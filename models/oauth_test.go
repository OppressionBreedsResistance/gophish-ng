package models

import (
	"errors"
	"net/url"
	"strings"
	"time"

	check "gopkg.in/check.v1"
)

func oauthProfile(name string) SMTP {
	return SMTP{Name: name, UserId: 1, Host: "smtp.gmail.com:587", FromAddress: "jan@gmail.com", Username: "jan@gmail.com",
		Password: "left over", AuthType: AuthGoogle, OAuthClientID: "client", OAuthClientSecret: "secret"}
}

func connect(ch *check.C, s SMTP, access string, expiry time.Time) {
	ch.Assert(db.Create(&OAuthGrant{Kind: KindSending, OwnerId: s.Id, Account: s.Username, RefreshToken: "refresh", AccessToken: access, Expiry: expiry}).Error, check.IsNil)
}

func (s *ModelsSuite) TestOAuthProfileValidation(ch *check.C) {
	good := oauthProfile("x")
	ch.Assert(good.Validate(), check.IsNil)
	for _, change := range []func(*SMTP){
		func(p *SMTP) { p.Username = "" },
		func(p *SMTP) { p.OAuthClientID = "" },
		func(p *SMTP) { p.OAuthClientSecret = "" },
		func(p *SMTP) { p.IgnoreCertErrors = true },
		func(p *SMTP) { p.AuthType = "yahoo" },
		func(p *SMTP) { p.AuthType, p.OAuthTenant = AuthMicrosoft, "../evil" },
	} {
		p := oauthProfile("x")
		change(&p)
		ch.Assert(p.Validate(), check.NotNil, check.Commentf("%+v", p))
	}
}

func (s *ModelsSuite) TestOAuthConnectionFollowsTheProfile(ch *check.C) {
	p := oauthProfile("gmail")
	ch.Assert(PostSMTP(&p), check.IsNil)
	ch.Assert(p.Password, check.Equals, "")
	ch.Assert(p.OAuthConnected, check.Equals, false)
	connect(ch, p, "access", time.Now().Add(time.Hour))

	// Changes that have nothing to do with the account keep it connected.
	p.Name, p.OAuthClientSecret = "gmail 2", "rotated"
	ch.Assert(PutSMTP(&p), check.IsNil)
	ch.Assert(p.OAuthConnected, check.Equals, true)
	got, err := GetSMTPByName("gmail 2", 1)
	ch.Assert(err, check.IsNil)
	ch.Assert(got.OAuthConnected, check.Equals, true)
	ch.Assert(got.OAuthAccount, check.Equals, "jan@gmail.com")

	// Another account or client is a new connection.
	p.Username = "ewa@gmail.com"
	ch.Assert(PutSMTP(&p), check.IsNil)
	ch.Assert(p.OAuthConnected, check.Equals, false)
	var n int64
	ch.Assert(db.Model(&OAuthGrant{}).Count(&n).Error, check.IsNil)
	ch.Assert(n, check.Equals, int64(0))

	connect(ch, p, "access", time.Now().Add(time.Hour))
	ch.Assert(DeleteSMTP(p.Id, 1), check.IsNil)
	ch.Assert(db.Model(&OAuthGrant{}).Count(&n).Error, check.IsNil)
	ch.Assert(n, check.Equals, int64(0))
}

