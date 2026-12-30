package models

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"gorm.io/gorm"
)

func resultsOf(t *testing.T, id int64) []Result {
	t.Helper()
	rs := []Result{}
	must(t, db.Where("campaign_id=?", id).Order("id").Find(&rs).Error)
	return rs
}

func eventsOf(t *testing.T, id int64) []Event {
	t.Helper()
	es := []Event{}
	must(t, db.Where("campaign_id=?", id).Order("id").Find(&es).Error)
	return es
}

func TestRemovePersonalData(t *testing.T) {
	path := useDatabaseFile(t, nil)
	c, g := smsCampaign(t, "Finished", 90)
	other, _ := smsCampaign(t, "Other client", 3)
	must(t, c.Results[1].HandleEmailReport(EventDetails{}))
	must(t, c.Results[2].HandleAttachmentOpened(EventDetails{}))
	must(t, c.Results[80].HandleEmailError(errors.New("550 person80@marked.example unknown")))
	must(t, db.Model(&Result{}).Where("campaign_id=?", c.Id).Updates(map[string]interface{}{"latitude": 52.2, "longitude": 21, "ip": "192.0.2.77"}).Error)
	must(t, PostEmailRequest(&EmailRequest{TemplateId: 9001, UserId: 1, BaseRecipient: BaseRecipient{Email: "tester@marked.example"}}))
	attachments := filepath.Join("static", "endpoint", "attachments", fmt.Sprint(c.Id))
	must(t, os.MkdirAll(filepath.Join(attachments, c.Results[0].RId), 0o700))
	must(t, CompleteCampaign(c.Id, 1))

	before, stats := resultsOf(t, c.Id), mustStats(t, c.Id)
	must(t, RemovePersonalData(c.Id, 1, []int64{g.Id}))

	if after := mustStats(t, c.Id); after != stats {
		t.Errorf("statistics changed from %+v to %+v", stats, after)
	}
	after := resultsOf(t, c.Id)
	if len(after) != len(before) {
		t.Fatalf("%d results, want %d", len(after), len(before))
	}
	old, order := map[string]bool{}, []string{}
	for _, r := range before {
		old[r.RId] = true
		order = append(order, r.Status)
	}
	shuffled := []string{}
	for _, r := range after {
		shuffled = append(shuffled, r.Status)
		if old[r.RId] || r.RId == "" {
			t.Errorf("the link of a recipient still leads to the result %q", r.RId)
		}
		old[r.RId] = true
		want := Result{Id: r.Id, RId: r.RId, CampaignId: c.Id, UserId: 1, Status: r.Status, Reported: r.Reported, AttachmentOpened: r.AttachmentOpened}
		if !reflect.DeepEqual(r, want) {
			t.Errorf("more than the outcome is left: %+v", r)
		}
	}
	// Who has the list of recipients must not be able to count
	if slices.Equal(order, shuffled) {
		t.Error("the results are in the order of the recipients")
	}
	// The times would tell who it was: the emails are sent in the order of the
	// group, so what happened before the second one was sent was done by the first
	if events := eventsOf(t, c.Id); len(events) != 0 {
		t.Errorf("%d events are left", len(events))
	}
	if _, err := os.Stat(attachments); !os.IsNotExist(err) {
		t.Errorf("the hosted attachments are still there: %v", err)
	}
	if n := count(t, "email_requests"); n != 0 {
		t.Errorf("%d test emails are left", n)
	}
	if _, err := GetGroup(g.Id, 1); !errors.Is(err, gorm.ErrRecordNotFound) {
		t.Errorf("the group is still there: %v", err)
	}
	cr, err := GetCampaignResults(c.Id, 1)
	must(t, err)
	if cr.PersonalDataRemoved == nil || cr.PersonalDataRemoved.IsZero() {
		t.Error("the campaign doesn't tell that its personal data was removed")
	}

	// Only the campaign and the group of the other client are left
	if rs := resultsOf(t, other.Id); len(rs) != 3 || rs[0].Email != "person0@marked.example" {
		t.Errorf("another campaign was changed: %+v", rs)
	}
	must(t, CompleteCampaign(other.Id, 1))
	must(t, RemovePersonalData(other.Id, 1, nil))
	if n := count(t, "targets"); n != 3 {
		t.Errorf("%d people are left in the group that wasn't chosen, want 3", n)
	}
	og, err := GetGroupByName("Other client group", 1)
	must(t, err)
	must(t, DeleteGroup(&og))
	for _, m := range append(marks, "192.0.2.77", before[0].RId, before[89].RId) {
		if n := inFile(t, path, m); n > 0 {
			t.Errorf("%s is still in the database file %d times", m, n)
		}
	}
}

