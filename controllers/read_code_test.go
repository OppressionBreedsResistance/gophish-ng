package controllers

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"

	log "github.com/OppressionBreedsResistance/gophish-ng/logger"
	"github.com/OppressionBreedsResistance/gophish-ng/models"
)

type opened struct {
	Success   *bool
	Message   string
	Passwords map[string]url.Values
	Locked    int
}

func openPasswords(t *testing.T, ctx *testContext, apiKey string, campaign int64, code string) (int, opened) {
	t.Helper()
	body, _ := json.Marshal(map[string]string{"code": code})
	req, _ := http.NewRequest(http.MethodPost, fmt.Sprintf("%s/api/campaigns/%d/passwords", ctx.adminServer.URL, campaign), strings.NewReader(string(body)))
	req.Header.Set("Authorization", "Bearer "+apiKey)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	b, _ := io.ReadAll(resp.Body)
	o := opened{}
	if err := json.Unmarshal(b, &o); err != nil {
		t.Fatalf("%d %s", resp.StatusCode, b)
	}
	if resp.StatusCode == http.StatusOK && resp.Header.Get("Cache-Control") != "no-store" {
		t.Error("the answer may be cached")
	}
	return resp.StatusCode, o
}

func newCode(t *testing.T) string {
	t.Helper()
	code := models.NewReadCode()
	if err := models.UseReadCode(1, code); err != nil {
		t.Fatal(err)
	}
	return code
}

// savePasswords makes the landing page of the test campaign save them.
func savePasswords(t *testing.T) models.Campaign {
	t.Helper()
	c := getFirstCampaign(t)
	p := c.Page
	p.UserId, p.CapturePasswords = 1, true
	p.HTML = `<form><input name="login"><input type="password"></form>`
	if err := models.PutPage(&p); err != nil {
		t.Fatal(err)
	}
	return c
}

func submit(t *testing.T, ctx *testContext, rid, password string) {
	t.Helper()
	resp, err := http.PostForm(recipientLink(ctx, "/", rid), url.Values{"login": {"jan"}, "password": {password}})
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
}

func lastSealed(t *testing.T) models.EventDetails {
	t.Helper()
	d := models.EventDetails{}
	if err := json.Unmarshal([]byte(lastEvent(t).Details), &d); err != nil {
		t.Fatal(err)
	}
	return d
}

func TestReadingSubmittedPasswords(t *testing.T) {
	ctx := setupTest(t)
	defer tearDown(t, ctx)
	first := newCode(t)
	c := savePasswords(t)
	submit(t, ctx, c.Results[0].RId, "Tajne,1")
	if e := lastEvent(t); strings.Contains(e.Details, "Tajne") || !strings.Contains(e.Details, "jan") {
		t.Fatal(e.Details)
	}
	one := lastSealed(t).Sealed.Id

	status, got := openPasswords(t, ctx, ctx.apiKey, c.Id, first)
	if status != http.StatusOK || got.Locked != 0 || got.Passwords[one].Get("password") != "Tajne,1" {
		t.Fatalf("%d %+v", status, got)
	}

	// Each code opens what was saved while it was the latest one
	second := newCode(t)
	if status, got = openPasswords(t, ctx, ctx.apiKey, c.Id, second); status != http.StatusOK || got.Locked != 1 || len(got.Passwords) != 0 {
		t.Fatalf("%d %+v", status, got)
	}
	submit(t, ctx, c.Results[1].RId, "Tajne,2")
	two := lastSealed(t).Sealed.Id
	if status, got = openPasswords(t, ctx, ctx.apiKey, c.Id, strings.ToLower(second)); status != http.StatusOK || got.Locked != 1 || got.Passwords[two].Get("password") != "Tajne,2" {
		t.Fatalf("%d %+v", status, got)
	}
	if status, got = openPasswords(t, ctx, ctx.apiKey, c.Id, first); status != http.StatusOK || got.Locked != 1 || got.Passwords[one].Get("password") != "Tajne,1" || len(got.Passwords) != 1 {
		t.Fatalf("%d %+v", status, got)
	}

	for _, wrong := range []string{"", "AAAA-AAAA-AAAA-AAAA-AAAA-AAAA-AAAA", first[:20]} {
		if status, got = openPasswords(t, ctx, ctx.apiKey, c.Id, wrong); status != http.StatusBadRequest || got.Message != models.ErrReadCode.Error() || got.Passwords != nil {
			t.Errorf("%q: %d %+v", wrong, status, got)
		}
	}
}

