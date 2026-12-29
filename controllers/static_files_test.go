package controllers

import (
	"net/http"
	"os"
	"path/filepath"
	"testing"
)

// The panel needs no login for its scripts and icons, so nothing else from
// static/ may be there: attachments made for recipients and the IP database are.
func TestPanelServesOnlyItsOwnFiles(t *testing.T) {
	ctx := setupTest(t)
	defer tearDown(t, ctx)
	dir := filepath.Join("static", "endpoint", "attachments", "panel-test")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = os.RemoveAll(dir) }()
	if err := os.WriteFile(filepath.Join(dir, "a.html"), []byte("<script></script>"), 0o644); err != nil {
		t.Fatal(err)
	}
	for path, want := range map[string]int{
		"/ui/app.js":          http.StatusOK,
		"/images/icon.svg":    http.StatusOK,
		"/images/favicon.ico": http.StatusOK,
		"/images/":            http.StatusForbidden,
		"/endpoint/attachments/panel-test/a.html":       http.StatusNotFound,
		"/ui/../endpoint/attachments/panel-test/a.html": http.StatusNotFound,
		"/db/geolite2-city.mmdb":                        http.StatusNotFound,
		"/nothing":                                      http.StatusNotFound,
	} {
		if resp, _ := get(t, ctx.adminServer.URL+path); resp.StatusCode != want {
			t.Errorf("%s: %d, want %d", path, resp.StatusCode, want)
		}
	}
}
