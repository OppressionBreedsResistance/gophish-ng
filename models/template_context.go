package models

import (
	"bytes"
	"errors"
	"fmt"
	"net/mail"
	"net/url"
	"path"
	"text/template"
)

// TemplateContext is an interface that allows both campaigns and email
// requests to have a PhishingTemplateContext generated for them.
type TemplateContext interface {
	getFromAddress() string
	getBaseURL() string
}

// PhishingTemplateContext is the context that is sent to any template, such
// as the email or landing page content.
type PhishingTemplateContext struct {
	From        string
	URL         string
	Tracker     string
	TrackingURL string
	RId         string
	BaseURL     string
	Attachment  string // Per-recipient URL a payload beacons to, recording a "Clicked Attachment" event
	QR          string // HTML <img> tag referencing the QR code via CID
	QRName      string // filename used for CID embedding
	QRBase64    string // base64-encoded PNG of the QR code
	BaseRecipient
}

// NewPhishingTemplateContext returns a populated PhishingTemplateContext,
// parsing the correct fields from the provided TemplateContext and recipient.
func NewPhishingTemplateContext(ctx TemplateContext, r BaseRecipient, rid string) (PhishingTemplateContext, error) {
	// SMS campaigns have no sending profile and therefore no From address;
	// {{.From}} is then empty. A From address that is set must be valid.
	fn := ""
	if from := ctx.getFromAddress(); from != "" {
		f, err := mail.ParseAddress(from)
		if err != nil {
			return PhishingTemplateContext{}, err
		}
		fn = f.Name
		if fn == "" {
			fn = f.Address
		}
	}
	phishURL, templateURL, err := phishingURL(ctx.getBaseURL(), r, rid)
	if err != nil {
		return PhishingTemplateContext{}, err
	}
	q := phishURL.Query()

	// For the base URL, we'll reset the the path and the query
	// This will create a URL in the form of http://example.com
	baseURL, err := url.Parse(templateURL)
	if err != nil {
		return PhishingTemplateContext{}, err
	}
	baseURL.Path = ""
	baseURL.RawQuery = ""

	trackingURL, _ := url.Parse(templateURL)
	trackingURL.Path = path.Join(trackingURL.Path, "/track")
	trackingURL.RawQuery = q.Encode()

	// The attachment tracking handler is registered at the root of the phishing
	// server, so this is built from the base URL rather than from the campaign
	// URL's path - it resolves to {{.BaseURL}}/attachment?keyname={{.RId}}
	attachmentURL, _ := url.Parse(baseURL.String())
	attachmentURL.Path = "/attachment"
	attachmentURL.RawQuery = q.Encode()

	ptx := PhishingTemplateContext{
		BaseRecipient: r,
		BaseURL:       baseURL.String(),
		URL:           phishURL.String(),
		TrackingURL:   trackingURL.String(),
		Attachment:    attachmentURL.String(),
		Tracker:       "<img alt='' style='display: none' src='" + trackingURL.String() + "'/>",
		From:          fn,
		RId:           rid,
	}

	if qrBase64, qrName, err := generateQRCode(phishURL.String(), rid); err == nil {
		ptx.QRBase64 = qrBase64
		ptx.QRName = qrName
		ptx.QR = `<img src="cid:` + qrName + `">`
	}

	return ptx, nil
}

// phishingURL fills in the URL of a campaign for a recipient. It returns it
// with and without the parameter that identifies them.
func phishingURL(base string, r BaseRecipient, rid string) (*url.URL, string, error) {
	plain, err := ExecuteTemplate(base, r)
	if err != nil {
		return nil, "", err
	}
	u, err := url.Parse(plain)
	if err != nil {
		return nil, "", err
	}
	q := u.Query()
	q.Set(RecipientParameter, rid)
	u.RawQuery = q.Encode()
	return u, plain, nil
}

// PhishingURL returns the link for one recipient of the campaign.
func (c *Campaign) PhishingURL(r Result) (string, error) {
	u, _, err := phishingURL(c.URL, r.BaseRecipient, r.RId)
	if err != nil {
		return "", err
	}
	return u.String(), nil
}

// ErrInvalidCampaignURL is returned for a URL that a browser couldn't open.
var ErrInvalidCampaignURL = errors.New("The URL must be a complete address that starts with https:// or http://") //nolint:staticcheck // shown to the user as it is

// validateCampaignURL makes sure that links can be built from the URL. It may
// use the variables of a recipient, but not those of an email.
func validateCampaignURL(base string) error {
	r := BaseRecipient{Email: "foo@bar.com", FirstName: "Foo", LastName: "Bar", Position: "Test", Phone: "123456789"}
	if _, err := ExecuteTemplate(base, r); err != nil {
		return fmt.Errorf("The URL can't be used: %w", err) //nolint:staticcheck // shown to the user as it is
	}
	u, _, err := phishingURL(base, r, "123456")
	if err != nil || u.Host == "" || (u.Scheme != "https" && u.Scheme != "http") {
		return ErrInvalidCampaignURL
	}
	return nil
}

// ExecuteTemplate creates a templated string based on the provided
// template body and data.
func ExecuteTemplate(text string, data interface{}) (string, error) {
	buff := bytes.Buffer{}
	tmpl, err := template.New("template").Parse(text)
	if err != nil {
		return buff.String(), err
	}
	err = tmpl.Execute(&buff, data)
	return buff.String(), err
}

// ValidationContext is used for validating templates and pages
type ValidationContext struct {
	FromAddress string
	BaseURL     string
}

func (vc ValidationContext) getFromAddress() string {
	return vc.FromAddress
}

func (vc ValidationContext) getBaseURL() string {
	return vc.BaseURL
}

// ValidateTemplate ensures that the provided text in the page or template
// uses the supported template variables correctly.
func ValidateTemplate(text string) error {
	vc := ValidationContext{
		FromAddress: "foo@bar.com",
		BaseURL:     "http://example.com",
	}
	td := Result{
		BaseRecipient: BaseRecipient{
			Email:     "foo@bar.com",
			FirstName: "Foo",
			LastName:  "Bar",
			Position:  "Test",
		},
		RId: "123456",
	}
	ptx, err := NewPhishingTemplateContext(vc, td.BaseRecipient, td.RId)
	if err != nil {
		return err
	}
	_, err = ExecuteTemplate(text, ptx)
	if err != nil {
		return err
	}
	return nil
}
