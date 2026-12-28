package api

import (
	"net/http"
	"strconv"
	"time"

	ctx "github.com/OppressionBreedsResistance/gophish-ng/context"
	log "github.com/OppressionBreedsResistance/gophish-ng/logger"
	"github.com/OppressionBreedsResistance/gophish-ng/models"
	"github.com/gorilla/mux"
)

// SendingProfiles handles requests for the /api/smtp/ endpoint
func (as *Server) SendingProfiles(w http.ResponseWriter, r *http.Request) {
	switch {
	case r.Method == "GET":
		ss, err := models.GetSMTPs(ctx.Get(r, "user_id").(int64))
		if err != nil {
			log.Error(err)
		}
		JSONResponse(w, ss, http.StatusOK)
	//POST: Create a new SMTP and return it as JSON
	case r.Method == "POST":
		s := models.SMTP{}
		if !decode(w, r, &s) {
			return
		}
		if err := s.Validate(); err != nil {
			errBadRequest(w, err.Error())
			return
		}
		s.ModifiedDate = time.Now().UTC()
		s.UserId = ctx.Get(r, "user_id").(int64)
		if !saved(w, models.PostSMTP(&s)) {
			return
		}
		JSONResponse(w, s, http.StatusCreated)
	}
}

// SendingProfile contains functions to handle the GET'ing, DELETE'ing, and PUT'ing
// of a SMTP object
func (as *Server) SendingProfile(w http.ResponseWriter, r *http.Request) {
	defer beginSave(r)()
	vars := mux.Vars(r)
	id, _ := strconv.ParseInt(vars["id"], 0, 64)
	s, err := models.GetSMTP(id, ctx.Get(r, "user_id").(int64))
	if err != nil {
		JSONResponse(w, models.Response{Success: false, Message: "SMTP not found"}, http.StatusNotFound)
		return
	}
	switch {
	case r.Method == "GET":
		JSONResponse(w, s, http.StatusOK)
	case r.Method == "DELETE":
		err = models.DeleteSMTP(id, ctx.Get(r, "user_id").(int64))
		if err != nil {
			JSONResponse(w, models.Response{Success: false, Message: "Error deleting SMTP"}, http.StatusInternalServerError)
			return
		}
		JSONResponse(w, models.Response{Success: true, Message: "SMTP Deleted Successfully"}, http.StatusOK)
	case r.Method == "PUT":
		if changedByOthers(w, r, s.ModifiedDate) {
			return
		}
		// The id is the one from the URL, and the user the one who asks
		s = models.SMTP{}
		if !decode(w, r, &s) {
			return
		}
		if s.Id != id {
			errBadRequest(w, "The id in the URL and the one in the request are different")
			return
		}
		if err := s.Validate(); err != nil {
			errBadRequest(w, err.Error())
			return
		}
		s.ModifiedDate = time.Now().UTC()
		s.UserId = ctx.Get(r, "user_id").(int64)
		if !saved(w, models.PutSMTP(&s)) {
			return
		}
		JSONResponse(w, s, http.StatusOK)
	}
}

// ConnectSendingProfile starts connecting a profile to its Google or Microsoft
// account. It answers with the page on which the owner of the account allows
// it, and which leads back to /oauth/callback of the panel.
func (as *Server) ConnectSendingProfile(w http.ResponseWriter, r *http.Request) {
	id, _ := strconv.ParseInt(mux.Vars(r)["id"], 0, 64)
	uid := ctx.Get(r, "user_id").(int64)
	if _, err := models.GetSMTP(id, uid); err != nil {
		JSONResponse(w, models.Response{Success: false, Message: "SMTP not found"}, http.StatusNotFound)
		return
	}
	request := struct {
		RedirectURL string `json:"redirect_url"`
	}{}
	if !decode(w, r, &request) {
		return
	}
	link, err := models.StartOAuth(models.KindSending, id, uid, request.RedirectURL)
	if err != nil {
		errBadRequest(w, err.Error())
		return
	}
	JSONResponse(w, map[string]string{"url": link}, http.StatusOK)
}
