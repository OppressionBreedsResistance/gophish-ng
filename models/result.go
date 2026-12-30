package models

import (
	"crypto/rand"
	"encoding/json"
	"errors"
	"math/big"
	"net"
	"slices"
	"time"

	"github.com/oschwald/maxminddb-golang"
	"gorm.io/gorm"
)

type mmCity struct {
	GeoPoint mmGeoPoint `maxminddb:"location"`
}

type mmGeoPoint struct {
	Latitude  float64 `maxminddb:"latitude"`
	Longitude float64 `maxminddb:"longitude"`
}

// Result contains the fields for a result object,
// which is a representation of a target in a campaign.
type Result struct {
	Id               int64     `json:"-"`
	CampaignId       int64     `json:"-"`
	UserId           int64     `json:"-"`
	RId              string    `json:"id"`
	Status           string    `json:"status" gorm:"not null"`
	IP               string    `json:"ip"`
	Latitude         float64   `json:"latitude"`
	Longitude        float64   `json:"longitude"`
	SendDate         time.Time `json:"send_date"`
	Reported         bool      `json:"reported" gorm:"not null"`
	AttachmentOpened bool      `json:"attachment_opened" gorm:"not null"`
	ModifiedDate     time.Time `json:"modified_date"`
	BaseRecipient
}

func (r *Result) createEvent(status string, details interface{}) (*Event, error) {
	e := &Event{Email: r.Email, Message: status}
	if details != nil {
		dj, err := json.Marshal(details)
		if err != nil {
			return nil, err
		}
		e.Details = string(dj)
	}
	if err := AddEvent(e, r.CampaignId); errors.Is(err, ErrPersonalDataRemoved) {
		return nil, err
	}
	return e, nil
}

// progress lists what a recipient can do, from the first step to the last.
var progress = []string{EventSent, EventOpened, EventClicked, EventDataSubmit}

// update writes the given columns and reads the result back. The mail server,
// the tracking image and the landing page change the same result at the same
// time, so writing the whole row would undo what the others have stored.
func (r *Result) update(columns map[string]interface{}) error {
	if err := db.Model(&Result{}).Where("id=?", r.Id).Updates(columns).Error; err != nil {
		return err
	}
	return r.reload()
}

func (r *Result) reload() error {
	stored := Result{}
	if err := db.Where("id=?", r.Id).First(&stored).Error; err != nil {
		return err
	}
	*r = stored
	return nil
}

// advance sets the status, unless the recipient got further already. A status
// that is not a step of the recipient, such as an error, never replaces one.
func (r *Result) advance(status string, at time.Time) error {
	query := db.Model(&Result{}).Where("id=?", r.Id)
	if further := progress[slices.Index(progress, status)+1:]; len(further) > 0 {
		query = query.Where("status not in ?", further)
	}
	return query.Updates(map[string]interface{}{"status": status, "modified_date": at}).Error
}

// HandleEmailSent updates a Result to indicate that the email has been
// successfully sent to the remote SMTP server
func (r *Result) HandleEmailSent() error {
	event, err := r.createEvent(EventSent, nil)
	if err != nil {
		return err
	}
	if err := r.advance(EventSent, event.Time); err != nil {
		return err
	}
	return r.update(map[string]interface{}{"send_date": event.Time})
}

// HandleEmailError updates a Result to indicate that there was an error when
// attempting to send the email to the remote SMTP server.
func (r *Result) HandleEmailError(err error) error {
	event, err := r.createEvent(EventSendingError, EventError{Error: err.Error()})
	if err != nil {
		return err
	}
	if err := r.advance(Error, event.Time); err != nil {
		return err
	}
	return r.update(map[string]interface{}{"modified_date": event.Time})
}

// HandleEmailCancelled returns a Result to the scheduled state when its email
// was not sent because the campaign was stopped. Nothing happened to the
// recipient, so no event is recorded.
func (r *Result) HandleEmailCancelled() error {
	return db.Model(&Result{}).Where("id=? and status in ?", r.Id, []string{StatusSending, StatusRetry}).
		Update("status", StatusScheduled).Error
}

