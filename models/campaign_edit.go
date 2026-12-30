package models

import (
	"errors"
	"strings"
	"sync"
	"time"

	log "github.com/OppressionBreedsResistance/gophish-ng/logger"
	"gorm.io/gorm"
)

// CampaignUpdate lists the changes to make to an existing campaign. Nil
// fields are left alone.
type CampaignUpdate struct {
	Name       *string    `json:"name"`
	URL        *string    `json:"url"`
	Template   *Template  `json:"template"`
	Page       *Page      `json:"page"`
	SMTP       *SMTP      `json:"smtp"`
	LaunchDate *time.Time `json:"launch_date"`
	// SendByDate spreads the emails still waiting until this time. A zero
	// time sends them as soon as possible.
	SendByDate *time.Time `json:"send_by_date"`
	// AddGroups adds the members of these groups who are not in the campaign yet.
	AddGroups []Group `json:"add_groups"`
	// RetryFailed queues the emails that failed permanently once more.
	RetryFailed bool `json:"retry_failed"`
	// SendUnsent queues the recipients left out when the campaign was resumed.
	SendUnsent bool `json:"send_unsent"`
}

// ResumeOptions decides what happens to the emails a completed campaign never
// delivered. By default nothing is sent.
type ResumeOptions struct {
	SendRemaining bool      `json:"send_remaining"`
	RetryFailed   bool      `json:"retry_failed"`
	SendByDate    time.Time `json:"send_by_date"`
}

// ErrCampaignCompleted is returned for changes that need a running campaign.
var ErrCampaignCompleted = errors.New("This campaign is completed. Resume it to change its schedule or recipients") //nolint:staticcheck // shown to the user as it is

// ErrCampaignNotCompleted is returned when resuming a campaign that is not completed.
var ErrCampaignNotCompleted = errors.New("Only a completed campaign can be resumed") //nolint:staticcheck // shown to the user as it is

// ErrCampaignStarted is returned when changing the start of a running campaign.
var ErrCampaignStarted = errors.New("The campaign has already started, so its launch date can't be changed") //nolint:staticcheck // shown to the user as it is

// ErrHostedAttachmentName is returned when a template change would break the
// hosted attachment links that were already sent.
var ErrHostedAttachmentName = errors.New("Links to the hosted attachment were already sent. The first attachment of the new template must have the same file name") //nolint:staticcheck // shown to the user as it is

// ErrSMSCampaign is returned for email settings on an SMS campaign.
var ErrSMSCampaign = errors.New("SMS campaigns have no email template or sending profile") //nolint:staticcheck // shown to the user as it is

// ErrInvalidResumeDate is returned for a send-by date in the past.
var ErrInvalidResumeDate = errors.New("The end of sending must be in the future") //nolint:staticcheck // shown to the user as it is

// campaignChanges lets one change of a campaign finish before the next one
// starts, so that each of them works on what the previous one stored.
var campaignChanges sync.Mutex

// notFoundAs replaces a missing-record error with a readable one.
func notFoundAs(err, readable error) error {
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return readable
	}
	return err
}

