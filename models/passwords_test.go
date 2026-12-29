package models

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"time"

	"gopkg.in/check.v1"
	"gorm.io/gorm"
)

const passwordPage = `<html><body><form>
<input name="login"><input type="hidden" name="lang" value="pl"><textarea name="note"></textarea>
<input type="password" name="pw"><input type="text" name="haslo2"><button name="go">OK</button>
<input type="hidden" name="data"><input type="hidden" name="csrf_token" value="public"><input type="hidden" name="who" value="{{.Email}}">
</form><div><input type="password" name="pin"><input name="kod"><input type="password" name="kod"></div></body></html>`

// passwordCampaign returns a campaign with the page above.
func (s *ModelsSuite) passwordCampaign(ch *check.C, capture bool) Campaign {
	c := s.createCampaign(ch)
	p := c.Page
	p.UserId, p.HTML, p.CaptureCredentials, p.CapturePasswords = 1, passwordPage, true, capture
	ch.Assert(p.Validate(), check.IsNil)
	ch.Assert(db.Save(&p).Error, check.IsNil)
	ch.Assert(db.Model(&Campaign{}).Where("id=?", c.Id).Update("url", "https://portal.example.com/?ref=mail").Error, check.IsNil)
	return c
}

func submission() url.Values {
	return url.Values{
		RecipientParameter: {"abc1234"}, "__original_url": {"https://portal.example.com/"},
		"login": {"jan"}, "lang": {"pl"}, "note": {"hej"}, "go": {""}, "ref": {"mail"},
		"password": {"Tajne-Haslo-1"}, "haslo2": {"Tajne-Haslo-2"}, "x_unknown": {"Tajne-Haslo-3"},
	}
}

func lastDetails(ch *check.C, cid int64) (string, EventDetails) {
	e := Event{}
	ch.Assert(db.Where("campaign_id=?", cid).Last(&e).Error, check.IsNil)
	d := EventDetails{}
	ch.Assert(json.Unmarshal([]byte(e.Details), &d), check.IsNil)
	return e.Details, d
}

// noSecrets checks a text for the passwords, also encoded ones.
func noSecrets(ch *check.C, text string) {
	for _, field := range []string{"password", "haslo2", "x_unknown"} {
		secret := submission().Get(field)
		for i := 0; i < 3; i++ {
			// What base64 makes of it, wherever it begins
			encoded := base64.StdEncoding.EncodeToString([]byte(strings.Repeat(" ", i) + secret))
			ch.Check(strings.Contains(text, encoded[4:len(encoded)-4]), check.Equals, false, check.Commentf(field))
		}
		ch.Check(strings.Contains(text, secret), check.Equals, false, check.Commentf(field))
	}
}

func (s *ModelsSuite) TestPasswordsAreStoredEncrypted(ch *check.C) {
	defer clearReadKeys()
	code, _ := newReadKey(ch, 1)
	received := make(chan string, 1)
	hook := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		received <- string(b)
	}))
	defer hook.Close()
	c := s.passwordCampaign(ch, true)
	ch.Assert(PostWebhook(&Webhook{Name: "hook", URL: hook.URL, IsActive: true}), check.IsNil)
	defer db.Session(&gorm.Session{AllowGlobalUpdate: true}).Delete(&Webhook{})

	r := c.Results[0]
	ch.Assert(r.HandleFormSubmit(EventDetails{Payload: submission(), Browser: map[string]string{"address": "192.0.2.1"}}), check.IsNil)
	stored, d := lastDetails(ch, c.Id)
	noSecrets(ch, stored)
	select {
	case sent := <-received:
		noSecrets(ch, sent)
	case <-time.After(5 * time.Second):
		ch.Error("the webhook got nothing")
	}
	ch.Assert(d.Payload, check.DeepEquals, url.Values{
		RecipientParameter: {"abc1234"}, "__original_url": {"https://portal.example.com/"},
		"login": {"jan"}, "lang": {"pl"}, "note": {"hej"}, "go": {""}, "ref": {"mail"},
	})
	ch.Assert(d.Sealed.Fields, check.DeepEquals, []string{"haslo2", "password"})
	ch.Assert(d.Sealed.Others, check.Equals, 1)
	values, err := openSealed(code, c.Id, r.Email, d.Sealed)
	ch.Assert(err, check.IsNil)
	ch.Assert(values, check.DeepEquals, url.Values{"password": {"Tajne-Haslo-1"}, "haslo2": {"Tajne-Haslo-2"}, "x_unknown": {"Tajne-Haslo-3"}})
	ch.Assert(d.Browser["address"], check.Equals, "192.0.2.1")
}

