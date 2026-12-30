package models

import (
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	log "github.com/OppressionBreedsResistance/gophish-ng/logger"
	"github.com/OppressionBreedsResistance/gophish-ng/webhook"
	"github.com/sirupsen/logrus"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// Campaign is a struct representing a created campaign
type Campaign struct {
	Id            int64     `json:"id"`
	UserId        int64     `json:"-"`
	Name          string    `json:"name" gorm:"not null"`
	CreatedDate   time.Time `json:"created_date"`
	LaunchDate    time.Time `json:"launch_date"`
	SendByDate    time.Time `json:"send_by_date"`
	CompletedDate time.Time `json:"completed_date"`
	TemplateId    int64     `json:"-"`
	Template      Template  `json:"template"`
	PageId        int64     `json:"-"`
	Page          Page      `json:"page"`
	Status        string    `json:"status"`
	Results       []Result  `json:"results,omitempty"`
	// Groups is transient input for PostCampaign (expanded into Results);
	// there is no campaign<->group relation in the database.
	Groups         []Group `json:"groups,omitempty" gorm:"-"`
	Events         []Event `json:"timeline,omitempty"`
	SMTPId         int64   `json:"-"`
	SMTP           SMTP    `json:"smtp"`
	URL            string  `json:"url"`
	HostAttachment bool    `json:"host_attachment"`
	CampaignType   string  `json:"campaign_type"`
	// PersonalDataRemoved is when the recipients were made anonymous.
	PersonalDataRemoved *time.Time `json:"personal_data_removed,omitempty"`
}

// CampaignResults is a struct representing the results from a campaign
type CampaignResults struct {
	Id     int64  `json:"id"`
	Name   string `json:"name"`
	Status string `json:"status"`
	// Results and Events are loaded by explicit queries, not a GORM relation.
	Results []Result `json:"results,omitempty" gorm:"-"`
	Events  []Event  `json:"timeline,omitempty" gorm:"-"`
	// PersonalDataRemoved is when the recipients were made anonymous.
	PersonalDataRemoved *time.Time `json:"personal_data_removed,omitempty"`
}

// CampaignSummaries is a struct representing the overview of campaigns
type CampaignSummaries struct {
	Total     int64             `json:"total"`
	Campaigns []CampaignSummary `json:"campaigns" gorm:"-"`
}

// CampaignSummary is a struct representing the overview of a single camaign
type CampaignSummary struct {
	Id            int64         `json:"id"`
	CreatedDate   time.Time     `json:"created_date"`
	LaunchDate    time.Time     `json:"launch_date"`
	SendByDate    time.Time     `json:"send_by_date"`
	CompletedDate time.Time     `json:"completed_date"`
	Status        string        `json:"status"`
	Name          string        `json:"name"`
	CampaignType  string        `json:"campaign_type"`
	Stats         CampaignStats `json:"stats" gorm:"-"`
}

// CampaignStats is a struct representing the statistics for a single campaign
type CampaignStats struct {
	Total            int64 `json:"total"`
	EmailsSent       int64 `json:"sent"`
	OpenedEmail      int64 `json:"opened"`
	ClickedLink      int64 `json:"clicked"`
	SubmittedData    int64 `json:"submitted_data"`
	EmailReported    int64 `json:"email_reported"`
	AttachmentOpened int64 `json:"attachment_opened"`
	Error            int64 `json:"error"`
}

// Event contains the fields for an event
// that occurs during the campaign
type Event struct {
	Id         int64     `json:"-"`
	CampaignId int64     `json:"campaign_id"`
	Email      string    `json:"email"`
	Time       time.Time `json:"time"`
	Message    string    `json:"message"`
	Details    string    `json:"details"`
}

// EventDetails is a struct that wraps common attributes we want to store
// in an event
type EventDetails struct {
	Payload url.Values        `json:"payload"`
	Browser map[string]string `json:"browser"`
	// Sealed are the passwords, which are only stored encrypted
	Sealed *Sealed `json:"sealed,omitempty"`
}

// EventError is a struct that wraps an error that occurs when sending an
// email to a recipient
type EventError struct {
	Error string `json:"error"`
}

// ErrCampaignNameNotSpecified indicates there was no template given by the user
var ErrCampaignNameNotSpecified = errors.New("Campaign name not specified")

// ErrGroupNotSpecified indicates there was no template given by the user
var ErrGroupNotSpecified = errors.New("No groups specified")

// ErrTemplateNotSpecified indicates there was no template given by the user
var ErrTemplateNotSpecified = errors.New("No email template specified")

// ErrPageNotSpecified indicates a landing page was not provided for the campaign
var ErrPageNotSpecified = errors.New("No landing page specified")

// ErrSMTPNotSpecified indicates a sending profile was not provided for the campaign
var ErrSMTPNotSpecified = errors.New("No sending profile specified")

// ErrTemplateNotFound indicates the template specified does not exist in the database
var ErrTemplateNotFound = errors.New("Template not found")

// ErrGroupNotFound indicates a group specified by the user does not exist in the database
var ErrGroupNotFound = errors.New("Group not found")

// ErrPageNotFound indicates a page specified by the user does not exist in the database
var ErrPageNotFound = errors.New("Page not found")

// ErrSMTPNotFound indicates a sending profile specified by the user does not exist in the database
var ErrSMTPNotFound = errors.New("Sending profile not found")

// ErrInvalidSendByDate indicates that the user specified a send by date that occurs before the
// launch date
var ErrInvalidSendByDate = errors.New("The launch date must be before the \"send emails by\" date")

// ErrCampaignURLNotSpecified indicates that no landing page URL was provided.
// This is required for SMS campaigns, since the per-recipient tracking link is
// built from the campaign URL.
var ErrCampaignURLNotSpecified = errors.New("No URL specified")

// RecipientParameter is the URL parameter that points to the result ID for a recipient.
const RecipientParameter = "keyname"

// Validate checks to make sure there are no invalid fields in a submitted campaign
func (c *Campaign) Validate() error {
	switch {
	case c.Name == "":
		return ErrCampaignNameNotSpecified
	case len(c.Groups) == 0:
		return ErrGroupNotSpecified
	case c.Page.Name == "":
		return ErrPageNotSpecified
	}
	if c.URL != "" {
		if err := validateCampaignURL(c.URL); err != nil {
			return err
		}
	}
	// SMS (smishing) campaigns are delivered manually via the CSV export, so
	// they don't need an email template or a sending profile - only a landing
	// page (for click/form tracking) and a URL to build the per-recipient link.
	if c.CampaignType == CampaignTypeSMS {
		if c.URL == "" {
			return ErrCampaignURLNotSpecified
		}
		return nil
	}
	switch {
	case c.Template.Name == "":
		return ErrTemplateNotSpecified
	case c.SMTP.Name == "":
		return ErrSMTPNotSpecified
	case !c.SendByDate.IsZero() && !c.LaunchDate.IsZero() && c.SendByDate.Before(c.LaunchDate):
		return ErrInvalidSendByDate
	}
	return nil
}

// UpdateStatus changes the campaign status appropriately
func (c *Campaign) UpdateStatus(s string) error {
	// This could be made simpler, but I think there's a bug in gorm
	return db.Table("campaigns").Where("id=?", c.Id).Update("status", s).Error
}

// AddEvent creates a new campaign event in the database. A campaign whose
// personal data was removed gets no more events, also not from someone who
// opened the page just before.
func AddEvent(e *Event, campaignID int64) error {
	e.CampaignId = campaignID
	e.Time = time.Now().UTC()
	stored := db.Transaction(func(tx *gorm.DB) error {
		var removed int64
		err := tx.Model(&Campaign{}).Where("id=? and personal_data_removed is not null", campaignID).Count(&removed).Error
		if err == nil && removed > 0 {
			return ErrPersonalDataRemoved
		}
		return tx.Save(e).Error
	})
	if errors.Is(stored, ErrPersonalDataRemoved) {
		return stored
	}

	whs, err := GetActiveWebhooks()
	if err == nil {
		whEndPoints := []webhook.EndPoint{}
		for _, wh := range whs {
			whEndPoints = append(whEndPoints, webhook.EndPoint{
				URL:    wh.URL,
				Secret: wh.Secret,
			})
		}
		webhook.SendAll(whEndPoints, e)
	} else {
		log.Errorf("error getting active webhooks: %v", err)
	}

	return stored
}

// getDetails retrieves the related attributes of the campaign
// from the database. If the Events and the Results are not available,
// an error is returned. Otherwise, the attribute name is set to [Deleted],
// indicating the user deleted the attribute (template, smtp, etc.)
func (c *Campaign) getDetails() error {
	err := db.Where("campaign_id = ?", c.Id).Find(&c.Results).Error
	if err != nil {
		log.Warnf("%s: results not found for campaign", err)
		return err
	}
	err = db.Where("campaign_id = ?", c.Id).Find(&c.Events).Error
	if err != nil {
		log.Warnf("%s: events not found for campaign", err)
		return err
	}
	return c.getObjects()
}

// getObjects retrieves the template, page and sending profile of the campaign.
// Columns of the attachments can be omitted.
func (c *Campaign) getObjects(omit ...string) error {
	var err error
	// SMS campaigns have no template and no sending profile (campaigns
	// created by older versions may point at empty placeholder rows), so
	// only email campaigns load them.
	isSMS := c.CampaignType == CampaignTypeSMS
	if !isSMS {
		err = db.Table("templates").Where("id=?", c.TemplateId).First(&c.Template).Error
		if err != nil {
			if !errors.Is(err, gorm.ErrRecordNotFound) {
				return err
			}
			c.Template = Template{Name: "[Deleted]"}
			log.Warnf("%s: template not found for campaign", err)
		}
		err = db.Omit(omit...).Where("template_id=?", c.Template.Id).Find(&c.Template.Attachments).Error
		if err != nil {
			log.Warn(err)
			return err
		}
	}
	err = db.Table("pages").Where("id=?", c.PageId).First(&c.Page).Error
	if err != nil {
		if !errors.Is(err, gorm.ErrRecordNotFound) {
			return err
		}
		c.Page = Page{Name: "[Deleted]"}
		log.Warnf("%s: page not found for campaign", err)
	}
	if isSMS {
		return nil
	}
	err = db.Table("smtp").Where("id=?", c.SMTPId).First(&c.SMTP).Error
	if err != nil {
		// Check if the SMTP was deleted
		if !errors.Is(err, gorm.ErrRecordNotFound) {
			return err
		}
		c.SMTP = SMTP{Name: "[Deleted]"}
		log.Warnf("%s: sending profile not found for campaign", err)
	}
	err = db.Where("smtp_id=?", c.SMTP.Id).Find(&c.SMTP.Headers).Error
	if err != nil {
		log.Warn(err)
		return err
	}
	return nil
}

// getBaseURL returns the Campaign's configured URL.
// This is used to implement the TemplateContext interface.
func (c *Campaign) getBaseURL() string {
	return c.URL
}

// getFromAddress returns the Campaign's configured SMTP "From" address.
// This is used to implement the TemplateContext interface.
func (c *Campaign) getFromAddress() string {
	return c.SMTP.FromAddress
}

// generateSendDate creates a sendDate
func (c *Campaign) generateSendDate(idx int, totalRecipients int) time.Time {
	// If no send date is specified, just return the launch date
	if c.SendByDate.IsZero() || c.SendByDate.Equal(c.LaunchDate) {
		return c.LaunchDate
	}
	// Otherwise, we can calculate the range of minutes to send emails
	// (since we only poll once per minute)
	totalMinutes := c.SendByDate.Sub(c.LaunchDate).Minutes()

	// Next, we can determine how many minutes should elapse between emails
	minutesPerEmail := totalMinutes / float64(totalRecipients)

	// Then, we can calculate the offset for this particular email
	offset := int(minutesPerEmail * float64(idx))

	// Finally, we can just add this offset to the launch date to determine
	// when the email should be sent
	return c.LaunchDate.Add(time.Duration(offset) * time.Minute)
}

// getCampaignStats returns a CampaignStats object for the campaign with the given campaign ID.
// It also backfills numbers as appropriate with a running total, so that the values are aggregated.
func getCampaignStats(cid int64) (CampaignStats, error) {
	s := CampaignStats{}
	// Session makes the base query reusable: in GORM v2 every further
	// Where() on a plain chain would otherwise add to the same statement and
	// the status conditions below would pile up.
	query := db.Table("results").Where("campaign_id = ?", cid).Session(&gorm.Session{})
	err := query.Count(&s.Total).Error
	if err != nil {
		return s, err
	}
	query.Where("status=?", EventDataSubmit).Count(&s.SubmittedData)
	if err != nil {
		return s, err
	}
	query.Where("status=?", EventClicked).Count(&s.ClickedLink)
	if err != nil {
		return s, err
	}
	query.Where("reported=?", true).Count(&s.EmailReported)
	if err != nil {
		return s, err
	}
	query.Where("attachment_opened=?", true).Count(&s.AttachmentOpened)
	if err != nil {
		return s, err
	}
	// Every submitted data event implies they clicked the link
	s.ClickedLink += s.SubmittedData
	err = query.Where("status=?", EventOpened).Count(&s.OpenedEmail).Error
	if err != nil {
		return s, err
	}
	// Every clicked link event implies they opened the email
	s.OpenedEmail += s.ClickedLink
	err = query.Where("status=?", EventSent).Count(&s.EmailsSent).Error
	if err != nil {
		return s, err
	}
	// Every opened email event implies the email was sent
	s.EmailsSent += s.OpenedEmail
	err = query.Where("status=?", Error).Count(&s.Error).Error
	return s, err
}

// GetCampaigns returns the campaigns owned by the given user.
func GetCampaigns(uid int64) ([]Campaign, error) {
	cs := []Campaign{}
	err := db.Where("user_id = ?", uid).Find(&cs).Error
	if err != nil {
		log.Error(err)
	}
	for i := range cs {
		err = cs[i].getDetails()
		if err != nil {
			log.Error(err)
		}
	}
	return cs, err
}

// GetCampaignSummaries gets the summary objects for all the campaigns
// owned by the current user
func GetCampaignSummaries(uid int64) (CampaignSummaries, error) {
	overview := CampaignSummaries{}
	cs := []CampaignSummary{}
	// Get the basic campaign information
	query := db.Table("campaigns").Where("user_id = ?", uid)
	query = query.Select("id, name, created_date, launch_date, send_by_date, completed_date, status, campaign_type")
	err := query.Scan(&cs).Error
	if err != nil {
		log.Error(err)
		return overview, err
	}
	for i := range cs {
		s, err := getCampaignStats(cs[i].Id)
		if err != nil {
			log.Error(err)
			return overview, err
		}
		cs[i].Stats = s
	}
	overview.Total = int64(len(cs))
	overview.Campaigns = cs
	return overview, nil
}

// GetCampaignSummary gets the summary object for a campaign specified by the campaign ID
func GetCampaignSummary(id int64, uid int64) (CampaignSummary, error) {
	cs := CampaignSummary{}
	query := db.Table("campaigns").Where("user_id = ? AND id = ?", uid, id)
	query = query.Select("id, name, created_date, launch_date, send_by_date, completed_date, status, campaign_type")
	// Take (not Scan) so a missing campaign is reported as ErrRecordNotFound.
	err := query.Take(&cs).Error
	if err != nil {
		log.Error(err)
		return cs, err
	}
	s, err := getCampaignStats(cs.Id)
	if err != nil {
		log.Error(err)
		return cs, err
	}
	cs.Stats = s
	return cs, nil
}

// GetCampaignMailContext returns a campaign object with just the relevant
// data needed to generate and send emails. This includes the top-level
// metadata, the template, and the sending profile.
//
// This should only ever be used if you specifically want this lightweight
// context, since it returns a non-standard campaign object.
// ref: #1726
func GetCampaignMailContext(id int64, uid int64) (Campaign, error) {
	c := Campaign{}
	err := db.Where("id = ?", id).Where("user_id = ?", uid).First(&c).Error
	if err != nil {
		return c, err
	}
	err = db.Table("smtp").Where("id=?", c.SMTPId).First(&c.SMTP).Error
	if err != nil {
		return c, err
	}
	err = db.Where("smtp_id=?", c.SMTP.Id).Find(&c.SMTP.Headers).Error
	if err != nil {
		return c, err
	}
	err = db.Table("templates").Where("id=?", c.TemplateId).First(&c.Template).Error
	if err != nil {
		return c, err
	}
	err = db.Where("template_id=?", c.Template.Id).Find(&c.Template.Attachments).Error
	if err != nil {
		return c, err
	}
	return c, nil
}

// GetCampaign returns the campaign, if it exists, specified by the given id and user_id.
func GetCampaign(id int64, uid int64) (Campaign, error) {
	c := Campaign{}
	err := db.Where("id = ?", id).Where("user_id = ?", uid).First(&c).Error
	if err != nil {
		log.Errorf("%s: campaign not found", err)
		return c, err
	}
	err = c.getDetails()
	return c, err
}

// GetCampaignForVisit returns the campaign with what is needed to answer a
// recipient. The results, the events and the content of attachments are left
// out, as they can be large and there may be many visits at the same time.
func GetCampaignForVisit(id int64, uid int64) (Campaign, error) {
	c := Campaign{}
	err := db.Where("id = ?", id).Where("user_id = ?", uid).First(&c).Error
	if err != nil {
		return c, err
	}
	return c, c.getObjects("content")
}

// GetCampaignResults returns just the campaign results for the given campaign
func GetCampaignResults(id int64, uid int64) (CampaignResults, error) {
	cr := CampaignResults{}
	err := db.Table("campaigns").Where("id=? and user_id=?", id, uid).First(&cr).Error
	if err != nil {
		log.WithFields(logrus.Fields{
			"campaign_id": id,
			"error":       err,
		}).Error(err)
		return cr, err
	}
	err = db.Table("results").Where("campaign_id=? and user_id=?", cr.Id, uid).Find(&cr.Results).Error
	if err != nil {
		log.Errorf("%s: results not found for campaign", err)
		return cr, err
	}
	err = db.Table("events").Where("campaign_id=?", cr.Id).Find(&cr.Events).Error
	if err != nil {
		log.Errorf("%s: events not found for campaign", err)
		return cr, err
	}
	return cr, err
}

// GetQueuedCampaigns returns the campaigns that are queued up for this given minute
func GetQueuedCampaigns(t time.Time) ([]Campaign, error) {
	cs := []Campaign{}
	err := db.Where("launch_date <= ?", t).
		Where("status = ?", CampaignQueued).Find(&cs).Error
	if err != nil {
		log.Error(err)
	}
	log.Infof("Found %d Campaigns to run\n", len(cs))
	for i := range cs {
		err = cs[i].getDetails()
		if err != nil {
			log.Error(err)
		}
	}
	return cs, err
}

// PostCampaign inserts a campaign and all associated records into the database.
func PostCampaign(c *Campaign, uid int64) error {
	// Default to an email campaign when the type isn't specified, so gorm
	// doesn't persist an empty string (which would bypass the DB column default).
	if c.CampaignType == "" {
		c.CampaignType = CampaignTypeEmail
	}
	err := c.Validate()
	if err != nil {
		return err
	}
	// Fill in the details
	c.Id = 0
	c.UserId = uid
	c.CreatedDate = time.Now().UTC()
	c.CompletedDate = time.Time{}
	c.PersonalDataRemoved = nil
	c.Status = CampaignQueued
	if c.LaunchDate.IsZero() {
		c.LaunchDate = c.CreatedDate
	} else {
		c.LaunchDate = c.LaunchDate.UTC()
	}
	if !c.SendByDate.IsZero() {
		c.SendByDate = c.SendByDate.UTC()
	}
	if c.LaunchDate.Before(c.CreatedDate) || c.LaunchDate.Equal(c.CreatedDate) {
		c.Status = CampaignInProgress
	}
	// Check to make sure all the groups already exist
	// Also, later we'll need to know the total number of recipients (counting
	// duplicates is ok for now), so we'll do that here to save a loop.
	totalRecipients := 0
	for i, g := range c.Groups {
		c.Groups[i], err = GetGroupByName(g.Name, uid)
		if errors.Is(err, gorm.ErrRecordNotFound) {
			log.WithFields(logrus.Fields{
				"group": g.Name,
			}).Error("Group does not exist")
			return ErrGroupNotFound
		} else if err != nil {
			log.Error(err)
			return err
		}
		totalRecipients += len(c.Groups[i].Targets)
	}
	// Email campaigns need a template and a sending profile. SMS campaigns are
	// exported to CSV and sent manually, so we skip those lookups entirely.
	if c.CampaignType != CampaignTypeSMS {
		// Check to make sure the template exists
		t, err := GetTemplateByName(c.Template.Name, uid)
		if errors.Is(err, gorm.ErrRecordNotFound) {
			log.WithFields(logrus.Fields{
				"template": c.Template.Name,
			}).Error("Template does not exist")
			return ErrTemplateNotFound
		} else if err != nil {
			log.Error(err)
			return err
		}
		c.Template = t
		c.TemplateId = t.Id
	}
	// Check to make sure the page exists
	p, err := GetPageByName(c.Page.Name, uid)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		log.WithFields(logrus.Fields{
			"page": c.Page.Name,
		}).Error("Page does not exist")
		return ErrPageNotFound
	} else if err != nil {
		log.Error(err)
		return err
	}
	if err := p.checkReadKey(); err != nil {
		return err
	}
	c.Page = p
	c.PageId = p.Id
	if c.CampaignType != CampaignTypeSMS {
		// Check to make sure the sending profile exists
		s, err := GetSMTPByName(c.SMTP.Name, uid)
		if errors.Is(err, gorm.ErrRecordNotFound) {
			log.WithFields(logrus.Fields{
				"smtp": c.SMTP.Name,
			}).Error("Sending profile does not exist")
			return ErrSMTPNotFound
		} else if err != nil {
			log.Error(err)
			return err
		}
		if err := s.checkConnected(); err != nil {
			return err
		}
		c.SMTP = s
		c.SMTPId = s.Id
	}
	// Insert into the DB. Only the campaign row is written: Template, Page
	// and SMTP were looked up above and must never be written through
	// (GORM v2 would upsert belongs-to associations), and Results/Events are
	// inserted explicitly below.
	err = db.Omit(clause.Associations).Save(c).Error
	if err != nil {
		log.Error(err)
		return err
	}
	err = AddEvent(&Event{Message: "Campaign Created"}, c.Id)
	if err != nil {
		log.Error(err)
	}
	// Insert all the results
	resultMap := make(map[string]bool)
	recipientIndex := 0
	tx := db.Begin()
	for _, g := range c.Groups {
		// Insert a result for each target in the group
		for _, t := range g.Targets {
			// Remove duplicate results - we should only
			// send emails to unique email addresses.
			mailbox := strings.ToLower(t.Email)
			if _, ok := resultMap[mailbox]; ok {
				continue
			}
			resultMap[mailbox] = true
			sendDate := c.generateSendDate(recipientIndex, totalRecipients)
			sendNow := sendDate.Before(c.CreatedDate) || sendDate.Equal(c.CreatedDate)
			r, err := c.insertRecipient(tx, t, sendDate, c.CreatedDate, sendNow)
			if err != nil {
				log.WithFields(logrus.Fields{
					"email": t.Email,
				}).Errorf("error adding recipient: %v", err)
				tx.Rollback()
				return err
			}
			c.Results = append(c.Results, *r)
			recipientIndex++
		}
	}
	groups := make([]ConfigGroup, 0, len(c.Groups))
	for _, g := range c.Groups {
		groups = append(groups, ConfigGroup{Name: g.Name, NumTargets: len(g.Targets)})
	}
	err = saveRevision(tx, c.Id, c.UserId, RevisionLaunched, c.buildConfig(groups, len(c.Results)))
	if err != nil {
		log.Error(err)
		tx.Rollback()
		return err
	}
	return tx.Commit().Error
}

