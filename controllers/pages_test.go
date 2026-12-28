package controllers

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"os"
	"regexp"
	"strings"
	"testing"

	"github.com/OppressionBreedsResistance/gophish-ng/models"
	"github.com/PuerkitoBio/goquery"
)

// signedInClient returns a client that is signed in as the given user, whose
// password has to be "gophish".
func signedInClient(t *testing.T, ctx *testContext, username string) *http.Client {
	t.Helper()
	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatal(err)
	}
	client := &http.Client{Jar: jar, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := client.PostForm(ctx.adminServer.URL+"/login", url.Values{"username": {username}, "password": {"gophish"}})
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusFound {
		t.Fatalf("signing in as %s returned %d", username, resp.StatusCode)
	}
	return client
}

func addUser(t *testing.T, name, role string) {
	t.Helper()
	admin, err := models.GetUser(1)
	if err != nil {
		t.Fatal(err)
	}
	r, err := models.GetRoleBySlug(role)
	if err != nil {
		t.Fatal(err)
	}
	u := models.User{Username: name, Hash: admin.Hash, ApiKey: "key-of-" + role, RoleID: r.ID, Role: r}
	if err = models.PutUser(&u); err != nil {
		t.Fatal(err)
	}
}

// pagePaths returns an example path for each page the panel can draw.
func pagePaths(t *testing.T) []string {
	t.Helper()
	src, err := os.ReadFile("ui/src/app.tsx")
	if err != nil {
		t.Fatal(err)
	}
	var paths []string
	for _, m := range regexp.MustCompile(`\[/\^(\S+)\$/,`).FindAllStringSubmatch(string(src), -1) {
		p := strings.ReplaceAll(m[1], `\/`, "/")
		if strings.Contains(p, "|new)") {
			paths = append(paths, strings.Replace(p, `(\d+|new)`, "new", 1))
		}
		paths = append(paths, strings.NewReplacer(`(\d+|new)`, "12", `(\d+)`, "12").Replace(p))
	}
	if len(paths) < 15 {
		t.Fatalf("found only %d pages in app.tsx", len(paths))
	}
	return paths
}

func TestPagesEmbedBootData(t *testing.T) {
	ctx := setupTest(t)
	defer tearDown(t, ctx)
	name := `x</script><script>alert("1")</script>`
	addUser(t, name, models.RoleAdmin)
	client := signedInClient(t, ctx, name)
	for _, path := range pagePaths(t) {
		resp, err := client.Get(ctx.adminServer.URL + path)
		if err != nil {
			t.Fatal(err)
		}
		if resp.StatusCode != http.StatusOK {
			t.Errorf("%s: got status %d", path, resp.StatusCode)
			_ = resp.Body.Close()
			continue
		}
		if got := resp.Header.Get("Cache-Control"); got != "no-store" {
			t.Errorf("%s: Cache-Control is %q, but the page contains the API key", path, got)
		}
		if got := resp.Header.Get("Content-Security-Policy"); !strings.Contains(got, "script-src 'self'") {
			t.Errorf("%s: Content-Security-Policy is %q", path, got)
		}
		doc, err := goquery.NewDocumentFromReader(resp.Body)
		_ = resp.Body.Close()
		if err != nil {
			t.Fatal(err)
		}
		var boot bootData
		if err = json.Unmarshal([]byte(doc.Find("#boot").Text()), &boot); err != nil {
			t.Fatalf("%s: %v", path, err)
		}
		if boot.User != name || boot.APIKey != "key-of-admin" || !boot.Admin || boot.Title == "" {
			t.Errorf("%s: unexpected boot data %+v", path, boot)
		}
	}
}

func TestPagesNeedSignIn(t *testing.T) {
	ctx := setupTest(t)
	defer tearDown(t, ctx)
	client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	for _, path := range pagePaths(t) {
		resp, err := client.Get(ctx.adminServer.URL + path)
		if err != nil {
			t.Fatal(err)
		}
		body, _ := io.ReadAll(resp.Body)
		_ = resp.Body.Close()
		if resp.StatusCode != http.StatusTemporaryRedirect || strings.Contains(string(body), ctx.apiKey) {
			t.Errorf("%s: got status %d without signing in", path, resp.StatusCode)
		}
	}
}

func TestAdminPagesNeedPermission(t *testing.T) {
	ctx := setupTest(t)
	defer tearDown(t, ctx)
	addUser(t, "plain", models.RoleUser)
	client := signedInClient(t, ctx, "plain")
	for path, want := range map[string]int{"/users": http.StatusForbidden, "/webhooks": http.StatusForbidden, "/campaigns/new": http.StatusOK} {
		resp, err := client.Get(ctx.adminServer.URL + path)
		if err != nil {
			t.Fatal(err)
		}
		body, _ := io.ReadAll(resp.Body)
		_ = resp.Body.Close()
		if resp.StatusCode != want {
			t.Errorf("%s: got status %d, want %d", path, resp.StatusCode, want)
		}
		if want == http.StatusOK && !strings.Contains(string(body), `"admin":false`) {
			t.Errorf("%s: a plain user is shown as an admin", path)
		}
	}
}

// The panel refers to files that have to exist after a build.
func TestPagesAssets(t *testing.T) {
	ctx := setupTest(t)
	defer tearDown(t, ctx)
	for _, name := range []string{"app", "login", "reset_password"} {
		page, err := os.ReadFile(fmt.Sprintf("templates/%s.html", name))
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range regexp.MustCompile(`(?:src|href)="(/(?:ui|images)/[^"]+)"`).FindAllStringSubmatch(string(page), -1) {
			resp, err := http.Get(ctx.adminServer.URL + m[1])
			if err != nil {
				t.Fatal(err)
			}
			_ = resp.Body.Close()
			if resp.StatusCode != http.StatusOK {
				t.Errorf("%s.html: %s returned %d", name, m[1], resp.StatusCode)
			}
			if strings.HasPrefix(m[1], "/ui/") && resp.Header.Get("Cache-Control") != "no-cache" {
				t.Errorf("%s can be reused after an upgrade", m[1])
			}
		}
	}
}
