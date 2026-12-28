package controllers

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/OppressionBreedsResistance/gophish-ng/models"
	"golang.org/x/oauth2"
)

// fakeGoogle hands out tokens like the token endpoint of Google does.
type fakeGoogle struct {
	account string
	scope   string
	refresh string // the only refresh token that works
	expires int
	calls   []url.Values
}

func (g *fakeGoogle) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	_ = r.ParseForm()
	g.calls = append(g.calls, r.PostForm)
	w.Header().Set("Content-Type", "application/json")
	if r.PostForm.Get("grant_type") == "refresh_token" && r.PostForm.Get("refresh_token") != g.refresh {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = fmt.Fprint(w, `{"error":"invalid_grant","error_description":"Token has been expired or revoked."}`)
		return
	}
	claims := base64.RawURLEncoding.EncodeToString([]byte(fmt.Sprintf(`{"email":%q}`, g.account)))
	_ = json.NewEncoder(w).Encode(map[string]interface{}{
		"access_token": fmt.Sprintf("access-%d", len(g.calls)), "expires_in": g.expires, "token_type": "Bearer",
		"scope": g.scope, "refresh_token": g.refresh, "id_token": "e30." + claims + ".sig",
	})
}

func startFakeGoogle(t *testing.T) *fakeGoogle {
	g := &fakeGoogle{account: "jan@gmail.com", scope: "openid https://mail.google.com/ email", refresh: "refresh-1", expires: 3599}
	ts := httptest.NewServer(g)
	before := models.OAuthEndpoints[models.AuthGoogle]
	models.OAuthEndpoints[models.AuthGoogle] = oauth2.Endpoint{AuthURL: ts.URL + "/auth", TokenURL: ts.URL + "/token", AuthStyle: oauth2.AuthStyleInParams}
	t.Cleanup(func() { ts.Close(); models.OAuthEndpoints[models.AuthGoogle] = before })
	return g
}

// connectURL creates a profile and returns the page of Google it leads to.
func connectURL(t *testing.T, ctx *testContext, name string) (int64, url.Values) {
	t.Helper()
	body := fmt.Sprintf(`{"name":%q,"host":"smtp.gmail.com:587","from_address":"jan@gmail.com","username":"Jan@gmail.com","auth_type":"google","oauth_client_id":"client","oauth_client_secret":"sekret"}`, name)
	status, answer := apiStatus(t, ctx, ctx.apiKey, "POST", "/api/smtp/", body)
	if status != http.StatusCreated {
		t.Fatalf("%d %s", status, answer)
	}
	profile := models.SMTP{}
	if err := json.Unmarshal([]byte(answer), &profile); err != nil {
		t.Fatal(err)
	}
	status, answer = apiStatus(t, ctx, ctx.apiKey, "POST", fmt.Sprintf("/api/smtp/%d/connect", profile.Id), `{"redirect_url":"https://localhost:3344/oauth/callback"}`)
	start := struct{ URL string }{}
	if err := json.Unmarshal([]byte(answer), &start); err != nil || status != http.StatusOK {
		t.Fatalf("%d %s", status, answer)
	}
	u, err := url.Parse(start.URL)
	if err != nil {
		t.Fatal(err)
	}
	return profile.Id, u.Query()
}

func signInAdmin(t *testing.T, ctx *testContext) *browser {
	t.Helper()
	u, err := models.GetUser(1)
	if err != nil {
		t.Fatal(err)
	}
	u.PasswordChangeRequired = false
	if err := models.PutUser(&u); err != nil {
		t.Fatal(err)
	}
	return signIn(t, ctx, "admin", "gophish")
}

func (b *browser) callback(q url.Values) string {
	b.t.Helper()
	resp, err := b.Get(b.base + "/oauth/callback?" + q.Encode())
	if err != nil {
		b.t.Fatal(err)
	}
	_ = resp.Body.Close()
	return resp.Header.Get("Location")
}

