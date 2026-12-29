package imap

import (
	"bytes"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"io"
	"net"
	"net/mail"
	"regexp"
	"strconv"
	"time"

	"github.com/OppressionBreedsResistance/gophish-ng/dialer"
	log "github.com/OppressionBreedsResistance/gophish-ng/logger"
	"github.com/OppressionBreedsResistance/gophish-ng/models"
	"github.com/emersion/go-imap"
	"github.com/emersion/go-imap/client"
	"github.com/emersion/go-message/charset"

	"github.com/jordan-wright/email"
)

// commandTimeout is how long the mail server may take to carry out a command,
// such as sending all unread emails.
var commandTimeout = 10 * time.Minute

// Email is an email with its UID in the mailbox. Unlike sequence numbers, UIDs
// stay the same when other programs delete emails.
type Email struct {
	UID uint32 `json:"uid"`
	*email.Email
}

// Mailbox holds onto the credentials and other information
// needed for connecting to an IMAP server.
type Mailbox struct {
	Host             string
	TLS              bool
	IgnoreCertErrors bool
	User             string
	Pwd              string
	// OAuth is set to sign in with a Google or Microsoft account instead of Pwd
	OAuth  *models.OAuthAccess
	Folder string
	// Read only mode, false (original logic) if not initialized
	ReadOnly bool
}

// mailboxOf returns the mailbox the settings are about.
func mailboxOf(im *models.IMAP) Mailbox {
	return Mailbox{
		Host:             net.JoinHostPort(im.Host, strconv.Itoa(int(im.Port))),
		TLS:              im.TLS,
		IgnoreCertErrors: im.IgnoreCertErrors,
		User:             im.Username,
		Pwd:              im.Password,
		OAuth:            im.Access(),
		Folder:           im.Folder,
	}
}

// Validate validates supplied IMAP model by connecting to the server
func Validate(s *models.IMAP) error {
	err := s.Validate()
	if err != nil {
		log.Error(err)
		return err
	}

	mailServer := mailboxOf(s)
	imapClient, err := mailServer.newClient()
	if err != nil {
		log.Error(err.Error())
	} else {
		imapClient.Logout()
	}
	return err
}

// MarkAsUnread will set the UNSEEN flag on the emails with the given UIDs
func (mbox *Mailbox) MarkAsUnread(uids []uint32) error {
	imapClient, err := mbox.newClient()
	if err != nil {
		return err
	}

	defer imapClient.Logout()

	seqSet := new(imap.SeqSet)
	seqSet.AddNum(uids...)

	item := imap.FormatFlagsOp(imap.RemoveFlags, true)
	err = imapClient.UidStore(seqSet, item, imap.SeenFlag, nil)
	if err != nil {
		return err
	}

	return nil

}

// DeleteEmails will delete the emails with the given UIDs
func (mbox *Mailbox) DeleteEmails(uids []uint32) error {
	imapClient, err := mbox.newClient()
	if err != nil {
		return err
	}

	defer imapClient.Logout()

	seqSet := new(imap.SeqSet)
	seqSet.AddNum(uids...)

	item := imap.FormatFlagsOp(imap.AddFlags, true)
	err = imapClient.UidStore(seqSet, item, imap.DeletedFlag, nil)
	if err != nil {
		return err
	}

	return nil
}

// GetUnread will find all unread emails in the folder and return them as a list.
func (mbox *Mailbox) GetUnread(markAsRead, delete bool) ([]Email, error) {
	imap.CharsetReader = charset.Reader
	var emails []Email

	imapClient, err := mbox.newClient()
	if err != nil {
		return emails, fmt.Errorf("failed to create IMAP connection: %s", err)
	}

	defer imapClient.Logout()

	// Search for unread emails
	criteria := imap.NewSearchCriteria()
	criteria.WithoutFlags = []string{imap.SeenFlag}
	uids, err := imapClient.UidSearch(criteria)
	if err != nil {
		return emails, err
	}

	if len(uids) == 0 {
		return emails, nil
	}

	seqset := new(imap.SeqSet)
	seqset.AddNum(uids...)
	section := &imap.BodySectionName{}
	items := []imap.FetchItem{imap.FetchUid, imap.FetchEnvelope, imap.FetchFlags, imap.FetchInternalDate, section.FetchItem()}
	messages := make(chan *imap.Message)

	go func() {
		if err := imapClient.UidFetch(seqset, items, messages); err != nil {
			log.Error("Error fetching emails: ", err.Error()) // TODO: How to handle this, need to propogate error out
		}
	}()

	// Step through each email
	for msg := range messages {
		// Extract raw message body. I can't find a better way to do this with the emersion library
		for _, value := range msg.Body {
			if value == nil {
				continue // The server didn't send it
			}
			raw, err := io.ReadAll(value)
			if err != nil {
				log.Error("Error reading an email: ", err)
				continue
			}
			emails = append(emails, Email{Email: parseEmail(raw), UID: msg.Uid})
			break // There should only ever be one item in this map, but I'm not 100% sure
		}
	}
	return emails, nil
}

