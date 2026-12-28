package models

import (
	"encoding/base64"
	"errors"
	"strings"
	"time"

	"github.com/gophish/gomail"
	check "gopkg.in/check.v1"
)

func strPtr(s string) *string { return &s }

// completeAt completes a campaign as if it happened d ago.
func completeAt(ch *check.C, c Campaign, d time.Duration) {
	ch.Assert(CompleteCampaign(c.Id, c.UserId), check.IsNil)
	err := db.Model(&Campaign{}).Where("id=?", c.Id).Update("completed_date", time.Now().UTC().Add(-d)).Error
	ch.Assert(err, check.IsNil)
}

func mailLogCount(ch *check.C, id int64) int {
	ms, err := GetMailLogsByCampaign(id)
	ch.Assert(err, check.IsNil)
	return len(ms)
}

func (s *ModelsSuite) TestLaunchStoresConfig(ch *check.C) {
	c := s.createCampaignDependencies(ch)
	t, err := GetTemplateByName(c.Template.Name, 1)
	ch.Assert(err, check.IsNil)
	t.Attachments = []Attachment{{Name: "a.txt", Type: "text/plain", Content: base64.StdEncoding.EncodeToString([]byte("SECRET-CONTENT")), Password: "zip-secret"}}
	ch.Assert(PutTemplate(&t), check.IsNil)
	smtp, err := GetSMTPByName(c.SMTP.Name, 1)
	ch.Assert(err, check.IsNil)
	smtp.Password = "smtp-secret"
	ch.Assert(PutSMTP(&smtp), check.IsNil)
	ch.Assert(PostCampaign(&c, 1), check.IsNil)

	// Later edits of the template must not change what was recorded.
	t.Subject = "changed later"
	ch.Assert(PutTemplate(&t), check.IsNil)

	h, err := GetCampaignConfig(c.Id, 1)
	ch.Assert(err, check.IsNil)
	ch.Assert(h.Revisions, check.HasLen, 1)
	rev := h.Revisions[0]
	ch.Assert(rev.Action, check.Equals, RevisionLaunched)
	ch.Assert(rev.Config.Groups, check.DeepEquals, []ConfigGroup{{Name: "Test Group", NumTargets: 4}})
	ch.Assert(rev.Config.Recipients, check.Equals, 4)
	ch.Assert(rev.Config.Template.Subject, check.Equals, "{{.RId}} - Subject")
	ch.Assert(rev.Config.Template.Attachments[0].Size, check.Equals, len("SECRET-CONTENT"))
	ch.Assert(rev.Config.Template.Attachments[0].PasswordProtected, check.Equals, true)
	ch.Assert(h.Current.Template.Subject, check.Equals, "changed later")
	for _, secret := range []string{"smtp-secret", "zip-secret", "SECRET-CONTENT", t.Attachments[0].Content} {
		ch.Assert(strings.Contains(rev.RawConfig, secret), check.Equals, false)
	}
}

func (s *ModelsSuite) TestConfigOfOlderCampaign(ch *check.C) {
	c := s.createCampaign(ch)
	ch.Assert(db.Where("campaign_id=?", c.Id).Delete(&CampaignRevision{}).Error, check.IsNil)
	h, err := GetCampaignConfig(c.Id, 1)
	ch.Assert(err, check.IsNil)
	ch.Assert(h.Revisions, check.HasLen, 0)
	ch.Assert(h.Current.Template.Name, check.Equals, "Test Template")
	ch.Assert(h.Current.Groups, check.HasLen, 0)
	ch.Assert(h.Current.Recipients, check.Equals, 4)
}

func (s *ModelsSuite) TestConfigIsPrivateToItsOwner(ch *check.C) {
	c := s.createCampaign(ch)
	_, err := GetCampaignConfig(c.Id, 2)
	ch.Assert(err, check.NotNil)
	ch.Assert(UpdateCampaign(c.Id, 2, CampaignUpdate{Name: strPtr("x")}), check.NotNil)
	_, err = ResumeCampaign(c.Id, 2, ResumeOptions{})
	ch.Assert(err, check.NotNil)
}

