package models

import (
	"crypto/rand"
	"encoding/json"
	"errors"
	"net/url"
	"regexp"
	"slices"
	"strings"

	log "github.com/OppressionBreedsResistance/gophish-ng/logger"
	"github.com/PuerkitoBio/goquery"
)

var (
	// passwordName matches the names of fields that hold a password.
	passwordName = regexp.MustCompile(`(?i)passw|passphrase|pass([^a-z]|$)|pwd|hasło|haslo([^a-z]|$)`)
	// secretName also matches those that may hold something of the kind.
	secretName = regexp.MustCompile(`(?i)pass|pwd|has[lł]o|secret|token|otp|cvv|cvc|(^|[^a-z])pin([^a-z]|$)`)
	// addedToLinks are the parameters that mail and advertising services add.
	addedToLinks = regexp.MustCompile(`^(utm_[a-z]+|fbclid|gclid|msclkid|mc_cid|mc_eid)$`)
	// usualName is what a script would call a field.
	usualName = regexp.MustCompile(`^[\w.:\[\]-]{1,64}$`)
)

// ownFields are the ones this server adds to a submission.
var ownFields = []string{RecipientParameter, "rid", "__original_url"}

// visitedPage is what decides about the data of a visit.
type visitedPage struct {
	HTML             string `gorm:"column:html"`
	CapturePasswords bool
	URL              string `gorm:"column:url"`
	UserId           int64

	fields map[string]*pageField
}

// pageField is what the landing page tells about the fields with one name.
type pageField struct {
	password, typed bool
	// hidden are the values of hidden fields.
	hidden []string
}

// protect takes the passwords out of the details of a visit. If the landing
// page saves them, they are kept encrypted. Whatever goes wrong, they are lost
// and not stored as they are.
func (r *Result) protect(details *EventDetails) {
	p := visitedPage{}
	payload, secret := url.Values{}, url.Values{}
	for name, values := range details.Payload {
		if slices.Contains(ownFields, name) {
			payload[name] = values
		} else {
			secret[name] = values
		}
	}
	if len(secret) == 0 {
		return
	}
	err := db.Table("campaigns").Joins("left join pages on pages.id=campaigns.page_id and pages.user_id=campaigns.user_id").
		Select("pages.html, coalesce(pages.capture_passwords, ?) as capture_passwords, campaigns.url, campaigns.user_id", false).
		Where("campaigns.id=?", r.CampaignId).Take(&p).Error
	if err != nil {
		log.Error(err)
	} else {
		p.readFields()
		for name, values := range secret {
			if !p.mayBePassword(name, values) {
				payload[name] = values
				delete(secret, name)
			}
		}
	}
	if len(secret) == 0 {
		return
	}
	details.Payload = payload
	details.Sealed = p.seal(r, secret)
}

// seal encrypts the fields. If that isn't wanted or possible, it only tells
// that there were some.
func (p *visitedPage) seal(r *Result, secret url.Values) *Sealed {
	s := &Sealed{Id: rand.Text()}
	if p.CapturePasswords {
		key, err := LatestReadKey(p.UserId)
		if err == nil {
			var sealed *Sealed
			if sealed, err = key.seal(r.CampaignId, r.Email, secret); err == nil {
				s = sealed
			}
		}
		if err != nil {
			log.Errorf("a password submitted in campaign %d is not saved: %v", r.CampaignId, err)
		}
	}
	s.Fields = []string{}
	for name := range secret {
		if p.fields[name] != nil {
			s.Fields = append(s.Fields, name)
		} else {
			s.Others++
		}
	}
	slices.Sort(s.Fields)
	return s
}

// readFields finds out what the landing page tells about its fields.
func (p *visitedPage) readFields() {
	p.fields = map[string]*pageField{}
	field := func(name string) *pageField {
		if p.fields[name] == nil {
			p.fields[name] = &pageField{}
		}
		return p.fields[name]
	}
	if link, err := url.Parse(p.URL); err == nil {
		for name, values := range link.Query() {
			field(name).hidden = values
		}
	}
	d, err := goquery.NewDocumentFromReader(strings.NewReader(p.HTML))
	if err != nil {
		log.Error(err)
		return
	}
	d.Find("input[name], textarea[name], select[name], button[name]").Each(func(_ int, s *goquery.Selection) {
		f := field(s.AttrOr("name", ""))
		switch strings.ToLower(s.AttrOr("type", "")) {
		case "password":
			f.password = true
		case "hidden":
			f.hidden = append(f.hidden, s.AttrOr("value", ""))
		default:
			f.typed = true
		}
	})
}

// mayBePassword reports whether a field could hold a password. Only those that
// are known not to are stored as they are.
func (p *visitedPage) mayBePassword(name string, values []string) bool {
	f := p.fields[name]
	if f != nil && f.password {
		return true
	}
	if f != nil && f.contains(values) {
		return false
	}
	if p.CapturePasswords && secretName.MatchString(name) || passwordName.MatchString(name) {
		return true
	}
	if f != nil {
		// Scripts of login pages like to put the password into a hidden field
		return !f.typed
	}
	if addedToLinks.MatchString(name) {
		return false
	}
	// The page doesn't have this field. If it saves passwords, this may be one.
	// If not, scripts can add fields, but not such that what was typed is the
	// name of the field.
	return p.CapturePasswords || !usualName.MatchString(name) || strings.Join(values, "") == ""
}

// contains reports whether the values are the ones the page itself has in a
// hidden field.
func (f *pageField) contains(values []string) bool {
	if len(f.hidden) == 0 || f.typed {
		return false
	}
	for _, value := range values {
		if !slices.ContainsFunc(f.hidden, func(h string) bool { return h == value || strings.Contains(h, "{{") }) {
			return false
		}
	}
	return true
}

// OpenedPasswords are the passwords submitted in a campaign.
type OpenedPasswords struct {
	// Passwords has the fields of each submission, by the id of its Sealed.
	Passwords map[string]url.Values `json:"passwords"`
	// Locked counts the submissions that need another read code.
	Locked int `json:"locked"`
}

// OpenPasswords decrypts the passwords submitted in a campaign of the user.
func OpenPasswords(campaignID, uid int64, code string) (OpenedPasswords, error) {
	opened := OpenedPasswords{Passwords: map[string]url.Values{}}
	if err := db.Select("id").Where("id=? and user_id=?", campaignID, uid).First(&Campaign{}).Error; err != nil {
		return opened, err
	}
	key, err := privateKey(code)
	if err != nil {
		return opened, err
	}
	events := []Event{}
	if err := db.Where("campaign_id=? and details like ?", campaignID, `%"sealed":%`).Find(&events).Error; err != nil {
		return opened, err
	}
	for _, e := range events {
		d := EventDetails{}
		if err := json.Unmarshal([]byte(e.Details), &d); err != nil {
			log.Error(err)
			continue
		}
		if d.Sealed == nil || d.Sealed.Key == "" {
			continue
		}
		values, err := openWith(key, campaignID, e.Email, d.Sealed)
		if err != nil {
			if !errors.Is(err, ErrReadCode) {
				log.Errorf("the passwords of event %d can't be decrypted: %v", e.Id, err)
			}
			opened.Locked++
			continue
		}
		opened.Passwords[d.Sealed.Id] = values
	}
	if len(opened.Passwords) > 0 {
		return opened, nil
	}
	// The code may still be a right one, for passwords of other campaigns
	return opened, isReadKey(uid, key)
}
