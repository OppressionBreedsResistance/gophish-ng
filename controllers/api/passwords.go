package api

import (
	"errors"
	"net/http"
	"strconv"

	ctx "github.com/OppressionBreedsResistance/gophish-ng/context"
	log "github.com/OppressionBreedsResistance/gophish-ng/logger"
	"github.com/OppressionBreedsResistance/gophish-ng/models"
	"github.com/gorilla/mux"
	"gorm.io/gorm"
)

// CampaignPasswords returns the passwords submitted in a campaign to the user
// who has the read code for them. Neither is kept.
func (as *Server) CampaignPasswords(w http.ResponseWriter, r *http.Request) {
	id, _ := strconv.ParseInt(mux.Vars(r)["id"], 0, 64)
	req := struct {
		Code string `json:"code"`
	}{}
	if !decode(w, r, &req) {
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	opened, err := models.OpenPasswords(id, ctx.Get(r, "user_id").(int64), req.Code)
	if errors.Is(err, models.ErrReadCode) || errors.Is(err, gorm.ErrRecordNotFound) {
		campaignError(w, err)
		return
	}
	if err != nil {
		JSONResponse(w, models.Response{Success: false, Message: "The passwords can't be read"}, http.StatusInternalServerError)
		return
	}
	log.Infof("the passwords of campaign %d were read by the user %d", id, ctx.Get(r, "user_id").(int64))
	JSONResponse(w, opened, http.StatusOK)
}