// A script on the page can send them with any request.
func (s *ModelsSuite) TestPasswordsOfOtherVisitsAreEncrypted(ch *check.C) {
	defer clearReadKeys()
	newReadKey(ch, 1)
	c := s.passwordCampaign(ch, true)
	for _, handle := range []func(*Result, EventDetails) error{(*Result).HandleEmailOpened, (*Result).HandleClickedLink, (*Result).HandleEmailReport, (*Result).HandleAttachmentOpened} {
		ch.Assert(handle(&c.Results[1], EventDetails{Payload: submission()}), check.IsNil)
		stored, d := lastDetails(ch, c.Id)
		noSecrets(ch, stored)
		ch.Assert(d.Sealed, check.NotNil)
	}
	// The usual visit has nothing to hide
	ch.Assert(c.Results[2].HandleClickedLink(EventDetails{Payload: url.Values{RecipientParameter: {"abc1234"}, "ref": {"mail"}}}), check.IsNil)
	_, d := lastDetails(ch, c.Id)
	ch.Assert(d.Sealed, check.IsNil)
	ch.Assert(d.Payload.Get("ref"), check.Equals, "mail")
}

// Pages from before the upgrade may save passwords of a user without a code.
func (s *ModelsSuite) TestPasswordsWithoutAReadCodeAreNotSaved(ch *check.C) {
	c := s.passwordCampaign(ch, true)
	r := c.Results[0]
	ch.Assert(r.HandleFormSubmit(EventDetails{Payload: submission()}), check.IsNil)
	stored, d := lastDetails(ch, c.Id)
	noSecrets(ch, stored)
	ch.Assert(d.Payload.Get("login"), check.Equals, "jan")
	ch.Assert(d.Sealed.Fields, check.DeepEquals, []string{"haslo2", "password"})
	ch.Assert(d.Sealed.Others, check.Equals, 1)
	ch.Assert(d.Sealed.Key+d.Sealed.Data, check.Equals, "")
	ch.Assert(r.Status, check.Equals, EventDataSubmit)
}

func (s *ModelsSuite) TestPasswordsAreLeftOutUnlessWanted(ch *check.C) {
	defer clearReadKeys()
	newReadKey(ch, 1)
	c := s.passwordCampaign(ch, false)
	ch.Assert(c.Results[0].HandleFormSubmit(EventDetails{Payload: submission()}), check.IsNil)
	_, d := lastDetails(ch, c.Id)
	// The page then has no field with the name password
	ch.Assert(d.Sealed, check.DeepEquals, &Sealed{Id: d.Sealed.Id, Fields: []string{"haslo2"}, Others: 1})
	ch.Assert(d.Payload.Has("password") || d.Payload.Has("haslo2"), check.Equals, false)
	// Other fields are kept as before
	ch.Assert(d.Payload.Get("x_unknown"), check.Equals, "Tajne-Haslo-3")
	ch.Assert(d.Payload.Get("login"), check.Equals, "jan")
}

func (s *ModelsSuite) TestPasswordsOfADeletedPageAreLeftOut(ch *check.C) {
	c := s.passwordCampaign(ch, true)
	ch.Assert(db.Where("id=?", c.PageId).Delete(&Page{}).Error, check.IsNil)
	ch.Assert(c.Results[0].HandleClickedLink(EventDetails{Payload: submission()}), check.IsNil)
	stored, _ := lastDetails(ch, c.Id)
	noSecrets(ch, stored[:strings.Index(stored, "x_unknown")])
}

func (s *ModelsSuite) TestPasswordNames(ch *check.C) {
	for name, want := range map[string]bool{
		"password": true, "password_2": true, "Passwd": true, "newPassword": true, "userpass": true, "pwd": true, "hasło": true, "noweHaslo": true, "haslo1": true, "pass": true,
		"login": false, "passport": false, "passenger": false, "hasLogo": false, "email": false, "pin": false,
	} {
		ch.Check(passwordName.MatchString(name), check.Equals, want, check.Commentf(name))
	}
	for name, want := range map[string]bool{"pin": true, "otp_code": true, "secret": true, "password": true, "shipping": false, "login": false} {
		ch.Check(secretName.MatchString(name), check.Equals, want, check.Commentf(name))
	}
}

// The limit for each recipient covers encrypted data as well.
func (s *ModelsSuite) TestEncryptedDataIsLimited(ch *check.C) {
	defer clearReadKeys()
	newReadKey(ch, 1)
	c := s.passwordCampaign(ch, true)
	for i := 0; i < 20; i++ {
		ch.Assert(c.Results[3].HandleFormSubmit(EventDetails{Payload: url.Values{"password": {strings.Repeat("x", 90_000)}}}), check.IsNil)
	}
	size := 0
	ch.Assert(db.Raw("select sum(length(details)) from events where campaign_id=?", c.Id).Scan(&size).Error, check.IsNil)
	ch.Assert(size > 500_000 && size < maxVisitDetails+20*1000, check.Equals, true, check.Commentf("%d bytes", size))
}

