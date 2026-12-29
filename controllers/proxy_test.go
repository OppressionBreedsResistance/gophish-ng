package controllers

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/OppressionBreedsResistance/gophish-ng/config"
	"github.com/OppressionBreedsResistance/gophish-ng/models"
)

// The address of a visitor is taken from what trusted proxies say, not from
// what the visitor sends.
func TestVisitorAddress(t *testing.T) {
	ctx := setupTest(t)
	defer tearDown(t, ctx)
	conf := config.PhishServer{}
	if err := json.Unmarshal([]byte(`{"trusted_proxies": ["10.0.0.0/8", "2001:db8::5", "nonsense"]}`), &conf); err != nil {
		t.Fatal(err)
	}
	h := NewPhishingServer(conf).server.Handler
	link := "/track?" + models.RecipientParameter + "=" + getFirstCampaign(t).Results[0].RId
	for _, tc := range []struct {
		peer      string
		forwarded []string
		real      string
		want      string
	}{
		{"192.0.2.1:1234", nil, "", "192.0.2.1"},
		// Nobody in between, so the headers are made up
		{"192.0.2.1:1234", []string{"8.8.8.8"}, "9.9.9.9", "192.0.2.1"},
		// nginx on the same server
		{"127.0.0.1:1234", []string{"192.0.2.1"}, "", "192.0.2.1"},
		{"[::1]:1234", []string{"192.0.2.1"}, "", "192.0.2.1"},
		{"127.0.0.1:1234", []string{"8.8.8.8, 192.0.2.1"}, "", "192.0.2.1"},
		{"127.0.0.1:1234", []string{"8.8.8.8", "192.0.2.1"}, "", "192.0.2.1"},
		{"127.0.0.1:1234", []string{"8.8.8.8, 192.0.2.1"}, "9.9.9.9", "192.0.2.1"},
		{"127.0.0.1:1234", nil, "192.0.2.1", "192.0.2.1"},
		{"127.0.0.1:1234", []string{"2001:db8::1"}, "", "2001:db8::1"},
		{"127.0.0.1:1234", []string{"::ffff:192.0.2.1"}, "", "192.0.2.1"},
		{"127.0.0.1:1234", []string{"192.0.2.1:5555"}, "", "192.0.2.1"},
		{"127.0.0.1:1234", []string{"[2001:db8::1]:5555"}, "", "2001:db8::1"},
		// Cloudflare in front of nginx, and of the server itself
		{"127.0.0.1:1234", []string{"8.8.8.8, 192.0.2.1, 172.70.1.2"}, "172.70.1.2", "192.0.2.1"},
		{"[2606:4700::1]:1234", []string{"8.8.8.8, 192.0.2.1"}, "", "192.0.2.1"},
		// Proxies from the configuration
		{"10.1.2.3:1234", []string{"8.8.8.8, 192.0.2.1, 10.9.9.9"}, "", "192.0.2.1"},
		{"[2001:db8::5]:1234", []string{"192.0.2.1"}, "", "192.0.2.1"},
		{"127.0.0.1:1234", []string{"10.0.0.7"}, "", "10.0.0.7"},
		// Whatever isn't an address ends the search
		{"127.0.0.1:1234", []string{"not an address"}, "", "127.0.0.1"},
		{"127.0.0.1:1234", []string{"8.8.8.8, <b>, 10.0.0.7"}, "", "10.0.0.7"},
		{"127.0.0.1:1234", nil, "nonsense", "127.0.0.1"},
	} {
		req := httptest.NewRequest(http.MethodGet, link, nil)
		req.RemoteAddr = tc.peer
		for _, f := range tc.forwarded {
			req.Header.Add("X-Forwarded-For", f)
		}
		if tc.real != "" {
			req.Header.Set("X-Real-IP", tc.real)
		}
		h.ServeHTTP(httptest.NewRecorder(), req)
		d := models.EventDetails{}
		if err := json.Unmarshal([]byte(lastEvent(t).Details), &d); err != nil {
			t.Fatal(err)
		}
		if got := d.Browser["address"]; got != tc.want {
			t.Errorf("%s %q %q: %q, want %q", tc.peer, tc.forwarded, tc.real, got, tc.want)
		}
	}
}

// Changing a header must not reset the limit for guessing passwords.
func TestLoginLimitIgnoresForgedAddresses(t *testing.T) {
	ctx := setupTest(t)
	defer tearDown(t, ctx)
	for peer, forwarded := range map[string]string{
		"192.0.2.1:1234":  "203.0.113.%d",
		"127.0.0.1:1234":  "203.0.113.%d, 192.0.2.2",
		"172.70.1.2:1234": "203.0.113.%d", // only the phishing server is meant to be behind Cloudflare
	} {
		h := NewAdminServer(config.AdminServer{}).server.Handler
		last := 0
		for i := range 6 {
			req := httptest.NewRequest(http.MethodPost, "/login", strings.NewReader("username=nobody&password=x"))
			req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
			req.RemoteAddr = peer
			req.Header.Set("X-Forwarded-For", fmt.Sprintf(forwarded, i))
			w := httptest.NewRecorder()
			h.ServeHTTP(w, req)
			last = w.Code
		}
		if last != http.StatusTooManyRequests {
			t.Errorf("%s: status %d after 6 attempts", peer, last)
		}
	}
}

// The panel compares its own name with the one the browser is on.
func TestForwardedHost(t *testing.T) {
	ctx := setupTest(t)
	defer tearDown(t, ctx)
	h := NewAdminServer(config.AdminServer{}).server.Handler
	for peer, want := range map[string]int{"127.0.0.1:1234": http.StatusFound, "192.0.2.1:1234": http.StatusForbidden} {
		req := httptest.NewRequest(http.MethodPost, "/login", strings.NewReader("username=admin&password=gophish"))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		req.Header.Set("Origin", "https://panel.example")
		req.Header.Set("X-Forwarded-Host", "panel.example")
		req.RemoteAddr = peer
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		if w.Code != want {
			t.Errorf("%s: status %d, want %d", peer, w.Code, want)
		}
	}
}
