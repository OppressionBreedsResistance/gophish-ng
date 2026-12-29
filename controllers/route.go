package controllers

import (
	"compress/gzip"
	"context"
	"crypto/tls"
	"errors"
	"html/template"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	filippocsrf "filippo.io/csrf"
	csrf "filippo.io/csrf/gorilla"
	"github.com/NYTimes/gziphandler"
	"github.com/OppressionBreedsResistance/gophish-ng/auth"
	"github.com/OppressionBreedsResistance/gophish-ng/config"
	ctx "github.com/OppressionBreedsResistance/gophish-ng/context"
	"github.com/OppressionBreedsResistance/gophish-ng/controllers/api"
	log "github.com/OppressionBreedsResistance/gophish-ng/logger"
	mid "github.com/OppressionBreedsResistance/gophish-ng/middleware"
	"github.com/OppressionBreedsResistance/gophish-ng/middleware/ratelimit"
	"github.com/OppressionBreedsResistance/gophish-ng/models"
	"github.com/OppressionBreedsResistance/gophish-ng/util"
	"github.com/OppressionBreedsResistance/gophish-ng/worker"
	"github.com/gorilla/handlers"
	"github.com/gorilla/mux"
	"github.com/gorilla/sessions"
	"github.com/jordan-wright/unindexed"
)

// AdminServerOption is a functional option that is used to configure the
// admin server
type AdminServerOption func(*AdminServer)

// AdminServer is an HTTP server that implements the administrative Gophish
// handlers, including the dashboard and REST API.
type AdminServer struct {
	server  *http.Server
	worker  worker.Worker
	config  config.AdminServer
	limiter *ratelimit.PostLimiter
	codes   *codeLimiter
}

var defaultTLSConfig = &tls.Config{
	PreferServerCipherSuites: true,
	CurvePreferences: []tls.CurveID{
		tls.X25519,
		tls.CurveP256,
	},
	MinVersion: tls.VersionTLS12,
	CipherSuites: []uint16{
		tls.TLS_ECDHE_ECDSA_WITH_AES_256_GCM_SHA384,
		tls.TLS_ECDHE_RSA_WITH_AES_256_GCM_SHA384,
		tls.TLS_ECDHE_ECDSA_WITH_CHACHA20_POLY1305,
		tls.TLS_ECDHE_RSA_WITH_CHACHA20_POLY1305,
		tls.TLS_ECDHE_ECDSA_WITH_AES_128_GCM_SHA256,
		tls.TLS_ECDHE_RSA_WITH_AES_128_GCM_SHA256,

		// Kept for backwards compatibility with some clients
		tls.TLS_RSA_WITH_AES_256_GCM_SHA384,
		tls.TLS_RSA_WITH_AES_128_GCM_SHA256,
	},
}

// WithWorker is an option that sets the background worker.
func WithWorker(w worker.Worker) AdminServerOption {
	return func(as *AdminServer) {
		as.worker = w
	}
}

// NewAdminServer returns a new instance of the AdminServer with the
// provided config and options applied.
func NewAdminServer(config config.AdminServer, options ...AdminServerOption) *AdminServer {
	defaultWorker, _ := worker.New()
	defaultServer := &http.Server{
		ReadTimeout: 10 * time.Second,
		Addr:        config.ListenURL,
	}
	defaultLimiter := ratelimit.NewPostLimiter()
	as := &AdminServer{
		worker:  defaultWorker,
		server:  defaultServer,
		limiter: defaultLimiter,
		config:  config,
		codes:   newCodeLimiter(),
	}
	for _, opt := range options {
		opt(as)
	}
	as.registerRoutes()
	return as
}

// Start launches the admin server, listening on the configured address.
func (as *AdminServer) Start() {
	if as.worker != nil {
		go as.worker.Start()
	}
	if as.config.UseTLS {
		// Only support TLS 1.2 and above - ref #1691, #1689
		as.server.TLSConfig = defaultTLSConfig
		err := util.CheckAndCreateSSL(as.config.CertPath, as.config.KeyPath)
		if err != nil {
			log.Fatal(err)
		}
		log.Infof("Starting admin server at https://%s", as.config.ListenURL)
		fatalUnlessClosed(as.server.ListenAndServeTLS(as.config.CertPath, as.config.KeyPath))
		return
	}
	// If TLS isn't configured, just listen on HTTP
	log.Infof("Starting admin server at http://%s", as.config.ListenURL)
	fatalUnlessClosed(as.server.ListenAndServe())
}

