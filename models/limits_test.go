package models

import (
	"archive/zip"
	"bytes"
	"encoding/base64"
	"fmt"
	"net/smtp"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	"github.com/OppressionBreedsResistance/gophish-ng/config"
	check "gopkg.in/check.v1"
)

// The variables are plain texts, so loops and texts that grow with every step
// can only keep the server busy or fill its memory.
func (s *ModelsSuite) TestTemplatesAreLimited(c *check.C) {
	r := BaseRecipient{FirstName: "Jan", LastName: "O'Nowak & Co", Position: "Analyst", Email: "jan@example.com"}
	grow := func(step string) string {
		return `{{$x := "''''"}}` + strings.Repeat(step, 20)
	}
	for _, text := range []string{
		`{{range 3}}x{{end}}`,
		`{{if true}}{{with .FirstName}}{{range 3}}x{{end}}{{end}}{{end}}`,
		`{{define "a"}}{{range 3}}x{{end}}{{end}}`,
		`{{define "a"}}x{{end}}{{template "a"}}`,
		`{{define "a"}}{{template "a"}}{{template "a"}}{{end}}{{template "a"}}`,
		`{{block "a" .}}x{{end}}`,
		strings.Repeat(`{{if 1}}`, 60_000) + strings.Repeat(`{{end}}`, 60_000),
		grow(`{{$x = print $x $x}}`),
		grow(`{{$x = println $x $x}}`),
		grow(`{{$x = printf "%s%s" $x $x}}`),
		grow(`{{$x = js $x}}`),
		`{{$x := print .FirstName}}{{if $x}}{{printf "%1000000d" 1}}{{end}}`,
		grow(`{{if lt (len $x) 30000}}{{$x = print $x $x}}{{end}}`) + strings.Repeat(`{{$x}}`, 1200),
	} {
		out, err := ExecuteTemplate(text, r)
		c.Check(err, check.NotNil, check.Commentf("%.80s: %d bytes", text, len(out)))
	}
	for text, want := range map[string]string{
		`Hi {{.FirstName}} {{.LastName}}`:                                  "Hi Jan O'Nowak & Co",
		`{{if eq .Position "Analyst"}}a{{else}}b{{end}}`:                   "a",
		`{{with .Phone}}{{.}}{{else}}none{{end}}`:                          "none",
		`{{printf "%.1s" .FirstName}}. {{print .FirstName "-" .Position}}`: "J. Jan-Analyst",
		`{{html .LastName}}|{{urlquery .LastName}}|{{js .LastName}}`:       `O&#39;Nowak &amp; Co|O%27Nowak+%26+Co|O\'Nowak \u0026 Co`,
		`{{.LastName | html}}|{{println .FirstName}}`:                      "O&#39;Nowak &amp; Co|Jan\n",
		`{{len .FirstName}}{{slice .FirstName 0 1}}{{index .FirstName 0}}`: "3J74",
		`{{define "unused"}}x{{end}}{{.FirstName}}`:                        "Jan",
	} {
		out, err := ExecuteTemplate(text, r)
		c.Check(err, check.IsNil, check.Commentf(text))
		c.Check(out, check.Equals, want)
	}
	// Attachments can be large; only what is added to them counts
	large := strings.Repeat("x", 40<<20)
	out, err := ExecuteTemplate(large+"{{.FirstName}}", r)
	c.Assert(err, check.IsNil)
	c.Assert(len(out), check.Equals, len(large)+3)
}

// zeros is a ZIP archive with files of the given size in MB.
func zeros(c *check.C, name string, sizes ...int) string {
	b := &bytes.Buffer{}
	w := zip.NewWriter(b)
	mb := make([]byte, 1<<20)
	for i, size := range sizes {
		f, err := w.Create(fmt.Sprintf("%d%s", i, name))
		c.Assert(err, check.IsNil)
		for range size {
			_, err = f.Write(mb)
			c.Assert(err, check.IsNil)
		}
	}
	c.Assert(w.Close(), check.IsNil)
	return base64.StdEncoding.EncodeToString(b.Bytes())
}

func (s *ModelsSuite) TestArchivesAreLimited(c *check.C) {
	for _, name := range []string{"a.zip", "a.docx"} {
		for _, inner := range []string{".bin", ".xml"} {
			a := Attachment{Name: name, Content: zeros(c, inner, 60, 60)}
			err := a.Validate()
			c.Check(err, check.ErrorMatches, ".*100 MB.*", check.Commentf("%s with %s", name, inner))
			a = Attachment{Name: name, Content: zeros(c, inner, 20, 20)}
			c.Check(a.Validate(), check.IsNil, check.Commentf("%s with %s", name, inner))
		}
	}
}

