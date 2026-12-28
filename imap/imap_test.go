package imap

import (
	"bytes"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/OppressionBreedsResistance/gophish-ng/config"
	"github.com/OppressionBreedsResistance/gophish-ng/models"
	goimap "github.com/emersion/go-imap"
	"github.com/emersion/go-imap/backend/memory"
	"github.com/emersion/go-imap/server"
	"github.com/emersion/go-sasl"
	"github.com/jordan-wright/email"
	"golang.org/x/oauth2"
)

// mailServer is an IMAP server with one mailbox.
type mailServer struct {
	*server.Server
	port  uint16
	inbox *memory.Mailbox
}

func startMailServer(t *testing.T, prepare func(*server.Server)) *mailServer {
	t.Helper()
	be := memory.New()
	user, err := be.Login(nil, "username", "password")
	if err != nil {
		t.Fatal(err)
	}
	inbox, err := user.GetMailbox("INBOX")
	if err != nil {
		t.Fatal(err)
	}
	s := server.New(be)
	s.AllowInsecureAuth = true
	if prepare != nil {
		prepare(s)
	}
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := uint16(l.Addr().(*net.TCPAddr).Port)
	if s.TLSConfig != nil {
		l = tls.NewListener(l, s.TLSConfig)
	}
	go func() { _ = s.Serve(l) }()
	t.Cleanup(func() { _ = s.Close() })
	return &mailServer{Server: s, port: port, inbox: inbox.(*memory.Mailbox)}
}

func (s *mailServer) deliver(t *testing.T, text string) {
	t.Helper()
	msg := "From: Jan <jan@example.com>\r\nTo: security@example.com\r\nSubject: FW: suspicious\r\nContent-Type: text/plain\r\n\r\n" + text + "\r\n"
	if err := s.inbox.CreateMessage(nil, time.Now(), bytes.NewBufferString(msg)); err != nil {
		t.Fatal(err)
	}
}

func (s *mailServer) settings() models.IMAP {
	return models.IMAP{UserId: 1, Enabled: true, Host: "127.0.0.1", Port: s.port, Username: "username", Password: "password", Folder: "INBOX"}
}

func setupModels(t *testing.T) {
	t.Helper()
	err := models.Setup(&config.Config{DBName: "sqlite3", DBPath: ":memory:", MigrationsPath: "../db/db_sqlite3/migrations/"})
	if err != nil {
		t.Fatal(err)
	}
}

// startCampaign returns the recipients of a new campaign.
func startCampaign(t *testing.T) []models.Result {
	t.Helper()
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	g := models.Group{Name: "Group", UserId: 1}
	for i := range 3 {
		g.Targets = append(g.Targets, models.Target{BaseRecipient: models.BaseRecipient{Email: fmt.Sprintf("r%d@example.com", i)}})
	}
	check(models.PostGroup(&g))
	tpl := models.Template{Name: "Template", UserId: 1, Subject: "s", Text: "{{.URL}}", HTML: "{{.URL}}"}
	check(models.PostTemplate(&tpl))
	p := models.Page{Name: "Page", UserId: 1, HTML: "<html></html>"}
	check(models.PostPage(&p))
	s := models.SMTP{Name: "SMTP", UserId: 1, Host: "example.com:25", FromAddress: "a@example.com"}
	check(models.PostSMTP(&s))
	c := models.Campaign{Name: "Campaign", UserId: 1, Template: tpl, Page: p, SMTP: s, Groups: []models.Group{g}, URL: "https://portal.example/login?b=1&z=2"}
	check(models.PostCampaign(&c, 1))
	c, err := models.GetCampaign(c.Id, 1)
	check(err)
	return c.Results
}

func TestReportedEmailsAreCounted(t *testing.T) {
	setupModels(t)
	results := startCampaign(t)
	s := startMailServer(t, nil)
	link := func(r models.Result) string {
		return fmt.Sprintf("https://portal.example/login?b=1&%s=%s&z=2", models.RecipientParameter, r.RId)
	}
	s.deliver(t, "Is this real? "+link(results[0]))
	// Microsoft Defender rewrites the links of emails it delivers
	s.deliver(t, "https://eur01.safelinks.protection.outlook.com/?url="+url.QueryEscape(link(results[1]))+"&data=05")
	checkForNewEmails(s.settings())
	for i, want := range []bool{true, true, false} {
		r, err := models.GetResult(results[i].RId)
		if err != nil {
			t.Fatal(err)
		}
		if r.Reported != want {
			t.Errorf("recipient %d: reported=%v", i, r.Reported)
		}
	}
}