// DeleteCampaign deletes the specified campaign
func DeleteCampaign(id int64) error {
	defer cleanFile()
	return deleteCampaign(id)
}

func deleteCampaign(id int64) error {
	campaignChanges.Lock()
	defer campaignChanges.Unlock()
	log.WithFields(logrus.Fields{
		"campaign_id": id,
	}).Info("Deleting campaign")
	// First, so that the campaign can be deleted again if this fails
	err := deleteHostedAttachments(id)
	if err == nil {
		err = db.Transaction(func(tx *gorm.DB) error {
			c := Campaign{}
			if err := tx.Select("user_id").Where("id=?", id).Find(&c).Error; err != nil {
				return err
			}
			// All of them, because it isn't known which templates it had before
			if err := deleteTestEmails(tx, "user_id=?", c.UserId); err != nil {
				return err
			}
			for _, rows := range []interface{}{&Result{}, &Event{}, &MailLog{}, &CampaignRevision{}} {
				if err := tx.Where("campaign_id=?", id).Delete(rows).Error; err != nil {
					return err
				}
			}
			return tx.Delete(&Campaign{Id: id}).Error
		})
	}
	if err == nil {
		// An email may have been in the making. See hostAttachment.
		err = deleteHostedAttachments(id)
	}
	if err != nil {
		log.Error(err)
	}
	return err
}