func (s *ModelsSuite) TestOAuthSignInToMailServer(ch *check.C) {
	p := oauthProfile("gmail")
	ch.Assert(PostSMTP(&p), check.IsNil)
	connect(ch, p, "good-token", time.Now().Add(time.Hour))
	f := &fakeSMTP{auth: "LOGIN PLAIN XOAUTH2"}
	d, stop := f.start(ch)
	defer stop()
	d.Username, d.oauth = p.Username, p.Access()
	sender, err := d.Dial()
	ch.Assert(err, check.IsNil)
	ch.Assert(sender.Close(), check.IsNil)

	// A token the server refuses isn't used again.
	ch.Assert(db.Model(&OAuthGrant{}).Where("owner_id=?", p.Id).Update("access_token", "refused-token").Error, check.IsNil)
	_, err = d.Dial()
	ch.Assert(err, check.ErrorMatches, "(?s).*535.*not accepted.*")
	t := OAuthGrant{}
	ch.Assert(db.First(&t, "owner_id=?", p.Id).Error, check.IsNil)
	ch.Assert(t.AccessToken, check.Equals, "")
	ch.Assert(t.RefreshToken, check.Equals, "refresh")
	heard := f.heard()
	ch.Assert(strings.Contains(heard, "user=jan@gmail.com\x01auth=Bearer good-token\x01\x01"), check.Equals, true, check.Commentf("%q", heard))
}

func (s *ModelsSuite) TestOAuthNeedsEncryptionAndSupport(ch *check.C) {
	d := &Dialer{}
	for _, f := range []*fakeSMTP{{auth: "XOAUTH2", noTLS: true}, {auth: "PLAIN LOGIN"}} {
		var stop func()
		d, stop = f.start(ch)
		d.oauth = &OAuthAccess{Token: func() (string, error) { return "good-token", nil }, Refused: func(string) {}}
		_, err := d.Dial()
		ch.Assert(err, check.NotNil)
		stop()
		ch.Assert(strings.Contains(f.heard(), "AUTH"), check.Equals, false)
	}
}

func (s *ModelsSuite) TestOAuthProfileMustBeConnected(ch *check.C) {
	p := oauthProfile("gmail")
	ch.Assert(PostSMTP(&p), check.IsNil)
	_, err := p.Access().Token()
	ch.Assert(errors.Is(err, ErrSMTPNotConnected), check.Equals, true)

	c := s.createCampaignDependencies(ch)
	c.SMTP = p
	ch.Assert(PostCampaign(&c, 1), check.Equals, ErrSMTPNotConnected)

	// Nobody can send with the account of another user.
	connect(ch, p, "good-token", time.Now().Add(time.Hour))
	p.UserId = 2
	_, err = p.Access().Token()
	ch.Assert(errors.Is(err, ErrSMTPNotConnected), check.Equals, true)
	c = s.createCampaignDependencies(ch)
	p.UserId = 1
	c.SMTP = p
	ch.Assert(PostCampaign(&c, 1), check.IsNil)

	// The connection was lost since then.
	ch.Assert(CompleteCampaign(c.Id, 1), check.IsNil)
	ch.Assert(db.Where("owner_id=?", p.Id).Delete(&OAuthGrant{}).Error, check.IsNil)
	_, err = ResumeCampaign(c.Id, 1, ResumeOptions{SendRemaining: true})
	ch.Assert(err, check.Equals, ErrSMTPNotConnected)
	_, err = ResumeCampaign(c.Id, 1, ResumeOptions{})
	ch.Assert(err, check.IsNil)
	ch.Assert(UpdateCampaign(c.Id, 1, CampaignUpdate{SMTP: &p}), check.Equals, ErrSMTPNotConnected)
}

func (s *ModelsSuite) TestOAuthStartURL(ch *check.C) {
	p := oauthProfile("ms")
	p.AuthType, p.OAuthTenant = AuthMicrosoft, "contoso.com"
	ch.Assert(PostSMTP(&p), check.IsNil)
	link, err := StartOAuth(KindSending, p.Id, 1, "https://localhost:3333/oauth/callback")
	ch.Assert(err, check.IsNil)
	u, err := url.Parse(link)
	ch.Assert(err, check.IsNil)
	q := u.Query()
	ch.Assert(u.Host+u.Path, check.Equals, "login.microsoftonline.com/contoso.com/oauth2/v2.0/authorize")
	ch.Assert(q.Get("redirect_uri"), check.Equals, "https://localhost:3333/oauth/callback")
	ch.Assert(strings.Contains(q.Get("scope"), "https://outlook.office.com/SMTP.Send"), check.Equals, true)
	ch.Assert(strings.Contains(q.Get("scope"), "offline_access"), check.Equals, true)
	ch.Assert(q.Get("code_challenge_method"), check.Equals, "S256")
	ch.Assert(strings.Contains(link, "secret"), check.Equals, false)
	for _, bad := range []string{"", "https://evil.example/", "javascript:alert(1)//oauth/callback", "https://x/oauth/callback?a=b"} {
		_, err = StartOAuth(KindSending, p.Id, 1, bad)
		ch.Assert(err, check.NotNil, check.Commentf(bad))
	}
	_, err = StartOAuth(KindSending, p.Id, 2, "https://localhost:3333/oauth/callback")
	ch.Assert(err, check.NotNil)
}

