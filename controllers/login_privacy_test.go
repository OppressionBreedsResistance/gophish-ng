package controllers

import (
	"bytes"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/OppressionBreedsResistance/gophish-ng/config"
	log "github.com/OppressionBreedsResistance/gophish-ng/logger"
)

type syncBuffer struct {
	sync.Mutex
	b bytes.Buffer
}

func (s *syncBuffer) Write(p []byte) (int, error) {
	s.Lock()
	defer s.Unlock()
	return s.b.Write(p)
}

func (s *syncBuffer) String() string {
	s.Lock()
	defer s.Unlock()
	return s.b.String()
}

func TestSecretsAreNotLogged(t *testing.T) {
	out := &syncBuffer{}
	before := log.Logger.Out
	log.Logger.SetOutput(out)
	defer log.Logger.SetOutput(before)
	ctx := setupTest(t)
	defer tearDown(t, ctx)
	for i, link := range []string{
		"/api/campaigns/?api_key=" + ctx.apiKey + "&a=1",
		"/api/campaigns/?a=1&api%5Fkey=" + ctx.apiKey,
		"/api/campaigns/?api_key=" + ctx.apiKey + ";x",
		"/oauth/callback?state=" + ctx.apiKey + "&code=" + ctx.apiKey + "&a=1",
	} {
		end := fmt.Sprintf("&n=line%d", i)
		resp, _ := get(t, ctx.adminServer.URL+link+end)
		if i < 2 && resp.StatusCode != http.StatusOK {
			t.Errorf("%s: status %d", link, resp.StatusCode)
		}
		for deadline := time.Now().Add(5 * time.Second); !strings.Contains(out.String(), end); time.Sleep(10 * time.Millisecond) {
			if time.Now().After(deadline) {
				t.Fatalf("not logged: %s", link)
			}
		}
	}
	if strings.Contains(out.String(), ctx.apiKey) {
		t.Errorf("in the log:\n%s", out)
	}
	if !strings.Contains(out.String(), "a=1") {
		t.Error("the other parameters are gone")
	}
}

// The time an answer takes must not tell which usernames exist.
func TestLoginTakesTheSameTimeForUnknownUsers(t *testing.T) {
	ctx := setupTest(t)
	defer tearDown(t, ctx)
	fastest := func(username string) time.Duration {
		h := NewAdminServer(config.AdminServer{}).server.Handler
		best := time.Hour
		for range 4 {
			req := httptest.NewRequest(http.MethodPost, "/login", strings.NewReader("username="+username+"&password=wrong"))
			req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
			w := httptest.NewRecorder()
			start := time.Now()
			h.ServeHTTP(w, req)
			best = min(best, time.Since(start))
			if w.Code != http.StatusUnauthorized {
				t.Fatalf("status %d", w.Code)
			}
		}
		return best
	}
	if known, unknown := fastest("admin"), fastest("nobody"); unknown < known/2 {
		t.Errorf("%v for an existing user, %v for an unknown one", known, unknown)
	}
}