// fatalUnlessClosed ends the program when a server fails, but not when it was
// shut down, so that the rest of the shutdown can finish.
func fatalUnlessClosed(err error) {
	if !errors.Is(err, http.ErrServerClosed) {
		log.Fatal(err)
	}
}

// sendingTimeout is how long shutting down waits for the emails being sent. It
// leaves time for the rest within the 90 seconds systemd gives a service.
const sendingTimeout = time.Minute

// Shutdown finishes the emails being sent and attempts to gracefully shutdown
// the server.
func (as *AdminServer) Shutdown() error {
	if as.worker != nil {
		as.worker.Shutdown(sendingTimeout)
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second*10)
	defer cancel()
	return as.server.Shutdown(ctx)
}

// SetupAdminRoutes creates the routes for handling requests to the web interface.
// This function returns an http.Handler to be used in http.ListenAndServe().
func (as *AdminServer) registerRoutes() {
	router := mux.NewRouter()
	// Base Front-end routes
	router.HandleFunc("/login", mid.Use(as.Login, as.limiter.Limit))
	router.HandleFunc("/login/code", as.LoginCode)
	router.HandleFunc("/logout", mid.Use(as.Logout, mid.RequireLogin))
	router.HandleFunc("/reset_password", mid.Use(as.ResetPassword, mid.RequireLogin))
	router.HandleFunc("/settings", mid.Use(as.Settings, mid.RequireLogin))
	router.HandleFunc("/settings/read_code{use:(?:/use)?}", mid.Use(as.ReadCode, mid.RequireLogin)).Methods(http.MethodPost)
	router.HandleFunc("/settings/two_factor/{action:start|enable|codes|disable}", mid.Use(as.TwoFactor, mid.RequireLogin)).Methods(http.MethodPost)
	router.HandleFunc("/oauth/callback", mid.Use(as.OAuthCallback, mid.RequireLogin))
	// The pages of the panel, drawn in the browser by the code in ui/
	for path, title := range map[string]string{
		"/":                                 "Dashboard",
		"/campaigns":                        "Campaigns",
		"/campaigns/new":                    "New campaign",
		"/campaigns/{id:[0-9]+}":            "Campaign",
		"/templates":                        "Email templates",
		"/templates/{id:[0-9]+|new}":        "Email template",
		"/groups":                           "Recipients",
		"/groups/{id:[0-9]+|new}":           "Recipients",
		"/landing_pages":                    "Landing pages",
		"/landing_pages/{id:[0-9]+|new}":    "Landing page",
		"/sending_profiles":                 "Sending profiles",
		"/sending_profiles/{id:[0-9]+|new}": "Sending profile",
	} {
		router.HandleFunc(path, mid.Use(appPage(title), mid.RequireLogin))
	}
	for path, title := range map[string]string{
		"/users":    "Users",
		"/webhooks": "Webhooks",
	} {
		router.HandleFunc(path, mid.Use(appPage(title), mid.RequirePermission(models.PermissionModifySystem), mid.RequireLogin))
	}
	router.HandleFunc("/impersonate", mid.Use(as.Impersonate, mid.RequirePermission(models.PermissionModifySystem), mid.RequireLogin))
	// Create the API routes
	api := api.NewServer(
		api.WithWorker(as.worker),
		api.WithLimiter(as.limiter),
	)
	router.PathPrefix("/api/").Handler(api)

	// Setup static file serving
	static := http.FileServer(unindexed.Dir("./static/"))
	// Only these: no login is needed for them, and static/ also has the
	// attachments made for recipients.
	router.PathPrefix("/ui/").Handler(revalidate(static))
	router.PathPrefix("/images/").Handler(static)

	// Setup CSRF Protection. filippo.io/csrf/gorilla rejects cross-origin
	// browser requests based on the Sec-Fetch-Site and Origin headers (the
	// same mechanism as net/http.CrossOriginProtection), so it works over
	// plain HTTP and behind proxies without tokens or Referer checks. The
	// csrf_token form field and the csrf_key setting are kept for
	// compatibility but no longer used.
	warnInvalidTrustedOrigins(as.config.TrustedOrigins)
	csrfHandler := csrf.Protect(nil,
		csrf.FieldName("csrf_token"),
		csrf.TrustedOrigins(as.config.TrustedOrigins))
	adminHandler := csrfHandler(router)
	adminHandler = mid.Use(adminHandler.ServeHTTP, mid.CSRFExceptions, mid.GetContext, mid.ApplySecurityHeaders)

	// Setup GZIP compression
	gzipWrapper, _ := gziphandler.NewGzipLevelHandler(gzip.BestCompression)
	adminHandler = gzipWrapper(adminHandler)

	// Respect X-Forwarded-For and X-Real-IP headers in case we're behind a
	// reverse proxy.
	adminHandler = mid.TrustedProxies(mid.Loopback, as.config.TrustedProxies).Handler(adminHandler)

	// Setup logging
	adminHandler = mid.HideSecrets(handlers.CombinedLoggingHandler(log.Writer(), adminHandler))
	as.server.Handler = adminHandler
}