func (s *ModelsSuite) TestOAuthMailbox(ch *check.C) {
	mailbox := func() IMAP {
		return IMAP{Host: "127.0.0.1", Port: 993, TLS: true, Username: "soc@gmail.com", Password: "left over", AuthType: AuthGoogle, OAuthClientID: "client", OAuthClientSecret: "secret"}
	}
	for _, change := range []func(*IMAP){
		func(im *IMAP) { im.TLS = false },
		func(im *IMAP) { im.IgnoreCertErrors = true },
		func(im *IMAP) { im.OAuthClientID = "" },
		func(im *IMAP) { im.AuthType = "" },
	} {
		im := mailbox()
		im.Password = ""
		change(&im)
		ch.Assert(im.Validate(), check.NotNil, check.Commentf("%+v", im))
	}
	connected := func() bool {
		ims, err := GetIMAP(1)
		ch.Assert(err, check.IsNil)
		ch.Assert(ims, check.HasLen, 1)
		return ims[0].OAuthConnected
	}
	im := mailbox()
	ch.Assert(PostIMAP(&im, 1), check.IsNil)
	ch.Assert(im.Password, check.Equals, "")
	ch.Assert(connected(), check.Equals, false)
	_, err := im.Access().Token()
	ch.Assert(err, check.Equals, ErrIMAPNotConnected)

	// The profile with the same ID is not the same account
	ch.Assert(db.Create(&OAuthGrant{Kind: KindSending, OwnerId: 1, Expiry: time.Now().Add(time.Hour)}).Error, check.IsNil)
	ch.Assert(connected(), check.Equals, false)
	ch.Assert(db.Create(&OAuthGrant{Kind: KindReports, OwnerId: 1, Account: "soc@gmail.com", AccessToken: "good-token", Expiry: time.Now().Add(time.Hour)}).Error, check.IsNil)
	im = mailbox()
	im.Folder = "Reports"
	ch.Assert(PostIMAP(&im, 1), check.IsNil)
	ch.Assert(connected(), check.Equals, true)
	token, err := im.Access().Token()
	ch.Assert(err, check.IsNil)
	ch.Assert(token, check.Equals, "good-token")

	im = mailbox()
	im.Username = "other@gmail.com"
	ch.Assert(PostIMAP(&im, 1), check.IsNil)
	ch.Assert(connected(), check.Equals, false)
	var n int64
	ch.Assert(db.Model(&OAuthGrant{}).Count(&n).Error, check.IsNil)
	ch.Assert(n, check.Equals, int64(1))

	im = mailbox()
	im.AuthType, im.Username = AuthMicrosoft, "soc@contoso.com"
	ch.Assert(PostIMAP(&im, 1), check.IsNil)
	link, err := StartOAuth(KindReports, 1, 1, "https://localhost:3333/oauth/callback")
	ch.Assert(err, check.IsNil)
	ch.Assert(strings.Contains(link, "IMAP.AccessAsUser.All"), check.Equals, true)
	ch.Assert(strings.Contains(link, "SMTP.Send"), check.Equals, false)
	_, err = StartOAuth(KindReports, 1, 2, "https://localhost:3333/oauth/callback")
	ch.Assert(err, check.NotNil)
}
