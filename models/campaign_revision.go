package models

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"time"

	log "github.com/OppressionBreedsResistance/gophish-ng/logger"
	"gorm.io/gorm"
)

// Actions recorded in a CampaignRevision.
const (
	RevisionLaunched = "launched"
	RevisionEdited   = "edited"
	RevisionResumed  = "resumed"
)

// CampaignConfig is a self-contained description of what a campaign sends and
// where it leads. Campaigns only reference their template, page and sending
// profile, which can be edited later; this keeps the values as they were.
//
// It never contains the SMTP password, attachment contents or ZIP passwords.
type CampaignConfig struct {
	Name           string          `json:"name"`
	CampaignType   string          `json:"campaign_type"`
	URL            string          `json:"url"`
	HostAttachment bool            `json:"host_attachment"`
	LaunchDate     time.Time       `json:"launch_date"`
	SendByDate     time.Time       `json:"send_by_date"`
	Groups         []ConfigGroup   `json:"groups"`
	Recipients     int             `json:"recipients"`
	Template       *ConfigTemplate `json:"template,omitempty"`
	Page           *ConfigPage     `json:"page,omitempty"`
	SMTP           *ConfigSMTP     `json:"smtp,omitempty"`
}

// ConfigGroup is a recipient group as it was when it was added.
type ConfigGroup struct {
	Name       string `json:"name"`
	NumTargets int    `json:"num_targets"`
}

// ConfigTemplate describes the email template.
type ConfigTemplate struct {
	Name           string             `json:"name"`
	EnvelopeSender string             `json:"envelope_sender"`
	Subject        string             `json:"subject"`
	Text           string             `json:"text"`
	HTML           string             `json:"html"`
	ModifiedDate   time.Time          `json:"modified_date"`
	Attachments    []ConfigAttachment `json:"attachments"`
}

// ConfigAttachment identifies an attachment without including its contents.
type ConfigAttachment struct {
	Name              string `json:"name"`
	Type              string `json:"type"`
	Size              int    `json:"size"`
	SHA256            string `json:"sha256"`
	PasswordProtected bool   `json:"password_protected"`
}

// ConfigPage describes the landing page.
type ConfigPage struct {
	Name               string    `json:"name"`
	HTML               string    `json:"html"`
	CaptureCredentials bool      `json:"capture_credentials"`
	CapturePasswords   bool      `json:"capture_passwords"`
	RedirectURL        string    `json:"redirect_url"`
	ModifiedDate       time.Time `json:"modified_date"`
}

// ConfigSMTP describes the sending profile.
type ConfigSMTP struct {
	Name             string    `json:"name"`
	Host             string    `json:"host"`
	Username         string    `json:"username"`
	FromAddress      string    `json:"from_address"`
	IgnoreCertErrors bool      `json:"ignore_cert_errors"`
	Headers          []Header  `json:"headers"`
	ModifiedDate     time.Time `json:"modified_date"`
}

// CampaignRevision is a stored CampaignConfig.
type CampaignRevision struct {
	Id          int64          `json:"id"`
	CampaignId  int64          `json:"-"`
	UserId      int64          `json:"-"`
	CreatedDate time.Time      `json:"created_date"`
	Action      string         `json:"action"`
	RawConfig   string         `json:"-" gorm:"column:config"`
	Config      CampaignConfig `json:"config" gorm:"-"`
}

// CampaignConfigHistory is the configuration in effect now, together with
// every stored revision, oldest first. Campaigns created before revisions
// existed have none.
type CampaignConfigHistory struct {
	Status    string             `json:"status"`
	Current   CampaignConfig     `json:"current"`
	Revisions []CampaignRevision `json:"revisions"`
	Queue     CampaignQueue      `json:"queue"`
}

// CampaignQueue tells which emails of a campaign can still be influenced.
type CampaignQueue struct {
	// Waiting emails are in the queue and will use the current configuration.
	Waiting int64 `json:"waiting"`
	// InFlight emails were already handed to the mailer.
	InFlight int64 `json:"in_flight"`
	// Unsent recipients have neither received the email nor are in the queue.
	Unsent int64 `json:"unsent"`
	// NotQueued lists the result IDs of the unsent recipients.
	NotQueued []string `json:"not_queued"`
	// Failed recipients got a permanent sending error.
	Failed int64 `json:"failed"`
	// Reached recipients have been sent the email.
	Reached int64 `json:"reached"`
}