func TestOnlyReportsFromTheDomainCount(t *testing.T) {
	setupModels(t)
	results := startCampaign(t)
	for i, domain := range []string{"other.example", "ample.com", "Example.com"} {
		s := startMailServer(t, nil) // the emails come from Jan <jan@example.com>
		s.deliver(t, "?keyname="+results[i].RId)
		im := s.settings()
		im.RestrictDomain = domain
		checkForNewEmails(im)
		r, err := models.GetResult(results[i].RId)
		if err != nil {
			t.Fatal(err)
		}
		if r.Reported != (domain == "Example.com") {
			t.Errorf("%s: reported=%v", domain, r.Reported)
		}
	}
}

func TestMatchEmail(t *testing.T) {
	for text, want := range map[string]string{
		"https://x.example/?keyname=AbC1234":                       "AbC1234",
		"https://x.example/?a=b&amp;keyname=AbC1234&amp;c=d":       "AbC1234",
		"https://x.example/track?keyname=3DAbC1234":                "AbC1234",
		"https://x.example/?keyname=3Dabcde&c=d":                   "3Dabcde",
		"https://safe.example/?url=x%2F%3Fkeyname%3DAbC1234%26":    "AbC1234",
		"https://safe.example/?url=x%252F%253Fkeyname%253DAbC1234": "AbC1234",
		"https://x.example/?rid=AbC1234":                           "",
		"https://x.example/?keyname=AbC":                           "",
	} {
		got, err := matchEmail(&email.Email{Text: []byte(text)})
		if err != nil {
			t.Fatal(err)
		}
		if want == "" && len(got) != 0 || want != "" && (len(got) != 1 || !got[want]) {
			t.Errorf("%s: %v", text, got)
		}
	}
}

// Other programs change the mailbox too, so the emails found must not be
// recognised by their place in it.
func TestOnlyTheReportedEmailIsDeleted(t *testing.T) {
	s := startMailServer(t, nil)
	s.deliver(t, "first")
	s.deliver(t, "second")
	s.deliver(t, "third")
	mbox := Mailbox{Host: net.JoinHostPort("127.0.0.1", strconv.Itoa(int(s.port))), User: "username", Pwd: "password", Folder: "INBOX"}
	found, err := mbox.GetUnread(true, false)
	if err != nil || len(found) != 3 {
		t.Fatalf("%d %v", len(found), err)
	}
	s.inbox.Messages = s.inbox.Messages[1:]
	if err := mbox.DeleteEmails([]uint32{found[1].UID}); err != nil {
		t.Fatal(err)
	}
	if err := mbox.MarkAsUnread([]uint32{found[2].UID}); err != nil {
		t.Fatal(err)
	}
	for _, m := range s.inbox.Messages {
		has := func(flag string) bool {
			for _, f := range m.Flags {
				if f == flag {
					return true
				}
			}
			return false
		}
		if has(`\Deleted`) != (m.Uid == found[1].UID) {
			t.Errorf("message %d has the flags %v", m.Uid, m.Flags)
		}
		if m.Uid == found[2].UID && has(`\Seen`) {
			t.Error("not marked as unread")
		}
	}
}

// xoauth2Server takes one access token, like the mail servers of Google do.
type xoauth2Server struct {
	conn   server.Conn
	good   *string
	given  *[]string
	failed bool
}

func (x *xoauth2Server) Next(response []byte) ([]byte, bool, error) {
	if x.failed {
		return nil, false, errors.New("Invalid credentials (Failure)") //nolint:staticcheck // as Gmail says it
	}
	if response == nil {
		return []byte{}, false, nil
	}
	*x.given = append(*x.given, string(response))
	if string(response) != "user=soc@gmail.com\x01auth=Bearer "+*x.good+"\x01\x01" {
		x.failed = true
		return []byte(`{"status":"400"}`), false, nil
	}
	user, err := x.conn.Server().Backend.Login(nil, "username", "password")
	if err != nil {
		return nil, false, err
	}
	x.conn.Context().State = goimap.AuthenticatedState
	x.conn.Context().User = user
	return nil, true, nil
}

