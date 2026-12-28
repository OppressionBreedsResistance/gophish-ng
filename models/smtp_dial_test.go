package models

import (
	"bufio"
	"crypto/tls"
	"encoding/base64"
	"net"
	"net/http/httptest"
	"net/textproto"
	"strings"
	"time"

	"github.com/gophish/gomail"
	check "gopkg.in/check.v1"
)

// fakeSMTP is a mail server that records what it is told.
type fakeSMTP struct {
	cert     tls.Certificate
	implicit bool   // TLS from the start, as on port 465
	noTLS    bool   // never offers STARTTLS
	auth     string // offered methods
	silentAt string // command it never answers; "greeting" for none at all
	hangUp   int    // closes the connection after this many emails, once
	lines    chan string
}

func (f *fakeSMTP) serve(ln net.Listener) {
	for {
		conn, err := ln.Accept()
		if err != nil {
			return
		}
		go f.talk(conn)
	}
}

func (f *fakeSMTP) talk(conn net.Conn) {
	defer func() { _ = conn.Close() }()
	secure := f.implicit
	conf := &tls.Config{Certificates: []tls.Certificate{f.cert}}
	if f.implicit {
		conn = tls.Server(conn, conf)
	}
	r := bufio.NewReader(conn)
	say := func(s string) { _, _ = conn.Write([]byte(s + "\r\n")) }
	read := func() string { l, _ := r.ReadString('\n'); return strings.TrimSpace(l) }
	if f.silentAt == "greeting" {
		read()
		return
	}
	say("220 ready")
	sent := 0
	for {
		line := read()
		if line == "" {
			return
		}
		f.lines <- line
		cmd := strings.ToUpper(strings.Fields(line)[0])
		if cmd == f.silentAt {
			read()
			return
		}
		switch cmd {
		case "EHLO":
			if secure || f.noTLS {
				say("250-hello\r\n250 AUTH " + f.auth)
			} else {
				say("250-hello\r\n250 STARTTLS")
			}
		case "STARTTLS":
			say("220 go")
			conn = tls.Server(conn, conf)
			r, secure = bufio.NewReader(conn), true
		case "AUTH":
			if text, ok := strings.CutPrefix(line, "AUTH XOAUTH2 "); ok {
				a, _ := base64.StdEncoding.DecodeString(text)
				f.lines <- string(a)
				if strings.Contains(string(a), "refused-token") {
					say("334 " + base64.StdEncoding.EncodeToString([]byte(`{"status":"401"}`)))
					// The client has to send an empty line
					l, _ := r.ReadString('\n')
					if l == "\r\n" {
						say("535 5.7.8 Username and Password not accepted")
					} else {
						say("501 bad answer")
					}
					continue
				}
			}
			if strings.HasSuffix(line, "LOGIN") {
				for _, q := range []string{"Username:", "Password:"} {
					say("334 " + base64.StdEncoding.EncodeToString([]byte(q)))
					a, _ := base64.StdEncoding.DecodeString(read())
					f.lines <- string(a)
				}
			}
			say("235 ok")
		case "DATA":
			say("354 go")
			for read2 := "x"; read2 != "."; {
				read2 = read()
			}
			say("250 accepted")
			if sent++; sent == f.hangUp {
				f.hangUp = 0
				return
			}
		case "RCPT":
			if strings.Contains(line, "refused") {
				say("550 no such user")
				continue
			}
			say("250 ok")
		case "QUIT":
			say("221 bye")
			return
		default:
			say("250 ok")
		}
	}
}

func (f *fakeSMTP) start(ch *check.C) (*Dialer, func()) {
	ts := httptest.NewTLSServer(nil)
	f.cert = ts.TLS.Certificates[0]
	ts.Close()
	f.lines = make(chan string, 100)
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	ch.Assert(err, check.IsNil)
	go f.serve(ln)
	profile := SMTP{Host: ln.Addr().String(), FromAddress: "a@example.com", Username: "jan", Password: "sekret", IgnoreCertErrors: true}
	d, err := profile.GetDialer()
	ch.Assert(err, check.IsNil)
	d.(*Dialer).SSL = f.implicit
	return d.(*Dialer), func() { _ = ln.Close() }
}

