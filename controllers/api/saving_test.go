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

const (
	groupBody    = `{"id":%d,"name":%q,"targets":[{"email":"a@example.com","first_name":"%s"}]}`
	templateBody = `{"id":%d,"name":%q,"subject":"s","text":"%s"}`
	pageBody     = `{"id":%d,"name":%q,"html":"%s"}`
	smtpBody     = `{"id":%d,"name":%q,"host":"example.com:25","from_address":"a@example.com","username":"%s"}`
)

var kinds = []struct{ path, body, taken string }{
	{"/api/groups/", groupBody, "Group name already in use"},
	{"/api/templates/", templateBody, "Template name already in use"},
	{"/api/pages/", pageBody, "Page name already in use"},
	{"/api/smtp/", smtpBody, "SMTP name already in use"},
}

func idOf(t *testing.T, body string) int64 {
	t.Helper()
	v := struct{ ID int64 }{}
	if err := json.Unmarshal([]byte(body), &v); err != nil || v.ID == 0 {
		t.Fatalf("no id in %s", body)
	}
	return v.ID
}

// Campaigns refer to groups, templates, pages and profiles by name, so two
// with the same name mean that the wrong one may be used.
func TestNamesStayUnique(t *testing.T) {
	ctx := setupTest(t)
	for _, k := range kinds {
		first := idOf(t, call(t, ctx, ctx.apiKey, "POST", k.path, fmt.Sprintf(k.body, 0, "First", "x"), http.StatusCreated))
		second := idOf(t, call(t, ctx, ctx.apiKey, "POST", k.path, fmt.Sprintf(k.body, 0, "Second", "x"), http.StatusCreated))
		got := call(t, ctx, ctx.apiKey, "POST", k.path, fmt.Sprintf(k.body, 0, "First", "x"), http.StatusConflict)
		if !strings.Contains(got, k.taken) {
			t.Errorf("%s: %s", k.path, got)
		}
		url := fmt.Sprintf("%s%d", k.path, second)
		got = call(t, ctx, ctx.apiKey, "PUT", url, fmt.Sprintf(k.body, second, "First", "x"), http.StatusConflict)
		if !strings.Contains(got, k.taken) {
			t.Errorf("%s: %s", k.path, got)
		}
		// Saving under its own or a free name is fine, and so is a name that
		// another user has.
		call(t, ctx, ctx.apiKey, "PUT", url, fmt.Sprintf(k.body, second, "Second", "y"), http.StatusOK)
		call(t, ctx, ctx.apiKey, "PUT", url, fmt.Sprintf(k.body, second, "Third", "y"), http.StatusOK)
		other := createUnpriviledgedUser(t, models.RoleUser)
		mine := call(t, ctx, other.ApiKey, "POST", k.path, fmt.Sprintf(k.body, 0, "First", "x"), http.StatusCreated)
		if err := models.DeleteUser(other.Id); err != nil {
			t.Fatal(err)
		}
		if idOf(t, mine) == first {
			t.Errorf("%s: the other user's First has the same id", k.path)
		}
	}
}

// An id sent when creating something used to overwrite the object with that
// id, whoever it belonged to.
func TestCreatingNeverOverwrites(t *testing.T) {
	ctx := setupTest(t)
	other := createUnpriviledgedUser(t, models.RoleUser)
	for _, k := range kinds {
		id := idOf(t, call(t, ctx, ctx.apiKey, "POST", k.path, fmt.Sprintf(k.body, 0, "Mine", "x"), http.StatusCreated))
		created := idOf(t, call(t, ctx, other.ApiKey, "POST", k.path, fmt.Sprintf(k.body, id, "Theirs", "y"), http.StatusCreated))
		if created == id {
			t.Errorf("%s: the object was overwritten", k.path)
		}
		call(t, ctx, ctx.apiKey, "GET", fmt.Sprintf("%s%d", k.path, id), "", http.StatusOK)
	}
	createTestData(t)
	cs, err := models.GetCampaigns(1)
	if err != nil {
		t.Fatal(err)
	}
	body := fmt.Sprintf(`{"id":%d,"name":"Again","url":"http://localhost","template":{"name":"Test Template"},"page":{"name":"Test Page"},"smtp":{"name":"Test Page"},"groups":[{"name":"Test Group"}],"launch_date":"2099-01-01T00:00:00Z"}`, cs[0].Id)
	if id := idOf(t, call(t, ctx, ctx.apiKey, "POST", "/api/campaigns/", body, http.StatusCreated)); id == cs[0].Id {
		t.Error("the campaign was overwritten")
	}
}

