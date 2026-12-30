package models

import (
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"math"
	"math/big"
	"net/mail"
	"os"
	"path/filepath"
	"strings"
	"time"

	log "github.com/OppressionBreedsResistance/gophish-ng/logger"
	"github.com/OppressionBreedsResistance/gophish-ng/mailer"
	"github.com/gophish/gomail"
	"gorm.io/gorm"
)

// MaxSendAttempts set to 8 since we exponentially backoff after each failed send
// attempt. This will give us a maximum send delay of 256 minutes, or about 4.2 hours.
var MaxSendAttempts = 8

// ErrMaxSendAttempts is thrown when the maximum number of sending attempts for a given
// MailLog is exceeded.
var ErrMaxSendAttempts = errors.New("max send attempts exceeded")

// ErrMailLogCancelled is returned when an email is about to be sent, but its
// maillog is gone because the campaign was completed or deleted meanwhile.
var ErrMailLogCancelled = errors.New("email cancelled: the campaign was stopped")

// Attachments with these file extensions have inline disposition
var embeddedFileExtensions = []string{".jpg", ".jpeg", ".png", ".gif"}

// MailLog is a struct that holds information about an email that is to be
// sent out.
type MailLog struct {
	Id          int64     `json:"-"`
	UserId      int64     `json:"-"`
	CampaignId  int64     `json:"campaign_id"`
	RId         string    `json:"id"`
	SendDate    time.Time `json:"send_date"`
	SendAttempt int       `json:"send_attempt"`
	Processing  bool      `json:"-"`

	cachedCampaign *Campaign
}

// GenerateMailLog creates a new maillog for the given campaign and
// result. It sets the initial send date to match the campaign's launch date.
func GenerateMailLog(c *Campaign, r *Result, sendDate time.Time) error {
	m := &MailLog{
		UserId:     c.UserId,
		CampaignId: c.Id,
		RId:        r.RId,
		SendDate:   sendDate,
	}
	return db.Save(m).Error
}

// Backoff sets the MailLog SendDate to be the next entry in an exponential
// backoff. ErrMaxRetriesExceeded is thrown if this maillog has been retried
// too many times. Backoff also unlocks the maillog so that it can be processed
// again in the future.
func (m *MailLog) Backoff(reason error) error {
	defer setInTransit(m.RId, false)
	r, err := GetResult(m.RId)
	if err != nil {
		return err
	}
	if m.SendAttempt == MaxSendAttempts {
		if err := r.HandleEmailError(ErrMaxSendAttempts); err != nil {
			return err
		}
		if err := db.Delete(m).Error; err != nil {
			return err
		}
		return ErrMaxSendAttempts
	}
	// Add an error, since we had to backoff because of a
	// temporary error of some sort during the SMTP transaction
	m.SendAttempt++
	backoffDuration := math.Pow(2, float64(m.SendAttempt))
	m.SendDate = m.SendDate.Add(time.Minute * time.Duration(backoffDuration))
	exists, err := m.update(map[string]interface{}{
		"send_attempt": m.SendAttempt,
		"send_date":    m.SendDate,
	})
	if err != nil {
		return err
	}
	if !exists {
		return r.HandleEmailCancelled()
	}
	err = r.HandleEmailBackoff(reason, m.SendDate)
	if err != nil {
		return err
	}
	err = m.Unlock()
	return err
}

// update writes the given columns of an existing maillog and reports whether
// the row still exists. It never inserts: completing a campaign deletes its
// maillogs, and Save would bring a deleted one back and send it later.
func (m *MailLog) update(columns map[string]interface{}) (bool, error) {
	err := db.Model(&MailLog{}).Where("id=?", m.Id).Updates(columns).Error
	if err != nil {
		return false, err
	}
	return m.exists()
}

// exists reports whether the maillog is still in the database.
func (m *MailLog) exists() (bool, error) {
	var n int64
	err := db.Model(&MailLog{}).Where("id=?", m.Id).Count(&n).Error
	return n > 0, err
}

