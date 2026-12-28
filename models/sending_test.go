package models

import (
	"errors"
	"sync"
	"time"

	"github.com/gophish/gomail"
	check "gopkg.in/check.v1"
)

// Deleting the sending profile while its emails go out used to crash the
// whole server.
func (s *ModelsSuite) TestSmtpFromWithDeletedProfile(ch *check.C) {
	c := s.createCampaign(ch)
	ms, err := GetMailLogsByCampaign(c.Id)
	ch.Assert(err, check.IsNil)
	mctx, err := GetCampaignMailContext(c.Id, 1)
	ch.Assert(err, check.IsNil)
	ch.Assert(ms[0].CacheCampaign(&mctx), check.IsNil)
	ch.Assert(DeleteSMTP(c.SMTPId, 1), check.IsNil)

	// Emails already picked up finish with the profile they started with.
	from, err := ms[0].GetSmtpFrom()
	ch.Assert(err, check.IsNil)
	ch.Assert(from, check.Equals, "test@test.com")
	_, err = ms[1].GetSmtpFrom()
	ch.Assert(err, check.NotNil)
}

// The envelope sender must come from the profile whose server is used, even
// if the campaign is given another profile meanwhile.
func (s *ModelsSuite) TestSmtpFromMatchesTheServerInUse(ch *check.C) {
	c := s.createCampaign(ch)
	ms, err := GetMailLogsByCampaign(c.Id)
	ch.Assert(err, check.IsNil)
	mctx, err := GetCampaignMailContext(c.Id, 1)
	ch.Assert(err, check.IsNil)
	ch.Assert(ms[0].CacheCampaign(&mctx), check.IsNil)
	other := SMTP{Name: "Other", Host: "other.example:25", FromAddress: "new@other.example", UserId: 1}
	ch.Assert(PostSMTP(&other), check.IsNil)
	ch.Assert(UpdateCampaign(c.Id, 1, CampaignUpdate{SMTP: &SMTP{Name: "Other"}}), check.IsNil)
	from, err := ms[0].GetSmtpFrom()
	ch.Assert(err, check.IsNil)
	ch.Assert(from, check.Equals, "test@test.com")
}

// An email that was scheduled, and not sent right at launch, must be protected
// from a second copy too, however long the mail server takes.
func (s *ModelsSuite) TestResumeWaitsForScheduledMailBeingSent(ch *check.C) {
	c := s.createCampaignDependencies(ch)
	c.LaunchDate = time.Now().UTC().Add(time.Hour)
	ch.Assert(PostCampaign(&c, 1), check.IsNil)
	ms, err := GetMailLogsByCampaign(c.Id)
	ch.Assert(err, check.IsNil)
	ch.Assert(LockMailLogs(ms, true), check.IsNil)
	ch.Assert(ms[0].Generate(gomail.NewMessage()), check.IsNil)
	completeAt(ch, c, time.Hour)

	_, err = ResumeCampaign(c.Id, 1, ResumeOptions{SendRemaining: true})
	ch.Assert(err, check.Equals, ErrCampaignStopping)
	ch.Assert(mailLogCount(ch, c.Id), check.Equals, 0)

	// The same goes for asking for it after a resume that sent nothing.
	_, err = ResumeCampaign(c.Id, 1, ResumeOptions{})
	ch.Assert(err, check.IsNil)
	ch.Assert(UpdateCampaign(c.Id, 1, CampaignUpdate{SendUnsent: true}), check.Equals, ErrCampaignStopping)

	ch.Assert(ms[0].Success(), check.IsNil)
	ch.Assert(UpdateCampaign(c.Id, 1, CampaignUpdate{SendUnsent: true}), check.IsNil)
	ch.Assert(mailLogCount(ch, c.Id), check.Equals, 3)
}

// Emails the mailer has not started with yet are cancelled by completing the
// campaign, so they don't hold up resuming it.
func (s *ModelsSuite) TestResumeRightAfterStopping(ch *check.C) {
	c := s.createCampaign(ch)
	ch.Assert(CompleteCampaign(c.Id, 1), check.IsNil)
	n, err := ResumeCampaign(c.Id, 1, ResumeOptions{SendRemaining: true})
	ch.Assert(err, check.IsNil)
	ch.Assert(n, check.Equals, 4)
}

// After the last attempt the email is given up, and can be retried by hand.
func (s *ModelsSuite) TestGivenUpMailLeavesTheQueue(ch *check.C) {
	c := s.createCampaign(ch)
	ms, err := GetMailLogsByCampaign(c.Id)
	ch.Assert(err, check.IsNil)
	ms[0].SendAttempt = MaxSendAttempts
	ch.Assert(ms[0].Backoff(errors.New("451 later")), check.Equals, ErrMaxSendAttempts)
	ch.Assert(mailLogCount(ch, c.Id), check.Equals, 3)
	ch.Assert(UpdateCampaign(c.Id, 1, CampaignUpdate{RetryFailed: true}), check.IsNil)
	ch.Assert(mailLogCount(ch, c.Id), check.Equals, 4)
}