func (s *ModelsSuite) TestDeleteCampaignDeletesRevisions(ch *check.C) {
	c := s.createCampaign(ch)
	ch.Assert(DeleteCampaign(c.Id), check.IsNil)
	rs, err := getRevisions(c.Id)
	ch.Assert(err, check.IsNil)
	ch.Assert(rs, check.HasLen, 0)
}

func (s *ModelsSuite) TestUpdateRunningCampaign(ch *check.C) {
	c := s.createCampaign(ch)
	t2 := Template{Name: "Second", Subject: "s2", Text: "t2", UserId: 1}
	ch.Assert(PostTemplate(&t2), check.IsNil)
	p2 := Page{Name: "Page 2", HTML: "<p>2</p>", UserId: 1}
	ch.Assert(PostPage(&p2), check.IsNil)
	g := Group{Name: "More", UserId: 1, Targets: []Target{
		{BaseRecipient: BaseRecipient{Email: "test1@example.com"}},
		{BaseRecipient: BaseRecipient{Email: "new@example.com", FirstName: "New"}},
	}}
	ch.Assert(PostGroup(&g), check.IsNil)

	err := UpdateCampaign(c.Id, 1, CampaignUpdate{
		Name:      strPtr("Renamed"),
		URL:       strPtr("https://second.example"),
		Template:  &Template{Name: "Second"},
		Page:      &Page{Name: "Page 2"},
		AddGroups: []Group{{Name: "More"}},
	})
	ch.Assert(err, check.IsNil)

	got, err := GetCampaign(c.Id, 1)
	ch.Assert(err, check.IsNil)
	ch.Assert(got.Name, check.Equals, "Renamed")
	ch.Assert(got.URL, check.Equals, "https://second.example")
	ch.Assert(got.Template.Name, check.Equals, "Second")
	ch.Assert(got.Page.Name, check.Equals, "Page 2")
	ch.Assert(got.SMTP.Name, check.Equals, c.SMTP.Name)
	// Only the address that was not in the campaign yet is added.
	ch.Assert(got.Results, check.HasLen, 5)
	ch.Assert(mailLogCount(ch, c.Id), check.Equals, 5)

	h, err := GetCampaignConfig(c.Id, 1)
	ch.Assert(err, check.IsNil)
	ch.Assert(h.Revisions, check.HasLen, 2)
	ch.Assert(h.Revisions[1].Action, check.Equals, RevisionEdited)
	ch.Assert(h.Revisions[1].Config.Groups, check.HasLen, 2)
	ch.Assert(h.Revisions[1].Config.Recipients, check.Equals, 5)
}

func (s *ModelsSuite) TestUpdateRejectsBadInput(ch *check.C) {
	c := s.createCampaign(ch)
	past := time.Now().Add(-time.Hour)
	for _, tc := range []struct {
		u    CampaignUpdate
		want error
	}{
		{CampaignUpdate{Name: strPtr("")}, ErrCampaignNameNotSpecified},
		{CampaignUpdate{URL: strPtr("")}, ErrCampaignURLNotSpecified},
		{CampaignUpdate{Template: &Template{Name: "missing"}}, ErrTemplateNotFound},
		{CampaignUpdate{Page: &Page{Name: "missing"}}, ErrPageNotFound},
		{CampaignUpdate{SMTP: &SMTP{Name: "missing"}}, ErrSMTPNotFound},
		{CampaignUpdate{AddGroups: []Group{{Name: "missing"}}}, ErrGroupNotFound},
		{CampaignUpdate{SendByDate: &past}, ErrInvalidSendByDate},
		{CampaignUpdate{LaunchDate: &past}, ErrCampaignStarted},
	} {
		ch.Assert(UpdateCampaign(c.Id, 1, tc.u), check.Equals, tc.want)
	}
	h, err := GetCampaignConfig(c.Id, 1)
	ch.Assert(err, check.IsNil)
	ch.Assert(h.Revisions, check.HasLen, 1)
}

