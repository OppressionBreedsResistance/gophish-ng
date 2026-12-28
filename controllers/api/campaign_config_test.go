package api

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/OppressionBreedsResistance/gophish-ng/models"
)

func call(t *testing.T, ctx *testContext, key, method, path, body string, want int) string {
	t.Helper()
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.Header.Set("Authorization", "Bearer "+key)
	w := httptest.NewRecorder()
	ctx.apiServer.ServeHTTP(w, req)
	if w.Code != want {
		t.Fatalf("%s %s = %d, want %d: %s", method, path, w.Code, want, w.Body.String())
	}
	return w.Body.String()
}

func TestCampaignConfigEndpoints(t *testing.T) {
	ctx := setupTest(t)
	createTestData(t)
	cs, err := models.GetCampaigns(1)
	if err != nil || len(cs) != 1 {
		t.Fatalf("campaigns: %v %v", cs, err)
	}
	base := fmt.Sprintf("/api/campaigns/%d", cs[0].Id)
	rid := cs[0].Results[0].RId

	other := models.User{Username: "other", ApiKey: "other-key", Hash: "x"}
	other.Role, err = models.GetRoleBySlug(models.RoleUser)
	if err != nil {
		t.Fatal(err)
	}
	other.RoleID = other.Role.ID
	if err := models.PutUser(&other); err != nil {
		t.Fatal(err)
	}

	// Without a key, and with somebody else's key.
	w := httptest.NewRecorder()
	ctx.apiServer.ServeHTTP(w, httptest.NewRequest("GET", base+"/config", nil))
	if w.Code != http.StatusUnauthorized {
		t.Fatalf("config without API key = %d", w.Code)
	}
	call(t, ctx, "other-key", "GET", base+"/config", "", http.StatusNotFound)
	call(t, ctx, "other-key", "PUT", base+"/config", `{"name":"x"}`, http.StatusNotFound)
	call(t, ctx, "other-key", "POST", base+"/resume", `{}`, http.StatusNotFound)
	call(t, ctx, "other-key", "POST", base+"/results/"+rid+"/report", "", http.StatusNotFound)

	if got := call(t, ctx, "other-key", "GET", "/api/campaigns/active", "", 200); got != "[]" {
		t.Fatalf("active campaigns of another user = %s", got)
	}
	if got := call(t, ctx, ctx.apiKey, "GET", "/api/campaigns/active", "", 200); !strings.Contains(got, cs[0].Name) {
		t.Fatalf("active campaigns = %s", got)
	}
	call(t, ctx, ctx.apiKey, "POST", "/api/campaigns/active", "{}", http.StatusMethodNotAllowed)

	h := models.CampaignConfigHistory{}
	if err := json.Unmarshal([]byte(call(t, ctx, ctx.apiKey, "PUT", base+"/config", `{"name":"New name"}`, 200)), &h); err != nil {
		t.Fatal(err)
	}
	if h.Current.Name != "New name" || len(h.Revisions) != 2 {
		t.Fatalf("unexpected config after edit: %+v", h)
	}
	call(t, ctx, ctx.apiKey, "PUT", base+"/config", `{"page":{"name":"missing"}}`, http.StatusBadRequest)
	call(t, ctx, ctx.apiKey, "POST", base+"/resume", `{}`, http.StatusBadRequest)
	call(t, ctx, ctx.apiKey, "GET", base+"/complete", "", 200)
	call(t, ctx, ctx.apiKey, "POST", base+"/resume", `{}`, 200)

	for i := 0; i < 2; i++ {
		call(t, ctx, ctx.apiKey, "POST", base+"/results/"+rid+"/report", "", 200)
	}
	c, err := models.GetCampaign(cs[0].Id, 1)
	if err != nil {
		t.Fatal(err)
	}
	reports := 0
	for _, e := range c.Events {
		if e.Message == models.EventReported {
			reports++
		}
	}
	if reports != 1 || c.Status != models.CampaignInProgress {
		t.Fatalf("reports=%d status=%s", reports, c.Status)
	}
}

func TestPreviewEndpoint(t *testing.T) {
	ctx := setupTest(t)
	body := call(t, ctx, ctx.apiKey, "POST", "/api/util/preview", `{"html":"<b>{{.FirstName}}</b>","from_address":"a@b.com","first_name":"Ala"}`, 200)
	out := models.PreviewResponse{}
	if err := json.Unmarshal([]byte(body), &out); err != nil || out.HTML != "<b>Ala</b>" {
		t.Fatalf("preview = %q %v", out.HTML, err)
	}
	call(t, ctx, ctx.apiKey, "POST", "/api/util/preview", `{"html":"{{.Nope}}"}`, http.StatusBadRequest)
}

func TestSMSExportKeepsURLParameters(t *testing.T) {
	ctx := setupTest(t)
	createTestData(t)
	for url, want := range map[string]string{
		"https://a.example/x":                                 "https://a.example/x?keyname=%s",
		"https://a.example/x?l=1":                             "https://a.example/x?keyname=%s&l=1",
		"https://a.example/x?":                                "https://a.example/x?keyname=%s",
		"https://a.example/x#top":                             "https://a.example/x?keyname=%s#top",
		"https://a.example/{{.FirstName}}?mail={{.LastName}}": "https://a.example/First?keyname=%s&mail=Example",
	} {
		c := models.Campaign{Name: "sms", CampaignType: models.CampaignTypeSMS, URL: url,
			Page: models.Page{Name: "Test Page"}, Groups: []models.Group{{Name: "Test Group"}}}
		if err := models.PostCampaign(&c, 1); err != nil {
			t.Fatal(err)
		}
		body := call(t, ctx, ctx.apiKey, "GET", fmt.Sprintf("/api/campaigns/%d/sms-export", c.Id), "", 200)
		if !strings.Contains(body, ","+fmt.Sprintf(want, c.Results[0].RId)+"\n") {
			t.Fatalf("export for %s:\n%s", url, body)
		}
	}
}
