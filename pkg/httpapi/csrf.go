package httpapi

import (
	"mime"
	"net/http"
	"net/url"
	"strings"

	"github.com/rs/zerolog/log"
)

// csrfGuard - refuses requests that change something when they come from
// another site's page.
//
// A page you visit can make your browser send a POST to anything it can
// reach, including a bridge on your own network. Cross-site requests with
// "simple" content types (text/plain, form posts) go out without a CORS
// preflight, and every handler here parses its body as JSON whatever the
// content type said. With no dashboard password set no cookie is needed
// either, so such a page could switch the night light, start sounds or set
// the dashboard password for you.
//
// Two checks on every request that isn't GET, HEAD or OPTIONS:
//
//  1. Origin: browsers send it on cross-origin and same-origin POST, PUT and
//     DELETE, and a page can't forge it. If it's there it must be this
//     dashboard's own address, or one in Config.AllowedOrigins. Without it
//     (curl, Home Assistant and other non-browser clients) Sec-Fetch-Site
//     says whether a browser made the request from another site.
//  2. Content type: a request with a body must say application/json, which
//     is what the dashboard sends. A cross-site page can't send that without
//     a preflight, and nothing here answers preflights.
//
// Requests without a body or an Origin, such as curl's, pass.
func (s *Server) csrfGuard(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodGet, http.MethodHead, http.MethodOptions:
			next.ServeHTTP(w, r)
			return
		}

		if origin := r.Header.Get("Origin"); origin != "" {
			if !s.sameOrigin(origin, r) {
				refuse(w, r, http.StatusForbidden, "cross_origin_request",
					"Requests from another site aren't accepted. Behind a reverse proxy that changes the host name, set NANIT_ALLOWED_ORIGINS to the address you open the dashboard at.")
				return
			}
		} else if site := r.Header.Get("Sec-Fetch-Site"); site == "cross-site" || site == "same-site" {
			refuse(w, r, http.StatusForbidden, "cross_origin_request",
				"Requests from another site aren't accepted.")
			return
		}

		// ContentLength is -1 when the length isn't known (chunked)
		if r.ContentLength != 0 && !isJSON(r.Header.Get("Content-Type")) {
			refuse(w, r, http.StatusUnsupportedMediaType, "unsupported_media_type",
				"Send the body as application/json.")
			return
		}

		next.ServeHTTP(w, r)
	})
}

func refuse(w http.ResponseWriter, r *http.Request, status int, code, message string) {
	log.Warn().
		Str("method", r.Method).
		Str("path", r.URL.Path).
		Str("origin", r.Header.Get("Origin")).
		Str("host", r.Host).
		Str("sec_fetch_site", r.Header.Get("Sec-Fetch-Site")).
		Msg("Refused a request that changes something: " + code)
	writeError(w, status, code, message)
}

func isJSON(contentType string) bool {
	mediaType, _, err := mime.ParseMediaType(contentType)
	return err == nil && mediaType == "application/json"
}

// sameOrigin - whether origin (an Origin header's value) is this dashboard:
// the host the request was sent to, the one a reverse proxy says it was
// reached at, or a configured address. A browser can't set X-Forwarded-Host
// on a cross-site request, so trusting it doesn't open anything to pages.
func (s *Server) sameOrigin(origin string, r *http.Request) bool {
	// Sandboxed frames and some redirects send "null"
	u, err := url.Parse(origin)
	if err != nil || u.Host == "" {
		return false
	}
	if strings.EqualFold(u.Host, r.Host) {
		return true
	}
	if fwd := r.Header.Get("X-Forwarded-Host"); fwd != "" {
		first, _, _ := strings.Cut(fwd, ",")
		if strings.EqualFold(u.Host, strings.TrimSpace(first)) {
			return true
		}
	}
	normalized := strings.ToLower(u.Scheme + "://" + u.Host)
	for _, allowed := range s.Config.AllowedOrigins {
		if normalized == strings.ToLower(strings.TrimRight(strings.TrimSpace(allowed), "/")) {
			return true
		}
	}
	return false
}