func (s *ModelsSuite) TestRescheduleLeavesMailBeingSentAlone(ch *check.C) {
	c := s.createCampaignDependencies(ch)
	c.LaunchDate = time.Now().UTC().Add(time.Hour)
	ch.Assert(PostCampaign(&c, 1), check.IsNil)
	ms, err := GetMailLogsByCampaign(c.Id)
	ch.Assert(err, check.IsNil)
	ch.Assert(ms[0].Lock(), check.IsNil)
	locked := ms[0].SendDate

	launch := time.Now().UTC().Add(2 * time.Hour)
	end := launch.Add(30 * time.Minute)
	ch.Assert(UpdateCampaign(c.Id, 1, CampaignUpdate{LaunchDate: &launch, SendByDate: &end}), check.IsNil)

	ms, err = GetMailLogsByCampaign(c.Id)
	ch.Assert(err, check.IsNil)
	ch.Assert(ms[0].SendDate.Equal(locked), check.Equals, true)
	for i, want := range []time.Duration{0, 10 * time.Minute, 20 * time.Minute} {
		ch.Assert(ms[i+1].SendDate.Sub(launch), check.Equals, want)
	}
}

func (s *ModelsSuite) TestHostedAttachmentNameIsKept(ch *check.C) {
	c := s.createCampaignDependencies(ch)
	mk := func(name, file string) {
		t := Template{Name: name, Text: "x", UserId: 1, Attachments: []Attachment{{Name: file, Content: "eA=="}}}
		ch.Assert(PostTemplate(&t), check.IsNil)
	}
	mk("A", "raport.txt")
	mk("B", "raport.txt")
	mk("C", "inny.txt")
	c.Template = Template{Name: "A"}
	c.HostAttachment = true
	ch.Assert(PostCampaign(&c, 1), check.IsNil)
	ch.Assert(UpdateCampaign(c.Id, 1, CampaignUpdate{Template: &Template{Name: "C"}}), check.Equals, ErrHostedAttachmentName)
	ch.Assert(UpdateCampaign(c.Id, 1, CampaignUpdate{Template: &Template{Name: "B"}}), check.IsNil)
}

func (s *ModelsSuite) TestResumeSendsNothingByDefault(ch *check.C) {
	c := s.createCampaign(ch)
	completeAt(ch, c, time.Hour)
	ch.Assert(UpdateCampaign(c.Id, 1, CampaignUpdate{AddGroups: []Group{{Name: "Test Group"}}}), check.Equals, ErrCampaignCompleted)
	n, err := ResumeCampaign(c.Id, 1, ResumeOptions{})
	ch.Assert(err, check.IsNil)
	ch.Assert(n, check.Equals, 0)
	ch.Assert(mailLogCount(ch, c.Id), check.Equals, 0)
	got, err := GetCampaign(c.Id, 1)
	ch.Assert(err, check.IsNil)
	ch.Assert(got.Status, check.Equals, CampaignInProgress)
	ch.Assert(got.CompletedDate.IsZero(), check.Equals, true)
	_, err = ResumeCampaign(c.Id, 1, ResumeOptions{})
	ch.Assert(err, check.Equals, ErrCampaignNotCompleted)
}

func (s *ModelsSuite) TestResumeQueuesOnlyUndelivered(ch *check.C) {
	c := s.createCampaign(ch)
	ms, err := GetMailLogsByCampaign(c.Id)
	ch.Assert(err, check.IsNil)
	ch.Assert(ms[0].Success(), check.IsNil)
	ch.Assert(ms[1].Error(errors.New("550 no such user")), check.IsNil)
	completeAt(ch, c, time.Hour)

	n, err := ResumeCampaign(c.Id, 1, ResumeOptions{SendRemaining: true})
	ch.Assert(err, check.IsNil)
	ch.Assert(n, check.Equals, 2)
	h, err := GetCampaignConfig(c.Id, 1)
	ch.Assert(err, check.IsNil)
	ch.Assert(h.Queue, check.DeepEquals, CampaignQueue{Waiting: 2, Failed: 1, Reached: 1, NotQueued: []string{}})
	ch.Assert(h.Revisions[1].Action, check.Equals, RevisionResumed)

	// The failed one can be retried in the running campaign, once.
	for i := 0; i < 2; i++ {
		ch.Assert(UpdateCampaign(c.Id, 1, CampaignUpdate{RetryFailed: true}), check.IsNil)
		ch.Assert(mailLogCount(ch, c.Id), check.Equals, 3)
	}
}

