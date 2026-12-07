package httpapi

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/andrewshaodev/nanit-web/pkg/baby"
	"github.com/andrewshaodev/nanit-web/pkg/camera"
	"github.com/andrewshaodev/nanit-web/pkg/client"
	"github.com/andrewshaodev/nanit-web/pkg/history"
	"github.com/andrewshaodev/nanit-web/pkg/session"
	"github.com/andrewshaodev/nanit-web/pkg/streaming"
	"github.com/andrewshaodev/nanit-web/pkg/webauth"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Every request frontend/src/lib/api.ts makes, spelled exactly as it builds
// them. Keep this in step with api.ts: it is what guards the dashboard when
// routes change.
var frontendRequests = []struct{ method, path string }{
	{"GET", "/api/status"},
	{"GET", "/api/device-info/baby1"},
	{"GET", "/api/history/sensor/baby1?start=0&end=1&limit=10"},
	{"GET", "/api/history/summary/baby1?start=0&end=1"},
	{"GET", "/api/history/day-night/baby1?start=0&end=1"},
	{"DELETE", "/api/history/reset/baby1"},
	{"GET", "/api/cries/baby1?start=0&end=1"},
	{"GET", "/api/cries/baby1/1700000000.0-abc/vod/1700000100/index.m3u8"},
	{"POST", "/api/control/night-light"},
	{"POST", "/api/control/standby"},
	{"POST", "/api/auth/login"},
	{"POST", "/api/auth/verify-2fa"},
	{"GET", "/api/auth/status"},
	{"DELETE", "/api/auth/reset"},
	{"POST", "/api/stream/start/"},
	{"POST", "/api/stream/stop/"},
	{"GET", "/api/stream/status/baby1"},
	{"GET", "/api/health/baby1"},
	{"GET", "/api/streaming/info"},
	{"PUT", "/api/streaming/password"},
	{"POST", "/api/streaming/password/regenerate"},
	{"GET", "/api/streaming/source"},
	{"PUT", "/api/streaming/source"},
	{"GET", "/api/stream/hls/baby1/playlist.m3u8"},
	{"GET", "/api/stream/live/baby1"},
	{"GET", "/api/sound/baby1"},
	{"POST", "/api/sound/baby1/play"},
	{"POST", "/api/sound/baby1/stop"},
	{"POST", "/api/sound/baby1/volume"},
	{"GET", "/api/speaker"},
	{"PUT", "/api/speaker/settings"},
	{"DELETE", "/api/speaker/settings"},
	{"POST", "/api/speaker/refresh"},
	{"POST", "/api/speaker/volume"},
	{"POST", "/api/speaker/brightness"},
	{"POST", "/api/speaker/color"},
	{"POST", "/api/speaker/power"},
	{"POST", "/api/speaker/play"},
	{"POST", "/api/speaker/stop"},
	{"POST", "/api/speaker/light"},
	{"GET", "/api/speaker/routines"},
	{"PUT", "/api/speaker/routines"},
	{"DELETE", "/api/speaker/routines/1"},
	{"GET", "/api/webauth/status"},
	{"POST", "/api/webauth/login"},
	{"POST", "/api/webauth/logout"},
	{"POST", "/api/webauth/set-password"},
	{"POST", "/api/webauth/change-password"},
	{"POST", "/api/webauth/remove-password"},
}

// Public: the page has to load these before anyone has signed in
var publicRequests = map[string]bool{
	"/api/webauth/status": true,
	"/api/webauth/login":  true,
	"/api/webauth/logout": true,
}

// newTestServer is the API with a dashboard password, no cameras running
// and history off. Files go in a temp dir.
func newTestServer(t *testing.T) (*Server, http.Handler) {
	t.Helper()
	dir := t.TempDir()
	wa := webauth.NewWebAuth(filepath.Join(dir, "password.json"))
	require.NoError(t, wa.SetPassword("correct horse battery staple"))
	tracker, err := history.NewTracker(dir, false)
	require.NoError(t, err)

	state := baby.NewStateManager()
	s := &Server{
		Config:    Config{SessionFile: filepath.Join(dir, "session.json"), WebDir: dir},
		Sessions:  session.NewSessionStore(),
		State:     state,
		Cameras:   camera.NewRegistry(camera.Options{}, camera.Deps{State: state}),
		HLS:       streaming.NewHLSManager(filepath.Join(dir, "hls")),
		History:   tracker,
		WebAuth:   wa,
		Nanit:     &client.NanitClient{},
		StartedAt: time.Now(),
	}
	return s, s.Handler()
}

// signedIn adds a valid dashboard session to r
func signedIn(t *testing.T, s *Server, r *http.Request) *http.Request {
	t.Helper()
	id, err := s.WebAuth.CreateSession()
	require.NoError(t, err)
	r.AddCookie(&http.Cookie{Name: sessionCookie, Value: id})
	return r
}

// Each request reaches its handler with the method the frontend uses. The
// requests have no body and the app has no cameras, so the handlers answer
// 400/404/503, but never 405 or the mux's own 404.
func TestFrontendRequestsAreRouted(t *testing.T) {
	app, mux := newTestServer(t)

	for _, req := range frontendRequests {
		t.Run(req.method+" "+req.path, func(t *testing.T) {
			// Signed out: 401, apart from the public routes
			w := httptest.NewRecorder()
			mux.ServeHTTP(w, httptest.NewRequest(req.method, req.path, nil))
			if publicRequests[req.path] {
				assert.NotEqual(t, http.StatusUnauthorized, w.Code)
			} else {
				assert.Equal(t, http.StatusUnauthorized, w.Code)
			}

			// Signed in: routed, with the method accepted
			w = httptest.NewRecorder()
			mux.ServeHTTP(w, signedIn(t, app, httptest.NewRequest(req.method, req.path, nil)))
			assert.NotEqual(t, http.StatusMethodNotAllowed, w.Code, w.Body.String())
			assert.NotContains(t, w.Body.String(), `"error":"not_found"`, "no route")
		})
	}
}

// The icons and manifest load without the dashboard password, as the
// browser and the iPhone home screen fetch them without the cookie
func TestPublicFiles(t *testing.T) {
	app, mux := newTestServer(t)
	for _, name := range publicFiles {
		require.NoError(t, os.WriteFile(filepath.Join(app.Config.WebDir, name), []byte(name), 0o644))
	}
	for _, name := range publicFiles {
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest("GET", "/"+name, nil))
		assert.Equal(t, http.StatusOK, w.Code, name)
		assert.Equal(t, name, w.Body.String())
	}
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, httptest.NewRequest("GET", "/manifest.webmanifest", nil))
	assert.Equal(t, "application/manifest+json", w.Header().Get("Content-Type"))
}