func TestMailboxOfGoogleAccount(t *testing.T) {
	setupModels(t)
	results := startCampaign(t)

	// hands out access-1, access-2 and so on
	calls, revoked := 0, false
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		calls++
		w.Header().Set("Content-Type", "application/json")
		if revoked {
			w.WriteHeader(http.StatusBadRequest)
			_, _ = fmt.Fprint(w, `{"error":"invalid_grant"}`)
			return
		}
		_, _ = fmt.Fprintf(w, `{"access_token":"access-%d","refresh_token":"refresh","expires_in":3599,"token_type":"Bearer"}`, calls)
	}))
	defer provider.Close()
	before := models.OAuthEndpoints[models.AuthGoogle]
	models.OAuthEndpoints[models.AuthGoogle] = oauth2.Endpoint{AuthURL: provider.URL, TokenURL: provider.URL, AuthStyle: oauth2.AuthStyleInParams}
	defer func() { models.OAuthEndpoints[models.AuthGoogle] = before }()

	certs := httptest.NewTLSServer(http.NotFoundHandler())
	defer certs.Close()
	trustedRoots = x509.NewCertPool()
	trustedRoots.AddCert(certs.Certificate())
	defer func() { trustedRoots = nil }()

	good, given := "access-1", []string{}
	s := startMailServer(t, func(s *server.Server) {
		s.TLSConfig = &tls.Config{Certificates: certs.TLS.Certificates}
		s.EnableAuth("XOAUTH2", func(conn server.Conn) sasl.Server {
			return &xoauth2Server{conn: conn, good: &good, given: &given}
		})
	})
	im := s.settings()
	im.TLS, im.Username, im.Password = true, "soc@gmail.com", ""
	im.AuthType, im.OAuthClientID, im.OAuthClientSecret = models.AuthGoogle, "client", "secret"
	if err := models.PostIMAP(&im, 1); err != nil {
		t.Fatal(err)
	}
	validate := func() error { c := im; return Validate(&c) }
	if err := validate(); !errors.Is(err, models.ErrIMAPNotConnected) {
		t.Errorf("%v", err)
	}
	link, err := models.StartOAuth(models.KindReports, 1, 1, "https://localhost/oauth/callback")
	if err != nil {
		t.Fatal(err)
	}
	u, _ := url.Parse(link)
	if _, err := models.FinishOAuth(1, u.Query().Get("state"), "code", ""); err != nil {
		t.Fatal(err)
	}

	if err := validate(); err != nil {
		t.Fatal(err)
	}
	s.deliver(t, "?keyname="+results[0].RId)
	checkForNewEmails(im)
	if r, err := models.GetResult(results[0].RId); err != nil || !r.Reported {
		t.Errorf("not reported: %v", err)
	}
	if calls != 1 {
		t.Errorf("%d calls for tokens", calls)
	}

	// A token the server doesn't take is replaced at the next attempt.
	good = "access-2"
	if err := validate(); err == nil || !strings.Contains(err.Error(), "Invalid credentials") {
		t.Errorf("%v", err)
	}
	if err := validate(); err != nil || calls != 2 {
		t.Errorf("%v, %d calls", err, calls)
	}

	// The owner of the account withdrew the permission.
	revoked, good = true, "access-3"
	_ = validate()
	n := len(given)
	for range 2 {
		if err := validate(); !errors.Is(err, models.ErrIMAPNotConnected) {
			t.Errorf("%v", err)
		}
	}
	if calls != 3 || len(given) != n {
		t.Errorf("%d calls, %d sign-ins", calls, len(given)-n)
	}
}

func TestTokenIsOnlySentEncrypted(t *testing.T) {
	given, good := []string{}, "x"
	s := startMailServer(t, func(s *server.Server) {
		s.EnableAuth("XOAUTH2", func(conn server.Conn) sasl.Server {
			return &xoauth2Server{conn: conn, good: &good, given: &given}
		})
	})
	mbox := Mailbox{Host: net.JoinHostPort("127.0.0.1", strconv.Itoa(int(s.port))), User: "soc@gmail.com", Folder: "INBOX",
		OAuth: &models.OAuthAccess{Token: func() (string, error) { return good, nil }, Refused: func(string) {}}}
	if _, err := mbox.GetUnread(true, false); err == nil || len(given) != 0 {
		t.Errorf("%v %q", err, given)
	}
}
