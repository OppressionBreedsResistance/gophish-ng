package controllers

import (
	"encoding/base64"
	"errors"
	"fmt"
	"net/http"
	"sync"
	"time"

	"github.com/OppressionBreedsResistance/gophish-ng/auth"
	ctx "github.com/OppressionBreedsResistance/gophish-ng/context"
	"github.com/OppressionBreedsResistance/gophish-ng/controllers/api"
	log "github.com/OppressionBreedsResistance/gophish-ng/logger"
	mid "github.com/OppressionBreedsResistance/gophish-ng/middleware"
	"github.com/OppressionBreedsResistance/gophish-ng/models"
	"github.com/gorilla/mux"
	"github.com/gorilla/sessions"
	"github.com/skip2/go-qrcode"
	"golang.org/x/time/rate"
)

// Codes have only six digits, so guessing has to be slow: ten attempts, and
// one more every two minutes. The limit is per user and not per address,
// because the attempts could come from many addresses.
const (
	codeAttempts = 10
	codeInterval = 2 * time.Minute
)

var errTooManyCodes = errors.New("Too many attempts. Try again in a few minutes") //nolint:staticcheck // shown to the user as it is

type codeLimiter struct {
	sync.Mutex
	users map[int64]*rate.Limiter
}

func newCodeLimiter() *codeLimiter {
	return &codeLimiter{users: map[int64]*rate.Limiter{}}
}

func (l *codeLimiter) allow(uid int64) bool {
	l.Lock()
	defer l.Unlock()
	if l.users[uid] == nil {
		l.users[uid] = rate.NewLimiter(rate.Every(codeInterval), codeAttempts)
	}
	return l.users[uid].Allow()
}

// useCode checks and uses up a code of the user.
func (as *AdminServer) useCode(uid int64, code string) (recovery bool, err error) {
	if !as.codes.allow(uid) {
		return false, errTooManyCodes
	}
	return models.UseTwoFactorCode(uid, code)
}

// LoginCode is the second step of signing in, for users with two-factor
// authentication.
func (as *AdminServer) LoginCode(w http.ResponseWriter, r *http.Request) {
	session := ctx.Get(r, "session").(*sessions.Session)
	u, ok := mid.Pending(session)
	if !ok {
		http.Redirect(w, r, "/login", http.StatusFound)
		return
	}
	params := formParams{User: u, Token: formToken(r)}
	if r.Method != http.MethodPost {
		renderPage(w, http.StatusOK, "login_code", params)
		return
	}
	recovery, err := as.useCode(u.Id, r.FormValue("code"))
	if err != nil {
		log.Warnf("two-factor code of %s refused: %v", u.Username, err)
		status := http.StatusUnauthorized
		if errors.Is(err, errTooManyCodes) {
			status = http.StatusTooManyRequests
		}
		params.Flashes = []interface{}{models.Flash{Type: "danger", Message: err.Error()}}
		renderPage(w, status, "login_code", params)
		return
	}
	if recovery {
		left, err := models.RecoveryCodesLeft(u.Id)
		if err != nil {
			log.Error(err)
		}
		Flash(w, r, "warning", fmt.Sprintf("You signed in with a recovery code, which doesn't work again. Codes left: %d. You can create new ones in Settings.", left))
	}
	as.finishLogin(w, r, u)
}

// TwoFactor turns the two-factor authentication of the signed-in user on and
// off.
func (as *AdminServer) TwoFactor(w http.ResponseWriter, r *http.Request) {
	u := ctx.Get(r, "user").(models.User)
	action := mux.Vars(r)["action"]
	refuse := func(err error) {
		api.JSONResponse(w, models.Response{Success: false, Message: err.Error()}, http.StatusBadRequest)
	}
	// The secret behind "enable" was only shown to someone with the password.
	if action != "enable" {
		if err := auth.ValidatePassword(r.FormValue("password"), u.Hash); err != nil {
			refuse(errors.New("The password is not correct")) //nolint:staticcheck // shown to the user as it is
			return
		}
	}
	if action == "codes" || action == "disable" {
		if _, err := as.useCode(u.Id, r.FormValue("code")); err != nil {
			refuse(err)
			return
		}
	}
	var data interface{}
	var err error
	switch action {
	case "start":
		data, err = startTwoFactor(u)
	case "enable":
		if !as.codes.allow(u.Id) {
			err = errTooManyCodes
			break
		}
		data, err = recoveryCodes(models.EnableTwoFactor(u.Id, r.FormValue("code")))
	case "codes":
		data, err = recoveryCodes(models.NewRecoveryCodes(u.Id))
	case "disable":
		err = models.DisableTwoFactor(u.Id)
	}
	if err != nil {
		refuse(err)
		return
	}
	if action == "enable" || action == "disable" {
		log.Infof("%s changed two-factor authentication: %s", u.Username, action)
		as.renewSession(w, r, u.Id)
	}
	// The answer may contain the secret or the codes
	w.Header().Set("Cache-Control", "no-store")
	api.JSONResponse(w, models.Response{Success: true, Data: data}, http.StatusOK)
}

func recoveryCodes(codes []string, err error) (interface{}, error) {
	return map[string][]string{"codes": codes}, err
}

func startTwoFactor(u models.User) (interface{}, error) {
	secret, err := models.StartTwoFactor(u.Id)
	if err != nil {
		return nil, err
	}
	png, err := qrcode.Encode(auth.TOTPURI(u.Username, secret), qrcode.Medium, 256)
	if err != nil {
		return nil, err
	}
	return map[string]string{"secret": secret, "qr": base64.StdEncoding.EncodeToString(png)}, nil
}

// renewSession keeps the user signed in here after a change that ends all
// their sessions.
func (as *AdminServer) renewSession(w http.ResponseWriter, r *http.Request, uid int64) {
	u, err := models.GetUser(uid)
	if err != nil {
		log.Error(err)
		return
	}
	session := ctx.Get(r, "session").(*sessions.Session)
	mid.SignIn(session, u)
	if err := session.Save(r, w); err != nil {
		log.Error(err)
	}
}
