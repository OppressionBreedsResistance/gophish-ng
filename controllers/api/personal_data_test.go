package api

import (
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/OppressionBreedsResistance/gophish-ng/models"
)

func TestRemovePersonalDataEndpoint(t *testing.T) {
	ctx := setupTest(t)
	createTestData(t)
	cs, err := models.GetCampaigns(1)
	if err != nil || len(cs) != 1 {
		t.Fatalf("campaigns: %v %v", cs, err)
	}
	base := fmt.Sprintf("/api/campaigns/%d", cs[0].Id)
	remove := base + "/remove-personal-data"
	other := models.User{Username: "other", ApiKey: "other-key", Hash: "x", RoleID: 2}
	if err := models.PutUser(&other); err != nil {
		t.Fatal(err)
	}

	call(t, ctx, ctx.apiKey, "GET", remove, "", http.StatusNotFound)
	call(t, ctx, ctx.apiKey, "POST", remove, "nonsense", http.StatusBadRequest)
	call(t, ctx, "other-key", "POST", remove, "{}", http.StatusNotFound)
	if got := call(t, ctx, ctx.apiKey, "POST", remove, "{}", http.StatusBadRequest); !strings.Contains(got, "Complete the campaign") {
		t.Errorf("the reason isn't given: %s", got)
	}
	call(t, ctx, ctx.apiKey, "GET", base+"/complete", "", http.StatusOK)
	if got := call(t, ctx, ctx.apiKey, "GET", base+"/results", "", http.StatusOK); strings.Contains(got, "personal_data_removed") {
		t.Errorf("results before: %s", got)
	}
	gs, err := models.GetGroups(1)
	if err != nil || len(gs) != 1 {
		t.Fatalf("groups: %v %v", gs, err)
	}
	call(t, ctx, "other-key", "GET", base+"/groups", "", http.StatusNotFound)
	if got, want := call(t, ctx, ctx.apiKey, "GET", base+"/groups", "", http.StatusOK), fmt.Sprintf(`"id": %d,`, gs[0].Id); !strings.Contains(got, want) {
		t.Errorf("groups of the campaign: %s, want %s", got, want)
	}
	call(t, ctx, ctx.apiKey, "POST", remove, fmt.Sprintf(`{"groups":[%d]}`, gs[0].Id), http.StatusOK)

	got := call(t, ctx, ctx.apiKey, "GET", base+"/results", "", http.StatusOK)
	if !strings.Contains(got, "personal_data_removed") || strings.Contains(got, "@example.com") {
		t.Errorf("results after: %s", got)
	}
	if got := call(t, ctx, ctx.apiKey, "GET", "/api/groups/", "", http.StatusOK); strings.Contains(got, "@example.com") {
		t.Errorf("groups after: %s", got)
	}
	call(t, ctx, ctx.apiKey, "POST", base+"/resume", "{}", http.StatusBadRequest)
	call(t, ctx, ctx.apiKey, "GET", base+"/sms-export", "", http.StatusBadRequest)
	call(t, ctx, ctx.apiKey, "DELETE", base, "", http.StatusOK)
}