// buildConfig describes a campaign whose template, page and sending profile
// are loaded.
func (c *Campaign) buildConfig(groups []ConfigGroup, recipients int) CampaignConfig {
	cc := CampaignConfig{
		Name:           c.Name,
		CampaignType:   c.CampaignType,
		URL:            c.URL,
		HostAttachment: c.HostAttachment,
		LaunchDate:     c.LaunchDate,
		SendByDate:     c.SendByDate,
		Groups:         groups,
		Recipients:     recipients,
		Page: &ConfigPage{
			Name:               c.Page.Name,
			HTML:               c.Page.HTML,
			CaptureCredentials: c.Page.CaptureCredentials,
			CapturePasswords:   c.Page.CapturePasswords,
			RedirectURL:        c.Page.RedirectURL,
			ModifiedDate:       c.Page.ModifiedDate,
		},
	}
	if cc.Groups == nil {
		cc.Groups = []ConfigGroup{}
	}
	if c.CampaignType == CampaignTypeSMS {
		return cc
	}
	cc.Template = &ConfigTemplate{
		Name:           c.Template.Name,
		EnvelopeSender: c.Template.EnvelopeSender,
		Subject:        c.Template.Subject,
		Text:           c.Template.Text,
		HTML:           c.Template.HTML,
		ModifiedDate:   c.Template.ModifiedDate,
		Attachments:    []ConfigAttachment{},
	}
	for _, a := range c.Template.Attachments {
		content, err := base64.StdEncoding.DecodeString(a.Content)
		if err != nil {
			content = []byte(a.Content)
		}
		sum := sha256.Sum256(content)
		cc.Template.Attachments = append(cc.Template.Attachments, ConfigAttachment{
			Name:              a.Name,
			Type:              a.Type,
			Size:              len(content),
			SHA256:            hex.EncodeToString(sum[:]),
			PasswordProtected: a.Password != "",
		})
	}
	cc.SMTP = &ConfigSMTP{
		Name:             c.SMTP.Name,
		Host:             c.SMTP.Host,
		Username:         c.SMTP.Username,
		FromAddress:      c.SMTP.FromAddress,
		IgnoreCertErrors: c.SMTP.IgnoreCertErrors,
		Headers:          append([]Header{}, c.SMTP.Headers...),
		ModifiedDate:     c.SMTP.ModifiedDate,
	}
	return cc
}

// saveRevision stores the configuration a campaign uses from now on.
func saveRevision(tx *gorm.DB, campaignID int64, uid int64, action string, cc CampaignConfig) error {
	raw, err := json.Marshal(cc)
	if err != nil {
		return err
	}
	return tx.Create(&CampaignRevision{
		CampaignId:  campaignID,
		UserId:      uid,
		CreatedDate: time.Now().UTC(),
		Action:      action,
		RawConfig:   string(raw),
	}).Error
}

// getRevisions returns the stored revisions of a campaign, oldest first.
func getRevisions(campaignID int64) ([]CampaignRevision, error) {
	rs := []CampaignRevision{}
	err := db.Where("campaign_id=?", campaignID).Order("id").Find(&rs).Error
	if err != nil {
		return rs, err
	}
	for i := range rs {
		if err := json.Unmarshal([]byte(rs[i].RawConfig), &rs[i].Config); err != nil {
			return rs, err
		}
	}
	return rs, nil
}

// lastGroups returns the groups recorded in the newest revision.
func lastGroups(rs []CampaignRevision) []ConfigGroup {
	if len(rs) == 0 {
		return []ConfigGroup{}
	}
	return rs[len(rs)-1].Config.Groups
}

// getCampaignQueue counts the recipients of a campaign by what can still
// happen to their email. Emails that are sent or added meanwhile would look
// like left out ones, so both tables are read in one transaction.
func getCampaignQueue(id int64) (CampaignQueue, error) {
	q := CampaignQueue{NotQueued: []string{}}
	ms, results := []MailLog{}, []Result{}
	err := db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Where("campaign_id=?", id).Find(&ms).Error; err != nil {
			return err
		}
		return tx.Select("id, r_id, status").Where("campaign_id=?", id).Find(&results).Error
	})
	if err != nil {
		return q, err
	}
	queued := make(map[string]bool, len(ms))
	for _, m := range ms {
		queued[m.RId] = true
		if m.Processing {
			q.InFlight++
		} else {
			q.Waiting++
		}
	}
	for _, r := range results {
		switch {
		case queued[r.RId]:
		case r.Status == Error:
			q.Failed++
		case isUnsent(r.Status):
			q.Unsent++
			q.NotQueued = append(q.NotQueued, r.RId)
		default:
			q.Reached++
		}
	}
	return q, nil
}

// isUnsent reports whether a result status means the email never went out
// and did not fail permanently either.
func isUnsent(status string) bool {
	return status == StatusScheduled || status == StatusRetry || status == StatusSending
}

// GetCampaignConfig returns the configuration history of a campaign.
func GetCampaignConfig(id int64, uid int64) (CampaignConfigHistory, error) {
	h := CampaignConfigHistory{}
	c, err := GetCampaign(id, uid)
	if err != nil {
		return h, err
	}
	h.Status = c.Status
	h.Revisions, err = getRevisions(id)
	if err != nil {
		log.Error(err)
		return h, err
	}
	h.Current = c.buildConfig(lastGroups(h.Revisions), len(c.Results))
	h.Queue, err = getCampaignQueue(id)
	return h, err
}
