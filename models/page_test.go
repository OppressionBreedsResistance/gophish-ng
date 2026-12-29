package models

import (
	"strings"

	"github.com/PuerkitoBio/goquery"
	"gopkg.in/check.v1"
)

func (s *ModelsSuite) TestPostPage(c *check.C) {
	html := `<html>
			<head></head>
			<body><form action="example.com">
				<input name="username"/>
				<input name="password" type="password"/>
			</form></body>
		  </html>`
	p := Page{
		Name:        "Test Page",
		HTML:        html,
		RedirectURL: "http://example.com",
	}
	defer clearReadKeys()
	newReadKey(c, 0)
	// Check the capturing credentials and passwords
	p.CaptureCredentials = true
	p.CapturePasswords = true
	err := PostPage(&p)
	c.Assert(err, check.Equals, nil)
	c.Assert(p.RedirectURL, check.Equals, "http://example.com")
	d, err := goquery.NewDocumentFromReader(strings.NewReader(p.HTML))
	c.Assert(err, check.Equals, nil)
	forms := d.Find("form")
	forms.Each(func(i int, f *goquery.Selection) {
		// Check the action has been set
		a, _ := f.Attr("action")
		c.Assert(a, check.Equals, "")
		// Check the password still has a name
		_, ok := f.Find("input[type=\"password\"]").Attr("name")
		c.Assert(ok, check.Equals, true)
		// Check the username is still correct
		u, ok := f.Find("input").Attr("name")
		c.Assert(ok, check.Equals, true)
		c.Assert(u, check.Equals, "username")
	})

	// Check what happens when we don't capture passwords
	p.CapturePasswords = false
	p.HTML = html
	p.RedirectURL = ""
	err = PutPage(&p)
	c.Assert(err, check.Equals, nil)
	c.Assert(p.RedirectURL, check.Equals, "")
	d, err = goquery.NewDocumentFromReader(strings.NewReader(p.HTML))
	c.Assert(err, check.Equals, nil)
	forms = d.Find("form")
	forms.Each(func(i int, f *goquery.Selection) {
		// Check the action has been set
		a, _ := f.Attr("action")
		c.Assert(a, check.Equals, "")
		// Check the password name has been removed
		_, ok := f.Find("input[type=\"password\"]").Attr("name")
		c.Assert(ok, check.Equals, false)
		// Check the username is still correct
		u, ok := f.Find("input").Attr("name")
		c.Assert(ok, check.Equals, true)
		c.Assert(u, check.Equals, "username")
	})

	// Check when we don't capture credentials
	p.CaptureCredentials = false
	p.HTML = html
	err = PutPage(&p)
	c.Assert(err, check.Equals, nil)
	d, err = goquery.NewDocumentFromReader(strings.NewReader(p.HTML))
	c.Assert(err, check.Equals, nil)
	forms = d.Find("form")
	forms.Each(func(i int, f *goquery.Selection) {
		// Check the action has been set
		a, _ := f.Attr("action")
		c.Assert(a, check.Equals, "")
		// Check the password name has been removed
		_, ok := f.Find("input[type=\"password\"]").Attr("name")
		c.Assert(ok, check.Equals, false)
		// Check the username name has been removed
		_, ok = f.Find("input").Attr("name")
		c.Assert(ok, check.Equals, false)
	})

	// Finally, re-enable capturing passwords (ref: #1267)
	p.CaptureCredentials = true
	p.CapturePasswords = true
	err = PutPage(&p)
	c.Assert(err, check.Equals, nil)
	d, err = goquery.NewDocumentFromReader(strings.NewReader(p.HTML))
	c.Assert(err, check.Equals, nil)
	forms = d.Find("form")
	forms.Each(func(i int, f *goquery.Selection) {
		// Check the password still has a name
		_, ok := f.Find("input[type=\"password\"]").Attr("name")
		c.Assert(ok, check.Equals, true)
	})
}

