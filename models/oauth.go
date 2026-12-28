package models

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/OppressionBreedsResistance/gophish-ng/auth"
	"github.com/OppressionBreedsResistance/gophish-ng/dialer"
	log "github.com/OppressionBreedsResistance/gophish-ng/logger"
	"golang.org/x/oauth2"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// Google and Microsoft don't let programs sign in to their mail servers with
// the password of the account. Instead, the owner of the account allows a
// registered application (the client) to use it, on a page of Google or
// Microsoft. This gives a refresh token, which is exchanged for access tokens
// that work for about an hour. Mail servers take them with the XOAUTH2
// mechanism.

// How gophish signs in to a mail server. Empty means a username and password.
const (
	AuthGoogle    = "google"
	AuthMicrosoft = "microsoft"
)

// What gophish uses an account for.
const (
	// KindSending is for a sending profile.
	KindSending = "smtp"
	// KindReports is for the mailbox with the reported emails of a user.
	KindReports = "imap"
)

// OAuthEndpoints are the addresses of the providers. {tenant} is replaced by
// the Microsoft tenant.
var OAuthEndpoints = map[string]oauth2.Endpoint{
	AuthGoogle: {
		AuthURL:   "https://accounts.google.com/o/oauth2/v2/auth",
		TokenURL:  "https://oauth2.googleapis.com/token",
		AuthStyle: oauth2.AuthStyleInParams,
	},
	AuthMicrosoft: {
		AuthURL:   "https://login.microsoftonline.com/{tenant}/oauth2/v2.0/authorize",
		TokenURL:  "https://login.microsoftonline.com/{tenant}/oauth2/v2.0/token",
		AuthStyle: oauth2.AuthStyleInParams,
	},
}

type oauthProvider struct {
	name string
	// scopes by what the account is used for. Without the first one it doesn't
	// work, and users can leave it out on the page of the provider.
	scopes map[string][]string
}

var oauthProviders = map[string]oauthProvider{
	// Google has no permission just for sending by SMTP or just for IMAP.
	AuthGoogle: {"Google", map[string][]string{
		KindSending: {"https://mail.google.com/", "openid", "email"},
		KindReports: {"https://mail.google.com/", "openid", "email"},
	}},
	AuthMicrosoft: {"Microsoft", map[string][]string{
		KindSending: {"https://outlook.office.com/SMTP.Send", "offline_access", "openid", "email", "profile"},
		KindReports: {"https://outlook.office.com/IMAP.AccessAsUser.All", "offline_access", "openid", "email", "profile"},
	}},
}

const (
	// oauthRedirectPath is where the providers send the browser back to.
	oauthRedirectPath = "/oauth/callback"
	// oauthFlowLifetime is how long allowing access may take.
	oauthFlowLifetime = 15 * time.Minute
	// oauthMargin is how long an access token has to work at the least.
	oauthMargin = 2 * time.Minute
)

// Errors about signing in with a Google or Microsoft account.
var (
	ErrSMTPNotConnected = errors.New("The sending profile is not connected to its Google or Microsoft account. Open the profile and connect it") //nolint:staticcheck // shown to the user as it is
	ErrIMAPNotConnected = errors.New("The mailbox is not connected to its Google or Microsoft account. Connect it in the settings")              //nolint:staticcheck // shown to the user as it is
	ErrOAuthType        = errors.New("Unknown way to sign in to the mail server")                                                                //nolint:staticcheck // shown to the user as it is
	ErrOAuthUsername    = errors.New("Enter the email address of the account")                                                                   //nolint:staticcheck // shown to the user as it is
	ErrOAuthClient      = errors.New("Enter the client ID and the client secret")                                                                //nolint:staticcheck // shown to the user as it is
	ErrOAuthTenant      = errors.New("The tenant is a domain or an ID, such as contoso.onmicrosoft.com")                                         //nolint:staticcheck // shown to the user as it is
	ErrOAuthCert        = errors.New("Certificate errors can't be ignored with a Google or Microsoft account")                                   //nolint:staticcheck // shown to the user as it is
	ErrOAuthTLS         = errors.New("A Google or Microsoft account needs a connection with TLS")                                                //nolint:staticcheck // shown to the user as it is
	ErrOAuthRedirect    = errors.New("The address to come back to has to be this panel")                                                         //nolint:staticcheck // shown to the user as it is
	ErrOAuthFlow        = errors.New("Connecting the account took too long or was started by someone else. Try again")                           //nolint:staticcheck // shown to the user as it is
)