// deleteHostedAttachments deletes the files made for the recipients of a
// campaign.
func deleteHostedAttachments(id int64) error {
	return os.RemoveAll(filepath.Join("static", "endpoint", "attachments", fmt.Sprintf("%d", id)))
}

// CompleteCampaign effectively "ends" a campaign.
// Any future emails clicked will return a simple "404" page.
func CompleteCampaign(id int64, uid int64) error {
	campaignChanges.Lock()
	defer campaignChanges.Unlock()
	log.WithFields(logrus.Fields{
		"campaign_id": id,
	}).Info("Marking campaign as complete")
	c, err := GetCampaign(id, uid)
	if err != nil {
		return err
	}
	// Delete any maillogs still set to be sent out, preventing future emails
	err = db.Where("campaign_id=?", id).Delete(&MailLog{}).Error
	if err != nil {
		log.Error(err)
		return err
	}
	// Don't overwrite original completed time
	if c.Status == CampaignComplete {
		return nil
	}
	// Mark the campaign as complete
	c.CompletedDate = time.Now().UTC()
	c.Status = CampaignComplete
	err = db.Model(&Campaign{}).Where("id=? and user_id=?", id, uid).
		UpdateColumns(map[string]interface{}{
			"completed_date": c.CompletedDate,
			"status":         c.Status,
		}).Error
	if err != nil {
		log.Error(err)
	}
	return err
}