// bootData is what the panel needs to know before it can call the API. It is
// embedded in the page as JSON; see Boot in ui/src/api.ts.
type bootData struct {
	User    string `json:"user"`
	APIKey  string `json:"apiKey"`
	Admin   bool   `json:"admin"`
	Version string `json:"version"`
	Title   string `json:"title"`
	// TwoFactor and RecoveryCodes are about the user's two-factor
	// authentication.
	TwoFactor     bool  `json:"twoFactor"`
	RecoveryCodes int64 `json:"recoveryCodes"`
	// ReadCode is when the user's latest code for submitted passwords was
	// created.
	ReadCode string        `json:"readCode"`
	Flashes  []interface{} `json:"flashes"`
}

// appPage returns the handler for a page of the panel. The content is drawn in
// the browser, so all pages share one template.
func appPage(title string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		user := ctx.Get(r, "user").(models.User)
		session := ctx.Get(r, "session").(*sessions.Session)
		admin, err := user.HasPermission(models.PermissionModifySystem)
		if err != nil {
			log.Error(err)
		}
		boot := bootData{
			User:    user.Username,
			APIKey:  user.ApiKey,
			Admin:   admin,
			Version: config.Version,
			Title:   title,
			Flashes: session.Flashes(),

			TwoFactor: user.TwoFactorEnabled,
			ReadCode:  readCodeCreated(user.Id),
		}
		if user.TwoFactorEnabled {
			if boot.RecoveryCodes, err = models.RecoveryCodesLeft(user.Id); err != nil {
				log.Error(err)
			}
		}
		if err = session.Save(r, w); err != nil {
			log.Error(err)
		}
		// The page contains the API key
		w.Header().Set("Cache-Control", "no-store")
		renderPage(w, http.StatusOK, "app", boot)
	}
}

// revalidate makes browsers check for a newer version of the panel on every
// load, so that an upgrade never mixes old and new files.
func revalidate(next http.Handler) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-cache")
		next.ServeHTTP(w, r)
	}
}