// Parsing takes the square of the time for parts that are put into each other,
// so an email with more of them than this isn't parsed.
const maxMultiparts = 100

var multipartPattern = regexp.MustCompile("(?i)multipart/")

// parseEmail reads an email. Anybody can write to the mailbox, so for one that
// is malformed the source is returned as the text, where links can be found too.
func parseEmail(raw []byte) *email.Email {
	//Remove CR characters, see https://github.com/jordan-wright/email/issues/106
	raw = bytes.ReplaceAll(raw, []byte("\r"), nil)
	err := errors.New("too many parts")
	if len(multipartPattern.FindAllIndex(raw, maxMultiparts+1)) <= maxMultiparts {
		var em *email.Email
		if em, err = email.NewEmailFromReader(bytes.NewReader(raw)); err == nil { // Parse with @jordanwright's library
			return em
		}
	}
	em := &email.Email{Text: raw}
	if m, headerErr := mail.ReadMessage(bytes.NewReader(raw)); headerErr == nil {
		em.From, em.Subject = m.Header.Get("From"), m.Header.Get("Subject")
	}
	log.Warnf("Searching the source of an email from '%s', as it can't be read: %v", em.From, err)
	return em
}

// trustedRoots are the authorities whose certificates count; nil for those of
// the system.
var trustedRoots *x509.CertPool

// newClient will initiate a new IMAP connection with the given creds.
func (mbox *Mailbox) newClient() (*client.Client, error) {
	token := ""
	if mbox.OAuth != nil {
		if !mbox.TLS || mbox.IgnoreCertErrors {
			return nil, models.ErrOAuthTLS
		}
		// Before connecting, as the mail server may not wait for it
		var err error
		if token, err = mbox.OAuth.Token(); err != nil {
			return nil, err
		}
	}
	var imapClient *client.Client
	var err error
	restrictedDialer := dialer.Dialer()
	if mbox.TLS {
		config := &tls.Config{RootCAs: trustedRoots, InsecureSkipVerify: mbox.IgnoreCertErrors}
		imapClient, err = client.DialWithDialerTLS(restrictedDialer, mbox.Host, config)
	} else {
		imapClient, err = client.DialWithDialer(restrictedDialer, mbox.Host)
	}
	if err != nil {
		return nil, err
	}
	imapClient.Timeout = commandTimeout

	if mbox.OAuth != nil {
		if err = imapClient.Authenticate(&xoauth2Client{mbox.User, token}); err != nil {
			// The next attempt gets a new one
			mbox.OAuth.Refused(token)
		}
	} else {
		err = imapClient.Login(mbox.User, mbox.Pwd)
	}
	if err == nil {
		_, err = imapClient.Select(mbox.Folder, mbox.ReadOnly)
	}
	if err != nil {
		_ = imapClient.Terminate()
		return nil, err
	}

	return imapClient, nil
}

// xoauth2Client signs in with an access token. Both Google and Microsoft take
// it this way; Microsoft doesn't know the standard OAUTHBEARER.
type xoauth2Client struct {
	username, token string
}

func (x *xoauth2Client) Start() (string, []byte, error) {
	return "XOAUTH2", []byte("user=" + x.username + "\x01auth=Bearer " + x.token + "\x01\x01"), nil
}

// Next answers the details the server gives before refusing a token. The reply
// has to be empty; the reason follows after it.
func (x *xoauth2Client) Next([]byte) ([]byte, error) {
	return []byte{}, nil
}
