package imap

import (
	"bufio"
	"bytes"
	"fmt"
	"net"
	"strings"
	"testing"
	"time"

	"github.com/OppressionBreedsResistance/gophish-ng/models"
)

// within fails the test if f takes longer than limit.
func within(t *testing.T, limit time.Duration, f func()) {
	t.Helper()
	done := make(chan struct{})
	go func() { defer close(done); f() }()
	select {
	case <-done:
	case <-time.After(limit):
		t.Fatalf("still running after %s", limit)
	}
}

func (s *mailServer) deliverRaw(t *testing.T, msg string) {
	t.Helper()
	if err := s.inbox.CreateMessage(nil, time.Now(), bytes.NewBufferString(strings.ReplaceAll(msg, "\n", "\r\n"))); err != nil {
		t.Fatal(err)
	}
}

func reported(t *testing.T, r models.Result) bool {
	t.Helper()
	stored, err := models.GetResult(r.RId)
	if err != nil {
		t.Fatal(err)
	}
	return stored.Reported
}

// Anybody can write to the mailbox for reports. An email that can't be read
// must neither stop the others from being counted nor be ignored.
func TestMalformedEmailsDontStopTheReports(t *testing.T) {
	const headers = "From: Jan <jan@example.com>\nTo: security@example.com\nSubject: FW\nMIME-Version: 1.0\n"
	for name, malformed := range map[string]string{
		"no boundary":     headers + "Content-Type: multipart/mixed\n\n?keyname=%s\n",
		"cut off":         headers + "Content-Type: multipart/mixed; boundary=b\n\n--b\nContent-Type: text/plain\n\n?keyname=%s\n",
		"unknown charset": headers + "Content-Type: text/plain; charset=nonsense\n\n?keyname=%s\n",
		"broken attachment": headers + "Content-Type: multipart/mixed; boundary=b\n\n--b\nContent-Type: text/plain\n\nsee attachment\n--b\n" +
			"Content-Type: message/rfc822; name=a.eml\nContent-Disposition: attachment; filename=a.eml\n\n" + headers + "Content-Type: multipart/mixed\n\n?keyname=%s\n--b--\n",
	} {
		t.Run(name, func(t *testing.T) {
			setupModels(t)
			results := startCampaign(t)
			s := startMailServer(t, nil)
			s.deliver(t, "?keyname="+results[0].RId)
			s.deliverRaw(t, fmt.Sprintf(malformed, results[1].RId))
			s.deliver(t, "?keyname="+results[2].RId)
			im := s.settings()
			im.RestrictDomain = "example.com"
			within(t, 10*time.Second, func() { checkForNewEmails(im) })
			for i, r := range results {
				if !reported(t, r) {
					t.Errorf("recipient %d is not counted", i)
				}
			}
		})
	}
}

// Parsing takes the square of the time when parts are put into each other.
func TestDeeplyNestedEmail(t *testing.T) {
	setupModels(t)
	results := startCampaign(t)
	s := startMailServer(t, nil)
	msg := &strings.Builder{}
	msg.WriteString("From: Jan <jan@example.com>\nMIME-Version: 1.0\n")
	const depth = 25000
	for i := range depth {
		fmt.Fprintf(msg, "Content-Type: MultiPart/mixed; boundary=b%d\n\n--b%d\n", i, i)
	}
	fmt.Fprintf(msg, "Content-Type: text/plain\n\n?keyname=%s\n", results[0].RId)
	for i := depth - 1; i >= 0; i-- {
		fmt.Fprintf(msg, "--b%d--\n", i)
	}
	s.deliverRaw(t, msg.String())
	within(t, 5*time.Second, func() { checkForNewEmails(s.settings()) })
	if !reported(t, results[0]) {
		t.Error("not counted")
	}
}

// scriptedServer answers each command with the lines given for its name and
// then with OK. A command without lines gets no answer at all.
func scriptedServer(t *testing.T, answers map[string][]string) models.IMAP {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = l.Close() })
	go func() {
		for {
			conn, err := l.Accept()
			if err != nil {
				return
			}
			go func() {
				defer func() { _ = conn.Close() }()
				_, _ = fmt.Fprint(conn, "* OK [CAPABILITY IMAP4rev1] ready\r\n")
				for lines := bufio.NewScanner(conn); lines.Scan(); {
					words := strings.Fields(strings.ToUpper(lines.Text()))
					answer, ok := answers[strings.TrimPrefix(strings.Join(words[1:min(3, len(words))], " "), "UID ")]
					if !ok {
						answer, ok = answers[words[1]]
					}
					if !ok {
						continue
					}
					for _, line := range answer {
						_, _ = fmt.Fprint(conn, line+"\r\n")
					}
					_, _ = fmt.Fprint(conn, strings.Fields(lines.Text())[0]+" OK done\r\n")
				}
			}()
		}
	}()
	return models.IMAP{UserId: 1, Enabled: true, Host: "127.0.0.1", Port: uint16(l.Addr().(*net.TCPAddr).Port), Username: "u", Password: "p", Folder: "INBOX"}
}

var mailboxWithOneEmail = map[string][]string{
	"CAPABILITY": {"* CAPABILITY IMAP4rev1"},
	"LOGIN":      {},
	"SELECT":     {"* 1 EXISTS"},
	"SEARCH":     {"* SEARCH 1"},
	"FETCH":      {"* 1 FETCH (UID 1 BODY[] NIL)"},
	"LOGOUT":     {"* BYE"},
}

// The email may be gone when it is fetched.
func TestEmailWithoutContent(t *testing.T) {
	setupModels(t)
	im := scriptedServer(t, mailboxWithOneEmail)
	within(t, 10*time.Second, func() { checkForNewEmails(im) })
}

func TestSilentMailServerIsGivenUp(t *testing.T) {
	setupModels(t)
	before := commandTimeout
	commandTimeout = 200 * time.Millisecond
	defer func() { commandTimeout = before }()
	for _, silentAt := range []string{"LOGIN", "SELECT", "SEARCH", "FETCH"} {
		answers := map[string][]string{}
		for command, lines := range mailboxWithOneEmail {
			if command != silentAt {
				answers[command] = lines
			}
		}
		im := scriptedServer(t, answers)
		within(t, 5*time.Second, func() { checkForNewEmails(im) })
	}
}
