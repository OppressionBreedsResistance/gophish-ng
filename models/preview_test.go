package models

import (
	"strings"

	check "gopkg.in/check.v1"
)

func (s *ModelsSuite) TestRenderPreview(c *check.C) {
	out, err := RenderPreview(PreviewRequest{
		Subject:        "Hi {{.FirstName}}",
		HTML:           `<a href="{{.URL}}">x</a>{{.QR}}{{.Tracker}}`,
		Text:           "{{.From}} {{.Email}}",
		EnvelopeSender: "HR <hr@example.com>",
		FromAddress:    "smtp@example.com",
		URL:            "https://portal.example/login",
		BaseRecipient:  BaseRecipient{Email: "a@example.com", FirstName: "Ala", LastName: "Nowak"},
	})
	c.Assert(err, check.IsNil)
	c.Assert(out.Subject, check.Equals, "Hi Ala")
	c.Assert(out.Text, check.Equals, "HR a@example.com")
	c.Assert(out.From, check.Equals, "HR <hr@example.com>")
	c.Assert(out.URL, check.Equals, "https://portal.example/login?keyname=EXAMPLE")
	c.Assert(strings.Contains(out.HTML, `href="https://portal.example/login?keyname=EXAMPLE"`), check.Equals, true)
	c.Assert(strings.Contains(out.HTML, "data:image/png;base64,"), check.Equals, true)
	c.Assert(strings.Contains(out.HTML, "/track"), check.Equals, false)

	_, err = RenderPreview(PreviewRequest{HTML: "{{.Nope}}"})
	c.Assert(err, check.NotNil)
}
