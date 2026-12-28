package worker

import (
	"context"
	"fmt"
	"io"
	"sync/atomic"
	"testing"
	"time"

	"github.com/OppressionBreedsResistance/gophish-ng/config"
	"github.com/OppressionBreedsResistance/gophish-ng/mailer"
	"github.com/OppressionBreedsResistance/gophish-ng/models"
)

type logMailer struct {
	queue chan []mailer.Mail
}

func (m *logMailer) Start(ctx context.Context) {}

func (m *logMailer) Queue(ms []mailer.Mail) {
	m.queue <- ms
}

// testContext is context to cover API related functions
type testContext struct {
	config *config.Config
}

func setupTest(t *testing.T) *testContext {
	conf := &config.Config{
		DBName:         "sqlite3",
		DBPath:         ":memory:",
		MigrationsPath: "../db/db_sqlite3/migrations/",
	}
	err := models.Setup(conf)
	if err != nil {
		t.Fatalf("Failed creating database: %v", err)
	}
	ctx := &testContext{}
	ctx.config = conf
	createTestData(t, ctx)
	return ctx
}

func createTestData(t *testing.T, ctx *testContext) {
	ctx.config.TestFlag = true
	// Add a group
	group := models.Group{Name: "Test Group"}
	for i := 0; i < 10; i++ {
		group.Targets = append(group.Targets, models.Target{
			BaseRecipient: models.BaseRecipient{
				Email:     fmt.Sprintf("test%d@example.com", i),
				FirstName: "First",
				LastName:  "Example"}})
	}
	group.UserId = 1
	models.PostGroup(&group)

	// Add a template
	template := models.Template{Name: "Test Template"}
	template.Subject = "Test subject"
	template.Text = "Text text"
	template.HTML = "<html>Test</html>"
	template.UserId = 1
	models.PostTemplate(&template)

	// Add a landing page
	p := models.Page{Name: "Test Page"}
	p.HTML = "<html>Test</html>"
	p.UserId = 1
	models.PostPage(&p)

	// Add a sending profile
	smtp := models.SMTP{Name: "Test Page"}
	smtp.UserId = 1
	smtp.Host = "example.com"
	smtp.FromAddress = "test@test.com"
	models.PostSMTP(&smtp)
}

func setupCampaign(id int) (*models.Campaign, error) {
	// Setup and "launch" our campaign
	// Set the status such that no emails are attempted
	c := models.Campaign{Name: fmt.Sprintf("Test campaign - %d", id)}
	c.UserId = 1
	template, err := models.GetTemplate(1, 1)
	if err != nil {
		return nil, err
	}
	c.Template = template

	page, err := models.GetPage(1, 1)
	if err != nil {
		return nil, err
	}
	c.Page = page

	smtp, err := models.GetSMTP(1, 1)
	if err != nil {
		return nil, err
	}
	c.SMTP = smtp

	group, err := models.GetGroup(1, 1)
	if err != nil {
		return nil, err
	}
	c.Groups = []models.Group{group}
	err = models.PostCampaign(&c, c.UserId)
	if err != nil {
		return nil, err
	}
	err = c.UpdateStatus(models.CampaignEmailsSent)
	return &c, err
}

func TestMailLogGrouping(t *testing.T) {
	setupTest(t)

	// Create the campaigns and unlock the maillogs so that they're picked up
	// by the worker
	for i := 0; i < 10; i++ {
		campaign, err := setupCampaign(i)
		if err != nil {
			t.Fatalf("error creating campaign: %v", err)
		}
		ms, err := models.GetMailLogsByCampaign(campaign.Id)
		if err != nil {
			t.Fatalf("error getting maillogs for campaign: %v", err)
		}
		for _, m := range ms {
			m.Unlock()
		}
	}

	lm := &logMailer{queue: make(chan []mailer.Mail)}
	worker := &DefaultWorker{}
	worker.mailer = lm

	// Trigger the worker, generating the maillogs and sending them to the
	// mailer
	worker.processCampaigns(time.Now())

	// Verify that each slice of maillogs received belong to the same campaign
	for i := 0; i < 10; i++ {
		ms := <-lm.queue
		maillog, ok := ms[0].(*models.MailLog)
		if !ok {
			t.Fatalf("unable to cast mail to models.MailLog")
		}
		expected := maillog.CampaignId
		for _, m := range ms {
			maillog, ok = m.(*models.MailLog)
			if !ok {
				t.Fatalf("unable to cast mail to models.MailLog")
			}
			got := maillog.CampaignId
			if got != expected {
				t.Fatalf("unexpected campaign ID received for maillog: got %d expected %d", got, expected)
			}
		}
	}
}

