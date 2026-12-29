package controllers

import (
	"errors"
	"net/http"
	"time"

	"github.com/OppressionBreedsResistance/gophish-ng/auth"
	ctx "github.com/OppressionBreedsResistance/gophish-ng/context"
	"github.com/OppressionBreedsResistance/gophish-ng/controllers/api"
	log "github.com/OppressionBreedsResistance/gophish-ng/logger"
	"github.com/OppressionBreedsResistance/gophish-ng/models"
	"github.com/gorilla/mux"
)

// ReadCode returns a new code with which the user can read submitted passwords,
// and with "use" puts one into effect. The panel does the latter after the user
// has saved the code, since it can't be shown again. Replacing a code takes the
// password of the account, or someone at an open browser could have all further
// passwords encrypted for themselves.
func (as *AdminServer) ReadCode(w http.ResponseWriter, r *http.Request) {
	u := ctx.Get(r, "user").(models.User)
	refuse := func(err error) {
		api.JSONResponse(w, models.Response{Success: false, Message: err.Error()}, http.StatusBadRequest)
	}
	_, err := models.LatestReadKey(u.Id)
	switch {
	case err == nil:
		if err := auth.ValidatePassword(r.FormValue("password"), u.Hash); err != nil {
			refuse(errors.New("The password is not correct")) //nolint:staticcheck // shown to the user as it is
			return
		}
	case !errors.Is(err, models.ErrNoReadKey):
		refuse(err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	if mux.Vars(r)["use"] == "" {
		api.JSONResponse(w, models.Response{Success: true, Data: map[string]string{"code": models.NewReadCode()}}, http.StatusOK)
		return
	}
	if err := models.UseReadCode(u.Id, r.FormValue("code")); err != nil {
		refuse(err)
		return
	}
	log.Infof("%s created a read code for submitted passwords", u.Username)
	api.JSONResponse(w, models.Response{Success: true, Data: map[string]string{"created": readCodeCreated(u.Id)}}, http.StatusOK)
}

// readCodeCreated tells when the user's latest read code was created, or is
// empty if there is none.
func readCodeCreated(uid int64) string {
	k, err := models.LatestReadKey(uid)
	if errors.Is(err, models.ErrNoReadKey) {
		return ""
	}
	if err != nil {
		log.Error(err)
		return ""
	}
	return k.CreatedDate.UTC().Format(time.RFC3339)
}