// OAuthGrant is the permission to use an account.
type OAuthGrant struct {
	Kind string `gorm:"primaryKey"`
	// OwnerId is the ID of the sending profile, or of the user whose mailbox it is
	OwnerId      int64 `gorm:"primaryKey;autoIncrement:false"`
	Account      string
	RefreshToken string
	AccessToken  string
	Expiry       time.Time
}

// TableName specifies the database tablename for Gorm to use
func (OAuthGrant) TableName() string {
	return "oauth_grants"
}

// oauthLogin is how a sending profile or a mailbox signs in to its server.
type oauthLogin struct {
	kind     string
	id, uid  int64 // of the profile or the user as in OAuthGrant, and of the user
	name     string
	authType string
	username string
	clientID string
	secret   string
	tenant   string
}

func (s *SMTP) login() oauthLogin {
	return oauthLogin{KindSending, s.Id, s.UserId, fmt.Sprintf("sending profile %q", s.Name), s.AuthType, s.Username, s.OAuthClientID, s.OAuthClientSecret, s.OAuthTenant}
}

func (im *IMAP) login() oauthLogin {
	return oauthLogin{KindReports, im.UserId, im.UserId, fmt.Sprintf("the mailbox of user %d", im.UserId), im.AuthType, im.Username, im.OAuthClientID, im.OAuthClientSecret, im.OAuthTenant}
}

// loadLogin returns the login as it is stored.
func loadLogin(kind string, id, uid int64) (oauthLogin, error) {
	if kind == KindSending {
		s, err := GetSMTP(id, uid)
		return s.login(), err
	}
	ims, err := GetIMAP(uid)
	if err != nil {
		return oauthLogin{}, err
	}
	if kind != KindReports || id != uid || len(ims) == 0 {
		return oauthLogin{}, gorm.ErrRecordNotFound
	}
	return ims[0].login(), nil
}

func (l oauthLogin) notConnected() error {
	if l.kind == KindReports {
		return ErrIMAPNotConnected
	}
	return ErrSMTPNotConnected
}

func (l oauthLogin) grant(tx *gorm.DB) *gorm.DB {
	return tx.Model(&OAuthGrant{}).Where("kind=? and owner_id=?", l.kind, l.id)
}

func deleteGrant(tx *gorm.DB, kind string, id int64) error {
	return tx.Where("kind=? and owner_id=?", kind, id).Delete(&OAuthGrant{}).Error
}

var tenantPattern = regexp.MustCompile(`^[A-Za-z0-9.-]*$`)

func (l oauthLogin) validate(ignoreCertErrors bool) error {
	switch {
	case l.authType == "":
		return nil
	case oauthProviders[l.authType].name == "":
		return ErrOAuthType
	case !validateFromAddress(l.username):
		return ErrOAuthUsername
	case l.clientID == "" || l.secret == "":
		return ErrOAuthClient
	case !tenantPattern.MatchString(l.tenant):
		return ErrOAuthTenant
	case ignoreCertErrors:
		return ErrOAuthCert
	}
	return nil
}

// clearUnusedAuth empties what the way to sign in doesn't use.
func clearUnusedAuth(authType string, password, clientID, secret, tenant *string) {
	if authType == "" {
		*clientID, *secret = "", ""
	} else {
		*password = ""
	}
	if authType != AuthMicrosoft {
		*tenant = ""
	}
}

