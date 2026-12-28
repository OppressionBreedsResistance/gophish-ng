package models

import (
	"errors"

	"gopkg.in/check.v1"
	"gorm.io/gorm"
)

// These tests pin ORM behaviour that production depends on and that differs
// between jinzhu/gorm v1 and gorm.io/gorm v2 (Review Focus 2, 3 and 5).

// TestSaveCampaignDoesNotTouchAssociations ensures that saving a campaign never
// writes through to the template, landing page or sending profile it points to.
func (s *ModelsSuite) TestSaveCampaignDoesNotTouchAssociations(ch *check.C) {
	c := s.createCampaign(ch)

	var templatesBefore, pagesBefore, smtpBefore int64
	db.Model(&Template{}).Count(&templatesBefore)
	db.Model(&Page{}).Count(&pagesBefore)
	db.Model(&SMTP{}).Count(&smtpBefore)

	oldTemplateHTML := c.Template.HTML
	oldPageHTML := c.Page.HTML
	oldSMTPHost := c.SMTP.Host

	c.Template.HTML = "changed"
	c.Page.HTML = "changed"
	c.SMTP.Host = "changed:25"

	ch.Assert(db.Save(&c).Error, check.Equals, nil)
	ch.Assert(c.UpdateStatus(CampaignEmailsSent), check.Equals, nil)

	t, err := GetTemplate(c.TemplateId, c.UserId)
	ch.Assert(err, check.Equals, nil)
	ch.Assert(t.HTML, check.Equals, oldTemplateHTML)

	p, err := GetPage(c.PageId, c.UserId)
	ch.Assert(err, check.Equals, nil)
	ch.Assert(p.HTML, check.Equals, oldPageHTML)

	smtp, err := GetSMTP(c.SMTPId, c.UserId)
	ch.Assert(err, check.Equals, nil)
	ch.Assert(smtp.Host, check.Equals, oldSMTPHost)

	var templatesAfter, pagesAfter, smtpAfter int64
	db.Model(&Template{}).Count(&templatesAfter)
	db.Model(&Page{}).Count(&pagesAfter)
	db.Model(&SMTP{}).Count(&smtpAfter)
	ch.Assert(templatesAfter, check.Equals, templatesBefore)
	ch.Assert(pagesAfter, check.Equals, pagesBefore)
	ch.Assert(smtpAfter, check.Equals, smtpBefore)

	got, err := GetCampaign(c.Id, c.UserId)
	ch.Assert(err, check.Equals, nil)
	ch.Assert(got.Status, check.Equals, CampaignEmailsSent)
}

// TestSaveUserDoesNotTouchRole ensures that saving a user never rewrites the
// role it is assigned to.
func (s *ModelsSuite) TestSaveUserDoesNotTouchRole(ch *check.C) {
	u, err := GetUser(1)
	ch.Assert(err, check.Equals, nil)
	oldName := u.Role.Name
	ch.Assert(oldName, check.Not(check.Equals), "")

	u.Role.Name = "changed"
	ch.Assert(PutUser(&u), check.Equals, nil)

	r, err := GetRoleBySlug(u.Role.Slug)
	ch.Assert(err, check.Equals, nil)
	ch.Assert(r.Name, check.Equals, oldName)

	var roles int64
	db.Model(&Role{}).Count(&roles)
	ch.Assert(roles, check.Equals, int64(2))

	// A Role that is not stored yet must not be created either, and the
	// role_id of the user comes from RoleID only.
	oldRoleID := u.RoleID
	u.Role = Role{Slug: "bogus", Name: "bogus"}
	ch.Assert(PutUser(&u), check.Equals, nil)
	db.Model(&Role{}).Count(&roles)
	ch.Assert(roles, check.Equals, int64(2))
	got, err := GetUser(u.Id)
	ch.Assert(err, check.Equals, nil)
	ch.Assert(got.RoleID, check.Equals, oldRoleID)
}

// TestPostSMSCampaignDoesNotCreateTemplateOrSMTP ensures that an SMS campaign,
// which skips the template and sending profile lookups, never stores whatever
// template or sending profile the client put in the request.
func (s *ModelsSuite) TestPostSMSCampaignDoesNotCreateTemplateOrSMTP(ch *check.C) {
	c := s.createCampaignDependencies(ch)
	var templatesBefore, smtpBefore int64
	db.Model(&Template{}).Count(&templatesBefore)
	db.Model(&SMTP{}).Count(&smtpBefore)

	c.CampaignType = CampaignTypeSMS
	c.URL = "http://example.com"
	c.Template = Template{Name: "not stored", HTML: "x"}
	c.SMTP = SMTP{Name: "not stored", Host: "example.com:25"}
	ch.Assert(PostCampaign(&c, c.UserId), check.Equals, nil)

	var templatesAfter, smtpAfter int64
	db.Model(&Template{}).Count(&templatesAfter)
	db.Model(&SMTP{}).Count(&smtpAfter)
	ch.Assert(templatesAfter, check.Equals, templatesBefore)
	ch.Assert(smtpAfter, check.Equals, smtpBefore)

	got, err := GetCampaign(c.Id, c.UserId)
	ch.Assert(err, check.Equals, nil)
	ch.Assert(got.CampaignType, check.Equals, CampaignTypeSMS)
	ch.Assert(len(got.Results), check.Equals, 4)
}

// TestUnlockAllMailLogs ensures the table-wide unlock run at startup still
// clears the processing flag on every maillog.
func (s *ModelsSuite) TestUnlockAllMailLogs(ch *check.C) {
	for i := 0; i < 3; i++ {
		m := &MailLog{UserId: 1, CampaignId: 1, RId: "unlock" + string(rune('a'+i)), Processing: true}
		ch.Assert(db.Save(m).Error, check.Equals, nil)
	}
	ch.Assert(UnlockAllMailLogs(), check.Equals, nil)

	ms := []MailLog{}
	ch.Assert(db.Find(&ms).Error, check.Equals, nil)
	ch.Assert(len(ms), check.Equals, 3)
	for _, m := range ms {
		ch.Assert(m.Processing, check.Equals, false)
	}
}

