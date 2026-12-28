package middleware

import (
	"encoding/gob"
	"net/http"

	"github.com/OppressionBreedsResistance/gophish-ng/models"
	"github.com/gorilla/securecookie"
	"github.com/gorilla/sessions"
)

// init registers the necessary models to be saved in the session later
func init() {
	gob.Register(&models.User{})
	gob.Register(&models.Flash{})
	Store.Options.HttpOnly = true
	// gorilla/sessions >= 1.4 defaults to SameSite=None, which browsers reject
	// on a cookie without Secure (admin server without TLS) and which also
	// sends the session along with cross-site requests. Lax is what browsers
	// applied to the attribute-less cookie of older versions.
	Store.Options.SameSite = http.SameSiteLaxMode
	Store.MaxAge(int(sessionLifetime.Seconds()))
}

// Store contains the session information for the request
var Store = sessions.NewCookieStore(
	[]byte(securecookie.GenerateRandomKey(64)), //Signing key
	[]byte(securecookie.GenerateRandomKey(32)))
