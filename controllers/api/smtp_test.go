package api

import (
	"bytes"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
)

// postSMTP sends a sending profile to POST /api/smtp/ through the full API
// router (authentication included) and returns the response.
func postSMTP(t *testing.T, ctx *testContext, body string) *httptest.ResponseRecorder {
	t.Helper()
	r := httptest.NewRequest(http.MethodPost, "/api/smtp/", bytes.NewBufferString(body))
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("Authorization", fmt.Sprintf("Bearer %s", ctx.apiKey))
	w := httptest.NewRecorder()
	ctx.apiServer.ServeHTTP(w, r)
	return w
}

// An invalid sending profile is a client error, as it already is for PUT.
func TestPostSMTPInvalidFromIsBadRequest(t *testing.T) {
	ctx := setupTest(t)
	w := postSMTP(t, ctx, `{"name":"Display name","host":"1.1.1.1:25","from_address":"Foo Bar <foo@example.com>"}`)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("unexpected status code. expected %d got %d (%s)", http.StatusBadRequest, w.Code, w.Body.String())
	}
}

func TestPostSMTPMissingHostIsBadRequest(t *testing.T) {
	ctx := setupTest(t)
	w := postSMTP(t, ctx, `{"name":"No host","from_address":"foo@example.com"}`)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("unexpected status code. expected %d got %d (%s)", http.StatusBadRequest, w.Code, w.Body.String())
	}
}

func TestPostSMTPValid(t *testing.T) {
	ctx := setupTest(t)
	w := postSMTP(t, ctx, `{"name":"Valid","host":"1.1.1.1:25","from_address":"foo@example.com"}`)
	if w.Code != http.StatusCreated {
		t.Fatalf("unexpected status code. expected %d got %d (%s)", http.StatusCreated, w.Code, w.Body.String())
	}
}