func (f *fakeSMTP) heard() string {
	close(f.lines)
	all := []string{}
	for l := range f.lines {
		all = append(all, l)
	}
	return strings.Join(all, "\n")
}

func message(to string) *gomail.Message {
	m := gomail.NewMessage()
	m.SetHeader("From", "a@example.com")
	m.SetHeader("To", to)
	m.SetBody("text/plain", "hi")
	return m
}

func (s *ModelsSuite) TestSendOverTLS(ch *check.C) {
	for _, tc := range []struct {
		f    fakeSMTP
		want string
	}{
		{fakeSMTP{auth: "PLAIN LOGIN"}, "AUTH PLAIN " + base64.StdEncoding.EncodeToString([]byte("\x00jan\x00sekret"))},
		{fakeSMTP{auth: "LOGIN"}, "AUTH LOGIN\njan\nsekret"},
		{fakeSMTP{auth: "PLAIN", implicit: true}, "AUTH PLAIN"},
	} {
		f := tc.f
		d, stop := f.start(ch)
		sender, err := d.Dial()
		ch.Assert(err, check.IsNil)
		ch.Assert(gomail.SendCustomFrom(sender, "env@example.com", message("b@example.com")), check.IsNil)

		// The reply code decides whether an email is retried.
		err = gomail.SendCustomFrom(sender, "env@example.com", message("refused@example.com"))
		te, ok := err.(*textproto.Error)
		ch.Assert(ok, check.Equals, true)
		ch.Assert(te.Code, check.Equals, 550)
		ch.Assert(sender.Reset(), check.IsNil)
		ch.Assert(sender.Close(), check.IsNil)
		stop()
		heard := f.heard()
		ch.Assert(strings.Contains(heard, tc.want), check.Equals, true, check.Commentf(heard))
		ch.Assert(strings.Contains(heard, "STARTTLS"), check.Equals, !f.implicit)
		ch.Assert(strings.Contains(heard, "MAIL FROM:<env@example.com>"), check.Equals, true, check.Commentf(heard))
	}
}

// A certificate that doesn't match is an error, unless the profile ignores it.
func (s *ModelsSuite) TestDialChecksCertificate(ch *check.C) {
	f := &fakeSMTP{auth: "PLAIN"}
	d, stop := f.start(ch)
	defer stop()
	d.TLSConfig.InsecureSkipVerify = false
	_, err := d.Dial()
	ch.Assert(err, check.ErrorMatches, ".*certificate.*")
}

func (s *ModelsSuite) TestSendReconnectsAfterIdleTimeout(ch *check.C) {
	f := &fakeSMTP{auth: "PLAIN", hangUp: 1}
	d, stop := f.start(ch)
	defer stop()
	sender, err := d.Dial()
	ch.Assert(err, check.IsNil)
	for i := 0; i < 2; i++ {
		ch.Assert(gomail.SendCustomFrom(sender, "a@example.com", message("b@example.com")), check.IsNil)
	}
}

// A mail server that accepts the connection and then says nothing must not
// hold up the campaign for ever.
func (s *ModelsSuite) TestSilentMailServerTimesOut(ch *check.C) {
	defer func(d, s time.Duration) { smtpDialTimeout, smtpSendTimeout = d, s }(smtpDialTimeout, smtpSendTimeout)
	smtpDialTimeout, smtpSendTimeout = 200*time.Millisecond, 200*time.Millisecond
	for _, at := range []string{"greeting", "EHLO", "AUTH", "MAIL", "DATA"} {
		f := &fakeSMTP{auth: "PLAIN", silentAt: at}
		d, stop := f.start(ch)
		failed := make(chan error, 1)
		go func() {
			sender, err := d.Dial()
			if err == nil {
				err = gomail.SendCustomFrom(sender, "a@example.com", message("b@example.com"))
			}
			failed <- err
		}()
		select {
		case err := <-failed:
			ch.Assert(err, check.NotNil)
		case <-time.After(5 * time.Second):
			ch.Fatalf("still waiting after %s", at)
		}
		stop()
	}
}
