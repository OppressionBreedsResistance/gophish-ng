package models

import (
	"net/mail"
	"strings"
)

// PreviewRequest holds template sources to render for one recipient without
// sending or storing anything.
type PreviewRequest struct {
	Subject        string `json:"subject"`
	Text           string `json:"text"`
	HTML           string `json:"html"`
	EnvelopeSender string `json:"envelope_sender"`
	FromAddress    string `json:"from_address"`
	URL            string `json:"url"`
	BaseRecipient
}

// PreviewResponse is a PreviewRequest with the template variables filled in.
type PreviewResponse struct {
	From    string `json:"from"`
	To      string `json:"to"`
	Subject string `json:"subject"`
	Text    string `json:"text"`
	HTML    string `json:"html"`
	URL     string `json:"url"`
}

// previewRId stands in for the recipient ID in previews. It matches no
// result, so opening a previewed link is never recorded as a click.
const previewRId = "EXAMPLE"

// RenderPreview fills in the template variables the same way the mailer and
// the phishing server do. The tracking image is left out and the QR code is
// inlined, so the result can be displayed as it is.
func RenderPreview(p PreviewRequest) (PreviewResponse, error) {
	out := PreviewResponse{To: p.FormatAddress()}
	from := p.EnvelopeSender
	if _, err := mail.ParseAddress(from); err != nil {
		from = p.FromAddress
	}
	out.From = from
	baseURL := p.URL
	if baseURL == "" {
		baseURL = "https://example.com"
	}
	ptx, err := NewPhishingTemplateContext(ValidationContext{FromAddress: from, BaseURL: baseURL}, p.BaseRecipient, previewRId)
	if err != nil {
		return out, err
	}
	out.URL = ptx.URL
	ptx.Tracker = ""
	ptx.TrackingURL = ""
	if ptx.QRName != "" {
		ptx.QR = strings.Replace(ptx.QR, "cid:"+ptx.QRName, "data:image/png;base64,"+ptx.QRBase64, 1)
	}
	for _, f := range []struct {
		src string
		dst *string
	}{{p.Subject, &out.Subject}, {p.Text, &out.Text}, {p.HTML, &out.HTML}} {
		*f.dst, err = ExecuteTemplate(f.src, ptx)
		if err != nil {
			return out, err
		}
	}
	return out, nil
}
