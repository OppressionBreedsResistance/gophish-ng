package imap

import (
	"bytes"
	"crypto/tls"
	"crypto/x509"
	"fmt"
	"net"
	"regexp"
	"strconv"

	"github.com/OppressionBreedsResistance/gophish-ng/dialer"
	log "github.com/OppressionBreedsResistance/gophish-ng/logger"
	"github.com/OppressionBreedsResistance/gophish-ng/models"
	"github.com/emersion/go-imap"
	"github.com/emersion/go-imap/client"
	"github.com/emersion/go-message/charset"

	"github.com/jordan-wright/email"
)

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
		var em *email.Email
		var buf []byte
		for _, value := range msg.Body {
			buf = make([]byte, value.Len())
			value.Read(buf)
			break // There should only ever be one item in this map, but I'm not 100% sure
		}

		//Remove CR characters, see https://github.com/jordan-wright/email/issues/106
		tmp := string(buf)
		re := regexp.MustCompile(`\r`)
		tmp = re.ReplaceAllString(tmp, "")
		buf = []byte(tmp)

		rawBodyStream := bytes.NewReader(buf)
		em, err = email.NewEmailFromReader(rawBodyStream) // Parse with @jordanwright's library
		if err != nil {
			return emails, err
		}

		emtmp := Email{Email: em, UID: msg.Uid}
		emails = append(emails, emtmp)

	}
	return emails, nil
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