// UpdateCampaign changes a campaign in place. A new landing page applies to
// everyone at once; URL, template and sending profile apply to the emails the
// mailer has not picked up yet.
func UpdateCampaign(id int64, uid int64, u CampaignUpdate) error {
	campaignChanges.Lock()
	defer campaignChanges.Unlock()
	c, err := GetCampaign(id, uid)
	if err != nil {
		return err
	}
	now := time.Now().UTC()
	completed := c.Status == CampaignComplete
	isSMS := c.CampaignType == CampaignTypeSMS
	if completed && (u.LaunchDate != nil || u.SendByDate != nil || len(u.AddGroups) > 0 || u.RetryFailed || u.SendUnsent) {
		return ErrCampaignCompleted
	}
	if isSMS && (u.Template != nil || u.SMTP != nil || u.RetryFailed || u.SendUnsent) {
		return ErrSMSCampaign
	}
	queue, err := getCampaignQueue(id)
	if err != nil {
		return err
	}

	columns := map[string]interface{}{}
	if u.Name != nil {
		if *u.Name == "" {
			return ErrCampaignNameNotSpecified
		}
		c.Name = *u.Name
		columns["name"] = c.Name
	}
	if u.URL != nil {
		if *u.URL == "" {
			return ErrCampaignURLNotSpecified
		}
		if err := validateCampaignURL(*u.URL); err != nil {
			return err
		}
		c.URL = *u.URL
		columns["url"] = c.URL
	}
	if u.Page != nil {
		p, err := GetPageByName(u.Page.Name, uid)
		if err != nil {
			return notFoundAs(err, ErrPageNotFound)
		}
		if p.Id != c.PageId {
			if err := p.checkReadKey(); err != nil {
				return err
			}
		}
		c.Page, c.PageId = p, p.Id
		columns["page_id"] = p.Id
	}
	if u.Template != nil {
		t, err := GetTemplateByName(u.Template.Name, uid)
		if err != nil {
			return notFoundAs(err, ErrTemplateNotFound)
		}
		if c.HostAttachment && queue.Reached+queue.InFlight > 0 && firstAttachmentName(c.Template) != firstAttachmentName(t) {
			return ErrHostedAttachmentName
		}
		c.Template, c.TemplateId = t, t.Id
		columns["template_id"] = t.Id
	}
	if u.SMTP != nil {
		s, err := GetSMTPByName(u.SMTP.Name, uid)
		if err != nil {
			return notFoundAs(err, ErrSMTPNotFound)
		}
		if err := s.checkConnected(); err != nil {
			return err
		}
		c.SMTP, c.SMTPId = s, s.Id
		columns["smtp_id"] = s.Id
	}
	if u.RetryFailed || u.SendUnsent {
		if err := c.SMTP.checkConnected(); err != nil {
			return err
		}
	}
	if u.LaunchDate != nil {
		if c.Status != CampaignQueued {
			return ErrCampaignStarted
		}
		c.LaunchDate = u.LaunchDate.UTC()
		if c.LaunchDate.Before(now) {
			c.LaunchDate = now
		}
		columns["launch_date"] = c.LaunchDate
	}
	start := later(c.LaunchDate, now)
	if u.SendByDate != nil {
		c.SendByDate = u.SendByDate.UTC()
		if u.SendByDate.IsZero() {
			c.SendByDate = time.Time{}
		}
		columns["send_by_date"] = c.SendByDate
	}
	reschedule := u.LaunchDate != nil || u.SendByDate != nil
	if reschedule && !c.SendByDate.IsZero() && !c.SendByDate.After(start) {
		return ErrInvalidSendByDate
	}

	revisions, err := getRevisions(id)
	if err != nil {
		return err
	}
	groups := lastGroups(revisions)
	added := make([]Group, 0, len(u.AddGroups))
	for _, g := range u.AddGroups {
		group, err := GetGroupByName(g.Name, uid)
		if err != nil {
			return notFoundAs(err, ErrGroupNotFound)
		}
		added = append(added, group)
		groups = append(groups, ConfigGroup{Name: group.Name, NumTargets: len(group.Targets)})
	}

	return db.Transaction(func(tx *gorm.DB) error {
		if len(columns) > 0 {
			err := tx.Model(&Campaign{}).Where("id=? and user_id=?", id, uid).Updates(columns).Error
			if err != nil {
				return err
			}
		}
		if u.RetryFailed || u.SendUnsent {
			_, err := queueResults(tx, &c, start, func(s string) bool {
				return (u.RetryFailed && s == Error) || (u.SendUnsent && isUnsent(s))
			})
			if err != nil {
				return err
			}
		}
		if reschedule {
			if err := rescheduleWaiting(tx, &c, start); err != nil {
				return err
			}
		}
		if len(added) > 0 {
			if err := addRecipients(tx, &c, added, start); err != nil {
				return err
			}
		}
		return saveRevision(tx, id, uid, RevisionEdited, c.buildConfig(groups, len(c.Results)))
	})
}

