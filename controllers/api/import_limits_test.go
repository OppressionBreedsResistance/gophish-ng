package api

import (
	"bytes"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/OppressionBreedsResistance/gophish-ng/dialer"
	"github.com/OppressionBreedsResistance/gophish-ng/models"
)

func importAs(ctx *testContext, u models.User, link string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPost, "/api/import/site", strings.NewReader(fmt.Sprintf(`{"url": %q}`, link)))
	req.Header.Set("Authorization", "Bearer "+u.ApiKey)
	w := httptest.NewRecorder()
	ctx.apiServer.ServeHTTP(w, req)
	return w
}

func plainUser(t *testing.T) models.User {
	t.Helper()
	role, err := models.GetRoleBySlug(models.RoleUser)
	if err != nil {
		t.Fatal(err)
	}
	u := models.User{Username: "jan", ApiKey: "jan's key", Role: role, RoleID: role.ID}
	if err := models.PutUser(&u); err != nil {
		t.Fatal(err)
	}
	return u
}

// Importing shows the content of a page, so only administrators can read
// internal ones, unless the configuration allows it.
func TestOnlyAdminsImportInternalSites(t *testing.T) {
	ctx := setupTest(t)
	page := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = fmt.Fprint(w, "<html><head></head><body>intranet</body></html>")
	}))
	defer page.Close()
	redirect := httptest.NewServer(http.RedirectHandler(page.URL, http.StatusFound))
	defer redirect.Close()
	jan := plainUser(t)
	for _, link := range []string{page.URL, redirect.URL, strings.Replace(page.URL, "127.0.0.1", "localhost", 1)} {
		if w := importAs(ctx, ctx.admin, link); w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "intranet") {
			t.Errorf("admin, %s: %d %s", link, w.Code, w.Body)
		}
		if w := importAs(ctx, jan, link); w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), "internal") {
			t.Errorf("user, %s: %d %s", link, w.Code, w.Body)
		}
	}
	before := *dialer.DefaultDialer
	defer func() { *dialer.DefaultDialer = before }()
	dialer.SetAllowedHosts([]string{"127.0.0.1"})
	if w := importAs(ctx, jan, page.URL); w.Code != http.StatusOK {
		t.Errorf("user, allowed host: %d %s", w.Code, w.Body)
	}
}

func TestImportGivesUpOnEndlessSites(t *testing.T) {
	ctx := setupTest(t)
	before := importTimeout
	importTimeout = 300 * time.Millisecond
	defer func() { importTimeout = before }()
	endless := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		for r.Context().Err() == nil {
			_, _ = fmt.Fprint(w, "x")
			w.(http.Flusher).Flush()
			time.Sleep(20 * time.Millisecond)
		}
	}))
	defer endless.Close()
	done := make(chan *httptest.ResponseRecorder, 1)
	go func() { done <- importAs(ctx, ctx.admin, endless.URL) }()
	select {
	case w := <-done:
		if w.Code != http.StatusBadRequest {
			t.Errorf("status %d", w.Code)
		}
	case <-time.After(3 * time.Second):
		t.Error("still waiting")
		endless.CloseClientConnections()
	}
}

func TestImportOfLargeSites(t *testing.T) {
	ctx := setupTest(t)
	for size, want := range map[int]int{5 << 20: http.StatusOK, 11 << 20: http.StatusBadRequest} {
		page := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			_, _ = io.WriteString(w, "<html><head></head><body>"+strings.Repeat("x", size)+"</body></html>")
		}))
		if w := importAs(ctx, ctx.admin, page.URL); w.Code != want {
			t.Errorf("%d MB: status %d", size>>20, w.Code)
		}
		page.Close()
	}
}

func TestImportGroupSaysWhatIsWrong(t *testing.T) {
	ctx := setupTest(t)
	body := &bytes.Buffer{}
	form := multipart.NewWriter(body)
	f, _ := form.CreateFormFile("files[]", "a.csv")
	_, _ = io.WriteString(f, "First Name,Last Name,Email\nJan,No\"wak,jan@example.com\n")
	_ = form.Close()
	req := httptest.NewRequest(http.MethodPost, "/api/import/group", body)
	req.Header.Set("Content-Type", form.FormDataContentType())
	req.Header.Set("Authorization", "Bearer "+ctx.apiKey)
	w := httptest.NewRecorder()
	ctx.apiServer.ServeHTTP(w, req)
	if w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), "line 2") {
		t.Errorf("%d %s", w.Code, w.Body)
	}
}
