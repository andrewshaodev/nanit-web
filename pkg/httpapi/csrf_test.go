package httpapi

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
)

// reached is a handler that says whether the guard let the request through
func reached(hit *bool) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		*hit = true
		w.WriteHeader(http.StatusNoContent)
	})
}

// asJSON says r's body is JSON, as the dashboard's requests do; the guard
// refuses a body that doesn't. Other tests wrap the requests they send in it.
func asJSON(r *http.Request) *http.Request {
	r.Header.Set("Content-Type", "application/json")
	return r
}

// request builds a request to http://nanit.lan:8080 (the Host the tests use)
func request(method, body string, headers map[string]string) *http.Request {
	var reader io.Reader
	if body != "" {
		reader = strings.NewReader(body)
	}
	r := httptest.NewRequest(method, "http://nanit.lan:8080/api/control/night-light", reader)
	for k, v := range headers {
		r.Header.Set(k, v)
	}
	return r
}

func TestCSRFGuard(t *testing.T) {
	const json = `{"enabled":true}`
	jsonType := map[string]string{"Content-Type": "application/json"}
	with := func(base map[string]string, extra map[string]string) map[string]string {
		out := map[string]string{}
		for k, v := range base {
			out[k] = v
		}
		for k, v := range extra {
			out[k] = v
		}
		return out
	}

	tests := []struct {
		name    string
		allowed []string
		req     *http.Request
		status  int // what the client gets
		reaches bool
	}{
		// What must keep working
		{"dashboard: JSON from its own origin", nil,
			request("POST", json, with(jsonType, map[string]string{"Origin": "http://nanit.lan:8080"})), 204, true},
		{"dashboard: bodyless DELETE from its own origin", nil,
			request("DELETE", "", map[string]string{"Origin": "http://nanit.lan:8080", "Content-Type": "application/json"}), 204, true},
		{"curl or Home Assistant: JSON, no Origin", nil,
			request("POST", json, jsonType), 204, true},
		{"curl: no body, no headers", nil,
			request("POST", "", nil), 204, true},
		{"JSON with a charset", nil,
			request("POST", json, map[string]string{"Content-Type": "application/json; charset=utf-8"}), 204, true},
		{"GET is never checked", nil,
			request("GET", "", map[string]string{"Origin": "https://evil.example"}), 204, true},
		{"OPTIONS is never checked", nil,
			request("OPTIONS", "", map[string]string{"Origin": "https://evil.example"}), 204, true},
		{"browser: same-origin Sec-Fetch-Site without Origin", nil,
			request("POST", json, with(jsonType, map[string]string{"Sec-Fetch-Site": "same-origin"})), 204, true},
		{"reverse proxy: X-Forwarded-Host matches the Origin", nil,
			request("POST", json, with(jsonType, map[string]string{"Origin": "https://nanit.example.com", "X-Forwarded-Host": "nanit.example.com"})), 204, true},
		{"reverse proxy: configured origin", []string{"https://nanit.example.com/"},
			request("POST", json, with(jsonType, map[string]string{"Origin": "https://nanit.example.com"})), 204, true},

		// What must be refused
		{"another site's JSON POST", nil,
			request("POST", json, with(jsonType, map[string]string{"Origin": "https://evil.example"})), 403, false},
		{"another site's text/plain POST (no preflight)", nil,
			request("POST", json, map[string]string{"Content-Type": "text/plain", "Origin": "https://evil.example"}), 403, false},
		{"another site's bodyless POST", nil,
			request("POST", "", map[string]string{"Origin": "https://evil.example"}), 403, false},
		{"another site's DELETE", nil,
			request("DELETE", "", map[string]string{"Origin": "https://evil.example"}), 403, false},
		{"another port on the same host", nil,
			request("POST", json, with(jsonType, map[string]string{"Origin": "http://nanit.lan:9999"})), 403, false},
		{"opaque origin", nil,
			request("POST", json, with(jsonType, map[string]string{"Origin": "null"})), 403, false},
		{"cross-site Sec-Fetch-Site without Origin", nil,
			request("POST", json, with(jsonType, map[string]string{"Sec-Fetch-Site": "cross-site"})), 403, false},
		{"same-site Sec-Fetch-Site without Origin", nil,
			request("POST", json, with(jsonType, map[string]string{"Sec-Fetch-Site": "same-site"})), 403, false},
		{"origin not in the configured list", []string{"https://nanit.example.com"},
			request("POST", json, with(jsonType, map[string]string{"Origin": "https://evil.example"})), 403, false},
		{"form post", nil,
			request("POST", "a=b", map[string]string{"Content-Type": "application/x-www-form-urlencoded"}), 415, false},
		{"text/plain body from a non-browser", nil,
			request("POST", json, map[string]string{"Content-Type": "text/plain"}), 415, false},
		{"body with no content type", nil,
			request("POST", json, nil), 415, false},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var hit bool
			s := &Server{Config: Config{AllowedOrigins: tc.allowed}}
			w := httptest.NewRecorder()
			s.csrfGuard(reached(&hit)).ServeHTTP(w, tc.req)
			assert.Equal(t, tc.status, w.Code)
			assert.Equal(t, tc.reaches, hit, "handler reached")
			if tc.status >= 400 {
				assert.Contains(t, w.Header().Get("Content-Type"), "application/json", "refusals use the API's JSON errors")
				assert.Contains(t, w.Body.String(), `"error"`)
			}
		})
	}
}

// A chunked body has no known length; it still has to be JSON
func TestCSRFGuardChunkedBody(t *testing.T) {
	var hit bool
	s := &Server{}
	r := request("POST", "", map[string]string{"Content-Type": "text/plain"})
	r.Body = io.NopCloser(strings.NewReader("x"))
	r.ContentLength = -1
	w := httptest.NewRecorder()
	s.csrfGuard(reached(&hit)).ServeHTTP(w, r)
	assert.Equal(t, http.StatusUnsupportedMediaType, w.Code)
	assert.False(t, hit)
}

// Through the real routes, signed in: a request from another site is refused
// before any handler runs, and the same request from the dashboard's own
// origin gets as far as the handler (which says the current password is wrong).
func TestCSRFGuardInFrontOfRoutes(t *testing.T) {
	app, mux := newTestServer(t)
	body := `{"current_password":"wrong","new_password":"another long password"}`

	cross := signedIn(t, app, httptest.NewRequest("POST", "/api/webauth/change-password", strings.NewReader(body)))
	cross.Header.Set("Content-Type", "text/plain")
	cross.Header.Set("Origin", "https://evil.example")
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, cross)
	assert.Equal(t, http.StatusForbidden, w.Code)
	assert.Contains(t, w.Body.String(), "cross_origin_request")

	own := signedIn(t, app, httptest.NewRequest("POST", "/api/webauth/change-password", strings.NewReader(body)))
	own.Header.Set("Content-Type", "application/json")
	own.Header.Set("Origin", "http://"+own.Host)
	w = httptest.NewRecorder()
	mux.ServeHTTP(w, own)
	assert.Equal(t, http.StatusUnauthorized, w.Code)
	assert.Contains(t, w.Body.String(), "invalid_current_password")
}
