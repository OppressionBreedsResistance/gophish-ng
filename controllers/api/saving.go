package api

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"

	log "github.com/OppressionBreedsResistance/gophish-ng/logger"
	"github.com/OppressionBreedsResistance/gophish-ng/models"
)

// errBadRequest answers with the reason why a request can't be carried out.
func errBadRequest(w http.ResponseWriter, message string) {
	JSONResponse(w, models.Response{Success: false, Message: message}, http.StatusBadRequest)
}

// saves lets one change finish before the next one is compared with what is
// stored.
var saves sync.Mutex

// beginSave has to run before the current version is read for a PUT request.
// The function it returns has to be called when the answer is ready.
func beginSave(r *http.Request) func() {
	if r.Method != http.MethodPut {
		return func() {}
	}
	// A slow client must not hold up the others. If the request is cut off,
	// decoding it fails.
	body, err := io.ReadAll(r.Body)
	if err != nil {
		log.Warn(err)
	}
	r.Body = io.NopCloser(bytes.NewReader(body))
	saves.Lock()
	return saves.Unlock
}

// changedByOthers reports, and answers the request, when the object was saved
// by someone else after the client opened it. The client says which one it
// opened by sending its modified_date in the If-Match header. Clients that
// don't send it overwrite whatever there is.
func changedByOthers(w http.ResponseWriter, r *http.Request, modified time.Time) bool {
	opened := strings.Trim(r.Header.Get("If-Match"), `"`)
	if opened == "" || opened == "*" {
		return false
	}
	t, err := time.Parse(time.RFC3339Nano, opened)
	if err == nil && t.Equal(modified) {
		return false
	}
	JSONResponse(w, models.Response{Success: false, Message: "This was changed somewhere else after you opened it. Copy what you need, then open it again to see the current version."}, http.StatusPreconditionFailed)
	return true
}

// decode reads the request into v. If that isn't possible it answers the
// request and returns false.
func decode(w http.ResponseWriter, r *http.Request, v interface{}) bool {
	if err := json.NewDecoder(r.Body).Decode(v); err != nil {
		log.Error(err)
		errBadRequest(w, "Invalid request: "+err.Error())
		return false
	}
	return true
}

// saved answers a request that couldn't be saved with the reason, and reports
// whether it was saved.
func saved(w http.ResponseWriter, err error) bool {
	if err == nil {
		return true
	}
	status := http.StatusInternalServerError
	if errors.As(err, &models.NameInUseError{}) {
		status = http.StatusConflict
	}
	if errors.Is(err, models.ErrNoReadKey) {
		status = http.StatusBadRequest
	}
	JSONResponse(w, models.Response{Success: false, Message: err.Error()}, status)
	return false
}
