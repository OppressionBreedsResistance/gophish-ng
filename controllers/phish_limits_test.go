package controllers

import (
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"runtime"
	"strings"
	"testing"

	"github.com/OppressionBreedsResistance/gophish-ng/config"
	log "github.com/OppressionBreedsResistance/gophish-ng/logger"
	"github.com/OppressionBreedsResistance/gophish-ng/models"
)

func recipientLink(ctx *testContext, path, rid string) string {
	return fmt.Sprintf("%s%s?%s=%s", ctx.phishServer.URL, path, models.RecipientParameter, rid)
}

func lastEvent(t *testing.T) models.Event {
	t.Helper()
	events := getFirstCampaign(t).Events
	return events[len(events)-1]
}

// However much is posted, the start of it is kept and the submission counts.
func TestLargeSubmissionsAreCut(t *testing.T) {
	ctx := setupTest(t)
	defer tearDown(t, ctx)
	setCapture(t, true)
	c := getFirstCampaign(t)
	for i, filler := range []string{
		strings.Repeat("x", 1<<20),
		strings.Repeat("%41", 1<<19), // can be cut within an escape sequence
		strings.Repeat("&a=%C4%85", 1<<17),
		strings.Repeat("x", 11<<20),
	} {
		rid := c.Results[i%len(c.Results)].RId
		resp, err := http.Post(recipientLink(ctx, "/", rid), "application/x-www-form-urlencoded", strings.NewReader("login=jan&note="+filler))
		if err != nil {
			t.Fatal(err)
		}
		_ = resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("%d: status %d", i, resp.StatusCode)
		}
		if got := lastPayload(t, models.EventDataSubmit); got.Get("login") != "jan" || got.Get(models.RecipientParameter) != rid {
			t.Errorf("%d: the fields are missing", i)
		}
		if n := len(lastEvent(t).Details); n > 200<<10 {
			t.Errorf("%d: %d bytes stored", i, n)
		}
	}
}

// Nobody has to have a link for this one.
func TestLargeTurnstileAnswersAreCut(t *testing.T) {
	ctx := setupTest(t)
	defer tearDown(t, ctx)
	ps := NewPhishingServer(ctx.config.PhishConf, WithTurnstile(config.TurnstileConfig{SiteKey: "site", SecretKey: "secret"}))
	req := httptest.NewRequest(http.MethodPost, "/ts-verify", strings.NewReader("x="+strings.Repeat("x", 8<<20)))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	w := httptest.NewRecorder()
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	ps.server.Handler.ServeHTTP(w, req)
	runtime.ReadMemStats(&after)
	if n := after.TotalAlloc - before.TotalAlloc; w.Code != http.StatusForbidden || n > 2<<20 {
		t.Errorf("status %d, %d MB allocated", w.Code, n>>20)
	}
}

func TestLongUserAgentsAreCut(t *testing.T) {
	ctx := setupTest(t)
	defer tearDown(t, ctx)
	req, _ := http.NewRequest(http.MethodGet, recipientLink(ctx, "/track", getFirstCampaign(t).Results[0].RId), nil)
	req.Header.Set("User-Agent", "Mozilla/5.0 "+strings.Repeat("x", 30<<10))
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	d := models.EventDetails{}
	if err := json.Unmarshal([]byte(lastEvent(t).Details), &d); err != nil {
		t.Fatal(err)
	}
	if ua := d.Browser["user-agent"]; !strings.HasPrefix(ua, "Mozilla/5.0 xxx") || len(ua) > 1<<10 {
		t.Errorf("%d bytes stored", len(ua))
	}
}

func TestHugeHeadersAreRefused(t *testing.T) {
	ctx := setupTest(t)
	defer tearDown(t, ctx)
	ps := NewPhishingServer(ctx.config.PhishConf)
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	go func() { _ = ps.server.Serve(l) }()
	defer func() { _ = ps.server.Close() }()
	resp, err := http.Get(fmt.Sprintf("http://%s/robots.txt?x=%s", l.Addr(), strings.Repeat("x", 200<<10)))
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusRequestHeaderFieldsTooLarge {
		t.Errorf("status %d", resp.StatusCode)
	}
}

