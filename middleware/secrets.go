package middleware

import (
	"net/http"
	"net/url"
	"slices"
	"strings"
)

// secretParameters give access to an account: the key of the API, and what
// Google and Microsoft send back after signing in.
var secretParameters = []string{"api_key", "code", "state"}

// HideSecrets keeps secret parameters out of the access log, which is written
// from RequestURI and Referer. Handlers use the URL of the request, which stays
// complete.
func HideSecrets(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r.RequestURI = hideSecrets(r.RequestURI)
		if referer := r.Referer(); referer != "" {
			r.Header.Set("Referer", hideSecrets(referer))
		}
		next.ServeHTTP(w, r)
	})
}

func hideSecrets(link string) string {
	path, query, ok := strings.Cut(link, "?")
	if !ok {
		return link
	}
	parameters := strings.Split(query, "&")
	for i, parameter := range parameters {
		name, _, _ := strings.Cut(parameter, "=")
		if name, err := url.QueryUnescape(name); err == nil && slices.Contains(secretParameters, name) {
			parameters[i] = name + "=***"
		}
	}
	return path + "?" + strings.Join(parameters, "&")
}
