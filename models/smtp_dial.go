package models

import (
	"bytes"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"net"
	"net/smtp"
	"net/textproto"
	"slices"
	"strings"
	"time"

	"github.com/OppressionBreedsResistance/gophish-ng/mailer"
	"github.com/gophish/gomail"
)

// How long a mail server may stay silent: while connecting and signing in, and
// while taking an email. RFC 5321 (4.5.3.2) asks for up to 10 minutes for the
// latter, since giving up on an email that was accepted sends it twice.
var (
	smtpDialTimeout = time.Minute
	smtpSendTimeout = 10 * time.Minute
)

// Dialer connects to the mail server of a sending profile. It works like
// gomail.Dialer, which has no way to limit how long a silent server is waited
// for.
type Dialer struct {
	*gomail.Dialer
	net *net.Dialer
	// oauth is set for profiles that sign in with an access token
	oauth *OAuthAccess
}

// timeoutConn fails when a single read or write takes longer than timeout.
type timeoutConn struct {
	net.Conn
	timeout time.Duration
}

func (c *timeoutConn) Read(b []byte) (int, error) {
	if err := c.SetReadDeadline(time.Now().Add(c.timeout)); err != nil {
		return 0, err
	}
	return c.Conn.Read(b)
}

func (c *timeoutConn) Write(b []byte) (int, error) {
	if err := c.SetWriteDeadline(time.Now().Add(c.timeout)); err != nil {
		return 0, err
	}
	return c.Conn.Write(b)
}

// Dial connects and signs in to the mail server.
func (d *Dialer) Dial() (mailer.Sender, error) {
	s, err := d.dial()
	if err != nil {
		return nil, err
	}
	return s, nil
}

func (d *Dialer) dial() (*smtpSender, error) {
	token := ""
	if d.oauth != nil {
		// Before connecting, as the mail server may not wait for it
		var err error
		if token, err = d.oauth.Token(); err != nil {
			return nil, err
		}
	}
	raw, err := d.net.Dial("tcp", net.JoinHostPort(d.Host, fmt.Sprint(d.Port)))
	if err != nil {
		return nil, err
	}
	limited := &timeoutConn{Conn: raw, timeout: smtpDialTimeout}
	var conn net.Conn = limited
	if d.SSL {
		conn = tls.Client(conn, d.TLSConfig)
	}
	c, err := smtp.NewClient(conn, d.Host)
	if err != nil {
		_ = conn.Close()
		return nil, err
	}
	if err := d.signIn(c, token); err != nil {
		_ = c.Close()
		return nil, err
	}
	limited.timeout = smtpSendTimeout
	return &smtpSender{Client: c, dialer: d}, nil
}

func (d *Dialer) signIn(c *smtp.Client, token string) error {
	if err := c.Hello(d.LocalName); err != nil {
		return err
	}
	if !d.SSL {
		if ok, _ := c.Extension("STARTTLS"); ok {
			if err := c.StartTLS(d.TLSConfig); err != nil {
				return err
			}
		}
	}
	ok, methods := c.Extension("AUTH")
	if d.oauth != nil {
		if !slices.Contains(strings.Fields(methods), "XOAUTH2") {
			return errors.New("the mail server doesn't offer signing in with a Google or Microsoft account over an encrypted connection. Check its address and port")
		}
		err := c.Auth(&xoauth2Auth{d.Username, token})
		if e := (&textproto.Error{}); errors.As(err, &e) && e.Code >= 500 {
			// The next attempt gets a new one
			d.oauth.Refused(token)
		}
		return err
	}
	if d.Username == "" {
		return nil
	}
	switch {
	case !ok:
		return nil
	case strings.Contains(methods, "CRAM-MD5"):
		return c.Auth(smtp.CRAMMD5Auth(d.Username, d.Password))
	case strings.Contains(methods, "LOGIN") && !strings.Contains(methods, "PLAIN"):
		return c.Auth(&loginAuth{d.Username, d.Password})
	default:
		return c.Auth(smtp.PlainAuth("", d.Username, d.Password, d.Host))
	}
}

// smtpSender sends emails over one connection.
type smtpSender struct {
	*smtp.Client
	dialer *Dialer
}

// Send hands one email to the mail server.
func (s *smtpSender) Send(from string, to []string, msg io.WriterTo) error {
	if err := s.Mail(from); err != nil {
		// Servers close connections that were idle for too long. Nothing of
		// this email was sent yet, so it can be tried over a new one.
		if !errors.Is(err, io.EOF) {
			return err
		}
		next, dialErr := s.dialer.dial()
		if dialErr != nil {
			return err
		}
		_ = s.Client.Close()
		s.Client = next.Client
		if err := s.Mail(from); err != nil {
			return err
		}
	}
	for _, addr := range to {
		if err := s.Rcpt(addr); err != nil {
			return err
		}
	}
	w, err := s.Data()
	if err != nil {
		return err
	}
	if _, err := msg.WriteTo(w); err != nil {
		_ = w.Close()
		return err
	}
	return w.Close()
}

// Close says goodbye to the mail server.
func (s *smtpSender) Close() error {
	defer func() { _ = s.Client.Close() }()
	return s.Quit()
}

// loginAuth is the LOGIN authentication mechanism, which net/smtp lacks. As
// there, passwords are only sent over an encrypted connection, or to a server
// on the same computer.
type loginAuth struct {
	username, password string
}

func (a *loginAuth) Start(server *smtp.ServerInfo) (string, []byte, error) {
	if !server.TLS && !slices.Contains([]string{"localhost", "127.0.0.1", "::1"}, server.Name) {
		return "", nil, errors.New("the connection to the mail server is not encrypted, so the password isn't sent")
	}
	return "LOGIN", nil, nil
}

func (a *loginAuth) Next(fromServer []byte, more bool) ([]byte, error) {
	switch {
	case !more:
		return nil, nil
	case bytes.EqualFold(fromServer, []byte("Username:")):
		return []byte(a.username), nil
	case bytes.EqualFold(fromServer, []byte("Password:")):
		return []byte(a.password), nil
	default:
		return nil, fmt.Errorf("unexpected question from the mail server: %s", fromServer)
	}
}

// xoauth2Auth signs in with an access token instead of a password.
type xoauth2Auth struct {
	username, token string
}

func (a *xoauth2Auth) Start(server *smtp.ServerInfo) (string, []byte, error) {
	if !server.TLS {
		return "", nil, errors.New("the connection to the mail server is not encrypted")
	}
	return "XOAUTH2", []byte("user=" + a.username + "\x01auth=Bearer " + a.token + "\x01\x01"), nil
}

// Next answers the details the server gives before refusing a token. The reply
// has to be empty; the reason follows after it.
func (a *xoauth2Auth) Next(_ []byte, more bool) ([]byte, error) {
	if more {
		return []byte{}, nil
	}
	return nil, nil
}
