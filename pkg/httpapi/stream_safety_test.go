package httpapi

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/andrewshaodev/nanit-web/pkg/baby"
	"github.com/stretchr/testify/assert"
)

// Stream start and stop take the UID from the request body, and it names a
// folder that starting a stream empties. Only the account's cameras are
// accepted.
func TestStreamRequestsNeedAKnownBaby(t *testing.T) {
	app, mux := newTestServer(t)
	app.Sessions.SetBabies([]baby.Baby{{UID: "baby1", Name: "Baby"}})

	for _, path := range []string{"/api/stream/start/", "/api/stream/stop/"} {
		for _, uid := range []string{"..", "../history", "unknown"} {
			body := strings.NewReader(`{"baby_uid":"` + uid + `"}`)
			w := httptest.NewRecorder()
			mux.ServeHTTP(w, signedIn(t, app, asJSON(httptest.NewRequest("POST", path, body))))
			assert.Equal(t, http.StatusNotFound, w.Code, "%s %s", path, uid)
		}
	}
	_, started := app.HLS.GetTranscoder("..")
	assert.False(t, started)
}

// Only the playlist and segments ffmpeg writes are served
func TestHLSServesOnlyStreamFiles(t *testing.T) {
	app, mux := newTestServer(t)
	app.Sessions.SetBabies([]baby.Baby{{UID: "baby1"}})
	for _, name := range []string{"session.json", "history.db", "playlist.m3u8.bak", "segment_x.ts"} {
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, signedIn(t, app, httptest.NewRequest("GET", "/api/stream/hls/baby1/"+name, nil)))
		assert.Equal(t, http.StatusBadRequest, w.Code, name)
	}
}

// The routes used to be given the camera list once, at startup. When the
// bridge started before signing in to Nanit, that list stayed empty, and so
// did /api/babies, until a restart.
func TestBabiesAreReadPerRequest(t *testing.T) {
	app, mux := newTestServer(t)
	app.Sessions.SetBabies([]baby.Baby{{UID: "baby1", Name: "Baby"}})

	w := httptest.NewRecorder()
	mux.ServeHTTP(w, signedIn(t, app, httptest.NewRequest("GET", "/api/babies", nil)))
	assert.Equal(t, http.StatusOK, w.Code)
	assert.Contains(t, w.Body.String(), `"uid":"baby1"`)
}