func (s *SMTP) dropUnusedAuth() {
	clearUnusedAuth(s.AuthType, &s.Password, &s.OAuthClientID, &s.OAuthClientSecret, &s.OAuthTenant)
}

func (im *IMAP) dropUnusedAuth() {
	clearUnusedAuth(im.AuthType, &im.Password, &im.OAuthClientID, &im.OAuthClientSecret, &im.OAuthTenant)
}

// sameAccount tells whether the grant for one login is good for the other.
// Microsoft accounts can use shared mailboxes, so there the username may
// change.
func (l oauthLogin) sameAccount(other oauthLogin) bool {
	return l.authType == other.authType && l.clientID == other.clientID && l.tenant == other.tenant &&
		(l.authType != AuthGoogle || strings.EqualFold(l.username, other.username))
}

// dropOldGrant forgets the connected account if the profile is about to use
// another one.
func dropOldGrant(tx *gorm.DB, s *SMTP) error {
	old := SMTP{}
	if err := tx.Where("id=?", s.Id).First(&old).Error; err != nil {
		return notFoundAs(err, nil)
	}
	if old.login().sameAccount(s.login()) {
		return nil
	}
	return deleteGrant(tx, KindSending, s.Id)
}

// connectedTo returns whether the owner of the account gave the permission,
// and the address of the account.
func (l oauthLogin) connectedTo() (bool, string, error) {
	if l.authType == "" {
		return false, "", nil
	}
	g := OAuthGrant{}
	err := l.grant(db).First(&g).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return false, "", nil
	}
	return err == nil, g.Account, err
}

// loadConnections fills in which accounts the profiles are connected to.
func loadConnections(ss ...*SMTP) (err error) {
	for _, s := range ss {
		if s.OAuthConnected, s.OAuthAccount, err = s.login().connectedTo(); err != nil {
			return err
		}
	}
	return nil
}

// checkConnected returns an error if the profile can't send yet.
func (s *SMTP) checkConnected() error {
	if s.AuthType == "" {
		return nil
	}
	if err := loadConnections(s); err != nil {
		return err
	}
	if !s.OAuthConnected {
		return ErrSMTPNotConnected
	}
	return nil
}

func (l oauthLogin) config(redirectURL string) *oauth2.Config {
	tenant := l.tenant
	if tenant == "" {
		tenant = "common"
	}
	e := OAuthEndpoints[l.authType]
	e.AuthURL = strings.ReplaceAll(e.AuthURL, "{tenant}", tenant)
	e.TokenURL = strings.ReplaceAll(e.TokenURL, "{tenant}", tenant)
	return &oauth2.Config{
		ClientID:     l.clientID,
		ClientSecret: l.secret,
		Endpoint:     e,
		RedirectURL:  redirectURL,
		Scopes:       oauthProviders[l.authType].scopes[l.kind],
	}
}

// oauthContext makes requests to the providers respect the limits on outgoing
// connections, and end at some point.
func oauthContext() (context.Context, context.CancelFunc) {
	client := &http.Client{Transport: &http.Transport{
		Proxy:             http.ProxyFromEnvironment,
		DialContext:       dialer.Dialer().DialContext,
		DisableKeepAlives: true,
	}}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	return context.WithValue(ctx, oauth2.HTTPClient, client), cancel
}

// oauthFlow is a connection that was started and waits for the user to come
// back from the provider.
type oauthFlow struct {
	kind        string
	id, uid     int64
	redirectURL string
	verifier    string
	until       time.Time
}

var oauthFlows = struct {
	sync.Mutex
	byState map[string]oauthFlow
}{byState: map[string]oauthFlow{}}