// Two people, or two tabs, editing the same thing: the second one to save must
// be told, instead of silently undoing the first one's work.
func TestSaveNoticesChangesByOthers(t *testing.T) {
	ctx := setupTest(t)
	put := func(url, body, version string) *httptest.ResponseRecorder {
		r := httptest.NewRequest("PUT", url, strings.NewReader(body))
		r.Header.Set("Authorization", "Bearer "+ctx.apiKey)
		if version != "" {
			r.Header.Set("If-Match", `"`+version+`"`)
		}
		w := httptest.NewRecorder()
		ctx.apiServer.ServeHTTP(w, r)
		return w
	}
	for _, k := range kinds {
		id := idOf(t, call(t, ctx, ctx.apiKey, "POST", k.path, fmt.Sprintf(k.body, 0, "Shared", "x"), http.StatusCreated))
		url := fmt.Sprintf("%s%d", k.path, id)
		opened := struct {
			Date string `json:"modified_date"`
		}{}
		if err := json.Unmarshal([]byte(call(t, ctx, ctx.apiKey, "GET", url, "", http.StatusOK)), &opened); err != nil {
			t.Fatal(err)
		}
		if w := put(url, fmt.Sprintf(k.body, id, "Shared", "first"), opened.Date); w.Code != http.StatusOK {
			t.Fatalf("%s: %d %s", k.path, w.Code, w.Body)
		}
		w := put(url, fmt.Sprintf(k.body, id, "Shared", "second"), opened.Date)
		if w.Code != http.StatusPreconditionFailed || !strings.Contains(w.Body.String(), "changed") {
			t.Errorf("%s: %d %s", k.path, w.Code, w.Body)
		}
		if got := call(t, ctx, ctx.apiKey, "GET", url, "", http.StatusOK); !strings.Contains(got, "first") {
			t.Errorf("%s: %s", k.path, got)
		}
		// Clients that don't say what they opened work as before.
		if w := put(url, fmt.Sprintf(k.body, id, "Shared", "third"), ""); w.Code != http.StatusOK {
			t.Errorf("%s: %d %s", k.path, w.Code, w.Body)
		}
	}
}

// The reason why something can't be saved has to reach the user.
func TestSaveErrorsAreExplained(t *testing.T) {
	ctx := setupTest(t)
	for _, tc := range []struct{ path, body, want string }{
		{"/api/templates/", `{"name":"x","subject":"s","text":"{{.Frist}}"}`, "Frist"},
		{"/api/templates/", `{"name":"x","subject":"s","text":"hi","envelope_sender":"nobody"}`, "mail"},
		{"/api/templates/", `{"name":"x","subject":"{{.Frist}}","text":"hi"}`, "Frist"},
		{"/api/pages/", `{"name":"x","html":"{{.Frist}}"}`, "Frist"},
		{"/api/pages/", `{"name":"","html":"x"}`, "Name"},
		{"/api/smtp/", `{"name":"x","host":"h:25","from_address":"a@example.com","headers":[{"key":"X-A","value":"{{.Frist}}"}]}`, "Frist"},
	} {
		if got := call(t, ctx, ctx.apiKey, "POST", tc.path, tc.body, http.StatusBadRequest); !strings.Contains(got, tc.want) {
			t.Errorf("%s: %s", tc.body, got)
		}
	}
	// Half of a request must not be saved.
	for _, k := range kinds {
		id := idOf(t, call(t, ctx, ctx.apiKey, "POST", k.path, fmt.Sprintf(k.body, 0, "Whole", "x"), http.StatusCreated))
		body := fmt.Sprintf(k.body, id, "Whole", "y")
		call(t, ctx, ctx.apiKey, "PUT", fmt.Sprintf("%s%d", k.path, id), body[:len(body)-1], http.StatusBadRequest)
	}
}

// Of several saves at the same moment, only one can be based on the current
// version.
func TestOnlyOneOfParallelSavesWins(t *testing.T) {
	ctx := setupTest(t)
	for _, k := range kinds {
		id := idOf(t, call(t, ctx, ctx.apiKey, "POST", k.path, fmt.Sprintf(k.body, 0, "Shared", "x"), http.StatusCreated))
		url := fmt.Sprintf("%s%d", k.path, id)
		opened := struct {
			Date string `json:"modified_date"`
		}{}
		if err := json.Unmarshal([]byte(call(t, ctx, ctx.apiKey, "GET", url, "", http.StatusOK)), &opened); err != nil {
			t.Fatal(err)
		}
		codes := make(chan int, 10)
		for i := 0; i < cap(codes); i++ {
			go func() {
				r := httptest.NewRequest("PUT", url, strings.NewReader(fmt.Sprintf(k.body, id, "Shared", fmt.Sprint(i))))
				r.Header.Set("Authorization", "Bearer "+ctx.apiKey)
				r.Header.Set("If-Match", `"`+opened.Date+`"`)
				w := httptest.NewRecorder()
				ctx.apiServer.ServeHTTP(w, r)
				codes <- w.Code
			}()
		}
		won := 0
		for i := 0; i < cap(codes); i++ {
			if <-codes == http.StatusOK {
				won++
			}
		}
		if won != 1 {
			t.Errorf("%s: %d saves went through", k.path, won)
		}
	}
}

func TestCampaignNeedsURL(t *testing.T) {
	ctx := setupTest(t)
	createTestData(t)
	body := `{"name":"No URL","template":{"name":"Test Template"},"page":{"name":"Test Page"},"smtp":{"name":"Test Page"},"groups":[{"name":"Test Group"}],"launch_date":"2099-01-01T00:00:00Z"}`
	if got := call(t, ctx, ctx.apiKey, "POST", "/api/campaigns/", body, http.StatusBadRequest); !strings.Contains(got, "URL") {
		t.Error(got)
	}
}