func (s *ModelsSuite) TestCampaignsSavingPasswordsNeedAReadCode(ch *check.C) {
	defer clearReadKeys()
	c := s.createCampaignDependencies(ch)
	ch.Assert(db.Model(&Page{}).Where("name=?", c.Page.Name).Update("capture_passwords", true).Error, check.IsNil)
	ch.Assert(PostCampaign(&c, 1), check.Equals, ErrNoReadKey)
	newReadKey(ch, 1)
	ch.Assert(PostCampaign(&c, 1), check.IsNil)
}

// Scripts send passwords in many ways. None of them may be stored as it is,
// whether the page saves passwords or not.
func (s *ModelsSuite) TestPasswordsSentByScripts(ch *check.C) {
	defer clearReadKeys()
	code, _ := newReadKey(ch, 1)
	c := s.passwordCampaign(ch, true)
	for _, capture := range []bool{true, false} {
		ch.Assert(db.Model(&Page{}).Where("id=?", c.PageId).Update("capture_passwords", capture).Error, check.IsNil)
		for what, payload := range map[string]url.Values{
			"JSON as the name of a field":         {`{"login":"jan","password":"Sekret123"}`: {""}},
			"JSON without a name for it":          {`{"u":"jan","p":"Sekret123"}`: {""}},
			"JSON cut at an equals sign":          {`{"u":"jan","p":"Sekret123`: {`"}`}},
			"an & within the password":            {"password": {"ab"}, "Sekret123": {""}},
			"a password field without a form":     {"pin": {"Sekret123"}},
			"two fields with the same name":       {"kod": {"jan", "Sekret123"}},
			"a hidden field filled by a script":   {"data": {"Sekret123"}, "login": {"jan"}},
			"a hidden field with another value":   {"csrf_token": {"Sekret123"}},
			"a field named like the password one": {"NewPassword": {"Sekret123"}},
		} {
			note := check.Commentf("%s, capture: %v", what, capture)
			ch.Assert(c.Results[0].HandleFormSubmit(EventDetails{Payload: payload}), check.IsNil)
			stored, d := lastDetails(ch, c.Id)
			ch.Check(strings.Contains(stored, "Sekret123"), check.Equals, false, note)
			ch.Assert(d.Sealed, check.NotNil, note)
			ch.Check(d.Sealed.Data != "", check.Equals, capture, note)
			if capture {
				values, err := openSealed(code, c.Id, c.Results[0].Email, d.Sealed)
				ch.Assert(err, check.IsNil)
				ch.Check(strings.Contains(fmt.Sprint(values), "Sekret123"), check.Equals, true, note)
			}
		}
		// What the page itself contains is no secret, and neither is what
		// other sites add to links
		plain := url.Values{"csrf_token": {"public"}, "who": {"jan@example.com"}, "fbclid": {"IwAR0"}, "utm_source": {"mail"}, "login": {"jan"}}
		ch.Assert(c.Results[1].HandleFormSubmit(EventDetails{Payload: plain}), check.IsNil)
		_, d := lastDetails(ch, c.Id)
		ch.Check(d.Sealed, check.IsNil)
		ch.Check(d.Payload, check.DeepEquals, plain)
	}
}

// The length of a password says a lot about it.
func (s *ModelsSuite) TestTheLengthOfAPasswordIsHidden(ch *check.C) {
	defer clearReadKeys()
	_, k := newReadKey(ch, 1)
	sizes := map[int]bool{}
	for _, n := range []int{1, 8, 20, 100} {
		sealed, err := k.seal(1, "jan@example.com", url.Values{"password": {strings.Repeat("x", n)}})
		ch.Assert(err, check.IsNil)
		sizes[len(sealed.Data)] = true
	}
	ch.Assert(sizes, check.HasLen, 1)
}

func (s *ModelsSuite) TestSwitchingToAPageSavingPasswordsNeedsAReadCode(ch *check.C) {
	defer clearReadKeys()
	c := s.createCampaign(ch)
	p := Page{Name: "Saves passwords", UserId: 1, HTML: passwordPage}
	ch.Assert(PostPage(&p), check.IsNil)
	ch.Assert(db.Model(&Page{}).Where("id=?", p.Id).Update("capture_passwords", true).Error, check.IsNil)
	u := CampaignUpdate{Page: &p}
	ch.Assert(UpdateCampaign(c.Id, 1, u), check.Equals, ErrNoReadKey)
	newReadKey(ch, 1)
	ch.Assert(UpdateCampaign(c.Id, 1, u), check.IsNil)
}
