package api

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"

	ctx "github.com/OppressionBreedsResistance/gophish-ng/context"
	log "github.com/OppressionBreedsResistance/gophish-ng/logger"
	"github.com/OppressionBreedsResistance/gophish-ng/models"
	"github.com/gorilla/mux"
	"gorm.io/gorm"
)

// campaignError answers with 404 for a campaign the user doesn't have and
// with 400 and the reason for everything else.
func campaignError(w http.ResponseWriter, err error) {
	log.Error(err)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		JSONResponse(w, models.Response{Success: false, Message: "Campaign not found"}, http.StatusNotFound)
		return
	}
	JSONResponse(w, models.Response{Success: false, Message: err.Error()}, http.StatusBadRequest)
}

// CampaignConfig returns the configuration of a campaign with its history
// (GET) or changes a campaign in place (PUT).
func (as *Server) CampaignConfig(w http.ResponseWriter, r *http.Request) {
	id, _ := strconv.ParseInt(mux.Vars(r)["id"], 0, 64)
	uid := ctx.Get(r, "user_id").(int64)
	switch r.Method {
	case http.MethodGet:
	case http.MethodPut:
		u := models.CampaignUpdate{}
		if err := json.NewDecoder(r.Body).Decode(&u); err != nil {
			JSONResponse(w, models.Response{Success: false, Message: "Invalid JSON structure"}, http.StatusBadRequest)
			return
		}
		if err := models.UpdateCampaign(id, uid, u); err != nil {
			campaignError(w, err)
			return
		}
	default:
		JSONResponse(w, models.Response{Success: false, Message: "Method not allowed"}, http.StatusMethodNotAllowed)
		return
	}
	h, err := models.GetCampaignConfig(id, uid)
	if err != nil {
		campaignError(w, err)
		return
	}
	JSONResponse(w, h, http.StatusOK)
}

// ActiveCampaigns lists the campaigns that are not completed, what they use
// and how much they still have to send.
func (as *Server) ActiveCampaigns(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		JSONResponse(w, models.Response{Success: false, Message: "Method not allowed"}, http.StatusMethodNotAllowed)
		return
	}
	cs, err := models.GetActiveCampaigns(ctx.Get(r, "user_id").(int64))
	if err != nil {
		log.Error(err)
		JSONResponse(w, models.Response{Success: false, Message: err.Error()}, http.StatusInternalServerError)
		return
	}
	JSONResponse(w, cs, http.StatusOK)
}

// CampaignResume makes a completed campaign active again.
func (as *Server) CampaignResume(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		JSONResponse(w, models.Response{Success: false, Message: "Method not allowed"}, http.StatusMethodNotAllowed)
		return
	}
	id, _ := strconv.ParseInt(mux.Vars(r)["id"], 0, 64)
	opts := models.ResumeOptions{}
	if err := json.NewDecoder(r.Body).Decode(&opts); err != nil {
		JSONResponse(w, models.Response{Success: false, Message: "Invalid JSON structure"}, http.StatusBadRequest)
		return
	}
	queued, err := models.ResumeCampaign(id, ctx.Get(r, "user_id").(int64), opts)
	if err != nil {
		campaignError(w, err)
		return
	}
	JSONResponse(w, models.Response{
		Success: true,
		Message: fmt.Sprintf("Campaign resumed. Emails queued: %d", queued),
		Data:    map[string]int{"queued": queued},
	}, http.StatusOK)
}

// CampaignGroups lists the groups that have people of the campaign.
func (as *Server) CampaignGroups(w http.ResponseWriter, r *http.Request) {
	id, _ := strconv.ParseInt(mux.Vars(r)["id"], 0, 64)
	groups, err := models.GetCampaignGroups(id, ctx.Get(r, "user_id").(int64))
	if err != nil {
		campaignError(w, err)
		return
	}
	JSONResponse(w, groups, http.StatusOK)
}

// CampaignRemovePersonalData deletes who the recipients of a completed campaign
// were, and the groups that are listed.
func (as *Server) CampaignRemovePersonalData(w http.ResponseWriter, r *http.Request) {
	id, _ := strconv.ParseInt(mux.Vars(r)["id"], 0, 64)
	req := struct {
		Groups []int64 `json:"groups"`
	}{}
	if !decode(w, r, &req) {
		return
	}
	if err := models.RemovePersonalData(id, ctx.Get(r, "user_id").(int64), req.Groups); err != nil {
		campaignError(w, err)
		return
	}
	JSONResponse(w, models.Response{Success: true, Message: "Personal data removed"}, http.StatusOK)
}

// CampaignReportResult marks a recipient as having reported the email, for
// reports that arrive outside of the tracked channels.
func (as *Server) CampaignReportResult(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		JSONResponse(w, models.Response{Success: false, Message: "Method not allowed"}, http.StatusMethodNotAllowed)
		return
	}
	id, _ := strconv.ParseInt(mux.Vars(r)["id"], 0, 64)
	rs, err := models.GetResult(mux.Vars(r)["rid"])
	if err != nil || rs.CampaignId != id || rs.UserId != ctx.Get(r, "user_id").(int64) {
		JSONResponse(w, models.Response{Success: false, Message: "Result not found"}, http.StatusNotFound)
		return
	}
	if !rs.Reported {
		if err := rs.HandleEmailReport(models.EventDetails{}); err != nil {
			campaignError(w, err)
			return
		}
	}
	JSONResponse(w, models.Response{Success: true, Message: "Marked as reported"}, http.StatusOK)
}

// Preview renders template sources for one recipient without sending anything.
func (as *Server) Preview(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		JSONResponse(w, models.Response{Success: false, Message: "Method not allowed"}, http.StatusMethodNotAllowed)
		return
	}
	p := models.PreviewRequest{}
	if err := json.NewDecoder(r.Body).Decode(&p); err != nil {
		JSONResponse(w, models.Response{Success: false, Message: "Invalid JSON structure"}, http.StatusBadRequest)
		return
	}
	out, err := models.RenderPreview(p)
	if err != nil {
		JSONResponse(w, models.Response{Success: false, Message: err.Error()}, http.StatusBadRequest)
		return
	}
	JSONResponse(w, out, http.StatusOK)
}
