package main

import (
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/andrewshaodev/nanit-web/pkg/speaker"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func newControl(t *testing.T) http.Handler {
	t.Helper()
	store := speaker.OpenStore(filepath.Join(t.TempDir(), "speaker.json"))
	serial, token := "L151TEST0001", "token"
	require.NoError(t, store.Set(&serial, &token))
	return controlHandler(speaker.New(store, speaker.Options{}))
}

func call(h http.Handler, method, target, body string, headers map[string]string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, target, strings.NewReader(body))
	r.Host = "127.0.0.1:18090"
	r.Header.Set("Content-Type", "application/json")
	for k, v := range headers {
		r.Header.Set(k, v)
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

func TestControlStatus(t *testing.T) {
	w := call(newControl(t), "GET", "/status", "", nil)
	assert.Equal(t, http.StatusOK, w.Code)
	assert.Contains(t, w.Body.String(), `"configured":true`)
	assert.Contains(t, w.Body.String(), `"connected":false`)
	assert.Contains(t, w.Body.String(), `"max_volume":0.5`)
}

// With no speaker connected an action says so; one over the limit is refused
// either way, before anything could be sent
func TestControlActions(t *testing.T) {
	h := newControl(t)
	for _, tc := range []struct {
		path, body string
		want       int
	}{
		{"/volume", `{"volume":0.2}`, http.StatusConflict},
		{"/volume", `{"volume":0.9}`, http.StatusBadRequest},
		{"/brightness", `{"brightness":0.2}`, http.StatusConflict},
		{"/power", `{"on":true}`, http.StatusConflict},
		{"/play", `{"name":"Rain","volume":0.2}`, http.StatusConflict},
		{"/play", `{"name":"Rain","volume":0.9}`, http.StatusBadRequest},
		{"/refresh", `{}`, http.StatusConflict},
		// Incomplete or malformed requests
		{"/volume", `{}`, http.StatusBadRequest},
		{"/power", `{}`, http.StatusBadRequest},
		{"/play", `{"name":"Rain"}`, http.StatusBadRequest},
		{"/volume", `not json`, http.StatusBadRequest},
	} {
		w := call(h, "POST", tc.path, tc.body, nil)
		assert.Equal(t, tc.want, w.Code, "%s %s -> %s", tc.path, tc.body, w.Body.String())
	}
}

func TestControlGuard(t *testing.T) {
	h := newControl(t)

	// Another host name: DNS rebinding
	r := httptest.NewRequest("GET", "/status", nil)
	r.Host = "evil.example:18090"
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	assert.Equal(t, http.StatusForbidden, w.Code)

	for _, host := range []string{"localhost:1", "127.0.0.1:1", "[::1]:1"} {
		r := httptest.NewRequest("GET", "/status", nil)
		r.Host = host
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		assert.Equal(t, http.StatusOK, w.Code, host)
	}

	// A change that isn't JSON, or comes from another site
	w = call(h, "POST", "/power", `{"on":true}`, map[string]string{"Content-Type": "text/plain"})
	assert.Equal(t, http.StatusUnsupportedMediaType, w.Code)
	w = call(h, "POST", "/power", `{"on":true}`, map[string]string{"Origin": "https://evil.example"})
	assert.Equal(t, http.StatusForbidden, w.Code)
	w = call(h, "POST", "/power", `{"on":true}`, map[string]string{"Origin": "http://127.0.0.1:18090"})
	assert.Equal(t, http.StatusConflict, w.Code, "its own origin passes the guard (and finds no speaker)")
}

func TestIsLoopback(t *testing.T) {
	for addr, want := range map[string]bool{
		"127.0.0.1:1": true, "localhost:1": true, "[::1]:1": true,
		"0.0.0.0:1": false, ":1": false, "192.0.2.10:1": false, "example.com:1": false, "nonsense": false,
	} {
		assert.Equal(t, want, isLoopback(addr), addr)
	}
}