func mustStats(t *testing.T, id int64) CampaignStats {
	t.Helper()
	s, err := getCampaignStats(id)
	must(t, err)
	return s
}

func TestRemovePersonalDataIsRefused(t *testing.T) {
	useDatabaseFile(t, nil)
	c, g := smsCampaign(t, "Refused", 3)
	u := User{Username: "second", Hash: "x", ApiKey: "second", RoleID: 2}
	must(t, PutUser(&u))
	theirs := marked("Theirs", 2)
	theirs.UserId = u.Id
	must(t, PostGroup(theirs))
	refused := func(why string, want, err error) {
		t.Helper()
		if !errors.Is(err, want) {
			t.Errorf("%s: got %v, want %v", why, err, want)
		}
		if rs := resultsOf(t, c.Id); len(rs) != 3 || rs[0].Email != "person0@marked.example" {
			t.Errorf("%s: the results were changed anyway", why)
		}
		if n := count(t, "targets"); n != 5 {
			t.Errorf("%s: %d people are left in the groups, want 5", why, n)
		}
	}
	refused("running campaign", ErrPersonalDataInUse, RemovePersonalData(c.Id, 1, []int64{g.Id}))
	must(t, CompleteCampaign(c.Id, 1))
	refused("somebody else's campaign", gorm.ErrRecordNotFound, RemovePersonalData(c.Id, u.Id, nil))
	refused("somebody else's group", ErrGroupNotFound, RemovePersonalData(c.Id, 1, []int64{g.Id, theirs.Id}))
	setInTransit(c.Results[2].RId, true)
	refused("an email is being sent", ErrCampaignSending, RemovePersonalData(c.Id, 1, []int64{g.Id}))
	setInTransit(c.Results[2].RId, false)

	if os.Getuid() != 0 {
		dir := filepath.Join("static", "endpoint", "attachments", fmt.Sprint(c.Id), "x")
		must(t, os.MkdirAll(dir, 0o700))
		must(t, os.WriteFile(filepath.Join(dir, "a.html"), []byte("x"), 0o600))
		must(t, os.Chmod(dir, 0o500))
		refused("the attachments can't be deleted", os.ErrPermission, RemovePersonalData(c.Id, 1, []int64{g.Id}))
		must(t, os.Chmod(dir, 0o700))
	}
	must(t, RemovePersonalData(c.Id, 1, nil))
	if err := RemovePersonalData(c.Id, 1, nil); !errors.Is(err, ErrPersonalDataRemoved) {
		t.Errorf("removing it again: %v", err)
	}
}