func (s *ModelsSuite) TestParallelEditsAddPeopleOnce(ch *check.C) {
	c := s.createCampaign(ch)
	g := Group{Name: "More", UserId: 1}
	for _, e := range []string{"a@example.com", "b@example.com", "c@example.com"} {
		g.Targets = append(g.Targets, Target{BaseRecipient: BaseRecipient{Email: e}})
	}
	ch.Assert(PostGroup(&g), check.IsNil)
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_ = UpdateCampaign(c.Id, 1, CampaignUpdate{AddGroups: []Group{{Name: "More"}}})
		}()
	}
	wg.Wait()
	got, err := GetCampaign(c.Id, 1)
	ch.Assert(err, check.IsNil)
	ch.Assert(got.Results, check.HasLen, 7)
	ch.Assert(mailLogCount(ch, c.Id), check.Equals, 7)
}

// Asking for the unsent emails while the mailer works must not queue anybody
// it has just sent the email to, and nobody may show up as left out.
func (s *ModelsSuite) TestSendUnsentWhileSending(ch *check.C) {
	c := s.createCampaignDependencies(ch)
	g := Group{Name: "Big", UserId: 1}
	for i := 0; i < 150; i++ {
		g.Targets = append(g.Targets, Target{BaseRecipient: BaseRecipient{Email: string(rune('a'+i%26)) + string(rune('a'+i/26)) + "@example.com"}})
	}
	ch.Assert(PostGroup(&g), check.IsNil)
	c.Groups = []Group{g}
	ch.Assert(PostCampaign(&c, 1), check.IsNil)
	ms, err := GetMailLogsByCampaign(c.Id)
	ch.Assert(err, check.IsNil)

	done := make(chan struct{})
	go func() {
		defer close(done)
		for _, m := range ms {
			_ = m.Success()
		}
	}()
	leftOut := int64(0)
	for sending := true; sending; {
		select {
		case <-done:
			sending = false
		default:
		}
		ch.Assert(UpdateCampaign(c.Id, 1, CampaignUpdate{SendUnsent: true}), check.IsNil)
		h, err := GetCampaignConfig(c.Id, 1)
		ch.Assert(err, check.IsNil)
		leftOut += h.Queue.Unsent
	}
	ch.Assert(mailLogCount(ch, c.Id), check.Equals, 0)
	ch.Assert(leftOut, check.Equals, int64(0))
}

// Results must never go back: a link opened by a mail scanner before the mail
// server confirmed the email used to end up as "Email Sent".
func (s *ModelsSuite) TestResultsNeverGoBack(ch *check.C) {
	c := s.createCampaign(ch)
	rid := c.Results[0].RId
	load := func() *Result {
		r, err := GetResult(rid)
		ch.Assert(err, check.IsNil)
		return &r
	}
	// Everyone read the row before anything happened.
	sent, opened, clicked, submitted, reported, attachment, geo := load(), load(), load(), load(), load(), load(), load()
	geo.IP = "stale"
	ch.Assert(submitted.HandleFormSubmit(EventDetails{}), check.IsNil)
	ch.Assert(reported.HandleEmailReport(EventDetails{}), check.IsNil)
	ch.Assert(clicked.HandleClickedLink(EventDetails{}), check.IsNil)
	ch.Assert(opened.HandleEmailOpened(EventDetails{}), check.IsNil)
	ch.Assert(attachment.HandleAttachmentOpened(EventDetails{}), check.IsNil)
	ch.Assert(sent.HandleEmailSent(), check.IsNil)

	got := load()
	ch.Assert(got.Status, check.Equals, EventDataSubmit)
	ch.Assert(got.Reported, check.Equals, true)
	ch.Assert(got.AttachmentOpened, check.Equals, true)
	ch.Assert(got.SendDate.Equal(sent.SendDate), check.Equals, true)
	// The object the caller holds shows what is stored.
	ch.Assert(sent.Status, check.Equals, EventDataSubmit)

	// A late error doesn't hide it either.
	ch.Assert(sent.HandleEmailError(errors.New("550")), check.IsNil)
	ch.Assert(load().Status, check.Equals, EventDataSubmit)
}

// An event for a campaign that was just deleted must not bring the result back.
func (s *ModelsSuite) TestDeletedResultStaysDeleted(ch *check.C) {
	c := s.createCampaign(ch)
	r, err := GetResult(c.Results[0].RId)
	ch.Assert(err, check.IsNil)
	ch.Assert(DeleteCampaign(c.Id), check.IsNil)
	_ = r.HandleClickedLink(EventDetails{})
	_, err = GetResult(r.RId)
	ch.Assert(err, check.NotNil)
}
