package models

import (
	"bytes"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/OppressionBreedsResistance/gophish-ng/config"
)

// useDatabaseFile runs the test on a database file in an empty directory,
// which also takes the hosted attachments. It returns the path of the file.
func useDatabaseFile(t *testing.T, prepare func(path string)) string {
	t.Helper()
	migrations, err := filepath.Abs("../db/db_sqlite3/migrations")
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "gophish.db")
	if prepare != nil {
		prepare(path)
	}
	t.Chdir(filepath.Dir(path))
	t.Cleanup(func() {
		if err := closeDB(); err != nil {
			t.Errorf("closing db: %v", err)
		}
		if err := Setup(&config.Config{DBName: "sqlite3", DBPath: ":memory:", MigrationsPath: migrations}); err != nil {
			t.Errorf("restoring in-memory db: %v", err)
		}
	})
	if err := Setup(&config.Config{DBName: "sqlite3", DBPath: path, MigrationsPath: migrations}); err != nil {
		t.Fatal(err)
	}
	return path
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

// inFile counts how often the text is in the file.
func inFile(t *testing.T, path, text string) int {
	t.Helper()
	b, err := os.ReadFile(path)
	must(t, err)
	return bytes.Count(b, []byte(text))
}

func count(t *testing.T, table string) int64 {
	t.Helper()
	var n int64
	must(t, db.Table(table).Count(&n).Error)
	return n
}

// marked returns a group whose people can be found in the database file.
func marked(name string, n int) *Group {
	g := &Group{Name: name, UserId: 1}
	for i := range n {
		g.Targets = append(g.Targets, Target{BaseRecipient: BaseRecipient{
			Email: fmt.Sprintf("person%d@marked.example", i), FirstName: "Markedfirst", LastName: "Markedlast",
			Position: "Markedposition", Phone: "+48500999888",
		}})
	}
	return g
}

var marks = []string{"@marked.example", "Markedfirst", "Markedlast", "Markedposition", "+48500999888"}

// smsCampaign launches a campaign for a group of n marked people, some of whom
// visited the page.
func smsCampaign(t *testing.T, name string, n int) (Campaign, *Group) {
	t.Helper()
	g := marked(name+" group", n)
	must(t, PostGroup(g))
	p := Page{Name: name + " page", HTML: `<form><input name="login"></form>`, CaptureCredentials: true, UserId: 1}
	must(t, PostPage(&p))
	c := Campaign{Name: name, CampaignType: CampaignTypeSMS, URL: "https://portal.example.com", Page: p, Groups: []Group{*g}}
	must(t, PostCampaign(&c, 1))
	for _, r := range c.Results[:n/3] {
		must(t, r.HandleFormSubmit(EventDetails{Payload: map[string][]string{"login": {r.Email}}, Browser: map[string]string{"address": "192.0.2.77"}}))
	}
	return c, g
}

func TestDeletedPeopleAreNotInTheDatabaseFile(t *testing.T) {
	path := useDatabaseFile(t, nil)
	c, g := smsCampaign(t, "Deleted", 300)
	// Saving a group replaces its people
	must(t, PutGroup(g))
	for _, m := range marks {
		if inFile(t, path, m) == 0 {
			t.Fatalf("%s was never in the file", m)
		}
	}
	must(t, DeleteCampaign(c.Id))
	must(t, DeleteGroup(g))
	for _, m := range marks {
		if n := inFile(t, path, m); n > 0 {
			t.Errorf("%s is still in the file %d times", m, n)
		}
	}
}

// leaveBehind puts a text into the unused part of the database file. SQLite does
// that now and then with rows it moves, also if it overwrites deleted ones.
func leaveBehind(t *testing.T, path, text string) {
	t.Helper()
	raw, err := sql.Open("sqlite3", path)
	must(t, err)
	defer func() { _ = raw.Close() }()
	raw.SetMaxOpenConns(1)
	for _, q := range []string{`create table filler (x text)`, `insert into filler values ('` + text + `')`, `delete from filler`, `drop table filler`} {
		_, err := raw.Exec(q)
		must(t, err)
	}
	if inFile(t, path, text) == 0 {
		t.Fatalf("%s isn't in the file", text)
	}
}