func TestNothingPersonalComesBack(t *testing.T) {
	geo, err := filepath.Abs("../static/db/geolite2-city.mmdb")
	must(t, err)
	path := useDatabaseFile(t, nil)
	must(t, os.MkdirAll(filepath.Join("static", "db"), 0o700))
	must(t, os.Symlink(geo, filepath.Join("static", "db", "geolite2-city.mmdb")))
	c, g := smsCampaign(t, "Late", 3)
	other, _ := smsCampaign(t, "Still running", 3)
	must(t, other.Results[0].UpdateGeo("192.0.2.1"))
	must(t, CompleteCampaign(c.Id, 1))
	received := make(chan string, 20)
	hook := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		received <- string(b)
	}))
	defer hook.Close()
	must(t, PostWebhook(&Webhook{Name: "hook", URL: hook.URL, IsActive: true}))
	// A visitor whose request began before
	late := c.Results[1]
	must(t, RemovePersonalData(c.Id, 1, []int64{g.Id}))
	stats, events := mustStats(t, c.Id), count(t, "events")

	details := EventDetails{Payload: map[string][]string{"login": {"Markedlast"}}, Browser: map[string]string{"address": "192.0.2.78"}}
	for name, handle := range map[string]func(EventDetails) error{
		"click": late.HandleClickedLink, "form": late.HandleFormSubmit, "report": late.HandleEmailReport, "attachment": late.HandleAttachmentOpened,
	} {
		if err := handle(details); err == nil {
			t.Errorf("the %s was recorded", name)
		}
	}
	if err := late.UpdateGeo("192.0.2.78"); !errors.Is(err, gorm.ErrRecordNotFound) {
		t.Errorf("the address of a late visitor: %v", err)
	}
	// A report by hand, which knows the new ID
	now := resultsOf(t, c.Id)[0]
	if err := now.HandleEmailReport(EventDetails{}); !errors.Is(err, ErrPersonalDataRemoved) {
		t.Errorf("a report by hand: %v", err)
	}
	if after := mustStats(t, c.Id); after != stats {
		t.Errorf("statistics changed from %+v to %+v", stats, after)
	}
	if n := count(t, "events"); n != events {
		t.Errorf("%d events, want %d", n, events)
	}
	if n := inFile(t, path, "192.0.2.78"); n > 0 {
		t.Errorf("the address of the late visitor is in the file %d times", n)
	}
	// Webhooks are called in the background, so wait for one that has to come
	must(t, other.Results[0].HandleClickedLink(EventDetails{}))
	for wait := time.After(5 * time.Second); ; {
		select {
		case body := <-received:
			if !strings.Contains(body, fmt.Sprintf(`"campaign_id":%d,`, other.Id)) {
				t.Errorf("a webhook got %s", body)
			}
			wait = time.After(300 * time.Millisecond)
			other.Id = -1
			continue
		case <-wait:
			if other.Id != -1 {
				t.Error("the webhook of the other campaign never came")
			}
		}
		break
	}
	if _, err := ResumeCampaign(c.Id, 1, ResumeOptions{}); !errors.Is(err, ErrPersonalDataRemoved) {
		t.Errorf("resuming the campaign: %v", err)
	}
}

func TestGroupsOfACampaign(t *testing.T) {
	useDatabaseFile(t, nil)
	c, g := smsCampaign(t, "Old", 3)
	// Campaigns of earlier versions have no record of their groups, and the
	// names of groups change
	must(t, db.Where("campaign_id=?", c.Id).Delete(&CampaignRevision{}).Error)
	g.Name = "Renamed"
	g.Targets[0].Email = strings.ToUpper(g.Targets[0].Email)
	must(t, PutGroup(g))
	larger := marked("Larger", 5)
	must(t, PostGroup(larger))
	must(t, PostGroup(&Group{Name: "Others", UserId: 1, Targets: []Target{{BaseRecipient: BaseRecipient{Email: "x@example.com"}}}}))
	theirs := marked("Theirs", 3)
	theirs.UserId = 2
	must(t, PostGroup(theirs))
	gs, err := GetCampaignGroups(c.Id, 1)
	must(t, err)
	want := []CampaignGroup{{Id: g.Id, Name: "Renamed", NumTargets: 3, InCampaign: 3}, {Id: larger.Id, Name: "Larger", NumTargets: 5, InCampaign: 3}}
	if !reflect.DeepEqual(gs, want) {
		t.Errorf("groups %+v, want %+v", gs, want)
	}
	if _, err := GetCampaignGroups(c.Id, 2); !errors.Is(err, gorm.ErrRecordNotFound) {
		t.Errorf("somebody else's campaign: %v", err)
	}
}

func TestLaunchedCampaignHasPersonalData(t *testing.T) {
	useDatabaseFile(t, nil)
	c, g := smsCampaign(t, "First", 3)
	must(t, CompleteCampaign(c.Id, 1))
	must(t, RemovePersonalData(c.Id, 1, nil))
	done, err := GetCampaign(c.Id, 1)
	must(t, err)
	// The API takes a whole campaign, so somebody may send this one again
	again := Campaign{Name: "Second", CampaignType: CampaignTypeSMS, URL: done.URL, Page: done.Page, Groups: []Group{*g}, PersonalDataRemoved: done.PersonalDataRemoved}
	must(t, PostCampaign(&again, 1))
	stored, err := GetCampaign(again.Id, 1)
	must(t, err)
	if stored.PersonalDataRemoved != nil || !strings.HasPrefix(stored.Results[0].Email, "person") {
		t.Errorf("a new campaign is marked as one without personal data: %+v", stored.PersonalDataRemoved)
	}
}
