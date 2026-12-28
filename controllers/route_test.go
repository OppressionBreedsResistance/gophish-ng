package controllers

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/PuerkitoBio/goquery"
)

func attemptLogin(t *testing.T, ctx *testContext, client *http.Client, username, password, optionalPath string) *http.Response {
	resp, err := http.Get(fmt.Sprintf("%s/login", ctx.adminServer.URL))
	if err != nil {
		t.Fatalf("error requesting the /login endpoint: %v", err)
	}
	got := resp.StatusCode
	expected := http.StatusOK
	if got != expected {
		t.Fatalf("invalid status code received. expected %d got %d", expected, got)
	}

	doc, err := goquery.NewDocumentFromResponse(resp)
	if err != nil {
		t.Fatalf("error parsing /login response body")
	}
	elem := doc.Find("input[name='csrf_token']").First()
	token, ok := elem.Attr("value")
	if !ok {
		t.Fatal("unable to find csrf_token value in login response")
	}
	if client == nil {
		client = &http.Client{}
	}

	req, err := http.NewRequest("POST", fmt.Sprintf("%s/login%s", ctx.adminServer.URL, optionalPath), strings.NewReader(url.Values{
		"username":   {username},
		"password":   {password},
		"csrf_token": {token},
	}.Encode()))
	if err != nil {
		t.Fatalf("error creating new /login request: %v", err)
	}

	req.Header.Set("Cookie", resp.Header.Get("Set-Cookie"))
	req.Header.Add("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Referer", fmt.Sprintf("%s/login", ctx.adminServer.URL))

	resp, err = client.Do(req)
	if err != nil {
		t.Fatalf("error requesting the /login endpoint: %v", err)
	}
	return resp
}

// postLoginWithHeaders POSTs valid credentials to baseURL/login with the given
// request headers and no CSRF token. CSRF protection is based on the Fetch
// metadata (Sec-Fetch-Site) and Origin headers a browser sends, so the outcome
// depends only on those headers.
func postLoginWithHeaders(t *testing.T, client *http.Client, baseURL string, headers map[string]string) *http.Response {
	t.Helper()
	if client == nil {
		client = &http.Client{}
	}
	client.CheckRedirect = func(req *http.Request, via []*http.Request) error {
		return http.ErrUseLastResponse
	}
	req, err := http.NewRequest("POST", baseURL+"/login", strings.NewReader(url.Values{
		"username": {"admin"},
		"password": {"gophish"},
	}.Encode()))
	if err != nil {
		t.Fatalf("error creating new /login request: %v", err)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	resp, err := client.Do(req)
	if err != nil {
		t.Fatalf("error posting to the /login endpoint: %v", err)
	}
	return resp
}

func TestLoginCSRF(t *testing.T) {
	ctx := setupTest(t)
	defer tearDown(t, ctx)
	resp := postLoginWithHeaders(t, nil, ctx.adminServer.URL, map[string]string{
		"Sec-Fetch-Site": "cross-site",
		"Origin":         "https://evil.example",
	})
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("invalid status code received. expected %d got %d", http.StatusForbidden, resp.StatusCode)
	}
}

// Older browsers send no Sec-Fetch-Site; a mismatched Origin alone must still
// be rejected.
func TestLoginCrossOriginWithoutFetchMetadata(t *testing.T) {
	ctx := setupTest(t)
	defer tearDown(t, ctx)
	resp := postLoginWithHeaders(t, nil, ctx.adminServer.URL, map[string]string{
		"Origin": "https://evil.example",
	})
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("invalid status code received. expected %d got %d", http.StatusForbidden, resp.StatusCode)
	}
}

// A same-origin browser POST over plain HTTP (the admin panel reached through
// an SSH tunnel) must work without any token or Referer.
func TestLoginSameOriginPlainHTTP(t *testing.T) {
	ctx := setupTest(t)
	defer tearDown(t, ctx)
	resp := postLoginWithHeaders(t, nil, ctx.adminServer.URL, map[string]string{
		"Sec-Fetch-Site": "same-origin",
		"Origin":         ctx.adminServer.URL,
	})
	if resp.StatusCode != http.StatusFound {
		t.Fatalf("invalid status code received. expected %d got %d", http.StatusFound, resp.StatusCode)
	}
}

func TestInvalidCredentials(t *testing.T) {
	ctx := setupTest(t)
	defer tearDown(t, ctx)
	resp := attemptLogin(t, ctx, nil, "admin", "bogus", "")
	got := resp.StatusCode
	expected := http.StatusUnauthorized
	if got != expected {
		t.Fatalf("invalid status code received. expected %d got %d", expected, got)
	}
}

func TestSuccessfulLogin(t *testing.T) {
	ctx := setupTest(t)
	defer tearDown(t, ctx)
	resp := attemptLogin(t, ctx, nil, "admin", "gophish", "")
	got := resp.StatusCode
	expected := http.StatusOK
	if got != expected {
		t.Fatalf("invalid status code received. expected %d got %d", expected, got)
	}
}

