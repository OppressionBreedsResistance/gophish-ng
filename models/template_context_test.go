package models

import (
	"fmt"

	check "gopkg.in/check.v1"
)

type mockTemplateContext struct {
	URL         string
	FromAddress string
}

func (m mockTemplateContext) getFromAddress() string {
	return m.FromAddress
}

func (m mockTemplateContext) getBaseURL() string {
	return m.URL
}

func (s *ModelsSuite) TestNewTemplateContext(c *check.C) {
	r := Result{
		BaseRecipient: BaseRecipient{
			FirstName: "Foo",
			LastName:  "Bar",
			Email:     "foo@bar.com",
		},
		RId: "1234567",
	}
	ctx := mockTemplateContext{
		URL:         "http://example.com",
		FromAddress: "From Address <from@example.com>",
	}
	expected := PhishingTemplateContext{
		URL:           fmt.Sprintf("%s?%s=%s", ctx.URL, RecipientParameter, r.RId),
		BaseURL:       ctx.URL,
		BaseRecipient: r.BaseRecipient,
		TrackingURL:   fmt.Sprintf("%s/track?%s=%s", ctx.URL, RecipientParameter, r.RId),
		Attachment:    fmt.Sprintf("%s/attachment?%s=%s", ctx.URL, RecipientParameter, r.RId),
		From:          "From Address",
		RId:           r.RId,
		QRName:        "qr_" + r.RId + ".png",
		QR:            `<img src="cid:qr_` + r.RId + `.png">`,
	}
	expected.Tracker = "<img alt='' style='display: none' src='" + expected.TrackingURL + "'/>"
	got, err := NewPhishingTemplateContext(ctx, r.BaseRecipient, r.RId)
	c.Assert(err, check.Equals, nil)
	// The QR image itself is a PNG of the phishing URL; only its presence is
	// asserted, the remaining fields are compared exactly.
	c.Assert(got.QRBase64, check.Not(check.Equals), "")
	got.QRBase64 = ""
	c.Assert(got, check.DeepEquals, expected)
}

// SMS campaigns have no sending profile, so the From address is empty. The
// context must still build - otherwise every SMS landing page fails.
func (s *ModelsSuite) TestNewTemplateContextNoFromAddress(c *check.C) {
	r := BaseRecipient{FirstName: "Foo", LastName: "Bar", Phone: "+48600000000"}
	ctx := mockTemplateContext{URL: "http://example.com"}
	got, err := NewPhishingTemplateContext(ctx, r, "1234567")
	c.Assert(err, check.Equals, nil)
	c.Assert(got.From, check.Equals, "")
	c.Assert(got.URL, check.Equals, fmt.Sprintf("http://example.com?%s=1234567", RecipientParameter))
}

// A From address that is present but malformed is still an error.
func (s *ModelsSuite) TestNewTemplateContextInvalidFromAddress(c *check.C) {
	ctx := mockTemplateContext{URL: "http://example.com", FromAddress: "not an address"}
	_, err := NewPhishingTemplateContext(ctx, BaseRecipient{}, "1234567")
	c.Assert(err, check.NotNil)
}