func TestDeletingWritesTheFileAnew(t *testing.T) {
	path := useDatabaseFile(t, nil)
	c, g := smsCampaign(t, "One", 3)
	other, og := smsCampaign(t, "Two", 3)
	must(t, CompleteCampaign(other.Id, 1))
	u := User{Username: "second", Hash: "x", ApiKey: "second", RoleID: 2}
	must(t, PutUser(&u))
	for name, remove := range map[string]func() error{
		"campaign":      func() error { return DeleteCampaign(c.Id) },
		"group":         func() error { return DeleteGroup(g) },
		"personal data": func() error { return RemovePersonalData(other.Id, 1, nil) },
		"user":          func() error { return DeleteUser(u.Id) },
	} {
		leaveBehind(t, path, "leftover@example.org")
		must(t, remove())
		if inFile(t, path, "leftover@example.org") > 0 {
			t.Errorf("deleting a %s leaves something in the unused part of the file", name)
		}
	}

	// Saving a group is too common for that. The next start does it.
	leaveBehind(t, path, "leftover@example.org")
	must(t, PutGroup(og))
	must(t, closeDB())
	must(t, Setup(conf))
	if inFile(t, path, "leftover@example.org") > 0 {
		t.Error("the start leaves something in the unused part of the file")
	}
	// But not every start, because that takes a while with a large database
	leaveBehind(t, path, "leftover@example.org")
	must(t, closeDB())
	must(t, Setup(conf))
	if inFile(t, path, "leftover@example.org") == 0 {
		t.Error("the file is written anew without a need")
	}
}

// TestAttachmentOfDeletedCampaignIsNotHosted is about an email that is being
// made while its campaign is deleted.
func TestAttachmentOfDeletedCampaignIsNotHosted(t *testing.T) {
	useDatabaseFile(t, nil)
	c, _ := smsCampaign(t, "Hosted", 3)
	r := c.Results[0]
	m := MailLog{CampaignId: c.Id, RId: r.RId, UserId: 1}
	must(t, db.Create(&m).Error)
	a := Attachment{Name: "a.txt", Type: "text/plain", Content: "eA=="}
	ptx, err := NewPhishingTemplateContext(&c, r.BaseRecipient, r.RId)
	must(t, err)
	file := filepath.Join("static", "endpoint", "attachments", fmt.Sprint(c.Id), r.RId, "a.txt")
	must(t, m.hostAttachment(a, ptx))
	if _, err := os.Stat(file); err != nil {
		t.Fatalf("the attachment isn't hosted: %v", err)
	}
	must(t, DeleteCampaign(c.Id))
	if err := m.hostAttachment(a, ptx); !errors.Is(err, ErrMailLogCancelled) {
		t.Errorf("the email is not cancelled: %v", err)
	}
	if _, err := os.Stat(filepath.Dir(filepath.Dir(file))); !os.IsNotExist(err) {
		t.Errorf("files of a deleted campaign are left: %v", err)
	}
}