// ResumeCampaign makes a completed campaign active again: its links work and
// events are recorded. Emails are only sent if the options ask for it. It
// returns the number of emails put back in the queue.
func ResumeCampaign(id int64, uid int64, opts ResumeOptions) (int, error) {
	campaignChanges.Lock()
	defer campaignChanges.Unlock()
	c, err := GetCampaign(id, uid)
	if err != nil {
		return 0, err
	}
	if c.Status != CampaignComplete {
		return 0, ErrCampaignNotCompleted
	}
	if c.PersonalDataRemoved != nil {
		return 0, ErrPersonalDataRemoved
	}
	if c.Page.Id == 0 {
		return 0, ErrPageNotFound
	}
	now := time.Now().UTC()
	start := later(c.LaunchDate, now)
	sends := c.CampaignType != CampaignTypeSMS && (opts.SendRemaining || opts.RetryFailed)
	if sends {
		if c.Template.Id == 0 {
			return 0, ErrTemplateNotFound
		}
		if c.SMTP.Id == 0 {
			return 0, ErrSMTPNotFound
		}
		if err := c.SMTP.checkConnected(); err != nil {
			return 0, err
		}
		if !opts.SendByDate.IsZero() && !opts.SendByDate.After(start) {
			return 0, ErrInvalidResumeDate
		}
	}
	c.Status = CampaignInProgress
	if c.LaunchDate.After(now) {
		c.Status = CampaignQueued
	}
	c.CompletedDate = time.Time{}
	c.SendByDate = time.Time{}
	if sends && !opts.SendByDate.IsZero() {
		c.SendByDate = opts.SendByDate.UTC()
	}
	revisions, err := getRevisions(id)
	if err != nil {
		return 0, err
	}
	queued := 0
	err = db.Transaction(func(tx *gorm.DB) error {
		err := tx.Model(&Campaign{}).Where("id=? and user_id=?", id, uid).
			Updates(map[string]interface{}{
				"status":         c.Status,
				"completed_date": c.CompletedDate,
				"send_by_date":   c.SendByDate,
			}).Error
		if err != nil {
			return err
		}
		if sends {
			queued, err = queueResults(tx, &c, start, func(status string) bool {
				return (opts.SendRemaining && isUnsent(status)) || (opts.RetryFailed && status == Error)
			})
			if err != nil {
				return err
			}
		}
		return saveRevision(tx, id, uid, RevisionResumed, c.buildConfig(lastGroups(revisions), len(c.Results)))
	})
	if err != nil {
		log.Error(err)
		return 0, err
	}
	return queued, nil
}

func later(a, b time.Time) time.Time {
	if a.After(b) {
		return a
	}
	return b
}

func firstAttachmentName(t Template) string {
	if len(t.Attachments) == 0 {
		return ""
	}
	return t.Attachments[0].Name
}

// spread returns when to send email number idx out of total between start and
// the campaign's send-by date.
func (c *Campaign) spread(start time.Time, idx, total int) time.Time {
	s := Campaign{LaunchDate: start, SendByDate: c.SendByDate}
	if !s.SendByDate.After(start) {
		s.SendByDate = time.Time{}
	}
	return s.generateSendDate(idx, total)
}

