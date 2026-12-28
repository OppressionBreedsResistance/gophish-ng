package controllers

import (
	"testing"

	"github.com/OppressionBreedsResistance/gophish-ng/models"
)

// createSMSCampaign launches an SMS (smishing) campaign against the test group
// created by createTestData. SMS campaigns have no template and no sending
// profile.
func createSMSCampaign(t *testing.T) models.Campaign {
	t.Helper()
	c := models.Campaign{
		Name:         "Test SMS campaign",
		UserId:       1,
		CampaignType: models.CampaignTypeSMS,
		URL:          "http://localhost.localdomain",
		Page:         models.Page{Name: "Test Page"},
		Groups:       []models.Group{{Name: "Test Group"}},
	}
	if err := models.PostCampaign(&c, c.UserId); err != nil {
		t.Fatalf("error creating SMS campaign: %v", err)
	}
	c, err := models.GetCampaign(c.Id, c.UserId)
	if err != nil {
		t.Fatalf("error getting SMS campaign: %v", err)
	}
	return c
}

// The landing page of an SMS campaign must be served as-is. Previously the
// empty From address made the template context fail and the response started
// with the 404 page text followed by the landing page.
func TestSMSClickedLink(t *testing.T) {
	ctx := setupTest(t)
	defer tearDown(t, ctx)
	c := createSMSCampaign(t)
	if len(c.Results) == 0 {
		t.Fatal("SMS campaign has no results")
	}
	clickLink(t, ctx, c.Results[0].RId, c.Page.HTML)

	c, err := models.GetCampaign(c.Id, c.UserId)
	if err != nil {
		t.Fatalf("error getting SMS campaign: %v", err)
	}
	if c.Results[0].Status != models.EventClicked {
		t.Fatalf("unexpected result status. expected %s got %s", models.EventClicked, c.Results[0].Status)
	}
}

// An SMS campaign never had a template or sending profile, so it must not be
// reported as having a deleted one.
func TestSMSCampaignHasNoDeletedTemplateOrSMTP(t *testing.T) {
	ctx := setupTest(t)
	defer tearDown(t, ctx)
	c := createSMSCampaign(t)
	if c.Template.Name != "" {
		t.Fatalf("unexpected template name for SMS campaign: %q", c.Template.Name)
	}
	if c.SMTP.Name != "" {
		t.Fatalf("unexpected sending profile name for SMS campaign: %q", c.SMTP.Name)
	}
	if c.Page.Name != "Test Page" {
		t.Fatalf("unexpected page name for SMS campaign: %q", c.Page.Name)
	}
}