func (s *ModelsSuite) TestPageValidation(c *check.C) {
	html := `<html>
			<head></head>
			<body>{{.BaseURL}}</body>
		  </html>`
	p := Page{
		HTML:        html,
		RedirectURL: "http://example.com",
	}
	// Validate that a name is required
	err := p.Validate()
	c.Assert(err, check.Equals, ErrPageNameNotSpecified)

	p.Name = "Test Page"

	// Validate that CaptureCredentials is automatically set if somehow the
	// user fails to set it, but does indicate that passwords should be
	// captured
	p.CapturePasswords = true
	c.Assert(p.CaptureCredentials, check.Equals, false)
	err = p.Validate()
	c.Assert(err, check.Equals, nil)
	c.Assert(p.CaptureCredentials, check.Equals, true)

	// Validate that if the HTML contains an invalid template tag, that we
	// catch it
	p.HTML = `<html>
		<head></head>
		<body>{{.INVALIDTAG}}</body>
	  </html>`
	err = p.Validate()
	c.Assert(err, check.NotNil)

	// Validate that if the RedirectURL contains an invalid template tag, that
	// we catch it
	p.HTML = "valid data"
	p.RedirectURL = "http://example.com/{{.INVALIDTAG}}"
	err = p.Validate()
	c.Assert(err, check.NotNil)
}

// Every kind of field can hold personal data, and a form or a button must not
// send it anywhere else.
func (s *ModelsSuite) TestPageFields(c *check.C) {
	html := `<html><head></head><body><form id="f" action="https://real.example" enctype="multipart/form-data">
		<input name="a"/><textarea name="b"></textarea><select name="c"></select>
		<button name="d" formaction="https://real.example" formenctype="multipart/form-data"></button></form>
		<input form="f" name="e"/><a name="top"></a></body></html>`
	p := Page{Name: "Fields", HTML: html, CaptureCredentials: true}
	c.Assert(p.Validate(), check.IsNil)
	for _, name := range []string{"a", "b", "c", "d", "e"} {
		c.Assert(strings.Contains(p.HTML, `name="`+name+`"`), check.Equals, true, check.Commentf(name))
	}
	c.Assert(strings.Contains(p.HTML, "real.example"), check.Equals, false)
	c.Assert(strings.Contains(p.HTML, "enctype"), check.Equals, false)
	p.CaptureCredentials = false
	c.Assert(p.Validate(), check.IsNil)
	c.Assert(strings.Count(p.HTML, " name="), check.Equals, 1, check.Commentf(p.HTML))
}

// Turning "Save what people submit" on again must bring the fields back.
func (s *ModelsSuite) TestFieldNamesSurviveCaptureOff(c *check.C) {
	p := Page{Name: "Fields", HTML: `<form><input name="login"/><select name="unit"></select><input type="password" name="pw"/><input type="password" name="again"/></form>`}
	c.Assert(p.Validate(), check.IsNil)
	c.Assert(strings.Contains(p.HTML, " name="), check.Equals, false, check.Commentf(p.HTML))
	p.CaptureCredentials = true
	c.Assert(p.Validate(), check.IsNil)
	c.Assert(strings.Contains(p.HTML, `<input name="login"/>`), check.Equals, true, check.Commentf(p.HTML))
	c.Assert(strings.Contains(p.HTML, `<select name="unit">`), check.Equals, true)
	c.Assert(strings.Count(p.HTML, " name="), check.Equals, 2)
	p.CapturePasswords = true
	c.Assert(p.Validate(), check.IsNil)
	c.Assert(strings.Contains(p.HTML, `name="password"`), check.Equals, true)
	c.Assert(strings.Contains(p.HTML, `name="password_2"`), check.Equals, true, check.Commentf(p.HTML))
}

// A form without method="post" puts what is typed into the address, and the
// parameter that identifies the recipient gets lost.
func (s *ModelsSuite) TestFormsArePosted(c *check.C) {
	p := Page{Name: "Fields", HTML: `<form><button formmethod="get">x</button></form><form method="GET"></form>`}
	c.Assert(p.Validate(), check.IsNil)
	c.Assert(strings.Count(p.HTML, `method="post"`), check.Equals, 2, check.Commentf(p.HTML))
	c.Assert(strings.Contains(p.HTML, "formmethod"), check.Equals, false)
}