// Every visit used to load all events of the campaign, so a few parallel ones
// filled the memory once there were many.
func TestVisitsDontLoadTheHistory(t *testing.T) {
	ctx := setupTest(t)
	defer tearDown(t, ctx)
	c := getFirstCampaign(t)
	details := `{"payload":{"x":["` + strings.Repeat("x", 100<<10) + `"]}}`
	for range 200 {
		if err := models.AddEvent(&models.Event{Email: "test2@example.com", Message: models.EventClicked, Details: details}, c.Id); err != nil {
			t.Fatal(err)
		}
	}
	rid := c.Results[0].RId
	for _, path := range []string{"/", "/track", "/report", "/attachment", fmt.Sprintf("/static/attachments/%d/%s/a.txt", c.Id, rid)} {
		var before, after runtime.MemStats
		runtime.ReadMemStats(&before)
		get(t, recipientLink(ctx, path, rid))
		runtime.ReadMemStats(&after)
		if n := after.TotalAlloc - before.TotalAlloc; n > 10<<20 {
			t.Errorf("%s: %d MB allocated", path, n>>20)
		}
	}
}

// survives fails the test if f would end the whole server.
func survives(t *testing.T, f func()) {
	t.Helper()
	before := log.Logger.ExitFunc
	log.Logger.ExitFunc = func(int) { panic("the server exits") }
	defer func() {
		log.Logger.ExitFunc = before
		if r := recover(); r != nil {
			t.Errorf("%v", r)
		}
	}()
	f()
}

// The files can't be opened while there are too many connections.
func TestMissingFilesDontStopTheServer(t *testing.T) {
	ctx := setupTest(t)
	defer tearDown(t, ctx)
	r := getFirstCampaign(t).Results[0]
	wd, _ := os.Getwd()
	if err := os.Chdir(t.TempDir()); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = os.Chdir(wd) }()
	survives(t, func() {
		w := httptest.NewRecorder()
		customNotFound(w, httptest.NewRequest(http.MethodGet, "/nothing", nil))
		if w.Code != http.StatusNotFound {
			t.Errorf("status %d", w.Code)
		}
	})
	survives(t, func() {
		if err := r.UpdateGeo("192.0.2.1"); err == nil {
			t.Error("no error without the database")
		}
	})
}

// A visitor who passed the challenge as one recipient is not verified as another.
func TestTurnstileCountsForOneRecipient(t *testing.T) {
	ctx := setupTest(t)
	defer tearDown(t, ctx)
	setCapture(t, true)
	c := getFirstCampaign(t)
	a, b := c.Results[0], c.Results[1]
	ps := NewPhishingServer(ctx.config.PhishConf, WithTurnstile(config.TurnstileConfig{SiteKey: "site", SecretKey: "secret"}))
	verified := httptest.NewRecorder()
	ps.setTurnstileCookie(verified, a.RId)
	visit := func(method, link, body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, link, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		req.AddCookie(verified.Result().Cookies()[0])
		w := httptest.NewRecorder()
		ps.server.Handler.ServeHTTP(w, req)
		return w
	}
	query := "?" + models.RecipientParameter + "="
	for _, id := range []string{a.RId, b.RId} {
		w := visit(http.MethodGet, fmt.Sprintf("/static/attachments/%d/%s/a.txt%s%s", c.Id, id, query, a.RId), "")
		if challenged := strings.Contains(w.Body.String(), "cf-turnstile"); challenged != (id == b.RId) {
			t.Errorf("attachment of %s: challenged=%v", id, challenged)
		}
	}
	visit(http.MethodPost, "/"+query+a.RId, url.Values{models.RecipientParameter: {b.RId}, "login": {"jan"}}.Encode())
	if e := lastEvent(t); e.Message != models.EventDataSubmit || e.Email != a.Email {
		t.Errorf("%s for %s", e.Message, e.Email)
	}
}
