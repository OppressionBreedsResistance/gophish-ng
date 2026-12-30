package models

import (
	"database/sql"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/OppressionBreedsResistance/gophish-ng/config"
)

// legacyLatestVersion is the schema version the legacy fixture was created at.
const legacyLatestVersion int64 = 20260511000000

// upgradeMigrations are the migrations added after the legacy fixture; Setup
// must apply exactly these, in order, on top of it.
var upgradeMigrations = []int64{
	20261130000000, // email_requests.phone
	20261228000000, // campaign_revisions
	20261228100000, // two_factors, recovery_codes
	20261228110000, // auth_type and oauth_* of smtp and imap, oauth_grants
	20261230000000, // read_keys
	20261230100000, // campaigns.personal_data_removed
	20261230110000, // rows without an owner deleted
}

// legacyTimeLayout is how mattn/go-sqlite3 stores time.Time values.
const legacyTimeLayout = "2006-01-02 15:04:05.999999999-07:00"

func countEvents(events []Event, msg string) int {
	n := 0
	for _, e := range events {
		if e.Message == msg {
			n++
		}
	}
	return n
}

// TestLegacyDatabaseUpgrade opens a database created by the pre-modernization
// code (GORM v1 + liamstask/goose) and checks that Setup migrates it cleanly
// and that campaigns, results and our custom columns are still readable.
func TestLegacyDatabaseUpgrade(t *testing.T) {
	src, err := os.Open("legacydata/legacy_v0.12.1.db")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = src.Close() }()
	dbPath := filepath.Join(t.TempDir(), "legacy.db")
	dst, err := os.Create(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := io.Copy(dst, src); err != nil {
		t.Fatal(err)
	}
	if err := dst.Close(); err != nil {
		t.Fatal(err)
	}

	gooseState := func() (int64, int64) {
		raw, err := sql.Open("sqlite3", dbPath)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = raw.Close() }()
		var max, n int64
		if err := raw.QueryRow("select max(version_id), count(*) from goose_db_version").Scan(&max, &n); err != nil {
			t.Fatal(err)
		}
		return max, n
	}
	maxBefore, rowsBefore := gooseState()
	if maxBefore != legacyLatestVersion {
		t.Fatalf("fixture version_id = %d, want %d", maxBefore, legacyLatestVersion)
	}

	t.Cleanup(func() {
		if err := closeDB(); err != nil {
			t.Errorf("closing db: %v", err)
		}
		if err := Setup(&config.Config{DBName: "sqlite3", DBPath: ":memory:", MigrationsPath: "../db/db_sqlite3/migrations/"}); err != nil {
			t.Errorf("restoring in-memory db: %v", err)
		}
	})

	err = Setup(&config.Config{DBName: "sqlite3", DBPath: dbPath, MigrationsPath: "../db/db_sqlite3/migrations/"})
	if err != nil {
		t.Fatalf("Setup on legacy db: %v", err)
	}

	max, rowsAfter := gooseState()
	if want := upgradeMigrations[len(upgradeMigrations)-1]; max != want {
		t.Errorf("max version_id = %d, want %d", max, want)
	}
	if want := rowsBefore + int64(len(upgradeMigrations)); rowsAfter != want {
		t.Errorf("goose_db_version rows %d -> %d, want %d", rowsBefore, rowsAfter, want)
	}

	camps, err := GetCampaigns(1)
	if err != nil {
		t.Fatal(err)
	}
	if len(camps) != 2 {
		t.Fatalf("got %d campaigns, want 2", len(camps))
	}
	byName := map[string]Campaign{}
	for _, c := range camps {
		byName[c.Name] = c
	}
	email, ok := byName["Legacy Email"]
	if !ok {
		t.Fatal("Legacy Email campaign missing")
	}
	if !email.HostAttachment {
		t.Error("HostAttachment = false, want true")
	}
	if email.Template.Name != "Legacy Template" || email.Page.Name != "Legacy Page" || email.SMTP.Name != "Legacy SMTP" {
		t.Errorf("associations: template %q page %q smtp %q", email.Template.Name, email.Page.Name, email.SMTP.Name)
	}
	if sms, ok := byName["Legacy SMS"]; !ok {
		t.Error("Legacy SMS campaign missing")
	} else if sms.CampaignType != CampaignTypeSMS {
		t.Errorf("SMS CampaignType = %q, want %q", sms.CampaignType, CampaignTypeSMS)
	} else if sms.Template.Name != "" || sms.SMTP.Name != "" {
		// The old code saved empty placeholder template/SMTP rows for SMS
		// campaigns; they must not surface (neither as "[Deleted]").
		t.Errorf("SMS associations: template %q smtp %q, want both empty", sms.Template.Name, sms.SMTP.Name)
	}

	// The test-email path stores the recipient, including its phone.
	er := EmailRequest{
		Template:      email.Template,
		TemplateId:    email.TemplateId,
		Page:          email.Page,
		PageId:        email.PageId,
		URL:           "http://localhost.localdomain",
		UserId:        1,
		FromAddress:   "test@example.com",
		BaseRecipient: BaseRecipient{Email: "er@example.com", Phone: "+48500100300"},
	}
	if err := PostEmailRequest(&er); err != nil {
		t.Errorf("PostEmailRequest on upgraded db: %v", err)
	}

	cr, err := GetCampaignResults(email.Id, 1)
	if err != nil {
		t.Fatal(err)
	}
	if len(cr.Results) == 0 {
		t.Fatal("no results for Legacy Email")
	}
	opened, withPhone := 0, 0
	for _, r := range cr.Results {
		if r.AttachmentOpened {
			opened++
		}
		if r.Phone == "+48500100200" {
			withPhone++
		}
	}
	if opened != 1 {
		t.Errorf("%d results with AttachmentOpened, want exactly 1", opened)
	}
	if withPhone != 1 {
		t.Errorf("%d results with Phone +48500100200, want exactly 1", withPhone)
	}
	if email.CreatedDate.IsZero() || email.LaunchDate.IsZero() {
		t.Errorf("campaign dates read as zero: created %v launch %v", email.CreatedDate, email.LaunchDate)
	}
	for _, e := range cr.Events {
		if e.Time.IsZero() {
			t.Errorf("event %q has zero time", e.Message)
		}
	}
	for _, msg := range []string{"Clicked Attachment", "Submitted Data"} {
		if n := countEvents(cr.Events, msg); n != 1 {
			t.Errorf("%d %q events, want 1", n, msg)
		}
	}

	tmpl, err := GetTemplateByName("Legacy Template", 1)
	if err != nil {
		t.Fatal(err)
	}
	if len(tmpl.Attachments) != 1 || tmpl.Attachments[0].Password == "" {
		t.Errorf("attachments = %+v, want one with non-empty password", tmpl.Attachments)
	}

	g, err := GetGroupByName("Legacy Group", 1)
	if err != nil {
		t.Fatal(err)
	}
	if len(g.Targets) != 2 {
		t.Fatalf("got %d targets, want 2", len(g.Targets))
	}
	phones := 0
	for _, tg := range g.Targets {
		if tg.Phone == "+48500100200" {
			phones++
		}
	}
	if phones != 1 {
		t.Errorf("%d targets with expected phone, want 1", phones)
	}

	s, err := getCampaignStats(email.Id)
	if err != nil {
		t.Fatal(err)
	}
	if s.OpenedEmail < 1 || s.ClickedLink < 1 || s.SubmittedData < 1 || s.AttachmentOpened < 1 {
		t.Errorf("stats = %+v, want opened/clicked/submitted/attachment >= 1", s)
	}

	if s.Total != 2 {
		t.Errorf("Legacy Email Total = %d, want 2", s.Total)
	}
	if s.SubmittedData != 1 || s.AttachmentOpened != 1 {
		t.Errorf("Legacy Email stats = %+v, want SubmittedData 1 and AttachmentOpened 1", s)
	}
	ss, err := getCampaignStats(byName["Legacy SMS"].Id)
	if err != nil {
		t.Fatal(err)
	}
	if want := (CampaignStats{Total: 2}); ss != want {
		t.Errorf("Legacy SMS stats = %+v, want %+v", ss, want)
	}

	// Exact stored times, read back as text through the raw handle.
	raw, err := sql.Open("sqlite3", dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = raw.Close() }()
	var launchText string
	if err := raw.QueryRow("select cast(launch_date as text) from campaigns where name='Legacy Email'").Scan(&launchText); err != nil {
		t.Fatal(err)
	}
	wantLaunch, err := time.Parse(legacyTimeLayout, launchText)
	if err != nil {
		t.Fatal(err)
	}
	if !email.LaunchDate.Equal(wantLaunch) {
		t.Errorf("LaunchDate = %v, want %v", email.LaunchDate, wantLaunch)
	}

	readSendDates := func() []string {
		rows, err := raw.Query("select cast(send_date as text) from mail_logs order by id")
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = rows.Close() }()
		var out []string
		for rows.Next() {
			var d string
			if err := rows.Scan(&d); err != nil {
				t.Fatal(err)
			}
			out = append(out, d)
		}
		if err := rows.Err(); err != nil {
			t.Fatal(err)
		}
		return out
	}
	sendTexts := readSendDates()
	if len(sendTexts) != 2 {
		t.Fatalf("got %d mail_logs, want 2", len(sendTexts))
	}
	var earliest, latest time.Time
	for i, txt := range sendTexts {
		d, err := time.Parse(legacyTimeLayout, txt)
		if err != nil {
			t.Fatal(err)
		}
		if i == 0 || d.Before(earliest) {
			earliest = d
		}
		if i == 0 || d.After(latest) {
			latest = d
		}
	}

	// The fixture's mail logs are locked (processing=1).
	if err := UnlockAllMailLogs(); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		name string
		at   time.Time
		want int
	}{
		{"now", time.Now().UTC(), 2},
		{"before earliest send_date", earliest.Add(-time.Second), 0},
		{"at latest send_date", latest, 2},
	} {
		ms, err := GetQueuedMailLogs(c.at)
		if err != nil {
			t.Fatal(err)
		}
		if len(ms) != c.want {
			t.Errorf("GetQueuedMailLogs(%s) = %d, want %d", c.name, len(ms), c.want)
		}
	}

	// Lock/Unlock round trip must not rewrite send_date.
	before := readSendDates()
	ms, err := GetQueuedMailLogs(time.Now().UTC())
	if err != nil || len(ms) == 0 {
		t.Fatalf("queued mail logs: %v (n=%d)", err, len(ms))
	}
	if err := ms[0].Lock(); err != nil {
		t.Fatal(err)
	}
	if err := ms[0].Unlock(); err != nil {
		t.Fatal(err)
	}
	if after := readSendDates(); !reflect.DeepEqual(before, after) {
		t.Errorf("send_date changed by Lock/Unlock: %v -> %v", before, after)
	}
}
