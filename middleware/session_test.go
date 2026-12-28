package middleware

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

// gorilla/sessions >= 1.4 defaults to SameSite=None. Browsers drop a
// SameSite=None cookie that is not Secure, so the admin session would never
// stick and every login would bounce back to /login. The session cookie must
// be SameSite=Lax (the browser default the older version relied on).
func TestSessionCookieSameSiteLax(t *testing.T) {
	r := httptest.NewRequest(http.MethodGet, "/", nil)
	w := httptest.NewRecorder()
	session, err := Store.Get(r, "gophish")
	if err != nil {
		t.Fatalf("error getting session: %v", err)
	}
	session.Values["id"] = int64(1)
	if err := session.Save(r, w); err != nil {
		t.Fatalf("error saving session: %v", err)
	}
	cookies := w.Result().Cookies()
	if len(cookies) != 1 {
		t.Fatalf("expected 1 cookie, got %d", len(cookies))
	}
	c := cookies[0]
	if c.SameSite != http.SameSiteLaxMode {
		t.Fatalf("unexpected SameSite for session cookie: %v (Set-Cookie: %s)", c.SameSite, w.Header().Get("Set-Cookie"))
	}
	if !c.HttpOnly {
		t.Fatal("session cookie is not HttpOnly")
	}
}
