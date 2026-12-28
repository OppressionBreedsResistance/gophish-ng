package controllers

import (
	"fmt"
	"net/http"

	ctx "github.com/OppressionBreedsResistance/gophish-ng/context"
	log "github.com/OppressionBreedsResistance/gophish-ng/logger"
	"github.com/OppressionBreedsResistance/gophish-ng/models"
	"github.com/gorilla/sessions"
)

// OAuthCallback is where Google and Microsoft send the browser back to after
// the user allowed, or refused, using their account.
func (as *AdminServer) OAuthCallback(w http.ResponseWriter, r *http.Request) {
	u := ctx.Get(r, "user").(models.User)
	q := r.URL.Query()
	problem := q.Get("error")
	if d := q.Get("error_description"); d != "" {
		problem += " (" + d + ")"
	}
	res, err := models.FinishOAuth(u.Id, q.Get("state"), q.Get("code"), problem)
	next, check := "/sending_profiles", "Send a test email to check it."
	if res.Kind == models.KindReports {
		next, check = "/settings#reporting", "Test the connection to check it."
	} else if res.OwnerId != 0 {
		next = fmt.Sprintf("/sending_profiles/%d", res.OwnerId)
	}
	if err != nil {
		log.Error(err)
		Flash(w, r, "danger", err.Error())
	} else {
		Flash(w, r, "success", fmt.Sprintf("Connected to %s. %s", res.Account, check))
	}
	if err := ctx.Get(r, "session").(*sessions.Session).Save(r, w); err != nil {
		log.Error(err)
	}
	http.Redirect(w, r, next, http.StatusFound)
}