// The variables can make the files larger, too.
func (s *ModelsSuite) TestArchivesAreLimitedAfterSubstitution(c *check.C) {
	grown := `{{$x := "xxxxxxxx"}}` + strings.Repeat(`{{$x = print $x $x}}`, 12) + strings.Repeat(`{{$x}}`, 700) // 22 MB
	for _, name := range []string{"a.zip", "a.docx"} {
		for files, ok := range map[int]bool{2: true, 6: false} {
			b := &bytes.Buffer{}
			w := zip.NewWriter(b)
			for i := range files {
				f, err := w.Create(fmt.Sprintf("%d.xml", i))
				c.Assert(err, check.IsNil)
				_, err = f.Write([]byte(grown))
				c.Assert(err, check.IsNil)
			}
			c.Assert(w.Close(), check.IsNil)
			a := Attachment{Name: name, Content: base64.StdEncoding.EncodeToString(b.Bytes())}
			c.Check(a.Validate() == nil, check.Equals, ok, check.Commentf("%s with %d files", name, files))
		}
	}
}

func (s *ModelsSuite) TestOneRecipientCantFillTheDatabase(c *check.C) {
	campaign := s.createCampaign(c)
	flooder, other := campaign.Results[0], campaign.Results[1]
	visit := func(size int) EventDetails {
		return EventDetails{
			Payload: url.Values{"x": {strings.Repeat("x", size)}},
			Browser: map[string]string{"address": "192.0.2.1", "user-agent": "Mozilla/5.0"},
		}
	}
	stored := func(r Result) (events, size int) {
		all := []Event{}
		c.Assert(db.Where("campaign_id=? and email=?", campaign.Id, r.Email).Find(&all).Error, check.IsNil)
		for _, e := range all {
			size += len(e.Details)
		}
		c.Assert(strings.Contains(all[len(all)-1].Details, "192.0.2.1"), check.Equals, true)
		return len(all), size
	}
	for range 40 {
		c.Assert(flooder.HandleClickedLink(visit(60<<10)), check.IsNil)
	}
	events, size := stored(flooder)
	c.Check(events, check.Equals, 40)
	c.Check(size > 500<<10 && size < 2<<20, check.Equals, true, check.Commentf("%d bytes", size))

	for range 1200 {
		c.Assert(flooder.HandleClickedLink(visit(1)), check.IsNil)
	}
	events, _ = stored(flooder)
	c.Check(events > 500 && events <= 1000, check.Equals, true, check.Commentf("%d events", events))

	// What happened still counts, and others are not affected
	c.Assert(flooder.HandleFormSubmit(visit(1)), check.IsNil)
	c.Assert(flooder.HandleEmailReport(visit(1)), check.IsNil)
	c.Assert(flooder.HandleAttachmentOpened(visit(1)), check.IsNil)
	r, err := GetResult(flooder.RId)
	c.Assert(err, check.IsNil)
	c.Check(r.Status, check.Equals, EventDataSubmit)
	c.Check(r.Reported && r.AttachmentOpened, check.Equals, true)
	c.Check(r.ModifiedDate.IsZero(), check.Equals, false)
	c.Assert(other.HandleClickedLink(visit(1000)), check.IsNil)
	events, size = stored(other)
	c.Check(events == 1 && size > 1000, check.Equals, true, check.Commentf("%d events, %d bytes", events, size))
}

// Without encryption, passwords only go to a server on the same computer.
func (s *ModelsSuite) TestLoginNeedsEncryption(c *check.C) {
	for _, tc := range []struct {
		server smtp.ServerInfo
		ok     bool
	}{
		{smtp.ServerInfo{Name: "mail.example.com", TLS: true}, true},
		{smtp.ServerInfo{Name: "mail.example.com"}, false},
		{smtp.ServerInfo{Name: "10.0.0.5"}, false},
		{smtp.ServerInfo{Name: "localhost"}, true},
		{smtp.ServerInfo{Name: "127.0.0.1"}, true},
		{smtp.ServerInfo{Name: "::1"}, true},
	} {
		_, _, err := (&loginAuth{"jan", "sekret"}).Start(&tc.server)
		c.Check(err == nil, check.Equals, tc.ok, check.Commentf("%+v: %v", tc.server, err))
	}
}

func (s *ModelsSuite) TestDatabaseIsPrivate(c *check.C) {
	oldDB, oldConf := db, conf
	defer func() { db, conf = oldDB, oldConf }()
	mode := func(path string) os.FileMode {
		info, err := os.Stat(path)
		c.Assert(err, check.IsNil)
		return info.Mode().Perm()
	}
	path := filepath.Join(c.MkDir(), "gophish.db")
	open := func() {
		c.Assert(Setup(&config.Config{DBName: "sqlite3", DBPath: path, MigrationsPath: s.config.MigrationsPath}), check.IsNil)
		sqlDB, err := db.DB()
		c.Assert(err, check.IsNil)
		c.Assert(sqlDB.Close(), check.IsNil)
	}
	open()
	c.Check(mode(path), check.Equals, os.FileMode(0o600))
	// A group that was given access keeps it
	c.Assert(os.Chmod(path, 0o664), check.IsNil)
	open()
	c.Check(mode(path), check.Equals, os.FileMode(0o660))
}
