package controllers

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/OppressionBreedsResistance/gophish-ng/auth"
	"github.com/OppressionBreedsResistance/gophish-ng/models"
)

func totp(t *testing.T, secret string, offset time.Duration) string {
	t.Helper()
	code, err := auth.TOTPCode(secret, time.Now().Add(offset))
	if err != nil {
		t.Fatal(err)
	}
	return code
}

// turnOn2FA sets it up the way the settings page does. The code of the
// previous 30 seconds is used, so that the current one is still unused.
func turnOn2FA(t *testing.T, b *browser) (secret string, codes []string) {
	t.Helper()
	status, body := b.post("/settings/two_factor/start", url.Values{"password": {"gophish1"}})
	start := struct {
		Data struct{ Secret, QR string }
	}{}
	if err := json.Unmarshal([]byte(body), &start); err != nil || status != http.StatusOK || start.Data.Secret == "" || start.Data.QR == "" {
		t.Fatalf("%d %s", status, body)
	}
	secret = start.Data.Secret
	status, body = b.post("/settings/two_factor/enable", url.Values{"code": {totp(t, secret, -30*time.Second)}})
	on := struct {
		Data struct{ Codes []string }
	}{}
	if err := json.Unmarshal([]byte(body), &on); err != nil || status != http.StatusOK || len(on.Data.Codes) != 10 {
		t.Fatalf("%d %s", status, body)
	}
	return secret, on.Data.Codes
}

func newBrowser(t *testing.T, ctx *testContext) *browser {
	t.Helper()
	b := signIn(t, ctx, "eve", "gophish1")
	return b
}

// signInAgain enters the password and then the code.
func (b *browser) secondStep(code string) (int, string) {
	b.t.Helper()
	status, _ := b.post("/login", url.Values{"username": {"eve"}, "password": {"gophish1"}})
	if status != http.StatusFound {
		b.t.Fatalf("password: %d", status)
	}
	if b.signedIn() {
		b.t.Fatal("signed in without the code")
	}
	return b.post("/login/code", url.Values{"code": {code}})
}

func TestTwoFactorSignIn(t *testing.T) {
	ctx := setupTest(t)
	defer tearDown(t, ctx)
	addAdmin(t, "eve")
	b, other := newBrowser(t, ctx), newBrowser(t, ctx)
	secret, codes := turnOn2FA(t, b)
	if !b.signedIn() {
		t.Error("turning it on signed this browser out")
	}
	if other.signedIn() {
		t.Error("a session that never saw a code goes on")
	}

	fresh := other
	if status, body := fresh.secondStep("000000"); status != http.StatusUnauthorized || !strings.Contains(body, "code") || fresh.signedIn() {
		t.Errorf("wrong code: %d", status)
	}
	code := totp(t, secret, 0)
	if status, _ := fresh.post("/login/code", url.Values{"code": {code}}); status != http.StatusFound || !fresh.signedIn() {
		t.Fatalf("the right code: %d", status)
	}
	third := fresh.copy()
	_, _ = third.Get(third.base + "/logout")
	if status, _ := third.secondStep(code); status != http.StatusUnauthorized || third.signedIn() {
		t.Error("a code worked twice")
	}

	// Recovery codes work once, however they are typed
	if status, _ := third.post("/login/code", url.Values{"code": {" " + strings.ToLower(codes[0]) + " "}}); status != http.StatusFound || !third.signedIn() {
		t.Errorf("recovery code: %d", status)
	}
	_, _ = third.Get(third.base + "/logout")
	if status, _ := third.secondStep(codes[0]); status != http.StatusUnauthorized {
		t.Errorf("a recovery code worked twice: %d", status)
	}
}

func TestSecondStepNeedsThePassword(t *testing.T) {
	ctx := setupTest(t)
	defer tearDown(t, ctx)
	u := addAdmin(t, "eve")
	b := newBrowser(t, ctx)
	secret, _ := turnOn2FA(t, b)
	stranger := b.copy()
	_, _ = stranger.Get(stranger.base + "/logout")
	if status, _ := stranger.post("/login/code", url.Values{"code": {totp(t, secret, 0)}}); status != http.StatusFound || stranger.signedIn() {
		t.Errorf("a code alone: %d", status)
	}
	// The account is locked, or gets a new password, between the two steps
	if status, _ := stranger.post("/login", url.Values{"username": {"eve"}, "password": {"gophish1"}}); status != http.StatusFound {
		t.Fatal(status)
	}
	if status, body := apiStatus(t, ctx, ctx.apiKey, "PUT", fmt.Sprintf("/api/users/%d", u.Id), `{"username":"eve","role":"admin","password":"another-one"}`); status != http.StatusOK {
		t.Fatal(body)
	}
	if status, _ := stranger.post("/login/code", url.Values{"code": {totp(t, secret, 0)}}); status != http.StatusFound || stranger.signedIn() {
		t.Errorf("the password was changed meanwhile: %d", status)
	}
}