// queueResults creates a maillog for every result with a matching status that
// has none, so nobody can be queued twice. The mailer goes on sending until
// the transaction starts, so the results are read again in it.
func queueResults(tx *gorm.DB, c *Campaign, start time.Time, match func(status string) bool) (int, error) {
	c.Results = []Result{}
	if err := tx.Where("campaign_id=?", c.Id).Find(&c.Results).Error; err != nil {
		return 0, err
	}
	var queuedIDs []string
	if err := tx.Model(&MailLog{}).Where("campaign_id=?", c.Id).Pluck("r_id", &queuedIDs).Error; err != nil {
		return 0, err
	}
	queued := make(map[string]bool, len(queuedIDs))
	for _, rid := range queuedIDs {
		queued[rid] = true
	}
	pending := []Result{}
	for _, r := range c.Results {
		if !match(r.Status) || queued[r.RId] {
			continue
		}
		if isInTransit(r.RId) {
			return 0, ErrCampaignStopping
		}
		pending = append(pending, r)
	}
	for i, r := range pending {
		sendDate := c.spread(start, i, len(pending))
		err := tx.Create(&MailLog{UserId: c.UserId, CampaignId: c.Id, RId: r.RId, SendDate: sendDate}).Error
		if err != nil {
			return 0, err
		}
		err = tx.Model(&Result{}).Where("id=?", r.Id).
			Updates(map[string]interface{}{"status": StatusScheduled, "send_date": sendDate}).Error
		if err != nil {
			return 0, err
		}
	}
	return len(pending), nil
}

// rescheduleWaiting spreads the emails the mailer has not picked up yet.
// Emails being retried after an error keep their own schedule.
func rescheduleWaiting(tx *gorm.DB, c *Campaign, start time.Time) error {
	ms := []MailLog{}
	err := tx.Where("campaign_id=? and processing=? and send_attempt=0", c.Id, false).Order("id").Find(&ms).Error
	if err != nil {
		return err
	}
	for i, m := range ms {
		sendDate := c.spread(start, i, len(ms))
		if err := tx.Model(&MailLog{}).Where("id=?", m.Id).Update("send_date", sendDate).Error; err != nil {
			return err
		}
		if err := tx.Model(&Result{}).Where("r_id=?", m.RId).Update("send_date", sendDate).Error; err != nil {
			return err
		}
	}
	return nil
}

// addRecipients adds the group members who are not part of the campaign yet.
func addRecipients(tx *gorm.DB, c *Campaign, groups []Group, start time.Time) error {
	seen := make(map[string]bool, len(c.Results))
	for _, r := range c.Results {
		seen[strings.ToLower(r.Email)] = true
	}
	targets := []Target{}
	for _, g := range groups {
		for _, t := range g.Targets {
			if mailbox := strings.ToLower(t.Email); !seen[mailbox] {
				seen[mailbox] = true
				targets = append(targets, t)
			}
		}
	}
	for i, t := range targets {
		r, err := c.insertRecipient(tx, t, c.spread(start, i, len(targets)), time.Now().UTC(), false)
		if err != nil {
			return err
		}
		c.Results = append(c.Results, *r)
	}
	return nil
}

// insertRecipient creates the result for a target and, unless this is an SMS
// campaign (delivered manually via the CSV export), the maillog that queues
// their email. With sendNow the caller hands the email to the mailer itself.
func (c *Campaign) insertRecipient(tx *gorm.DB, t Target, sendDate, now time.Time, sendNow bool) (*Result, error) {
	isSMS := c.CampaignType == CampaignTypeSMS
	r := &Result{
		BaseRecipient: t.BaseRecipient,
		Status:        StatusScheduled,
		CampaignId:    c.Id,
		UserId:        c.UserId,
		SendDate:      sendDate,
		ModifiedDate:  now,
	}
	if sendNow && !isSMS {
		r.Status = StatusSending
	}
	if err := r.GenerateId(tx); err != nil {
		return nil, err
	}
	if err := tx.Save(r).Error; err != nil {
		return nil, err
	}
	if isSMS {
		return r, nil
	}
	return r, tx.Save(&MailLog{
		UserId:     c.UserId,
		CampaignId: c.Id,
		RId:        r.RId,
		SendDate:   sendDate,
		Processing: sendNow,
	}).Error
}