// Unlock removes the processing flag so the maillog can be processed again
func (m *MailLog) Unlock() error {
	m.Processing = false
	_, err := m.update(map[string]interface{}{"processing": false})
	return err
}

// Lock sets the processing flag so that other processes cannot modify the maillog
func (m *MailLog) Lock() error {
	m.Processing = true
	_, err := m.update(map[string]interface{}{"processing": true})
	return err
}

// Error sets the error status on the models.Result that the
// maillog refers to. Since MailLog errors are permanent,
// this action also deletes the maillog.
func (m *MailLog) Error(e error) error {
	defer setInTransit(m.RId, false)
	r, err := GetResult(m.RId)
	if err != nil {
		log.Warn(err)
		return err
	}
	if errors.Is(e, ErrMailLogCancelled) {
		return r.HandleEmailCancelled()
	}
	err = r.HandleEmailError(e)
	if err != nil {
		log.Warn(err)
		return err
	}
	err = db.Delete(m).Error
	return err
}

// Success deletes the maillog from the database and updates the underlying
// campaign result.
func (m *MailLog) Success() error {
	defer setInTransit(m.RId, false)
	r, err := GetResult(m.RId)
	if err != nil {
		return err
	}
	err = r.HandleEmailSent()
	if err != nil {
		return err
	}
	err = db.Delete(m).Error
	return err
}

// GetDialer returns a dialer based on the maillog campaign's SMTP configuration
func (m *MailLog) GetDialer() (mailer.Dialer, error) {
	c, err := m.campaign()
	if err != nil {
		return nil, err
	}
	return c.SMTP.GetDialer()
}

// campaign returns the campaign with its template and sending profile, as they
// were when the mailer was given the email if it was cached then.
func (m *MailLog) campaign() (*Campaign, error) {
	if m.cachedCampaign != nil {
		return m.cachedCampaign, nil
	}
	c, err := GetCampaignMailContext(m.CampaignId, m.UserId)
	if err != nil {
		return nil, err
	}
	return &c, nil
}

// CacheCampaign allows bulk-mail workers to cache the otherwise expensive
// campaign lookup operation by providing a pointer to the campaign here.
func (m *MailLog) CacheCampaign(campaign *Campaign) error {
	if campaign.Id != m.CampaignId {
		return fmt.Errorf("incorrect campaign provided for caching. expected %d got %d", m.CampaignId, campaign.Id)
	}
	m.cachedCampaign = campaign
	return nil
}

// GetSmtpFrom returns the envelope sender. It belongs to the same sending
// profile as the server GetDialer connects to.
func (m *MailLog) GetSmtpFrom() (string, error) {
	c, err := m.campaign()
	if err != nil {
		return "", err
	}
	f, err := mail.ParseAddress(c.SMTP.FromAddress)
	if err != nil {
		return "", err
	}
	return f.Address, nil
}

