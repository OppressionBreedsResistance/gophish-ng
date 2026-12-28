package middleware

import (
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"sync"
	"time"

	"github.com/OppressionBreedsResistance/gophish-ng/auth"
	log "github.com/OppressionBreedsResistance/gophish-ng/logger"
	"github.com/OppressionBreedsResistance/gophish-ng/models"
	"github.com/gorilla/sessions"
)

// The session is kept in the cookie, so the server has to recognise cookies
// that must not work any more:
//   - "auth" depends on the password and on two-factor authentication, which
//     ends all sessions of a user when one of them changes;
//   - "sid" identifies the session, so that a single one can be ended.

// sessionLifetime is how long a sign-in lasts.
const sessionLifetime = 5 * 24 * time.Hour

// ended holds the sessions that were signed out until their cookies expire. A
// restart may forget them, since it also changes the keys of the cookies.
var ended = struct {
	sync.Mutex
	until map[string]time.Time
}{until: map[string]time.Time{}}

func fingerprint(u models.User) string {
	sum := sha256.Sum256([]byte(u.Hash + u.TwoFactorSecret))
	return hex.EncodeToString(sum[:])
}

// SignIn makes the session that of the user, ending the one it was before. It
// also has to be called when the user changes their own password or two-factor
// authentication.
func SignIn(session *sessions.Session, u models.User) {
	SignOut(session)
	forgetPending(session)
	session.Values["id"] = u.Id
	session.Values["auth"] = fingerprint(u)
	session.Values["sid"] = auth.GenerateSecureKey(16)
}

// SignOut ends the session, also for copies of its cookie.
func SignOut(session *sessions.Session) {
	if sid, ok := session.Values["sid"].(string); ok {
		now := time.Now()
		ended.Lock()
		for id, until := range ended.until {
			if until.Before(now) {
				delete(ended.until, id)
			}
		}
		ended.until[sid] = now.Add(sessionLifetime)
		ended.Unlock()
	}
	delete(session.Values, "id")
	delete(session.Values, "auth")
	delete(session.Values, "sid")
}

// signedIn returns the user the session belongs to, if it is still valid.
func signedIn(session *sessions.Session) (models.User, bool) {
	id, ok := session.Values["id"].(int64)
	if !ok {
		return models.User{}, false
	}
	sid, _ := session.Values["sid"].(string)
	ended.Lock()
	_, over := ended.until[sid]
	ended.Unlock()
	if over || sid == "" {
		return models.User{}, false
	}
	u, err := models.GetUser(id)
	if err != nil {
		log.Error(err)
		return models.User{}, false
	}
	proof, _ := session.Values["auth"].(string)
	if u.AccountLocked || subtle.ConstantTimeCompare([]byte(proof), []byte(fingerprint(u))) != 1 {
		return models.User{}, false
	}
	return u, true
}

// pendingLifetime is how long the code may be entered after the password.
const pendingLifetime = 10 * time.Minute

// Between the password and the code the session only says who is signing in.

// SetPending remembers that the user entered the right password.
func SetPending(session *sessions.Session, u models.User) {
	session.Values["pending"] = u.Id
	session.Values["pending_auth"] = fingerprint(u)
	session.Values["pending_until"] = time.Now().Add(pendingLifetime).Unix()
}

func forgetPending(session *sessions.Session) {
	delete(session.Values, "pending")
	delete(session.Values, "pending_auth")
	delete(session.Values, "pending_until")
}

// Pending returns the user who still has to enter the code.
func Pending(session *sessions.Session) (models.User, bool) {
	id, ok := session.Values["pending"].(int64)
	until, _ := session.Values["pending_until"].(int64)
	if !ok || time.Now().Unix() > until {
		return models.User{}, false
	}
	u, err := models.GetUser(id)
	if err != nil {
		log.Error(err)
		return models.User{}, false
	}
	proof, _ := session.Values["pending_auth"].(string)
	if u.AccountLocked || subtle.ConstantTimeCompare([]byte(proof), []byte(fingerprint(u))) != 1 {
		return models.User{}, false
	}
	return u, true
}