func TestPasswordsAreForTheOwnerOfTheCampaign(t *testing.T) {
	ctx := setupTest(t)
	defer tearDown(t, ctx)
	code := newCode(t)
	c := savePasswords(t)
	submit(t, ctx, c.Results[0].RId, "Tajne")
	addAdmin(t, "eve")
	eve, err := models.GetUserByUsername("eve")
	if err != nil {
		t.Fatal(err)
	}
	if status, got := openPasswords(t, ctx, eve.ApiKey, c.Id, code); status != http.StatusNotFound || got.Passwords != nil {
		t.Errorf("another user: %d %+v", status, got)
	}
	resp, err := http.Post(fmt.Sprintf("%s/api/campaigns/%d/passwords", ctx.adminServer.URL, c.Id), "application/json", strings.NewReader(`{"code":"`+code+`"}`))
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Errorf("without a key: %d", resp.StatusCode)
	}
}

// What can't be decrypted must not keep the rest from being read.
func TestDamagedPasswordsAreSkipped(t *testing.T) {
	ctx := setupTest(t)
	defer tearDown(t, ctx)
	code := newCode(t)
	c := savePasswords(t)
	submit(t, ctx, c.Results[0].RId, "Tajne,1")
	moved := lastEvent(t)
	moved.Id, moved.Email = 0, c.Results[1].Email
	if err := models.AddEvent(&moved, c.Id); err != nil {
		t.Fatal(err)
	}
	submit(t, ctx, c.Results[1].RId, "Tajne,2")
	status, got := openPasswords(t, ctx, ctx.apiKey, c.Id, code)
	if status != http.StatusOK || got.Locked != 1 || len(got.Passwords) != 2 {
		t.Errorf("%d %+v", status, got)
	}
}

func TestSavingPasswordsNeedsAReadCode(t *testing.T) {
	ctx := setupTest(t)
	defer tearDown(t, ctx)
	page := func(method, path string, id int64) (int, string) {
		body, _ := json.Marshal(models.Page{Id: id, Name: "Saves passwords", HTML: "<form><input type=password></form>", CapturePasswords: true})
		req, _ := http.NewRequest(method, ctx.adminServer.URL+path, strings.NewReader(string(body)))
		req.Header.Set("Authorization", "Bearer "+ctx.apiKey)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = resp.Body.Close() }()
		b, _ := io.ReadAll(resp.Body)
		return resp.StatusCode, string(b)
	}
	c := getFirstCampaign(t)
	if status, body := page(http.MethodPost, "/api/pages/", 0); status != http.StatusBadRequest || !strings.Contains(body, "read code") {
		t.Errorf("new page: %d %s", status, body)
	}
	if status, body := page(http.MethodPut, fmt.Sprintf("/api/pages/%d", c.PageId), c.PageId); status != http.StatusBadRequest || !strings.Contains(body, "read code") {
		t.Errorf("existing page: %d %s", status, body)
	}
	newCode(t)
	if status, body := page(http.MethodPost, "/api/pages/", 0); status != http.StatusCreated {
		t.Errorf("with a code: %d %s", status, body)
	}
}