// Generate fills in the details of a gomail.Message instance with
// the correct headers and body from the campaign and recipient listed in
// the maillog. We accept the gomail.Message as an argument so that the caller
// can choose to re-use the message across recipients.
func (m *MailLog) Generate(msg *gomail.Message) error {
	// From here until Success, Error or Backoff nobody can tell whether the
	// email is delivered. This is noted before looking for the maillog, so
	// that a campaign completed in between is stopped by one of the two.
	setInTransit(m.RId, true)
	// The mailer may have been holding this email in memory for a while.
	exists, err := m.exists()
	if err != nil {
		return err
	}
	if !exists {
		return ErrMailLogCancelled
	}
	r, err := GetResult(m.RId)
	if err != nil {
		return err
	}
	c, err := m.campaign()
	if err != nil {
		return err
	}

	f, err := mail.ParseAddress(c.Template.EnvelopeSender)
	if err != nil {
		f, err = mail.ParseAddress(c.SMTP.FromAddress)
		if err != nil {
			return err
		}
	}
	msg.SetAddressHeader("From", f.Address, f.Name)

	ptx, err := NewPhishingTemplateContext(c, r.BaseRecipient, r.RId)
	if err != nil {
		return err
	}

	// Add the transparency header
	if conf.ContactAddress != "" {
		msg.SetHeader("X-Contact", conf.ContactAddress)
	}

	// Add Message-Id header as described in RFC 2822.
	messageID, err := generateMessageID(f.Address)
	if err != nil {
		return err
	}
	msg.SetHeader("Message-Id", messageID)

	// Parse the customHeader templates
	for _, header := range c.SMTP.Headers {
		key, err := ExecuteTemplate(header.Key, ptx)
		if err != nil {
			log.Warn(err)
		}

		value, err := ExecuteTemplate(header.Value, ptx)
		if err != nil {
			log.Warn(err)
		}

		// Add our header immediately
		msg.SetHeader(key, value)
	}

	// Parse remaining templates
	subject, err := ExecuteTemplate(c.Template.Subject, ptx)

	if err != nil {
		log.Warn(err)
	}
	// don't set Subject header if the subject is empty
	if subject != "" {
		msg.SetHeader("Subject", subject)
	}

	msg.SetHeader("To", r.FormatAddress())
	if c.Template.Text != "" {
		text, err := ExecuteTemplate(c.Template.Text, ptx)
		if err != nil {
			log.Warn(err)
		}
		msg.SetBody("text/plain", text)
	}
	if c.Template.HTML != "" {
		html, err := ExecuteTemplate(c.Template.HTML, ptx)
		if err != nil {
			log.Warn(err)
		}
		if c.Template.Text == "" {
			msg.SetBody("text/html", html)
		} else {
			msg.AddAlternative("text/html", html)
		}
	}
	// Attach the files (or host them if host_attachment is enabled)
	if c.HostAttachment && len(c.Template.Attachments) > 0 {
		if err := m.hostAttachment(c.Template.Attachments[0], ptx); err != nil {
			return err
		}
	} else {
		for _, a := range c.Template.Attachments {
			addAttachment(msg, a, ptx)
		}
	}

	// Embed QR code inline only if the template actually uses {{.QR}}.
	// The QR image is generated for every recipient, so without this check
	// every email carries an unreferenced inline PNG, which many mail clients
	// display as a stray attachment.
	if ptx.QRName != "" && (strings.Contains(c.Template.HTML, ".QR") || strings.Contains(c.Template.Text, ".QR")) {
		qrAttachment := Attachment{
			Name:        ptx.QRName,
			Content:     ptx.QRBase64,
			Type:        "image/png",
			vanillaFile: true,
		}
		addAttachment(msg, qrAttachment, ptx)
	}

	return nil
}

// GetQueuedMailLogs returns the mail logs that are queued up for the given minute.
func GetQueuedMailLogs(t time.Time) ([]*MailLog, error) {
	ms := []*MailLog{}
	err := db.Where("send_date <= ? AND processing = ?", t, false).
		Find(&ms).Error
	if err != nil {
		log.Warn(err)
	}
	return ms, err
}

// GetMailLogsByCampaign returns all of the mail logs for a given campaign.
func GetMailLogsByCampaign(cid int64) ([]*MailLog, error) {
	ms := []*MailLog{}
	err := db.Where("campaign_id = ?", cid).Find(&ms).Error
	return ms, err
}

// LockMailLogs locks or unlocks a slice of maillogs for processing.
func LockMailLogs(ms []*MailLog, lock bool) error {
	tx := db.Begin()
	for i := range ms {
		ms[i].Processing = lock
		err := tx.Model(&MailLog{}).Where("id=?", ms[i].Id).Update("processing", lock).Error
		if err != nil {
			tx.Rollback()
			return err
		}
	}
	tx.Commit()
	return nil
}

