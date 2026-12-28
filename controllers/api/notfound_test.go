package api

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
)

// TestGetMissingObjectsReturnNotFound ensures the API answers 404 (not 200 with
// an empty object) for campaigns, templates, pages, sending profiles and groups
// that do not exist.
func TestGetMissingObjectsReturnNotFound(t *testing.T) {
	ctx := setupTest(t)
	createTestData(t)
	paths := []string{
		"/api/campaigns/9999",
		"/api/campaigns/9999/results",
		"/api/campaigns/9999/summary",
		"/api/campaigns/9999/complete",
		"/api/templates/9999",
		"/api/pages/9999",
		"/api/smtp/9999",
		"/api/groups/9999",
		"/api/groups/9999/summary",
	}
	for _, p := range paths {
		r := httptest.NewRequest(http.MethodGet, p, nil)
		r.Header.Set("Authorization", fmt.Sprintf("Bearer %s", ctx.apiKey))
		w := httptest.NewRecorder()
		ctx.apiServer.ServeHTTP(w, r)
		if w.Code != http.StatusNotFound {
			t.Errorf("GET %s: status %d, want %d (body %s)", p, w.Code, http.StatusNotFound, w.Body.String())
		}
	}
}