// A code that nobody has must never be used, or the passwords are lost. So the
// panel shows it first, and the server uses it when the user has saved it.
func TestReadCodeSettings(t *testing.T) {
	ctx := setupTest(t)
	defer tearDown(t, ctx)
	addAdmin(t, "eve")
	eve, err := models.GetUserByUsername("eve")
	if err != nil {
		t.Fatal(err)
	}
	b := newBrowser(t, ctx)
	send := func(path string, fields url.Values) (int, map[string]string, string) {
		status, body := b.post(path, fields)
		answer := struct {
			Message string
			Data    map[string]string
		}{}
		if err := json.Unmarshal([]byte(body), &answer); err != nil {
			t.Fatalf("%d %s", status, body)
		}
		return status, answer.Data, answer.Message
	}
	newOne := func(password string) string {
		status, data, message := send("/settings/read_code", url.Values{"password": {password}})
		if status != http.StatusOK || len(data["code"]) != 34 {
			t.Fatalf("%d %q", status, message)
		}
		return data["code"]
	}
	current := func() string {
		k, err := models.LatestReadKey(eve.Id)
		if err != nil {
			return ""
		}
		return k.PublicKey
	}
	first := newOne("")
	if current() != "" {
		t.Fatal("the code is used before the user has it")
	}
	if status, data, message := send("/settings/read_code/use", url.Values{"code": {first}}); status != http.StatusOK || data["created"] == "" {
		t.Fatalf("%d %q", status, message)
	}
	one := current()
	if one == "" {
		t.Fatal("the code is not used")
	}
	// Someone at an open browser must not be able to replace it
	for _, password := range []string{"", "wrong"} {
		for path, fields := range map[string]url.Values{"/settings/read_code": {}, "/settings/read_code/use": {"code": {models.NewReadCode()}}} {
			fields.Set("password", password)
			if status, data, message := send(path, fields); status != http.StatusBadRequest || data != nil || !strings.Contains(message, "password") {
				t.Errorf("%s %q: %d %q", path, password, status, message)
			}
		}
	}
	second := newOne("gophish1")
	if status, _, _ := send("/settings/read_code/use", url.Values{"code": {"x"}, "password": {"gophish1"}}); status != http.StatusBadRequest || current() != one {
		t.Error("something else is used as a code")
	}
	if status, _, message := send("/settings/read_code/use", url.Values{"code": {second}, "password": {"gophish1"}}); status != http.StatusOK || current() == one {
		t.Errorf("%d %q", status, message)
	}
	resp, err := b.Get(ctx.adminServer.URL + "/settings")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	page, _ := io.ReadAll(resp.Body)
	if !strings.Contains(string(page), `"readCode":"20`) || strings.Contains(string(page), second) {
		t.Error("the page doesn't tell that there is a code, or shows it")
	}
}

// The log lies next to the database, or in the journal of the server.
func TestSubmittedDataIsNotLogged(t *testing.T) {
	out := &syncBuffer{}
	before := log.Logger.Out
	log.Logger.SetOutput(out)
	defer log.Logger.SetOutput(before)
	ctx := setupTest(t)
	defer tearDown(t, ctx)
	c := getFirstCampaign(t)
	rid := c.Results[0].RId
	link := recipientLink(ctx, "/portal", rid)
	req, _ := http.NewRequest(http.MethodGet, link+"&password=Sekret123&%7B%22p%22:%22Sekret123%22%7D&utm_source=mail", nil)
	req.Header.Set("Referer", link+"&password=Sekret123")
	for _, send := range []func() (*http.Response, error){
		func() (*http.Response, error) { return http.DefaultClient.Do(req) },
		func() (*http.Response, error) {
			return http.Post(link, "application/x-www-form-urlencoded", strings.NewReader("password=%Sekret123"))
		},
		func() (*http.Response, error) {
			return http.Post(link, "multipart/form-data; boundary=x", strings.NewReader("--x\r\nSekret123\r\n\r\n"))
		},
	} {
		resp, err := send()
		if err != nil {
			t.Fatal(err)
		}
		_ = resp.Body.Close()
	}
	text := out.String()
	for _, secret := range []string{"Sekret", "%Se"} {
		if strings.Contains(text, secret) {
			t.Errorf("%q is in the log:\n%s", secret, text)
		}
	}
	if !strings.Contains(text, "/portal?"+models.RecipientParameter+"="+rid) {
		t.Errorf("the log doesn't tell who it was:\n%s", text)
	}
}