// Resuming right after completing must not send a second copy of an email
// that is just being handed to the mail server.
func (s *ModelsSuite) TestResumeWaitsForMailBeingSent(ch *check.C) {
	c := s.createCampaign(ch)
	ms, err := GetMailLogsByCampaign(c.Id)
	ch.Assert(err, check.IsNil)
	ch.Assert(ms[0].Generate(gomail.NewMessage()), check.IsNil)
	ch.Assert(CompleteCampaign(c.Id, 1), check.IsNil)
	_, err = ResumeCampaign(c.Id, 1, ResumeOptions{SendRemaining: true})
	ch.Assert(err, check.Equals, ErrCampaignStopping)
	_, err = ResumeCampaign(c.Id, 1, ResumeOptions{})
	ch.Assert(err, check.IsNil)
}

func (s *ModelsSuite) TestResumeSMSCampaignQueuesNoEmail(ch *check.C) {
	c := s.createCampaignDependencies(ch)
	c.CampaignType = CampaignTypeSMS
	c.URL = "https://example.com"
	ch.Assert(PostCampaign(&c, 1), check.IsNil)
	completeAt(ch, c, time.Hour)
	n, err := ResumeCampaign(c.Id, 1, ResumeOptions{SendRemaining: true, RetryFailed: true})
	ch.Assert(err, check.IsNil)
	ch.Assert(n, check.Equals, 0)
	ch.Assert(mailLogCount(ch, c.Id), check.Equals, 0)
	ch.Assert(UpdateCampaign(c.Id, 1, CampaignUpdate{SMTP: &SMTP{Name: "Test Page"}}), check.Equals, ErrSMSCampaign)
	h, err := GetCampaignConfig(c.Id, 1)
	ch.Assert(err, check.IsNil)
	ch.Assert(h.Current.SMTP, check.IsNil)
}

func (s *ModelsSuite) TestResumeWithDeletedTemplate(ch *check.C) {
	c := s.createCampaign(ch)
	completeAt(ch, c, time.Hour)
	ch.Assert(DeleteTemplate(c.Template.Id, 1), check.IsNil)
	_, err := ResumeCampaign(c.Id, 1, ResumeOptions{SendRemaining: true})
	ch.Assert(err, check.Equals, ErrTemplateNotFound)
	_, err = ResumeCampaign(c.Id, 1, ResumeOptions{})
	ch.Assert(err, check.IsNil)
}

func (s *ModelsSuite) TestResumeBeforeLaunchStaysQueued(ch *check.C) {
	c := s.createCampaignDependencies(ch)
	c.LaunchDate = time.Now().UTC().Add(time.Hour)
	ch.Assert(PostCampaign(&c, 1), check.IsNil)
	completeAt(ch, c, time.Second)
	n, err := ResumeCampaign(c.Id, 1, ResumeOptions{SendRemaining: true})
	ch.Assert(err, check.IsNil)
	ch.Assert(n, check.Equals, 4)
	got, err := GetCampaign(c.Id, 1)
	ch.Assert(err, check.IsNil)
	ch.Assert(got.Status, check.Equals, CampaignQueued)
	ms, err := GetMailLogsByCampaign(c.Id)
	ch.Assert(err, check.IsNil)
	ch.Assert(ms[0].SendDate.Before(time.Now().Add(50*time.Minute)), check.Equals, false)
}