func TestSuccessfulRedirect(t *testing.T) {
	ctx := setupTest(t)
	defer tearDown(t, ctx)
	next := "/campaigns"
	client := &http.Client{
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			return http.ErrUseLastResponse
		}}
	resp := attemptLogin(t, ctx, client, "admin", "gophish", fmt.Sprintf("?next=%s", next))
	got := resp.StatusCode
	expected := http.StatusFound
	if got != expected {
		t.Fatalf("invalid status code received. expected %d got %d", expected, got)
	}
	url, err := resp.Location()
	if err != nil {
		t.Fatalf("error parsing response Location header: %v", err)
	}
	if url.Path != next {
		t.Fatalf("unexpected Location header received. expected %s got %s", next, url.Path)
	}
}

func TestAccountLocked(t *testing.T) {
	ctx := setupTest(t)
	defer tearDown(t, ctx)
	resp := attemptLogin(t, ctx, nil, "houdini", "gophish", "")
	got := resp.StatusCode
	expected := http.StatusUnauthorized
	if got != expected {
		t.Fatalf("invalid status code received. expected %d got %d", expected, got)
	}
}

// newTLSAdminServer starts an admin server with use_tls enabled, modelling a
// production deployment reached over https (e.g. through an SSH tunnel).
func newTLSAdminServer(t *testing.T, ctx *testContext) *httptest.Server {
	conf := ctx.config.AdminConf
	conf.UseTLS = true
	conf.CSRFKey = "0123456789abcdef0123456789abcdef"
	srv := httptest.NewTLSServer(NewAdminServer(conf).server.Handler)
	t.Cleanup(srv.Close)
	return srv
}

// tlsLogin fetches the login form from srv and POSTs valid credentials with
// the CSRF token, optionally adding a Referer header.
func tlsLogin(t *testing.T, srv *httptest.Server, referer string) *http.Response {
	client := srv.Client()
	client.CheckRedirect = func(req *http.Request, via []*http.Request) error {
		return http.ErrUseLastResponse
	}
	resp, err := client.Get(srv.URL + "/login")
	if err != nil {
		t.Fatalf("error requesting the /login endpoint: %v", err)
	}
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("invalid status code received. expected %d got %d", http.StatusOK, resp.StatusCode)
	}
	cookies := resp.Cookies()
	doc, err := goquery.NewDocumentFromReader(resp.Body)
	if err != nil {
		t.Fatalf("error parsing /login response body: %v", err)
	}
	token, ok := doc.Find("input[name='csrf_token']").First().Attr("value")
	if !ok {
		t.Fatal("unable to find csrf_token value in login response")
	}
	req, err := http.NewRequest("POST", srv.URL+"/login", strings.NewReader(url.Values{
		"username":   {"admin"},
		"password":   {"gophish"},
		"csrf_token": {token},
	}.Encode()))
	if err != nil {
		t.Fatalf("error creating new /login request: %v", err)
	}
	for _, c := range cookies {
		req.AddCookie(c)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	if referer != "" {
		req.Header.Set("Referer", referer)
	}
	resp, err = client.Do(req)
	if err != nil {
		t.Fatalf("error posting to the /login endpoint: %v", err)
	}
	return resp
}

func TestLoginWithTLSReferer(t *testing.T) {
	ctx := setupTest(t)
	defer tearDown(t, ctx)
	srv := newTLSAdminServer(t, ctx)
	resp := tlsLogin(t, srv, srv.URL+"/login")
	if resp.StatusCode != http.StatusFound {
		t.Fatalf("invalid status code received. expected %d got %d", http.StatusFound, resp.StatusCode)
	}
	if loc, err := resp.Location(); err != nil || loc.Path != "/" {
		t.Fatalf("unexpected redirect location: %v (err %v)", loc, err)
	}
}

func TestLoginCrossSiteOverTLSRejected(t *testing.T) {
	ctx := setupTest(t)
	defer tearDown(t, ctx)
	srv := newTLSAdminServer(t, ctx)
	resp := postLoginWithHeaders(t, srv.Client(), srv.URL, map[string]string{
		"Sec-Fetch-Site": "cross-site",
	})
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("invalid status code received. expected %d got %d", http.StatusForbidden, resp.StatusCode)
	}
}

func TestAPIKeyPostWithoutReferer(t *testing.T) {
	ctx := setupTest(t)
	defer tearDown(t, ctx)
	srv := newTLSAdminServer(t, ctx)
	body := `{"name":"Referer-less Group","targets":[{"first_name":"A","last_name":"B","email":"ab@example.com"}]}`
	req, err := http.NewRequest("POST", srv.URL+"/api/groups/", strings.NewReader(body))
	if err != nil {
		t.Fatalf("error creating request: %v", err)
	}
	req.Header.Set("Authorization", "Bearer "+ctx.apiKey)
	req.Header.Set("Content-Type", "application/json")
	resp, err := srv.Client().Do(req)
	if err != nil {
		t.Fatalf("error posting to the API: %v", err)
	}
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("invalid status code received. expected %d got %d", http.StatusCreated, resp.StatusCode)
	}
}