// UnlockAllMailLogs removes the processing lock for all maillogs
// in the database. This is intended to be called when Gophish is started
// so that any previously locked maillogs can resume processing.
func UnlockAllMailLogs() error {
	// Intentionally table-wide: GORM v2 refuses an UPDATE without a WHERE
	// clause unless the session allows it explicitly.
	return db.Session(&gorm.Session{AllowGlobalUpdate: true}).
		Model(&MailLog{}).Update("processing", false).Error
}

var maxBigInt = big.NewInt(math.MaxInt64)

// generateMessageID generates and returns a string suitable for an RFC 2822
// compliant Message-ID, e.g.:
// <1444789264909237300.3464.1819418242800517193@DESKTOP01>
//
// The following parameters are used to generate a Message-ID:
// - The nanoseconds since Epoch
// - The calling PID
// - A cryptographically random int64
// - The domain of the sender, since the hostname would reveal the server
func generateMessageID(from string) (string, error) {
	t := time.Now().UnixNano()
	pid := os.Getpid()
	rint, err := rand.Int(rand.Reader, maxBigInt)
	if err != nil {
		return "", err
	}
	msgid := fmt.Sprintf("<%d.%d.%d@%s>", t, pid, rint, from[strings.LastIndex(from, "@")+1:])
	return msgid, nil
}

// Check if an attachment should have inline disposition based on
// its file extension.
func shouldEmbedAttachment(name string) bool {
	ext := filepath.Ext(name)
	for _, v := range embeddedFileExtensions {
		if strings.EqualFold(ext, v) {
			return true
		}
	}
	return false
}

// hostAttachment writes the attachment for the recipient of the email. If the
// campaign was deleted or completed meanwhile, the file is deleted again:
// whoever deletes the campaign may already have been past its files.
func (m *MailLog) hostAttachment(a Attachment, ptx PhishingTemplateContext) error {
	if err := writeHostedAttachment(m.CampaignId, m.RId, a, ptx); err != nil {
		log.Warnf("error writing hosted attachment for rid %s: %v", m.RId, err)
	}
	exists, err := m.exists()
	if err != nil || exists {
		return err
	}
	dir := filepath.Join("static", "endpoint", "attachments", fmt.Sprintf("%d", m.CampaignId))
	if err := os.RemoveAll(filepath.Join(dir, m.RId)); err != nil {
		log.Error(err)
	}
	// Only goes if nobody else has a file there
	_ = os.Remove(dir)
	return ErrMailLogCancelled
}

// writeHostedAttachment writes an attachment to disk under
// static/endpoint/attachments/<campaignId>/<rid>/<filename>.
// The phishing URL ({{.URL}}) will redirect to this file via PhishHandler.
func writeHostedAttachment(campaignId int64, rid string, a Attachment, ptx PhishingTemplateContext) error {
	// Sanitize filename to prevent path traversal
	safeFilename := filepath.Base(a.Name)
	dir := filepath.Join("static", "endpoint", "attachments", fmt.Sprintf("%d", campaignId), rid)
	if err := os.MkdirAll(dir, 0755); err != nil {
		return err
	}
	reader, err := a.ApplyTemplate(ptx)
	if err != nil {
		return err
	}
	filePath := filepath.Join(dir, safeFilename)
	f, err := os.Create(filePath)
	if err != nil {
		return err
	}
	defer f.Close()
	_, err = io.Copy(f, reader)
	return err
}

// Add an attachment to a gomail message, with the Content-Disposition
// header set to inline or attachment depending on its file extension.
func addAttachment(msg *gomail.Message, a Attachment, ptx PhishingTemplateContext) {
	copyFunc := gomail.SetCopyFunc(func(c Attachment) func(w io.Writer) error {
		return func(w io.Writer) error {
			reader, err := a.ApplyTemplate(ptx)
			if err != nil {
				return err
			}
			_, err = io.Copy(w, reader)
			return err
		}
	}(a))
	if shouldEmbedAttachment(a.Name) {
		msg.Embed(a.Name, copyFunc)
	} else {
		msg.Attach(a.Name, copyFunc)
	}
}