func (s *ModelsSuite) TestSendToPeopleLeftOutWhenResuming(ch *check.C) {
	c := s.createCampaign(ch)
	completeAt(ch, c, time.Hour)
	_, err := ResumeCampaign(c.Id, 1, ResumeOptions{})
	ch.Assert(err, check.IsNil)
	h, err := GetCampaignConfig(c.Id, 1)
	ch.Assert(err, check.IsNil)
	ch.Assert(h.Queue.Unsent, check.Equals, int64(4))
	ch.Assert(h.Queue.NotQueued, check.HasLen, 4)

	// One of them was being sent when the campaign was completed.
	rid := h.Queue.NotQueued[0]
	setInTransit(rid, true)
	ch.Assert(UpdateCampaign(c.Id, 1, CampaignUpdate{SendUnsent: true}), check.Equals, ErrCampaignStopping)
	ch.Assert(mailLogCount(ch, c.Id), check.Equals, 0)
	setInTransit(rid, false)
	ch.Assert(UpdateCampaign(c.Id, 1, CampaignUpdate{SendUnsent: true}), check.IsNil)
	ch.Assert(mailLogCount(ch, c.Id), check.Equals, 4)

	// Asking twice must not send twice.
	ch.Assert(UpdateCampaign(c.Id, 1, CampaignUpdate{SendUnsent: true}), check.IsNil)
	ch.Assert(mailLogCount(ch, c.Id), check.Equals, 4)
	h, err = GetCampaignConfig(c.Id, 1)
	ch.Assert(err, check.IsNil)
	ch.Assert(h.Queue.NotQueued, check.HasLen, 0)

	ch.Assert(CompleteCampaign(c.Id, 1), check.IsNil)
	ch.Assert(UpdateCampaign(c.Id, 1, CampaignUpdate{SendUnsent: true}), check.Equals, ErrCampaignCompleted)
}

func (s *ModelsSuite) TestActiveCampaigns(ch *check.C) {
	c := s.createCampaign(ch)
	all, err := GetActiveCampaigns(1)
	ch.Assert(err, check.IsNil)
	ch.Assert(all, check.HasLen, 1)
	ch.Assert(all[0].Name, check.Equals, c.Name)
	ch.Assert(all[0].TemplateId, check.Equals, c.TemplateId)
	ch.Assert(all[0].PageId, check.Equals, c.PageId)
	ch.Assert(all[0].SMTPId, check.Equals, c.SMTPId)
	ch.Assert(all[0].Waiting, check.Equals, int64(4))
	ch.Assert(all[0].Unsent, check.Equals, int64(0))
	ch.Assert(all[0].Missing, check.HasLen, 0)

	// One failed, one was left out of the queue, and the template is gone.
	ms, err := GetMailLogsByCampaign(c.Id)
	ch.Assert(err, check.IsNil)
	ch.Assert(db.Model(&Result{}).Where("r_id=?", ms[0].RId).Update("status", Error).Error, check.IsNil)
	ch.Assert(db.Where("id in ?", []int64{ms[0].Id, ms[1].Id}).Delete(&MailLog{}).Error, check.IsNil)
	ch.Assert(DeleteTemplate(c.TemplateId, 1), check.IsNil)
	all, err = GetActiveCampaigns(1)
	ch.Assert(err, check.IsNil)
	ch.Assert(all[0].Waiting, check.Equals, int64(2))
	ch.Assert(all[0].Unsent, check.Equals, int64(1))
	ch.Assert(all[0].Failed, check.Equals, int64(1))
	ch.Assert(all[0].Missing, check.DeepEquals, []string{"template"})

	others, err := GetActiveCampaigns(2)
	ch.Assert(err, check.IsNil)
	ch.Assert(others, check.HasLen, 0)
	ch.Assert(CompleteCampaign(c.Id, 1), check.IsNil)
	all, err = GetActiveCampaigns(1)
	ch.Assert(err, check.IsNil)
	ch.Assert(all, check.HasLen, 0)
}

func (s *ModelsSuite) TestSummaryTellsTheCampaignType(ch *check.C) {
	c := s.createCampaign(ch)
	ch.Assert(db.Model(&Campaign{}).Where("id=?", c.Id).Update("campaign_type", CampaignTypeSMS).Error, check.IsNil)
	list, err := GetCampaignSummaries(1)
	ch.Assert(err, check.IsNil)
	ch.Assert(list.Campaigns[0].CampaignType, check.Equals, CampaignTypeSMS)
	one, err := GetCampaignSummary(c.Id, 1)
	ch.Assert(err, check.IsNil)
	ch.Assert(one.CampaignType, check.Equals, CampaignTypeSMS)
}
