package api

import (
	"encoding/json"
	"errors"
	"net/http"
	"time"

	ctx "github.com/OppressionBreedsResistance/gophish-ng/context"
	"github.com/OppressionBreedsResistance/gophish-ng/imap"
	"github.com/OppressionBreedsResistance/gophish-ng/models"
	"gorm.io/gorm"
)

// IMAPServerValidate handles requests for the /api/imapserver/validate endpoint
func (as *Server) IMAPServerValidate(w http.ResponseWriter, r *http.Request) {
	switch {
	case r.Method == "GET":
		JSONResponse(w, models.Response{Success: false, Message: "Only POSTs allowed"}, http.StatusBadRequest)
	case r.Method == "POST":
		im := models.IMAP{}
		err := json.NewDecoder(r.Body).Decode(&im)
		if err != nil {
			JSONResponse(w, models.Response{Success: false, Message: "Invalid request"}, http.StatusBadRequest)
			return
		}
		im.UserId = ctx.Get(r, "user_id").(int64)
		err = imap.Validate(&im)
		if err != nil {
			JSONResponse(w, models.Response{Success: false, Message: err.Error()}, http.StatusOK)
			return
		}
		JSONResponse(w, models.Response{Success: true, Message: "Successful login."}, http.StatusCreated)
	}
}

// IMAPServer handles requests for the /api/imapserver/ endpoint
func (as *Server) IMAPServer(w http.ResponseWriter, r *http.Request) {
	switch {
	case r.Method == "GET":
		ss, err := models.GetIMAP(ctx.Get(r, "user_id").(int64))
		if err != nil {
			JSONResponse(w, models.Response{Success: false, Message: err.Error()}, http.StatusInternalServerError)
			return
		}
		JSONResponse(w, ss, http.StatusOK)

	// POST: Update database
	case r.Method == "POST":
		im := models.IMAP{}
		err := json.NewDecoder(r.Body).Decode(&im)
		if err != nil {
			JSONResponse(w, models.Response{Success: false, Message: "Invalid data. Please check your IMAP settings."}, http.StatusBadRequest)
			return
		}
		im.ModifiedDate = time.Now().UTC()
		im.UserId = ctx.Get(r, "user_id").(int64)
		err = models.PostIMAP(&im, ctx.Get(r, "user_id").(int64))
		if err != nil {
			JSONResponse(w, models.Response{Success: false, Message: err.Error()}, http.StatusInternalServerError)
			return
		}
		JSONResponse(w, models.Response{Success: true, Message: "Successfully saved IMAP settings."}, http.StatusCreated)
	}
}

// ConnectIMAP starts connecting the mailbox to its Google or Microsoft account.
// It works like ConnectSendingProfile.
func (as *Server) ConnectIMAP(w http.ResponseWriter, r *http.Request) {
	request := struct {
		RedirectURL string `json:"redirect_url"`
	}{}
	if !decode(w, r, &request) {
		return
	}
	uid := ctx.Get(r, "user_id").(int64)
	link, err := models.StartOAuth(models.KindReports, uid, uid, request.RedirectURL)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		JSONResponse(w, models.Response{Success: false, Message: "Save the settings of the mailbox first"}, http.StatusNotFound)
		return
	}
	if err != nil {
		errBadRequest(w, err.Error())
		return
	}
	JSONResponse(w, map[string]string{"url": link}, http.StatusOK)
}
