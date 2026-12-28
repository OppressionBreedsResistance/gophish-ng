package mailer

import (
	"context"
	"fmt"
	"io"
	"net/textproto"
	"runtime/debug"
	"sync"

	log "github.com/OppressionBreedsResistance/gophish-ng/logger"
	"github.com/gophish/gomail"
	"github.com/sirupsen/logrus"
)

// MaxReconnectAttempts is the maximum number of times we should reconnect to a server
var MaxReconnectAttempts = 10

// ErrMaxConnectAttempts is thrown when the maximum number of reconnect attempts
// is reached.
type ErrMaxConnectAttempts struct {
	underlyingError error
}

// Error returns the wrapped error response
func (e *ErrMaxConnectAttempts) Error() string {
	errString := "Max connection attempts exceeded"
	if e.underlyingError != nil {
		errString = fmt.Sprintf("%s - %s", errString, e.underlyingError.Error())
	}
	return errString
}

// Mailer is an interface that defines an object used to queue and
// send mailer.Mail instances.
type Mailer interface {
	Start(ctx context.Context)
	Queue([]Mail)
}

// Sender exposes the common operations required for sending email.
type Sender interface {
	Send(from string, to []string, msg io.WriterTo) error
	Close() error
	Reset() error
}

// Dialer dials to an SMTP server and returns the SendCloser
type Dialer interface {
	Dial() (Sender, error)
}

// Mail is an interface that handles the common operations for email messages
type Mail interface {
	Backoff(reason error) error
	Error(err error) error
	Success() error
	Generate(msg *gomail.Message) error
	GetDialer() (Dialer, error)
	GetSmtpFrom() (string, error)
}

// MailWorker is the worker that receives slices of emails
// on a channel to send. It's assumed that every slice of emails received is meant
// to be sent to the same server.
type MailWorker struct {
	queue chan []Mail
}

// NewMailWorker returns an instance of MailWorker with the mail queue
// initialized.
func NewMailWorker() *MailWorker {
	return &MailWorker{
		queue: make(chan []Mail),
	}
}

// Start launches the mail worker to begin listening on the Queue channel
// for new slices of Mail instances to process.
// It returns when the context is cancelled and the emails that were being sent
// at that moment are finished.
func (mw *MailWorker) Start(ctx context.Context) {
	var sending sync.WaitGroup
	defer sending.Wait()
	for {
		select {
		case <-ctx.Done():
			return
		case ms := <-mw.queue:
			sending.Add(1)
			go func(ctx context.Context, ms []Mail) {
				defer sending.Done()
				var dialer Dialer
				err := safely(func() (err error) {
					dialer, err = ms[0].GetDialer()
					return err
				})
				if err != nil {
					errorMail(err, ms)
					return
				}
				sendMail(ctx, dialer, ms)
			}(ctx, ms)
		}
	}
}

// Queue sends the provided mail to the internal queue for processing.
func (mw *MailWorker) Queue(ms []Mail) {
	if len(ms) == 0 {
		return
	}
	mw.queue <- ms
}

// safely runs f and turns a panic into an error. One broken email must not
// take down the server, and with it the pages of every other campaign.
func safely(f func() error) (err error) {
	defer func() {
		if p := recover(); p != nil {
			log.Errorf("panic while sending email: %v\n%s", p, debug.Stack())
			err = fmt.Errorf("internal error while sending: %v", p)
		}
	}()
	return f()
}

// errorMail is a helper to handle erroring out a slice of Mail instances
// in the case that an unrecoverable error occurs.
func errorMail(err error, ms []Mail) {
	for _, m := range ms {
		fail(m, err)
	}
}

// fail marks an email as failed for good.
func fail(m Mail, reason error) {
	if err := safely(func() error { return m.Error(reason) }); err != nil {
		log.Error(err)
	}
}

// logError notes that the outcome of an email couldn't be stored.
func logError(err error) {
	if err != nil {
		log.Error(err)
	}
}

// dialHost attempts to make a connection to the host specified by the Dialer.
// It returns MaxReconnectAttempts if the number of connection attempts has been
// exceeded.
func dialHost(ctx context.Context, dialer Dialer) (Sender, error) {
	sendAttempt := 0
	var sender Sender
	var err error
	for {
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		default:
			break
		}
		sender, err = dialer.Dial()
		if err == nil {
			break
		}
		sendAttempt++
		if sendAttempt == MaxReconnectAttempts {
			err = &ErrMaxConnectAttempts{
				underlyingError: err,
			}
			break
		}
	}
	return sender, err
}

// sendMail attempts to send the provided Mail instances.
// If the context is cancelled before all of the mail are sent,
// sendMail just returns and does not modify those emails.
func sendMail(ctx context.Context, dialer Dialer, ms []Mail) {
	sender, err := dialHost(ctx, dialer)
	if ctx.Err() != nil {
		return
	}
	if err != nil {
		log.Warn(err)
		errorMail(err, ms)
		return
	}
	// The connection may be replaced on the way.
	defer func() { _ = sender.Close() }()
	message := gomail.NewMessage()
	for i, m := range ms {
		select {
		case <-ctx.Done():
			return
		default:
			break
		}
		var lost error
		err := safely(func() (err error) {
			lost, err = sendOne(sender, message, m)
			return err
		})
		if err != nil {
			log.Warn(err)
			fail(m, err)
			continue
		}
		if lost == nil {
			continue
		}
		// Something happened to the underlying connection. We'll try to
		// reconnect and, if that fails, we'll error out the remaining emails.
		next, err := dialHost(ctx, dialer)
		if ctx.Err() != nil {
			return
		}
		if err != nil {
			errorMail(err, ms[i:])
			return
		}
		sender = next
		logError(m.Backoff(lost))
	}
}

// sendOne sends a single email. It returns an error if the email can't be
// sent at all, and lost if the connection to the server broke down.
func sendOne(sender Sender, message *gomail.Message, m Mail) (lost error, err error) {
	message.Reset()
	if err = m.Generate(message); err != nil {
		return nil, err
	}
	smtp_from, err := m.GetSmtpFrom()
	if err != nil {
		return nil, err
	}
	err = gomail.SendCustomFrom(sender, smtp_from, message)
	if err == nil {
		log.WithFields(logrus.Fields{
			"smtp_from":     smtp_from,
			"envelope_from": message.GetHeader("From")[0],
			"email":         message.GetHeader("To")[0],
		}).Info("Email sent")
		logError(m.Success())
		return nil, nil
	}
	fields := logrus.Fields{"email": message.GetHeader("To")[0]}
	te, ok := err.(*textproto.Error)
	if !ok {
		log.WithFields(fields).Warn(err)
		return err, nil
	}
	fields["code"] = te.Code
	log.WithFields(fields).Warn(err)
	// If it's a temporary error, we should backoff and try again later. If
	// it's a permanent error, we shouldn't, since the RFC specifies that
	// running the same commands won't work next time.
	if te.Code >= 400 && te.Code <= 499 {
		logError(m.Backoff(err))
	} else {
		logError(m.Error(err))
	}
	// We'll reset the connection so future messages don't incur a different
	// error (see https://github.com/gophish/gophish/issues/787).
	_ = sender.Reset()
	return nil, nil
}