// TestGetMissingObjectsReturnNotFound ensures single-object getters report
// gorm.ErrRecordNotFound for a missing row instead of an empty object.
func (s *ModelsSuite) TestGetMissingObjectsReturnNotFound(ch *check.C) {
	_, err := GetCampaign(9999, 1)
	ch.Assert(errors.Is(err, gorm.ErrRecordNotFound), check.Equals, true, check.Commentf("GetCampaign: %v", err))
	_, err = GetCampaignResults(9999, 1)
	ch.Assert(errors.Is(err, gorm.ErrRecordNotFound), check.Equals, true, check.Commentf("GetCampaignResults: %v", err))
	_, err = GetCampaignSummary(9999, 1)
	ch.Assert(errors.Is(err, gorm.ErrRecordNotFound), check.Equals, true, check.Commentf("GetCampaignSummary: %v", err))
	_, err = GetCampaignMailContext(9999, 1)
	ch.Assert(errors.Is(err, gorm.ErrRecordNotFound), check.Equals, true, check.Commentf("GetCampaignMailContext: %v", err))
	_, err = GetTemplate(9999, 1)
	ch.Assert(errors.Is(err, gorm.ErrRecordNotFound), check.Equals, true, check.Commentf("GetTemplate: %v", err))
	_, err = GetTemplateByName("missing", 1)
	ch.Assert(errors.Is(err, gorm.ErrRecordNotFound), check.Equals, true, check.Commentf("GetTemplateByName: %v", err))
	_, err = GetPage(9999, 1)
	ch.Assert(errors.Is(err, gorm.ErrRecordNotFound), check.Equals, true, check.Commentf("GetPage: %v", err))
	_, err = GetPageByName("missing", 1)
	ch.Assert(errors.Is(err, gorm.ErrRecordNotFound), check.Equals, true, check.Commentf("GetPageByName: %v", err))
	_, err = GetSMTP(9999, 1)
	ch.Assert(errors.Is(err, gorm.ErrRecordNotFound), check.Equals, true, check.Commentf("GetSMTP: %v", err))
	_, err = GetSMTPByName("missing", 1)
	ch.Assert(errors.Is(err, gorm.ErrRecordNotFound), check.Equals, true, check.Commentf("GetSMTPByName: %v", err))
	_, err = GetGroup(9999, 1)
	ch.Assert(errors.Is(err, gorm.ErrRecordNotFound), check.Equals, true, check.Commentf("GetGroup: %v", err))
	_, err = GetGroupByName("missing", 1)
	ch.Assert(errors.Is(err, gorm.ErrRecordNotFound), check.Equals, true, check.Commentf("GetGroupByName: %v", err))
	_, err = GetGroupSummary(9999, 1)
	ch.Assert(errors.Is(err, gorm.ErrRecordNotFound), check.Equals, true, check.Commentf("GetGroupSummary: %v", err))
}

// TestIMAPSettingsRoundTrip covers the imap table, which has no primary key:
// saving settings must insert a row (not attempt a WHERE-less UPDATE), replace
// the previous settings, and SuccessfulLogin must update last_login.
func (s *ModelsSuite) TestIMAPSettingsRoundTrip(ch *check.C) {
	for _, host := range []string{"127.0.0.1", "127.0.0.2"} {
		im := IMAP{UserId: 1, Host: host, Port: 993, Username: "u", Password: "p", Enabled: true}
		ch.Assert(PostIMAP(&im, 1), check.Equals, nil)
	}
	ims, err := GetIMAP(1)
	ch.Assert(err, check.Equals, nil)
	ch.Assert(len(ims), check.Equals, 1)
	ch.Assert(ims[0].Host, check.Equals, "127.0.0.2")
	ch.Assert(ims[0].LastLogin.IsZero(), check.Equals, true)

	ch.Assert(SuccessfulLogin(&ims[0]), check.Equals, nil)
	ims, err = GetIMAP(1)
	ch.Assert(err, check.Equals, nil)
	ch.Assert(ims[0].LastLogin.IsZero(), check.Equals, false)
	ch.Assert(DeleteIMAP(1), check.Equals, nil)
}

// TestCampaignStatsCountEachStatus ensures every counter in the campaign
// statistics is computed from the results of that campaign alone,
// independently of the other counters.
func (s *ModelsSuite) TestCampaignStatsCountEachStatus(ch *check.C) {
	c := s.createCampaign(ch)
	ch.Assert(len(c.Results), check.Equals, 4)
	set := func(r Result, fields map[string]interface{}) {
		ch.Assert(db.Model(&Result{}).Where("id = ?", r.Id).Updates(fields).Error, check.Equals, nil)
	}
	set(c.Results[0], map[string]interface{}{"status": EventOpened})
	set(c.Results[1], map[string]interface{}{"status": EventClicked})
	set(c.Results[2], map[string]interface{}{"status": EventDataSubmit, "reported": true})
	set(c.Results[3], map[string]interface{}{"status": EventSent, "attachment_opened": true})

	st, err := getCampaignStats(c.Id)
	ch.Assert(err, check.Equals, nil)
	ch.Assert(st, check.DeepEquals, CampaignStats{
		Total:            4,
		EmailsSent:       4,
		OpenedEmail:      3,
		ClickedLink:      2,
		SubmittedData:    1,
		EmailReported:    1,
		AttachmentOpened: 1,
		Error:            0,
	})
}
