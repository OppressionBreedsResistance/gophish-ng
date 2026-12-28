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

// Templates handles the functionality for the /api/templates endpoint
func (as *Server) Templates(w http.ResponseWriter, r *http.Request) {
	switch {
	case r.Method == "GET":
		ts, err := models.GetTemplates(ctx.Get(r, "user_id").(int64))
		if err != nil {
			log.Error(err)
		}
		JSONResponse(w, ts, http.StatusOK)
	//POST: Create a new template and return it as JSON
	case r.Method == "POST":
		t := models.Template{}
		if !decode(w, r, &t) {
			return
		}
		if err := t.Validate(); err != nil {
			errBadRequest(w, err.Error())
			return
		}
		t.ModifiedDate = time.Now().UTC()
		t.UserId = ctx.Get(r, "user_id").(int64)
		if !saved(w, models.PostTemplate(&t)) {
			return
		}
		JSONResponse(w, t, http.StatusCreated)
	}
}

// Template handles the functions for the /api/templates/:id endpoint
func (as *Server) Template(w http.ResponseWriter, r *http.Request) {
	defer beginSave(r)()
	vars := mux.Vars(r)
	id, _ := strconv.ParseInt(vars["id"], 0, 64)
	t, err := models.GetTemplate(id, ctx.Get(r, "user_id").(int64))
	if err != nil {
		JSONResponse(w, models.Response{Success: false, Message: "Template not found"}, http.StatusNotFound)
		return
	}
	switch {
	case r.Method == "GET":
		JSONResponse(w, t, http.StatusOK)
	case r.Method == "DELETE":
		err = models.DeleteTemplate(id, ctx.Get(r, "user_id").(int64))
		if err != nil {
			JSONResponse(w, models.Response{Success: false, Message: "Error deleting template"}, http.StatusInternalServerError)
			return
		}
		JSONResponse(w, models.Response{Success: true, Message: "Template deleted successfully!"}, http.StatusOK)
	case r.Method == "PUT":
		if changedByOthers(w, r, t.ModifiedDate) {
			return
		}
		// The id is the one from the URL, and the user the one who asks
		t = models.Template{}
		if !decode(w, r, &t) {
			return
		}
		if t.Id != id {
			errBadRequest(w, "The id in the URL and the one in the request are different")
			return
		}
		if err := t.Validate(); err != nil {
			errBadRequest(w, err.Error())
			return
		}
		t.ModifiedDate = time.Now().UTC()
		t.UserId = ctx.Get(r, "user_id").(int64)
		if !saved(w, models.PutTemplate(&t)) {
			return
		}
		JSONResponse(w, t, http.StatusOK)
	}
}