func profile(t *testing.T, id int64) models.SMTP {
	t.Helper()
	s, err := models.GetSMTP(id, 1)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestConnectGoogleAccount(t *testing.T) {
	ctx := setupTest(t)
	defer tearDown(t, ctx)
	g := startFakeGoogle(t)
	b := signInAdmin(t, ctx)
	id, q := connectURL(t, ctx, "gmail")
	for k, want := range map[string]string{"access_type": "offline", "prompt": "consent", "login_hint": "Jan@gmail.com", "client_id": "client", "response_type": "code"} {
		if q.Get(k) != want {
			t.Errorf("%s=%q", k, q.Get(k))
		}
	}
	page := fmt.Sprintf("/sending_profiles/%d", id)

	// Someone else must not be able to put their account into this profile
	addAdmin(t, "eve")
	eve := signIn(t, ctx, "eve", "gophish1")
	eve.callback(url.Values{"state": {q.Get("state")}, "code": {"stolen"}})
	b.callback(url.Values{"state": {"guessed"}, "code": {"x"}})
	if len(g.calls) != 0 || profile(t, id).OAuthConnected {
		t.Fatalf("a foreign answer was used: %v", g.calls)
	}

	if to := b.callback(url.Values{"state": {q.Get("state")}, "code": {"the-code"}}); to != page {
		t.Errorf("leads to %q", to)
	}
	if s := profile(t, id); !s.OAuthConnected || s.OAuthAccount != "jan@gmail.com" {
		t.Fatalf("not connected: %+v", s)
	}
	sent := g.calls[0]
	if sent.Get("code") != "the-code" || sent.Get("client_secret") != "sekret" || sent.Get("code_verifier") == "" || sent.Get("redirect_uri") != "https://localhost:3344/oauth/callback" {
		t.Error(sent)
	}
	b.callback(url.Values{"state": {q.Get("state")}, "code": {"again"}})
	if len(g.calls) != 1 {
		t.Error("an answer was used twice")
	}
	// The API tells that it is connected, but not the tokens
	if _, body := apiStatus(t, ctx, ctx.apiKey, "GET", fmt.Sprintf("/api/smtp/%d", id), ""); strings.Contains(body, "refresh-1") || strings.Contains(body, "access-1") || !strings.Contains(body, `"oauth_connected": true`) {
		t.Error(body)
	}
}

func TestConnectRefused(t *testing.T) {
	ctx := setupTest(t)
	defer tearDown(t, ctx)
	g := startFakeGoogle(t)
	b := signInAdmin(t, ctx)
	message := func() string {
		resp, err := b.Get(b.base + "/settings")
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = resp.Body.Close() }()
		buf := new(strings.Builder)
		_ = resp.Write(buf)
		return buf.String()
	}
	for i, tc := range []struct {
		prepare func()
		answer  url.Values
		want    string
	}{
		{func() {}, url.Values{"error": {"access_denied"}}, "access_denied"},
		{func() { g.account = "other@gmail.com" }, url.Values{"code": {"x"}}, "other@gmail.com"},
		{func() { g.account, g.scope = "jan@gmail.com", "openid email" }, url.Values{"code": {"x"}}, "permission"},
	} {
		tc.prepare()
		id, q := connectURL(t, ctx, fmt.Sprintf("gmail %d", i))
		tc.answer.Set("state", q.Get("state"))
		b.callback(tc.answer)
		if text := message(); !strings.Contains(text, tc.want) {
			t.Errorf("%d: no message about %s", i, tc.want)
		}
		if profile(t, id).OAuthConnected {
			t.Errorf("%d: connected", i)
		}
	}
}

func TestAccessIsRefreshed(t *testing.T) {
	ctx := setupTest(t)
	defer tearDown(t, ctx)
	g := startFakeGoogle(t)
	b := signInAdmin(t, ctx)
	id, q := connectURL(t, ctx, "gmail")
	g.expires = 60
	b.callback(url.Values{"state": {q.Get("state")}, "code": {"x"}})

	s := profile(t, id)
	token := func(want string, calls int) {
		t.Helper()
		if got, err := s.Access().Token(); err != nil || got != want || len(g.calls) != calls {
			t.Fatalf("%q %v, %d calls", got, err, len(g.calls))
		}
	}
	token("access-2", 2) // the first one is about to expire
	g.expires = 3599
	token("access-3", 3)
	token("access-3", 3)

	// The user removed gophish from the account
	id, q = connectURL(t, ctx, "gmail 2")
	g.expires = 60
	b.callback(url.Values{"state": {q.Get("state")}, "code": {"x"}})
	g.refresh = "something else"
	s = profile(t, id)
	for range 3 {
		if _, err := s.Access().Token(); err == nil || !strings.Contains(err.Error(), "connect") {
			t.Errorf("%v", err)
		}
	}
	if len(g.calls) != 5 || profile(t, id).OAuthConnected {
		t.Errorf("%d calls, still connected: %v", len(g.calls), profile(t, id).OAuthConnected)
	}
}

func TestConnectMailbox(t *testing.T) {
	ctx := setupTest(t)
	defer tearDown(t, ctx)
	g := startFakeGoogle(t)
	g.account = "soc@gmail.com"
	b := signInAdmin(t, ctx)
	connect := func() (int, string) {
		return apiStatus(t, ctx, ctx.apiKey, "POST", "/api/imap/connect", `{"redirect_url":"https://localhost:3344/oauth/callback"}`)
	}
	if status, body := connect(); status != http.StatusNotFound || !strings.Contains(body, "Save the settings") {
		t.Errorf("%d %s", status, body)
	}
	settings := `{"enabled":true,"host":"127.0.0.1","port":"993","tls":true,"username":"soc@gmail.com","auth_type":"google","oauth_client_id":"client","oauth_client_secret":"sekret"}`
	if status, body := apiStatus(t, ctx, ctx.apiKey, "POST", "/api/imap/", settings); status != http.StatusCreated {
		t.Fatalf("%d %s", status, body)
	}
	status, body := connect()
	start := struct{ URL string }{}
	if err := json.Unmarshal([]byte(body), &start); err != nil || status != http.StatusOK {
		t.Fatalf("%d %s", status, body)
	}
	u, err := url.Parse(start.URL)
	if err != nil {
		t.Fatal(err)
	}
	if to := b.callback(url.Values{"state": {u.Query().Get("state")}, "code": {"x"}}); to != "/settings#reporting" {
		t.Errorf("leads to %q", to)
	}
	_, body = apiStatus(t, ctx, ctx.apiKey, "GET", "/api/imap/", "")
	if !strings.Contains(body, `"oauth_connected": true`) || !strings.Contains(body, `"oauth_account": "soc@gmail.com"`) || strings.Contains(body, "refresh-1") || strings.Contains(body, "access-1") {
		t.Error(body)
	}
}