// A campaign that can't be sent, because its template was deleted, must not
// hold up the others. Its own emails keep waiting, so that they go out once
// the campaign gets another template.
func TestDeletedTemplateDoesNotBlockOtherCampaigns(t *testing.T) {
	setupTest(t)
	campaigns := map[string]*models.Campaign{}
	for i, name := range []string{"broken", "healthy"} {
		c, err := setupCampaign(i)
		if err != nil {
			t.Fatal(err)
		}
		ms, err := models.GetMailLogsByCampaign(c.Id)
		if err != nil {
			t.Fatal(err)
		}
		if err = models.LockMailLogs(ms, false); err != nil {
			t.Fatal(err)
		}
		campaigns[name] = c
	}
	other := models.Template{Name: "Other", Subject: "s", Text: "t", UserId: 1}
	if err := models.PostTemplate(&other); err != nil {
		t.Fatal(err)
	}
	update := models.CampaignUpdate{Template: &models.Template{Name: other.Name}}
	if err := models.UpdateCampaign(campaigns["broken"].Id, 1, update); err != nil {
		t.Fatal(err)
	}
	if err := models.DeleteTemplate(other.Id, 1); err != nil {
		t.Fatal(err)
	}

	lm := &logMailer{queue: make(chan []mailer.Mail, 2)}
	worker := &DefaultWorker{mailer: lm}
	if err := worker.processCampaigns(time.Now().Add(time.Minute)); err != nil {
		t.Errorf("processing stopped: %v", err)
	}
	select {
	case ms := <-lm.queue:
		if got := ms[0].(*models.MailLog).CampaignId; got != campaigns["healthy"].Id || len(ms) != 10 {
			t.Errorf("got %d emails of campaign %d", len(ms), got)
		}
	case <-time.After(2 * time.Second):
		t.Error("the other campaign was not sent")
	}
	ms, err := models.GetMailLogsByCampaign(campaigns["broken"].Id)
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range ms {
		if m.Processing {
			t.Fatal("the emails of the broken campaign are locked until a restart")
		}
	}
	if len(ms) != 10 {
		t.Errorf("%d emails of the broken campaign are left, want 10", len(ms))
	}
}

// slowSender is a mail server that takes a while to accept an email.
type slowSender struct {
	started chan struct{}
	release chan struct{}
	sent    atomic.Int32
}

func (s *slowSender) Send(from string, to []string, msg io.WriterTo) error {
	s.started <- struct{}{}
	<-s.release
	s.sent.Add(1)
	return nil
}
func (s *slowSender) Close() error                 { return nil }
func (s *slowSender) Reset() error                 { return nil }
func (s *slowSender) Dial() (mailer.Sender, error) { return s, nil }

type slowMail struct {
	*models.MailLog
	sender *slowSender
}

func (m *slowMail) GetDialer() (mailer.Dialer, error) { return m.sender, nil }

// Stopping the server used to cut off the email being sent, which was then
// sent again after the restart. It must be finished, and no other started.
func TestShutdownFinishesTheCurrentEmail(t *testing.T) {
	setupTest(t)
	c, err := setupCampaign(1)
	if err != nil {
		t.Fatal(err)
	}
	ms, err := models.GetMailLogsByCampaign(c.Id)
	if err != nil {
		t.Fatal(err)
	}
	sender := &slowSender{started: make(chan struct{}, 20), release: make(chan struct{})}
	mails := []mailer.Mail{}
	for _, m := range ms {
		mails = append(mails, &slowMail{m, sender})
	}
	w, err := New()
	if err != nil {
		t.Fatal(err)
	}
	go w.Start()
	w.(*DefaultWorker).mailer.Queue(mails)
	<-sender.started

	stopped := make(chan bool)
	go func() { stopped <- w.Shutdown(10 * time.Second) }()
	select {
	case <-stopped:
		t.Fatal("the worker stopped in the middle of an email")
	case <-time.After(100 * time.Millisecond):
	}
	close(sender.release)
	if !<-stopped {
		t.Fatal("the worker did not stop in time")
	}
	if n := sender.sent.Load(); n != 1 {
		t.Fatalf("%d emails sent, want 1", n)
	}
	left, err := models.GetMailLogsByCampaign(c.Id)
	if err != nil {
		t.Fatal(err)
	}
	if len(left) != len(ms)-1 {
		t.Fatalf("%d emails left in the queue, want %d", len(left), len(ms)-1)
	}
}