// renderPage writes the page made from templates/<name>.html.
func renderPage(w http.ResponseWriter, status int, name string, data interface{}) {
	t, err := template.ParseFiles("templates/" + name + ".html")
	if err != nil {
		log.Error(err)
		http.Error(w, "Error loading the page", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	if err = t.Execute(w, data); err != nil {
		log.Error(err)
	}
}

// formParams is the data for the pages shown outside of the panel, for signing
// in and setting a new password.
type formParams struct {
	User    models.User
	Flashes []interface{}
	Token   string
}

// formToken returns the value of the csrf_token field. The CSRF protection
// ignores it, but scripts that sign in may expect the field to be there.
func formToken(r *http.Request) string {
	return csrf.Token(r) //nolint:staticcheck // deprecated because it is not needed
}

// Settings handles the changing of settings
func (as *AdminServer) Settings(w http.ResponseWriter, r *http.Request) {
	switch {
	case r.Method == "GET":
		appPage("Settings")(w, r)
	case r.Method == "POST":
		u := ctx.Get(r, "user").(models.User)
		currentPw := r.FormValue("current_password")
		newPassword := r.FormValue("new_password")
		confirmPassword := r.FormValue("confirm_new_password")
		// Check the current password
		err := auth.ValidatePassword(currentPw, u.Hash)
		msg := models.Response{Success: true, Message: "Settings Updated Successfully"}
		if err != nil {
			msg.Message = "The current password is not correct"
			msg.Success = false
			api.JSONResponse(w, msg, http.StatusBadRequest)
			return
		}
		newHash, err := auth.ValidatePasswordChange(u.Hash, newPassword, confirmPassword)
		if err != nil {
			msg.Message = err.Error()
			msg.Success = false
			api.JSONResponse(w, msg, http.StatusBadRequest)
			return
		}
		u.Hash = string(newHash)
		// Whoever knew the old password could read the API key
		u.ApiKey = auth.GenerateSecureKey(auth.APIKeyLength)
		if err = models.PutUser(&u); err != nil {
			msg.Message = err.Error()
			msg.Success = false
			api.JSONResponse(w, msg, http.StatusInternalServerError)
			return
		}
		session := ctx.Get(r, "session").(*sessions.Session)
		mid.SignIn(session, u)
		if err = session.Save(r, w); err != nil {
			log.Error(err)
		}
		msg.Data = u.ApiKey
		api.JSONResponse(w, msg, http.StatusOK)
	}
}

func (as *AdminServer) nextOrIndex(w http.ResponseWriter, r *http.Request) {
	next := "/"
	url, err := url.Parse(r.FormValue("next"))
	if err == nil {
		path := url.EscapedPath()
		if path != "" {
			next = "/" + strings.TrimLeft(path, "/")
		}
	}
	http.Redirect(w, r, next, http.StatusFound)
}

func (as *AdminServer) handleInvalidLogin(w http.ResponseWriter, r *http.Request, message string) {
	session := ctx.Get(r, "session").(*sessions.Session)
	Flash(w, r, "danger", message)
	params := formParams{Token: formToken(r), Flashes: session.Flashes()}
	session.Save(r, w)
	renderPage(w, http.StatusUnauthorized, "login", params)
}

// Impersonate allows an admin to login to a user account without needing the password
func (as *AdminServer) Impersonate(w http.ResponseWriter, r *http.Request) {

	if r.Method == "POST" {
		username := r.FormValue("username")
		u, err := models.GetUserByUsername(username)
		if err != nil {
			log.Error(err)
			http.Error(w, err.Error(), http.StatusNotFound)
			return
		}
		session := ctx.Get(r, "session").(*sessions.Session)
		mid.SignIn(session, u)
		session.Save(r, w)
	}
	http.Redirect(w, r, "/", http.StatusFound)
}

// unknownUserHash is what the password of a user who doesn't exist is compared
// with, so that the answer takes as long as for others.
var unknownUserHash = sync.OnceValue(func() string {
	hash, err := auth.GeneratePasswordHash(auth.GenerateSecureKey(auth.APIKeyLength))
	if err != nil {
		log.Error(err)
	}
	return hash
})

// Login handles the authentication flow for a user. If credentials are valid,
// a session is created
func (as *AdminServer) Login(w http.ResponseWriter, r *http.Request) {
	session := ctx.Get(r, "session").(*sessions.Session)
	switch {
	case r.Method == "GET":
		params := formParams{Token: formToken(r), Flashes: session.Flashes()}
		session.Save(r, w)
		renderPage(w, http.StatusOK, "login", params)
	case r.Method == "POST":
		// Find the user with the provided username
		username, password := r.FormValue("username"), r.FormValue("password")
		u, err := models.GetUserByUsername(username)
		if err != nil {
			log.Error(err)
			_ = auth.ValidatePassword(password, unknownUserHash())
			as.handleInvalidLogin(w, r, "Invalid Username/Password")
			return
		}
		// Validate the user's password
		err = auth.ValidatePassword(password, u.Hash)
		if err != nil {
			log.Error(err)
			as.handleInvalidLogin(w, r, "Invalid Username/Password")
			return
		}
		if u.AccountLocked {
			as.handleInvalidLogin(w, r, "Account Locked")
			return
		}
		if u.TwoFactorEnabled {
			mid.SetPending(session, u)
			if err = session.Save(r, w); err != nil {
				log.Error(err)
			}
			http.Redirect(w, r, "/login/code?next="+url.QueryEscape(r.FormValue("next")), http.StatusFound)
			return
		}
		as.finishLogin(w, r, u)
	}
}

// finishLogin starts the session of a user who has proved who they are.
func (as *AdminServer) finishLogin(w http.ResponseWriter, r *http.Request, u models.User) {
	u.LastLogin = time.Now().UTC()
	if err := models.PutUser(&u); err != nil {
		log.Error(err)
	}
	session := ctx.Get(r, "session").(*sessions.Session)
	mid.SignIn(session, u)
	if err := session.Save(r, w); err != nil {
		log.Error(err)
	}
	as.nextOrIndex(w, r)
}

// Logout destroys the current user session
func (as *AdminServer) Logout(w http.ResponseWriter, r *http.Request) {
	session := ctx.Get(r, "session").(*sessions.Session)
	mid.SignOut(session)
	Flash(w, r, "success", "You have successfully logged out")
	session.Save(r, w)
	http.Redirect(w, r, "/login", http.StatusFound)
}

// ResetPassword handles the password reset flow when a password change is
// required either by the Gophish system or an administrator.
//
// This handler is meant to be used when a user is required to reset their
// password, not just when they want to.
//
// This is an important distinction since in this handler we don't require
// the user to re-enter their current password, as opposed to the flow
// through the settings handler.
//
// To that end, if the user doesn't require a password change, we will
// redirect them to the settings page.
func (as *AdminServer) ResetPassword(w http.ResponseWriter, r *http.Request) {
	u := ctx.Get(r, "user").(models.User)
	session := ctx.Get(r, "session").(*sessions.Session)
	if !u.PasswordChangeRequired {
		Flash(w, r, "info", "Please reset your password through the settings page")
		session.Save(r, w)
		http.Redirect(w, r, "/settings", http.StatusTemporaryRedirect)
		return
	}
	params := formParams{User: u, Token: formToken(r)}
	switch {
	case r.Method == http.MethodGet:
		params.Flashes = session.Flashes()
		session.Save(r, w)
		renderPage(w, http.StatusOK, "reset_password", params)
		return
	case r.Method == http.MethodPost:
		newPassword := r.FormValue("password")
		confirmPassword := r.FormValue("confirm_password")
		newHash, err := auth.ValidatePasswordChange(u.Hash, newPassword, confirmPassword)
		if err != nil {
			Flash(w, r, "danger", err.Error())
			params.Flashes = session.Flashes()
			session.Save(r, w)
			renderPage(w, http.StatusBadRequest, "reset_password", params)
			return
		}
		u.PasswordChangeRequired = false
		u.Hash = newHash
		if err = models.PutUser(&u); err != nil {
			Flash(w, r, "danger", err.Error())
			params.Flashes = session.Flashes()
			session.Save(r, w)
			renderPage(w, http.StatusInternalServerError, "reset_password", params)
			return
		}
		mid.SignIn(session, u)
		if err = session.Save(r, w); err != nil {
			log.Error(err)
		}
		as.nextOrIndex(w, r)
	}
}

// Flash handles the rendering flash messages
func Flash(w http.ResponseWriter, r *http.Request, t string, m string) {
	session := ctx.Get(r, "session").(*sessions.Session)
	session.AddFlash(models.Flash{
		Type:    t,
		Message: m,
	})
}

// warnInvalidTrustedOrigins logs the trusted_origins entries the CSRF
// protection cannot use, since filippo.io/csrf/gorilla skips them silently.
// As in gorilla/csrf, an entry without a scheme means https://.
func warnInvalidTrustedOrigins(origins []string) {
	p := filippocsrf.New()
	for _, o := range origins {
		full := o
		if !strings.Contains(full, "://") {
			full = "https://" + full
		}
		if err := p.AddTrustedOrigin(full); err != nil {
			log.Errorf("ignoring trusted_origins entry: %v", err)
		}
	}
}