// TestUpgradeCleansTheDatabase covers what earlier versions left behind: they
// kept the people of deleted groups, and what was deleted stayed in the file.
func TestUpgradeCleansTheDatabase(t *testing.T) {
	path := useDatabaseFile(t, func(path string) {
		b, err := os.ReadFile("legacydata/legacy_v0.12.1.db")
		must(t, err)
		must(t, os.WriteFile(path, b, 0o600))
		raw, err := sql.Open("sqlite3", path)
		must(t, err)
		defer func() { _ = raw.Close() }()
		for _, q := range []string{
			`insert into targets (email, first_name) values ('nogroup@marked.example', 'Markedfirst')`,
			`insert into targets (id, email) values (9001, 'gonegroup@marked.example')`,
			`insert into group_targets (group_id, target_id) values (9999, 9001)`,
			`insert into results (campaign_id, user_id, r_id, email, status, reported, attachment_opened) values (9999, 1, 'zzzzzzz', 'result@marked.example', 'Scheduled', 0, 0)`,
			`insert into events (campaign_id, email, message) values (9999, 'event@marked.example', 'Email Opened')`,
			`insert into email_requests (user_id, r_id, email, url, from_address, template_id, page_id, first_name, last_name, position) values (1, 'preview-zzzzzzz', 'test@marked.example', '', '', 1, 1, '', '', '')`,
			`create table filler (x text)`,
			`insert into filler select 'freed@marked.example ' || hex(randomblob(200)) from sqlite_master a, sqlite_master b`,
			`delete from filler`,
			`drop table filler`,
		} {
			if _, err := raw.Exec(q); err != nil {
				t.Fatalf("%s: %v", q, err)
			}
		}
	})
	if n := inFile(t, path, "@marked.example"); n > 0 {
		t.Errorf("deleted people are still in the file %d times", n)
	}
	for table, want := range map[string]int64{"targets": 2, "group_targets": 2, "campaigns": 2, "results": 4} {
		if n := count(t, table); n != want {
			t.Errorf("%d rows in %s, want %d", n, table, want)
		}
	}
}

func TestTestEmailsAreDeletedWithWhatTheyUse(t *testing.T) {
	useDatabaseFile(t, nil)
	c, _ := smsCampaign(t, "Test emails", 3)
	post := func(template, page, user int64) {
		must(t, PostEmailRequest(&EmailRequest{TemplateId: template, PageId: page, UserId: user, BaseRecipient: BaseRecipient{Email: "me@example.com"}}))
	}
	left := func(want int64, after string) {
		t.Helper()
		if n := count(t, "email_requests"); n != want {
			t.Errorf("%d test emails are left after %s, want %d", n, after, want)
		}
	}
	tmpl := Template{Name: "T", Text: "x", UserId: 1}
	must(t, PostTemplate(&tmpl))
	post(tmpl.Id, 0, 1)
	post(9001, 0, 1)
	must(t, DeleteTemplate(tmpl.Id, 2))
	left(2, "somebody else tried to delete the template")
	must(t, DeleteTemplate(tmpl.Id, 1))
	left(1, "deleting the template")

	page := Page{Name: "P", HTML: "x", UserId: 1}
	must(t, PostPage(&page))
	post(9001, page.Id, 1)
	must(t, DeletePage(page.Id, 1))
	left(1, "deleting the page")

	u := User{Username: "second", Hash: "x", ApiKey: "second", RoleID: 2}
	must(t, PutUser(&u))
	post(9001, 0, u.Id)
	// The campaign may have had another template when its test emails were sent
	must(t, DeleteCampaign(c.Id))
	left(1, "deleting the campaign")
	must(t, DeleteUser(u.Id))
	left(0, "deleting the user")
}

func TestCampaignStaysIfItsAttachmentsCantBeDeleted(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("root can delete everything")
	}
	useDatabaseFile(t, nil)
	c, _ := smsCampaign(t, "Attachments", 3)
	dir := filepath.Join("static", "endpoint", "attachments", fmt.Sprint(c.Id), c.Results[0].RId)
	must(t, os.MkdirAll(dir, 0o700))
	must(t, os.WriteFile(filepath.Join(dir, "a.html"), []byte("x"), 0o600))
	must(t, os.Chmod(dir, 0o500))
	defer func() { _ = os.Chmod(dir, 0o700) }()
	if err := DeleteCampaign(c.Id); err == nil {
		t.Error("nobody is told that the attachments are still there")
	}
	if n := count(t, "results"); n != 3 {
		t.Errorf("%d results are left, want all 3", n)
	}
	must(t, os.Chmod(dir, 0o700))
	must(t, DeleteCampaign(c.Id))
	if n := count(t, "results"); n != 0 {
		t.Errorf("%d results are left after trying again", n)
	}
}