func TestSecondStepLimitsGuessing(t *testing.T) {
	ctx := setupTest(t)
	defer tearDown(t, ctx)
	addAdmin(t, "eve")
	b := newBrowser(t, ctx)
	secret, _ := turnOn2FA(t, b)
	guesser := b.copy()
	_, _ = guesser.Get(guesser.base + "/logout")
	if status, _ := guesser.secondStep("000000"); status != http.StatusUnauthorized {
		t.Fatal(status)
	}
	status := 0
	for range 15 {
		status, _ = guesser.post("/login/code", url.Values{"code": {"000000"}})
	}
	if status != http.StatusTooManyRequests {
		t.Errorf("after 16 guesses: %d", status)
	}
	if status, _ := guesser.post("/login/code", url.Values{"code": {totp(t, secret, 0)}}); status != http.StatusTooManyRequests || guesser.signedIn() {
		t.Errorf("guessing goes on: %d", status)
	}
}

func TestTwoFactorSettings(t *testing.T) {
	ctx := setupTest(t)
	defer tearDown(t, ctx)
	u := addAdmin(t, "eve")
	b := newBrowser(t, ctx)
	if status, _ := b.post("/settings/two_factor/start", url.Values{"password": {"wrong"}}); status != http.StatusBadRequest {
		t.Errorf("without the password: %d", status)
	}
	if status, _ := b.post("/settings/two_factor/enable", url.Values{"code": {"123456"}}); status != http.StatusBadRequest {
		t.Errorf("enabling before starting: %d", status)
	}
	// Starting alone changes nothing about signing in
	if status, _ := b.post("/settings/two_factor/start", url.Values{"password": {"gophish1"}}); status != http.StatusOK {
		t.Fatal(status)
	}
	if status, _ := b.post("/settings/two_factor/enable", url.Values{"code": {"000000"}}); status != http.StatusBadRequest {
		t.Errorf("enabling with a wrong code: %d", status)
	}
	if !newBrowser(t, ctx).signedIn() {
		t.Fatal("asks for a code that was never confirmed")
	}
	secret, codes := turnOn2FA(t, b)
	if status, _ := b.post("/settings/two_factor/start", url.Values{"password": {"gophish1"}}); status != http.StatusBadRequest {
		t.Errorf("replacing the secret without turning it off: %d", status)
	}

	status, body := b.post("/settings/two_factor/codes", url.Values{"password": {"gophish1"}, "code": {totp(t, secret, 0)}})
	again := struct {
		Data struct{ Codes []string }
	}{}
	if err := json.Unmarshal([]byte(body), &again); err != nil || status != http.StatusOK || len(again.Data.Codes) != 10 {
		t.Fatalf("%d %s", status, body)
	}
	for _, tc := range []url.Values{
		{"password": {"wrong"}, "code": {again.Data.Codes[0]}},
		{"password": {"gophish1"}, "code": {"000000"}},
		{"password": {"gophish1"}, "code": {codes[0]}}, // replaced by the new ones
	} {
		if status, _ := b.post("/settings/two_factor/disable", tc); status != http.StatusBadRequest {
			t.Errorf("turned off with %v: %d", tc, status)
		}
	}
	if status, body := b.post("/settings/two_factor/disable", url.Values{"password": {"gophish1"}, "code": {again.Data.Codes[0]}}); status != http.StatusOK {
		t.Fatalf("%d %s", status, body)
	}
	if !b.signedIn() || !newBrowser(t, ctx).signedIn() {
		t.Error("signing in with the password alone doesn't work again")
	}

	// Neither the API nor a password change tells the secret or turns it off
	secret, _ = turnOn2FA(t, b)
	path := fmt.Sprintf("/api/users/%d", u.Id)
	if _, body := apiStatus(t, ctx, ctx.apiKey, "GET", path, ""); strings.Contains(body, secret) || !strings.Contains(body, `"two_factor_enabled": true`) {
		t.Error(body)
	}
	if status, _ := b.post("/settings", url.Values{"current_password": {"gophish1"}, "new_password": {"second-pass"}, "confirm_new_password": {"second-pass"}}); status != http.StatusOK || !b.signedIn() {
		t.Errorf("password change: %d", status)
	}
	if now, err := models.GetUser(u.Id); err != nil || !now.TwoFactorEnabled {
		t.Error("a password change turned it off")
	}
}

// Someone who lost both the phone and the recovery codes asks an admin.
func TestAdminTurnsOffTwoFactor(t *testing.T) {
	ctx := setupTest(t)
	defer tearDown(t, ctx)
	u := addAdmin(t, "eve")
	turnOn2FA(t, newBrowser(t, ctx))
	path := fmt.Sprintf("/api/users/%d/two_factor", u.Id)
	if status, body := apiStatus(t, ctx, u.ApiKey, "DELETE", path, ""); status != http.StatusBadRequest {
		t.Errorf("turning off one's own with the API key: %d %s", status, body)
	}
	if status, body := apiStatus(t, ctx, ctx.apiKey, "DELETE", path, ""); status != http.StatusOK {
		t.Fatalf("%d %s", status, body)
	}
	if !newBrowser(t, ctx).signedIn() {
		t.Error("still asks for a code")
	}
}
