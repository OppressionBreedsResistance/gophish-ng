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
	return rewriteLinks(next, func(name, parameter string) string {
		if slices.Contains(secretParameters, name) {
			return name + "=***"
		}
		return parameter
	})
}

// LogOnly keeps all parameters but the given ones out of the access log. What
// visitors send may be a password.
func LogOnly(names ...string) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return rewriteLinks(next, func(name, parameter string) string {
			if slices.Contains(names, name) {
				return parameter
			}
			return "***"
		})
	}
}

func rewriteLinks(next http.Handler, rewrite func(name, parameter string) string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r.RequestURI = rewriteLink(r.RequestURI, rewrite)
		if referer := r.Referer(); referer != "" {
			r.Header.Set("Referer", rewriteLink(referer, rewrite))
		}
		next.ServeHTTP(w, r)
	})
}

func rewriteLink(link string, rewrite func(name, parameter string) string) string {
	path, query, ok := strings.Cut(link, "?")
	if !ok {
		return link
	}
	parameters := strings.Split(query, "&")
	for i, parameter := range parameters {
		name, _, _ := strings.Cut(parameter, "=")
		if unescaped, err := url.QueryUnescape(name); err == nil {
			name = unescaped
		}
		parameters[i] = rewrite(name, parameter)
	}
	return path + "?" + strings.Join(parameters, "&")
}
