package controllers

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/OppressionBreedsResistance/gophish-ng/models"
)

// lastPayload returns the fields stored with the newest event of the campaign.
func lastPayload(t *testing.T, message string) url.Values {
	t.Helper()
	events := getFirstCampaign(t).Events
	e := events[len(events)-1]
	if e.Message != message {
		t.Fatalf("last event is %q, want %q", e.Message, message)
	}
	d := models.EventDetails{}
	if err := json.Unmarshal([]byte(e.Details), &d); err != nil {
		t.Fatal(err)
	}
	return d.Payload
}

func setCapture(t *testing.T, capture bool) {
	t.Helper()
	p := getFirstCampaign(t).Page
	p.UserId = 1
	p.CaptureCredentials = capture
	if err := models.PutPage(&p); err != nil {
		t.Fatal(err)
	}
}

func postMultipart(t *testing.T, ctx *testContext, rid string, file []byte) *http.Response {
	t.Helper()
	body := &bytes.Buffer{}
	form := multipart.NewWriter(body)
	_ = form.WriteField("login", "jan")
	f, _ := form.CreateFormFile("scan", "scan.pdf")
	_, _ = f.Write(file)
	_ = form.WriteField("note", "after the file")
	_ = form.Close()
	resp, err := http.Post(fmt.Sprintf("%s/?%s=%s", ctx.phishServer.URL, models.RecipientParameter, rid), form.FormDataContentType(), body)
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	return resp
}

// Forms sent as multipart/form-data used to be recorded without their fields.
func TestMultipartSubmit(t *testing.T) {
	ctx := setupTest(t)
	defer tearDown(t, ctx)
	setCapture(t, true)
	t.Setenv("TMPDIR", t.TempDir())
	rid := getFirstCampaign(t).Results[0].RId
	if resp := postMultipart(t, ctx, rid, bytes.Repeat([]byte("x"), 40<<20)); resp.StatusCode != http.StatusOK {
		t.Fatalf("status %d", resp.StatusCode)
	}
	got := lastPayload(t, models.EventDataSubmit)
	if got.Get("login") != "jan" || got.Get("note") != "after the file" || got.Get("scan") != "scan.pdf" {
		t.Fatalf("stored %v", got)
	}
	if files, _ := os.ReadDir(os.Getenv("TMPDIR")); len(files) != 0 {
		t.Fatalf("the file was stored: %v", files)
	}
}

// Without "Save what people submit" nothing typed may be stored, however the
// page sends it: scripts can send fields that have no name in the HTML.
func TestSubmitWithoutCapture(t *testing.T) {
	ctx := setupTest(t)
	defer tearDown(t, ctx)
	setCapture(t, false)
	rid := getFirstCampaign(t).Results[0].RId
	link := fmt.Sprintf("%s/?%s=%s", ctx.phishServer.URL, models.RecipientParameter, rid)
	resp, err := http.PostForm(link, url.Values{"password": {"hunter2"}})
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	got := lastPayload(t, models.EventDataSubmit)
	if len(got) != 1 || got.Get(models.RecipientParameter) != rid {
		t.Fatalf("stored %v", got)
	}
	postMultipart(t, ctx, rid, nil)
	if got := lastPayload(t, models.EventDataSubmit); len(got) != 1 {
		t.Fatalf("stored %v", got)
	}
}

func get(t *testing.T, link string) (*http.Response, string) {
	t.Helper()
	resp, err := http.Get(link)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	b, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	return resp, string(b)
}

// A hosted attachment is only there for its recipient and while the campaign
// runs, like the landing page.
func TestHostedAttachmentAccess(t *testing.T) {
	ctx := setupTest(t)
	defer tearDown(t, ctx)
	c := getFirstCampaign(t)
	rid := c.Results[0].RId
	put := func(id int64, rid string) string {
		dir := filepath.Join("static", "endpoint", "attachments", fmt.Sprint(id), rid)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "a.txt"), []byte("payload"), 0o644); err != nil {
			t.Fatal(err)
		}
		return fmt.Sprintf("%s/static/attachments/%d/%s/a.txt", ctx.phishServer.URL, id, rid)
	}
	defer func() {
		_ = os.RemoveAll(filepath.Join("static", "endpoint", "attachments", fmt.Sprint(c.Id)))
		_ = os.RemoveAll(filepath.Join("static", "endpoint", "attachments", "987654"))
	}()
	_, missing := get(t, ctx.phishServer.URL+"/nothing")
	good := put(c.Id, rid)
	if resp, body := get(t, good); resp.StatusCode != 200 || body != "payload" {
		t.Fatalf("%d %q", resp.StatusCode, body)
	}
	gone := []string{put(c.Id, "nobody"), put(987654, rid), good + "x", ctx.phishServer.URL + "/static/attachments/", ctx.phishServer.URL + "/static/nothing.png"}
	if err := models.CompleteCampaign(c.Id, 1); err != nil {
		t.Fatal(err)
	}
	for _, link := range append(gone, good) {
		if resp, body := get(t, link); resp.StatusCode != http.StatusNotFound || body != missing {
			t.Errorf("%s: %d %q", link, resp.StatusCode, body)
		}
	}
}

// Nothing in the answers may name the software, unless its owner chose to say
// whom to contact.
func TestNoServerMarkers(t *testing.T) {
	ctx := setupTest(t)
	defer tearDown(t, ctx)
	rid := getFirstCampaign(t).Results[0].RId
	resp, _ := get(t, fmt.Sprintf("%s/?%s=%s", ctx.phishServer.URL, models.RecipientParameter, rid))
	if v := resp.Header.Get("X-Server"); v != "" {
		t.Errorf("X-Server: %s", v)
	}
	for _, path := range []string{"/", "/track", "/report", "/attachment"} {
		resp, body := get(t, fmt.Sprintf("%s%s?%s=%s%%2b", ctx.phishServer.URL, path, models.RecipientParameter, rid))
		if resp.StatusCode != http.StatusNotFound || strings.Contains(body, "contact_address") {
			t.Errorf("%s: %d %s", path, resp.StatusCode, body)
		}
	}
}