// StartOAuth returns the page of the provider on which the owner of the
// account allows using it. It leads back to redirectURL. The ID is that of the
// sending profile, or for KindReports of the user.
func StartOAuth(kind string, id, uid int64, redirectURL string) (string, error) {
	u, err := url.Parse(redirectURL)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" || u.Path != oauthRedirectPath || u.RawQuery != "" || u.Fragment != "" {
		return "", ErrOAuthRedirect
	}
	l, err := loadLogin(kind, id, uid)
	if err != nil {
		return "", err
	}
	if l.authType == "" {
		return "", ErrOAuthType
	}
	if err := l.validate(false); err != nil {
		return "", err
	}
	state := auth.GenerateSecureKey(32)
	flow := oauthFlow{kind: kind, id: id, uid: uid, redirectURL: redirectURL, verifier: oauth2.GenerateVerifier(), until: time.Now().Add(oauthFlowLifetime)}
	oauthFlows.Lock()
	for k, f := range oauthFlows.byState {
		if time.Now().After(f.until) {
			delete(oauthFlows.byState, k)
		}
	}
	oauthFlows.byState[state] = flow
	oauthFlows.Unlock()

	options := []oauth2.AuthCodeOption{oauth2.S256ChallengeOption(flow.verifier)}
	if l.authType == AuthGoogle {
		// Google gives a refresh token only for offline access, and only the
		// first time unless it asks for consent again.
		options = append(options, oauth2.AccessTypeOffline, oauth2.SetAuthURLParam("prompt", "consent"), oauth2.SetAuthURLParam("login_hint", l.username))
	} else {
		options = append(options, oauth2.SetAuthURLParam("prompt", "select_account"))
	}
	return l.config(redirectURL).AuthCodeURL(state, options...), nil
}

// OAuthResult is what an answer of a provider was about.
type OAuthResult struct {
	Kind    string
	OwnerId int64
	Account string
}

// FinishOAuth handles the answer of the provider: either a code to get the
// tokens with, or a problem. It returns what the answer is about, if that is
// known.
func FinishOAuth(uid int64, state, code, problem string) (OAuthResult, error) {
	oauthFlows.Lock()
	flow, ok := oauthFlows.byState[state]
	// An answer meant for someone else is left for them.
	if ok && flow.uid == uid {
		delete(oauthFlows.byState, state)
	}
	oauthFlows.Unlock()
	if !ok || flow.uid != uid || time.Now().After(flow.until) {
		return OAuthResult{}, ErrOAuthFlow
	}
	res := OAuthResult{Kind: flow.kind, OwnerId: flow.id}
	l, err := loadLogin(flow.kind, flow.id, uid)
	if err != nil {
		return res, err
	}
	if l.authType == "" {
		return res, ErrOAuthFlow
	}
	p := oauthProviders[l.authType]
	if problem != "" || code == "" {
		return res, fmt.Errorf("%s did not allow it: %s", p.name, problem)
	}
	ctx, cancel := oauthContext()
	defer cancel()
	t, err := l.config(flow.redirectURL).Exchange(ctx, code, oauth2.VerifierOption(flow.verifier))
	if err != nil {
		return res, fmt.Errorf("%s refused the connection. Check the client ID, the client secret and the redirect address. The answer was: %w", p.name, err)
	}
	// Microsoft may leave out the address in front of the name of the scope.
	needed := strings.TrimPrefix(strings.ToLower(p.scopes[l.kind][0]), "https://outlook.office.com/")
	if scope, _ := t.Extra("scope").(string); scope != "" && !strings.Contains(strings.ToLower(scope), needed) {
		return res, fmt.Errorf("The permission to use the mailbox is missing. Connect again and leave all boxes on the page of %s ticked", p.name) //nolint:staticcheck // shown to the user as it is
	}
	if t.RefreshToken == "" {
		return res, fmt.Errorf("%s gave access only for an hour. Remove this application from the account's connected apps, then connect again", p.name)
	}
	res.Account = accountOf(t)
	if l.authType == AuthGoogle && res.Account != "" && !strings.EqualFold(res.Account, l.username) {
		return res, fmt.Errorf("You allowed access to %s, but the account entered here is %s. Choose that account, or change it here", res.Account, l.username) //nolint:staticcheck // shown to the user as it is
	}
	if res.Account == "" {
		res.Account = l.username
	}
	row := OAuthGrant{Kind: l.kind, OwnerId: l.id, Account: res.Account, RefreshToken: t.RefreshToken, AccessToken: t.AccessToken, Expiry: t.Expiry.UTC()}
	return res, db.Clauses(clause.OnConflict{UpdateAll: true}).Create(&row).Error
}

