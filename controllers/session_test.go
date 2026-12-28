package controllers

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"strings"
	"testing"

	"github.com/OppressionBreedsResistance/gophish-ng/auth"
	"github.com/OppressionBreedsResistance/gophish-ng/models"
)

// browser signs in and keeps cookies, without following redirects.
type browser struct {
	*http.Client
	t    *testing.T
	base string
}

func signIn(t *testing.T, ctx *testContext, username, password string) *browser {
	t.Helper()
	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatal(err)
	}
	b := &browser{Client: &http.Client{Jar: jar, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}, t: t, base: ctx.adminServer.URL}
	if status, _ := b.post("/login", url.Values{"username": {username}, "password": {password}}); status != http.StatusFound {
		t.Fatalf("signing in as %s: %d", username, status)
	}
	return b
}

func (b *browser) post(path string, form url.Values) (int, string) {
	b.t.Helper()
	resp, err := b.PostForm(b.base+path, form)
	if err != nil {
		b.t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	body, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(body)
}

func (b *browser) signedIn() bool {
	b.t.Helper()
	resp, err := b.Get(b.base + "/settings")
	if err != nil {
		b.t.Fatal(err)
	}
	_ = resp.Body.Close()
	return resp.StatusCode == http.StatusOK
}

// copy returns a browser with the same cookies, as after stealing them.
func (b *browser) copy() *browser {
	jar, _ := cookiejar.New(nil)
	u, _ := url.Parse(b.base)
	jar.SetCookies(u, b.Jar.Cookies(u))
	c := *b.Client
	c.Jar = jar
	return &browser{Client: &c, t: b.t, base: b.base}
}

func addAdmin(t *testing.T, name string) models.User {
	t.Helper()
	hash, err := auth.GeneratePasswordHash("gophish1")
	if err != nil {
		t.Fatal(err)
	}
	role, err := models.GetRoleBySlug(models.RoleAdmin)
	if err != nil {
		t.Fatal(err)
	}
	u := models.User{Username: name, Hash: hash, ApiKey: auth.GenerateSecureKey(auth.APIKeyLength), RoleID: role.ID}
	if err := models.PutUser(&u); err != nil {
		t.Fatal(err)
	}
	return u
}

func apiStatus(t *testing.T, ctx *testContext, key, method, path, body string) (int, string) {
	t.Helper()
	req, err := http.NewRequest(method, ctx.adminServer.URL+path, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer "+key)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	b, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(b)
}

func TestLogoutEndsTheSession(t *testing.T) {
	ctx := setupTest(t)
	defer tearDown(t, ctx)
	addAdmin(t, "eve")
	b := signIn(t, ctx, "eve", "gophish1")
	stolen, other := b.copy(), signIn(t, ctx, "eve", "gophish1")
	if !b.signedIn() || !stolen.signedIn() {
		t.Fatal("not signed in")
	}
	if resp, err := b.Get(b.base + "/logout"); err != nil {
		t.Fatal(err)
	} else {
		_ = resp.Body.Close()
	}
	if b.signedIn() || stolen.signedIn() {
		t.Error("the cookie still works after signing out")
	}
	if !other.signedIn() {
		t.Error("signing out ended another session")
	}
}

func TestLockingEndsAccess(t *testing.T) {
	ctx := setupTest(t)
	defer tearDown(t, ctx)
	u := addAdmin(t, "eve")
	b := signIn(t, ctx, "eve", "gophish1")
	if status, _ := apiStatus(t, ctx, u.ApiKey, "GET", "/api/campaigns/", ""); status != http.StatusOK {
		t.Fatalf("API: %d", status)
	}
	path := fmt.Sprintf("/api/users/%d", u.Id)
	if status, body := apiStatus(t, ctx, ctx.apiKey, "PUT", path, `{"username":"eve","role":"admin","account_locked":true}`); status != http.StatusOK {
		t.Fatalf("%d %s", status, body)
	}
	if b.signedIn() {
		t.Error("the session of a locked account still works")
	}
	if status, _ := apiStatus(t, ctx, u.ApiKey, "GET", "/api/campaigns/", ""); status != http.StatusUnauthorized {
		t.Errorf("the API key of a locked account: %d", status)
	}
	// Nobody may be left without a way in.
	if status, body := apiStatus(t, ctx, ctx.apiKey, "PUT", "/api/users/1", `{"username":"admin","role":"admin","account_locked":true}`); status != http.StatusBadRequest {
		t.Errorf("locking yourself: %d %s", status, body)
	}
	if status, body := apiStatus(t, ctx, ctx.apiKey, "PUT", "/api/users/1", `{"username":"admin","role":"user"}`); status == http.StatusOK {
		t.Errorf("the only other admin is locked: %s", body)
	}
	if status, body := apiStatus(t, ctx, ctx.apiKey, "DELETE", path, ""); status != http.StatusOK {
		t.Errorf("deleting a locked admin: %d %s", status, body)
	}
}

func TestPasswordChangeEndsOtherSessions(t *testing.T) {
	ctx := setupTest(t)
	defer tearDown(t, ctx)
	u := addAdmin(t, "eve")
	b, other := signIn(t, ctx, "eve", "gophish1"), signIn(t, ctx, "eve", "gophish1")
	status, body := b.post("/settings", url.Values{"current_password": {"wrong"}, "new_password": {"second-pass"}, "confirm_new_password": {"second-pass"}})
	if status != http.StatusBadRequest || strings.Contains(body, "bcrypt") || !strings.Contains(body, "current password") {
		t.Errorf("%d %s", status, body)
	}
	status, body = b.post("/settings", url.Values{"current_password": {"gophish1"}, "new_password": {"second-pass"}, "confirm_new_password": {"second-pass"}})
	if status != http.StatusOK {
		t.Fatalf("%d %s", status, body)
	}
	if !b.signedIn() || other.signedIn() {
		t.Errorf("this session: %v, the other one: %v", b.signedIn(), other.signedIn())
	}
	answer := struct{ Data string }{}
	if err := json.Unmarshal([]byte(body), &answer); err != nil {
		t.Fatal(err)
	}
	if status, _ := apiStatus(t, ctx, u.ApiKey, "GET", "/api/campaigns/", ""); status != http.StatusUnauthorized {
		t.Errorf("the previous API key: %d", status)
	}
	if status, _ := apiStatus(t, ctx, answer.Data, "GET", "/api/campaigns/", ""); status != http.StatusOK {
		t.Errorf("the new API key: %d", status)
	}

	// The same when an admin sets the password
	path := fmt.Sprintf("/api/users/%d", u.Id)
	if status, body := apiStatus(t, ctx, ctx.apiKey, "PUT", path, `{"username":"eve","role":"admin","password":"third-pass"}`); status != http.StatusOK {
		t.Fatalf("%d %s", status, body)
	}
	if b.signedIn() {
		t.Error("the session survived a password set by an admin")
	}
	if status, _ := apiStatus(t, ctx, answer.Data, "GET", "/api/campaigns/", ""); status != http.StatusUnauthorized {
		t.Errorf("the API key after a password set by an admin: %d", status)
	}
}

// Setting the password after the first sign-in keeps the session and the API
// key, which may have been chosen with GOPHISH_INITIAL_API_TOKEN.
func TestRequiredPasswordChangeKeepsAccess(t *testing.T) {
	ctx := setupTest(t)
	defer tearDown(t, ctx)
	u := addAdmin(t, "eve")
	u.PasswordChangeRequired = true
	if err := models.PutUser(&u); err != nil {
		t.Fatal(err)
	}
	b := signIn(t, ctx, "eve", "gophish1")
	if status, body := b.post("/reset_password", url.Values{"password": {"second-pass"}, "confirm_password": {"second-pass"}}); status != http.StatusFound {
		t.Fatalf("%d %s", status, body)
	}
	if !b.signedIn() {
		t.Error("signed out")
	}
	if status, _ := apiStatus(t, ctx, u.ApiKey, "GET", "/api/campaigns/", ""); status != http.StatusOK {
		t.Errorf("API: %d", status)
	}
}

func TestImpersonate(t *testing.T) {
	ctx := setupTest(t)
	defer tearDown(t, ctx)
	addAdmin(t, "eve")
	addAdmin(t, "boss")
	b := signIn(t, ctx, "boss", "gophish1")
	if status, _ := b.post("/impersonate", url.Values{"username": {"eve"}}); status != http.StatusFound {
		t.Fatal(status)
	}
	resp, err := b.Get(b.base + "/settings")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	page, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(page), `"user":"eve"`) {
		t.Fatalf("%d %s", resp.StatusCode, page)
	}
}

func TestUsernamesAreDistinct(t *testing.T) {
	ctx := setupTest(t)
	defer tearDown(t, ctx)
	for name, want := range map[string]int{"Admin": 400, " admin ": 400, "   ": 400, "jan": 200} {
		if status, body := apiStatus(t, ctx, ctx.apiKey, "POST", "/api/users/", fmt.Sprintf(`{"username":%q,"password":"long-enough","role":"user"}`, name)); status != want {
			t.Errorf("%q: %d %s", name, status, body)
		}
	}
	if status, _ := apiStatus(t, ctx, ctx.apiKey, "POST", "/api/users/", `{"username":"JAN ","password":"long-enough","role":"user"}`); status != 400 {
		t.Errorf("JAN: %d", status)
	}
	long := strings.Repeat("x", 73)
	if status, body := apiStatus(t, ctx, ctx.apiKey, "POST", "/api/users/", `{"username":"ola","password":"`+long+`","role":"user"}`); status != 400 || !strings.Contains(body, "72") {
		t.Errorf("a password bcrypt can't hash: %d %s", status, body)
	}
}