// HandleEmailBackoff updates a Result to indicate that the email received a
// temporary error and needs to be retried
func (r *Result) HandleEmailBackoff(err error, sendDate time.Time) error {
	event, err := r.createEvent(EventSendingError, EventError{Error: err.Error()})
	if err != nil {
		return err
	}
	if err := r.advance(StatusRetry, event.Time); err != nil {
		return err
	}
	return r.update(map[string]interface{}{"send_date": sendDate})
}

// HandleEmailOpened updates a Result in the case where the recipient opened the
// email.
func (r *Result) HandleEmailOpened(details EventDetails) error {
	return r.handleStep(EventOpened, details)
}

// HandleClickedLink updates a Result in the case where the recipient clicked
// the link in an email.
func (r *Result) HandleClickedLink(details EventDetails) error {
	return r.handleStep(EventClicked, details)
}

// HandleFormSubmit updates a Result in the case where the recipient submitted
// credentials to the form on a Landing Page.
func (r *Result) HandleFormSubmit(details EventDetails) error {
	return r.handleStep(EventDataSubmit, details)
}

func (r *Result) handleStep(step string, details EventDetails) error {
	event, err := r.createVisit(step, details)
	if err != nil {
		return err
	}
	if err := r.advance(step, event.Time); err != nil {
		return err
	}
	return r.reload()
}

// HandleEmailReport updates a Result in the case where they report a simulated
// phishing email using the HTTP handler.
func (r *Result) HandleEmailReport(details EventDetails) error {
	event, err := r.createVisit(EventReported, details)
	if err != nil {
		return err
	}
	return r.update(map[string]interface{}{"reported": true, "modified_date": event.Time})
}

// HandleAttachmentOpened updates a Result in the case where the recipient
// executes the tracked attachment payload.
// If the email was not yet tracked as opened, it is inferred that the email
// was opened (since the recipient had to open it to access the attachment).
func (r *Result) HandleAttachmentOpened(details EventDetails) error {
	inferred := db.Model(&Result{}).Where("id=? and status=?", r.Id, EventSent).Update("status", EventOpened)
	if inferred.Error != nil {
		return inferred.Error
	}
	if inferred.RowsAffected > 0 {
		if _, err := r.createVisit(EventOpened, details); err != nil {
			return err
		}
	}
	event, err := r.createVisit(EventAttachment, details)
	if err != nil {
		return err
	}
	return r.update(map[string]interface{}{"attachment_opened": true, "modified_date": event.Time})
}

// UpdateGeo updates the latitude and longitude of the result in
// the database given an IP address
func (r *Result) UpdateGeo(addr string) error {
	// Open a connection to the maxmind db
	mmdb, err := maxminddb.Open("static/db/geolite2-city.mmdb")
	if err != nil {
		return err
	}
	defer mmdb.Close()
	ip := net.ParseIP(addr)
	var city mmCity
	// Get the record
	err = mmdb.Lookup(ip, &city)
	if err != nil {
		return err
	}
	// Update the database with the record information
	return r.update(map[string]interface{}{
		"ip":        addr,
		"latitude":  city.GeoPoint.Latitude,
		"longitude": city.GeoPoint.Longitude,
	})
}

func generateResultId() (string, error) {
	const alphaNum = "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789"
	k := make([]byte, 7)
	for i := range k {
		idx, err := rand.Int(rand.Reader, big.NewInt(int64(len(alphaNum))))
		if err != nil {
			return "", err
		}
		k[i] = alphaNum[idx.Int64()]
	}
	return string(k), nil
}

// GenerateId generates a unique key to represent the result
// in the database
func (r *Result) GenerateId(tx *gorm.DB) error {
	// Keep trying until we generate a unique key (shouldn't take more than one or two iterations)
	for {
		rid, err := generateResultId()
		if err != nil {
			return err
		}
		r.RId = rid
		err = tx.Table("results").Where("r_id=?", r.RId).First(&Result{}).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			break
		}
	}
	return nil
}

// GetResult returns the Result object from the database
// given the ResultId
func GetResult(rid string) (Result, error) {
	r := Result{}
	err := db.Where("r_id=?", rid).First(&r).Error
	return r, err
}
