package models

import (
	"errors"

	"github.com/gophish/gomail"

	check "gopkg.in/check.v1"
)

// Completing a campaign must also stop the emails the mailer already holds in
// memory, not only the ones still waiting in the database.
func (s *ModelsSuite) TestCompletedCampaignStopsInMemoryMail(c *check.C) {
	campaign := s.createCampaign(c)
	ms, err := GetMailLogsByCampaign(campaign.Id)
	c.Assert(err, check.IsNil)
	c.Assert(len(ms) > 0, check.Equals, true)
	c.Assert(LockMailLogs(ms, true), check.IsNil)

	c.Assert(CompleteCampaign(campaign.Id, campaign.UserId), check.IsNil)

	err = ms[0].Generate(gomail.NewMessage())
	c.Assert(errors.Is(err, ErrMailLogCancelled), check.Equals, true)

	// This is what the mailer does with an error from Generate.
	c.Assert(ms[0].Error(err), check.IsNil)
	r, err := GetResult(ms[0].RId)
	c.Assert(err, check.IsNil)
	c.Assert(r.Status, check.Equals, StatusScheduled)
	got, err := GetCampaign(campaign.Id, campaign.UserId)
	c.Assert(err, check.IsNil)
	for _, e := range got.Events {
		c.Assert(e.Message, check.Not(check.Equals), EventSendingError)
	}
}

// A temporary SMTP error after the campaign was completed used to write the
// deleted maillog back to the database, so the email went out later anyway.
func (s *ModelsSuite) TestBackoffDoesNotReviveMailOfCompletedCampaign(c *check.C) {
	campaign := s.createCampaign(c)
	ms, err := GetMailLogsByCampaign(campaign.Id)
	c.Assert(err, check.IsNil)
	c.Assert(CompleteCampaign(campaign.Id, campaign.UserId), check.IsNil)

	c.Assert(ms[0].Backoff(errors.New("421 try later")), check.IsNil)
	c.Assert(ms[0].Unlock(), check.IsNil)
	c.Assert(ms[0].Lock(), check.IsNil)
	c.Assert(LockMailLogs(ms, false), check.IsNil)

	left, err := GetMailLogsByCampaign(campaign.Id)
	c.Assert(err, check.IsNil)
	c.Assert(left, check.HasLen, 0)
}
