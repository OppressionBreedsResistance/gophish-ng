package models

import (
	"errors"
	"fmt"
	"strings"
	"time"

	log "github.com/OppressionBreedsResistance/gophish-ng/logger"
	"github.com/PuerkitoBio/goquery"
	"gorm.io/gorm"
)

// Page contains the fields used for a Page model
type Page struct {
	Id                 int64     `json:"id" gorm:"column:id;primaryKey"`
	UserId             int64     `json:"-" gorm:"column:user_id"`
	Name               string    `json:"name"`
	HTML               string    `json:"html" gorm:"column:html"`
	CaptureCredentials bool      `json:"capture_credentials" gorm:"column:capture_credentials"`
	CapturePasswords   bool      `json:"capture_passwords" gorm:"column:capture_passwords"`
	RedirectURL        string    `json:"redirect_url" gorm:"column:redirect_url"`
	ModifiedDate       time.Time `json:"modified_date"`
}

// ErrPageNameNotSpecified is thrown if the name of the landing page is blank.
var ErrPageNameNotSpecified = errors.New("Page Name not specified")

// keptName is the attribute with the name of a field that isn't captured.
const keptName = "data-name"

// parseHTML parses the page HTML on save to handle the
// capturing (or lack thereof!) of credentials and passwords
func (p *Page) parseHTML() error {
	d, err := goquery.NewDocumentFromReader(strings.NewReader(p.HTML))
	if err != nil {
		return err
	}
	forms := d.Find("form")
	// We always want the submitted events to be sent to our server, without
	// the contents of files
	forms.SetAttr("action", "").SetAttr("method", "post")
	d.Find("form, input, button").RemoveAttr("enctype").RemoveAttr("formenctype").RemoveAttr("formaction").RemoveAttr("formmethod")
	// Fields can be outside of the form they belong to
	const kinds = "input, textarea, select, button"
	fields := forms.Find(kinds).AddSelection(d.Find("[form]").Filter(kinds))
	passwords := 0
	fields.Each(func(_ int, field *goquery.Selection) {
		if t, _ := field.Attr("type"); strings.EqualFold(t, "password") {
			// Password fields get a name of our own, so that it is known later
			// what the data is.
			field.RemoveAttr("name")
			if p.CapturePasswords {
				passwords++
				name := "password"
				if passwords > 1 {
					name = fmt.Sprintf("password_%d", passwords)
				}
				field.SetAttr("name", name)
			}
			return
		}
		// What has no name isn't submitted. It is kept aside for when the user
		// decides to capture the data after all.
		from, to := "name", keptName
		if p.CaptureCredentials {
			from, to = keptName, "name"
		}
		if name, ok := field.Attr(from); ok {
			if _, taken := field.Attr("name"); !taken || from == "name" {
				field.SetAttr(to, name)
			}
			field.RemoveAttr(from)
		}
	})
	p.HTML, err = d.Html()
	return err
}

// Validate ensures that a page contains the appropriate details
func (p *Page) Validate() error {
	if p.Name == "" {
		return ErrPageNameNotSpecified
	}
	// If the user specifies to capture passwords,
	// we automatically capture credentials
	if p.CapturePasswords && !p.CaptureCredentials {
		p.CaptureCredentials = true
	}
	if err := ValidateTemplate(p.HTML); err != nil {
		return err
	}
	if err := ValidateTemplate(p.RedirectURL); err != nil {
		return err
	}
	return p.parseHTML()
}

// GetPages returns the pages owned by the given user.
func GetPages(uid int64) ([]Page, error) {
	ps := []Page{}
	err := db.Where("user_id=?", uid).Find(&ps).Error
	if err != nil {
		log.Error(err)
		return ps, err
	}
	return ps, err
}

// GetPage returns the page, if it exists, specified by the given id and user_id.
func GetPage(id int64, uid int64) (Page, error) {
	p := Page{}
	err := db.Where("user_id=? and id=?", uid, id).First(&p).Error
	if err != nil {
		log.Error(err)
	}
	return p, err
}

// GetPageByName returns the page, if it exists, specified by the given name and user_id.
func GetPageByName(n string, uid int64) (Page, error) {
	p := Page{}
	// Names are not unique in the database. GORM v1 Find scanned every
	// matching row into the struct, so the last row (highest id) won; Last
	// keeps that.
	err := db.Where("user_id=? and name=?", uid, n).Last(&p).Error
	if err != nil {
		log.Error(err)
	}
	return p, err
}

// PostPage creates a new page in the database.
func PostPage(p *Page) error {
	p.Id = 0
	return savePage(p)
}

// PutPage edits an existing Page in the database.
// Per the PUT Method RFC, it presumes all data for a page is provided.
func PutPage(p *Page) error {
	return savePage(p)
}

// checkReadKey makes sure that passwords can be encrypted if the page saves
// them.
func (p *Page) checkReadKey() error {
	if !p.CapturePasswords {
		return nil
	}
	_, err := LatestReadKey(p.UserId)
	return err
}

func savePage(p *Page) error {
	if err := p.Validate(); err != nil {
		return err
	}
	if err := p.checkReadKey(); err != nil {
		return err
	}
	err := db.Transaction(func(tx *gorm.DB) error {
		if err := checkName(tx, "pages", "Page", p.UserId, p.Id, p.Name); err != nil {
			return err
		}
		return tx.Save(p).Error
	})
	if err != nil {
		log.Error(err)
	}
	return err
}

// DeletePage deletes an existing page in the database.
// An error is returned if a page with the given user id and page id is not found.
func DeletePage(id int64, uid int64) error {
	if err := deleteTestEmails(db, "user_id=? and page_id=?", uid, id); err != nil {
		log.Error(err)
		return err
	}
	err := db.Where("user_id=?", uid).Delete(&Page{Id: id}).Error
	if err != nil {
		log.Error(err)
	}
	return err
}