// accountOf reads the address of the account from the ID token. It came
// straight from the provider, so its signature doesn't have to be checked.
func accountOf(t *oauth2.Token) string {
	raw, _ := t.Extra("id_token").(string)
	parts := strings.Split(raw, ".")
	if len(parts) != 3 {
		return ""
	}
	payload, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return ""
	}
	claims := struct {
		Email    string `json:"email"`
		Username string `json:"preferred_username"`
	}{}
	if err := json.Unmarshal(payload, &claims); err != nil {
		return ""
	}
	if claims.Email != "" {
		return claims.Email
	}
	return claims.Username
}

// OAuthAccess is how connections get the access tokens of an account.
type OAuthAccess struct {
	Token func() (string, error)
	// Refused has to be called with a token the mail server didn't take.
	Refused func(token string)
}

func (l oauthLogin) access() *OAuthAccess {
	if l.authType == "" {
		return nil
	}
	return &OAuthAccess{Token: l.token, Refused: func(token string) {
		if err := l.grant(db).Where("access_token=?", token).Update("access_token", "").Error; err != nil {
			log.Error(err)
		}
	}}
}

// Access returns how the profile gets access tokens, or nil if it has a password.
func (s *SMTP) Access() *OAuthAccess { return s.login().access() }

// Access returns how the mailbox gets access tokens, or nil if it has a password.
func (im *IMAP) Access() *OAuthAccess { return im.login().access() }

type grantKey struct {
	kind string
	id   int64
}

// tokenRefreshes lets only one connection at a time get a new token for a
// grant. Microsoft replaces the refresh token each time.
var tokenRefreshes sync.Map

// token returns an access token for the mail server.
func (l oauthLogin) token() (string, error) {
	lock, _ := tokenRefreshes.LoadOrStore(grantKey{l.kind, l.id}, &sync.Mutex{})
	lock.(*sync.Mutex).Lock()
	defer lock.(*sync.Mutex).Unlock()

	// The stored login counts: tests come with one that may have been changed,
	// and must not use the account of another user.
	stored, err := loadLogin(l.kind, l.id, l.uid)
	if err != nil {
		return "", notFoundAs(err, l.notConnected())
	}
	g := OAuthGrant{}
	if err := l.grant(db).First(&g).Error; err != nil {
		return "", notFoundAs(err, l.notConnected())
	}
	if g.AccessToken != "" && time.Until(g.Expiry) > oauthMargin {
		return g.AccessToken, nil
	}
	ctx, cancel := oauthContext()
	defer cancel()
	fresh, err := stored.config("").TokenSource(ctx, &oauth2.Token{RefreshToken: g.RefreshToken}).Token()
	// A connection made in the meantime must not be changed.
	row := l.grant(db).Where("refresh_token=?", g.RefreshToken)
	refusal := &oauth2.RetrieveError{}
	if errors.As(err, &refusal) && refusal.ErrorCode == "invalid_grant" {
		log.Errorf("%s lost its access to %s: %v", stored.name, g.Account, err)
		if err := row.Delete(&OAuthGrant{}).Error; err != nil {
			log.Error(err)
		}
		return "", l.notConnected()
	}
	if err != nil {
		return "", fmt.Errorf("couldn't get access to %s: %w", g.Account, err)
	}
	err = row.Updates(map[string]interface{}{"access_token": fresh.AccessToken, "refresh_token": fresh.RefreshToken, "expiry": fresh.Expiry.UTC()}).Error
	return fresh.AccessToken, err
}
