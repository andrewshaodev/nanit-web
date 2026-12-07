package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/andrewshaodev/nanit-web/pkg/httpapi/apitypes"
	"github.com/andrewshaodev/nanit-web/pkg/speaker"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// stubSpeaker - a SpeakerService that records what it is asked to do
type stubSpeaker struct {
	mu     sync.Mutex
	status speaker.Status
	err    error // what every command returns
	calls  []string
	// what the settings were last set to
	serial, token *string
	forgotten     bool
}

func (s *stubSpeaker) record(call string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.calls = append(s.calls, call)
	return s.err
}

func (s *stubSpeaker) called() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]string(nil), s.calls...)
}

func (s *stubSpeaker) Status() speaker.Status        { s.mu.Lock(); defer s.mu.Unlock(); return s.status }
func (s *stubSpeaker) Refresh(context.Context) error { return s.record("refresh") }
func (s *stubSpeaker) SetVolume(_ context.Context, v float32) error {
	return s.record(fmt.Sprintf("volume %g", v))
}
func (s *stubSpeaker) SetBrightness(_ context.Context, v float32) error {
	return s.record(fmt.Sprintf("brightness %g", v))
}
func (s *stubSpeaker) SetColor(_ context.Context, hue, saturation float32) error {
	return s.record(fmt.Sprintf("color %g %g", hue, saturation))
}
func (s *stubSpeaker) SaveRoutine(_ context.Context, r speaker.Routine) error {
	if err := r.Validate(); err != nil { // as the real service does
		return fmt.Errorf("%w: %v", speaker.ErrInvalid, err)
	}
	if err := s.record("routine " + r.Name); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if r.ID == nil {
		next := len(s.status.State.Routines)
		r.ID = &next
		s.status.State.Routines = append(s.status.State.Routines, r)
	} else {
		for i := range s.status.State.Routines {
			if *s.status.State.Routines[i].ID == *r.ID {
				s.status.State.Routines[i] = r
			}
		}
	}
	s.status.State.HasRoutines = true
	return nil
}
func (s *stubSpeaker) DeleteRoutine(_ context.Context, id int) error {
	if err := s.record(fmt.Sprintf("delete routine %d", id)); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	kept := s.status.State.Routines[:0]
	for _, r := range s.status.State.Routines {
		if *r.ID != id {
			kept = append(kept, r)
		}
	}
	s.status.State.Routines = kept
	return nil
}
func (s *stubSpeaker) SetLight(_ context.Context, on bool) error {
	return s.record(fmt.Sprintf("light %t", on))
}
func (s *stubSpeaker) SetPower(_ context.Context, on bool) error {
	return s.record(fmt.Sprintf("power %t", on))
}
func (s *stubSpeaker) PlaySound(_ context.Context, name string, v float32) error {
	return s.record(fmt.Sprintf("play %s %g", name, v))
}
func (s *stubSpeaker) Stop(context.Context) error { return s.record("stop") }
func (s *stubSpeaker) Configure(serial, token *string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.err != nil {
		return s.err
	}
	s.serial, s.token = serial, token
	return nil
}
func (s *stubSpeaker) Forget() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.forgotten = true
	return s.err
}

func f32(v float32) *float32 { return &v }
func bptr(v bool) *bool      { return &v }

func connectedSpeaker() *stubSpeaker {
	updated := time.Unix(1700000000, 0)
	return &stubSpeaker{status: speaker.Status{
		Configured: true, Serial: "L151TEST0001", TokenSet: true, Connected: true, MaxVolume: 0.5,
		State: speaker.State{
			PowerOn: bptr(false), LightOff: bptr(false), Brightness: f32(0.15), Volume: f32(0.1),
			Hue: f32(0.109), Saturation: f32(0.843),
			Sound: "Brown Noise", Sounds: []string{"Rain", "Brown Noise"},
		},
		Playing:   "Rain",
		UpdatedAt: &updated,
	}}
}

// speakerCall sends a signed-in JSON request and decodes the answer
func speakerCall(t *testing.T, app *Server, mux http.Handler, method, path, body string) (*httptest.ResponseRecorder, apitypes.SpeakerStatus) {
	t.Helper()
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, signedIn(t, app, asJSON(httptest.NewRequest(method, path, strings.NewReader(body)))))
	var st apitypes.SpeakerStatus
	_ = json.Unmarshal(w.Body.Bytes(), &st)
	return w, st
}

func TestSpeakerDisabledByDefault(t *testing.T) {
	app, mux := newTestServer(t)

	w, st := speakerCall(t, app, mux, "GET", "/api/speaker", "")
	require.Equal(t, http.StatusOK, w.Code)
	assert.False(t, st.Enabled)
	assert.Contains(t, w.Body.String(), `"sounds":[]`, "an empty list, not null")

	for _, tc := range []struct{ method, path, body string }{
		{"POST", "/api/speaker/volume", `{"volume":0.2}`},
		{"POST", "/api/speaker/play", `{"name":"Rain","volume":0.2}`},
		{"POST", "/api/speaker/stop", ``},
		{"POST", "/api/speaker/color", `{"hue":0.5,"saturation":0.5}`},
		{"PUT", "/api/speaker/settings", `{"serial":"L151TEST0001"}`},
		{"DELETE", "/api/speaker/settings", ``},
	} {
		w, _ := speakerCall(t, app, mux, tc.method, tc.path, tc.body)
		assert.Equal(t, http.StatusServiceUnavailable, w.Code, tc.path)
		assert.Contains(t, w.Body.String(), "speaker_disabled", tc.path)
	}
}

func TestSpeakerStatus(t *testing.T) {
	app, mux := newTestServer(t)
	app.Speaker = connectedSpeaker()

	w, st := speakerCall(t, app, mux, "GET", "/api/speaker", "")
	require.Equal(t, http.StatusOK, w.Code)
	assert.True(t, st.Enabled)
	assert.True(t, st.Configured)
	assert.True(t, st.Connected)
	assert.Equal(t, "L151TEST0001", st.Serial)
	assert.True(t, st.TokenSet)
	assert.Equal(t, float32(0.5), st.MaxVolume)
	require.NotNil(t, st.Volume)
	assert.InDelta(t, 0.1, *st.Volume, 1e-4)
	assert.InDelta(t, 0.15, *st.Brightness, 1e-4)
	assert.False(t, *st.PowerOn)
	require.NotNil(t, st.LightOn)
	assert.False(t, *st.LightOn, "the master power is off, so the light isn't lit")
	assert.Equal(t, "Brown Noise", st.Sound)
	assert.Equal(t, []string{"Rain", "Brown Noise"}, st.Sounds)
	assert.Equal(t, "Rain", st.Playing)
	require.NotNil(t, st.Hue)
	assert.InDelta(t, 0.109, *st.Hue, 1e-4)
	assert.InDelta(t, 0.843, *st.Saturation, 1e-4)
	require.NotNil(t, st.UpdatedAt)
	assert.Equal(t, int64(1700000000), *st.UpdatedAt)

	// Nothing reported yet: nulls, not zeroes
	app.Speaker = &stubSpeaker{}
	w, _ = speakerCall(t, app, mux, "GET", "/api/speaker", "")
	for _, want := range []string{`"light_on":null`, `"brightness":null`, `"volume":null`, `"updated_at":null`, `"connected":false`} {
		assert.Contains(t, w.Body.String(), want)
	}
}

func TestSpeakerActions(t *testing.T) {
	app, mux := newTestServer(t)
	stub := connectedSpeaker()
	app.Speaker = stub

	for _, tc := range []struct{ path, body, call string }{
		{"/api/speaker/refresh", ``, "refresh"},
		{"/api/speaker/volume", `{"volume":0.3}`, "volume 0.3"},
		{"/api/speaker/brightness", `{"brightness":0.4}`, "brightness 0.4"},
		{"/api/speaker/color", `{"hue":0.6,"saturation":0.9}`, "color 0.6 0.9"},
		{"/api/speaker/power", `{"on":true}`, "power true"},
		{"/api/speaker/power", `{"on":false}`, "power false"},
		{"/api/speaker/light", `{"on":false}`, "light false"},
		{"/api/speaker/light", `{"on":true}`, "light true"},
		{"/api/speaker/play", `{"name":"Rain","volume":0.25}`, "play Rain 0.25"},
		{"/api/speaker/stop", ``, "stop"},
	} {
		w, st := speakerCall(t, app, mux, "POST", tc.path, tc.body)
		require.Equal(t, http.StatusOK, w.Code, "%s: %s", tc.path, w.Body.String())
		assert.True(t, st.Connected, "an action answers with the status")
		assert.Equal(t, tc.call, stub.called()[len(stub.called())-1])
	}

	// Values at the edges are the service's to judge; a missing one is ours
	before := len(stub.called())
	for _, tc := range []struct{ path, body, code string }{
		{"/api/speaker/volume", `{}`, "missing_volume"},
		{"/api/speaker/brightness", `{}`, "missing_brightness"},
		{"/api/speaker/color", `{}`, "missing_color"},
		{"/api/speaker/color", `{"hue":0.5}`, "missing_color"},
		{"/api/speaker/color", `{"saturation":0.5}`, "missing_color"},
		{"/api/speaker/power", `{}`, "missing_on"},
		{"/api/speaker/light", `{}`, "missing_on"},
		{"/api/speaker/play", `{"name":"Rain"}`, "missing_fields"},
		{"/api/speaker/play", `{"volume":0.2}`, "missing_fields"},
		{"/api/speaker/volume", `not json`, "invalid_json"},
	} {
		w, _ := speakerCall(t, app, mux, "POST", tc.path, tc.body)
		assert.Equal(t, http.StatusBadRequest, w.Code, "%s %s", tc.path, tc.body)
		assert.Contains(t, w.Body.String(), tc.code)
	}
	assert.Len(t, stub.called(), before, "a malformed request sends nothing")
}

func TestSpeakerErrorsMapToStatusCodes(t *testing.T) {
	app, mux := newTestServer(t)
	stub := connectedSpeaker()
	app.Speaker = stub

	for _, tc := range []struct {
		err  error
		code int
		name string
	}{
		{speaker.ErrNotConnected, http.StatusServiceUnavailable, "speaker_not_connected"},
		{fmt.Errorf("%w (0.5)", speaker.ErrOverLimit), http.StatusBadRequest, "over_limit"},
		{speaker.ErrUnknownSound, http.StatusBadRequest, "unknown_sound"},
		{&speaker.StatusError{Status: 500, Message: "boom"}, http.StatusBadGateway, "speaker_error"},
		{errors.New("the speaker didn't answer"), http.StatusBadGateway, "speaker_failed"},
	} {
		stub.err = tc.err
		w, _ := speakerCall(t, app, mux, "POST", "/api/speaker/volume", `{"volume":0.2}`)
		assert.Equal(t, tc.code, w.Code, tc.name)
		assert.Contains(t, w.Body.String(), tc.name)
	}
}

// The token goes in and never comes back, in an answer or the log of what was set
func TestSpeakerSettings(t *testing.T) {
	app, mux := newTestServer(t)
	stub := connectedSpeaker()
	app.Speaker = stub

	w, _ := speakerCall(t, app, mux, "PUT", "/api/speaker/settings", `{"serial":"L151TEST0001","token":"super-secret-token"}`)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.NotContains(t, w.Body.String(), "super-secret-token")
	require.NotNil(t, stub.serial)
	require.NotNil(t, stub.token)
	assert.Equal(t, "L151TEST0001", *stub.serial)
	assert.Equal(t, "super-secret-token", *stub.token)

	// Only the token: the serial is left alone
	_, _ = speakerCall(t, app, mux, "PUT", "/api/speaker/settings", `{"token":"another"}`)
	assert.Nil(t, stub.serial)
	assert.Equal(t, "another", *stub.token)

	w, _ = speakerCall(t, app, mux, "PUT", "/api/speaker/settings", `{}`)
	assert.Equal(t, http.StatusBadRequest, w.Code)
	assert.Contains(t, w.Body.String(), "nothing_to_set")

	stub.err = errors.New("the serial number is 4 to 32 letters and digits")
	w, _ = speakerCall(t, app, mux, "PUT", "/api/speaker/settings", `{"serial":"x"}`)
	assert.Equal(t, http.StatusBadRequest, w.Code)
	assert.Contains(t, w.Body.String(), "invalid_speaker_settings")
	stub.err = nil

	w, _ = speakerCall(t, app, mux, "DELETE", "/api/speaker/settings", ``)
	assert.Equal(t, http.StatusOK, w.Code)
	assert.True(t, stub.forgotten)
}

// A page on another site can't drive the speaker, with or without a session
func TestSpeakerRefusesOtherSites(t *testing.T) {
	app, mux := newTestServer(t)
	stub := connectedSpeaker()
	app.Speaker = stub

	req := signedIn(t, app, httptest.NewRequest("POST", "/api/speaker/volume", strings.NewReader(`{"volume":0.4}`)))
	req.Header.Set("Content-Type", "text/plain")
	req.Header.Set("Origin", "https://evil.example")
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, req)
	assert.Equal(t, http.StatusForbidden, w.Code)
	assert.Empty(t, stub.called())

	// And signed out: no session, no speaker
	w = httptest.NewRecorder()
	mux.ServeHTTP(w, asJSON(httptest.NewRequest("POST", "/api/speaker/volume", strings.NewReader(`{"volume":0.4}`))))
	assert.Equal(t, http.StatusUnauthorized, w.Code)
	assert.Empty(t, stub.called())
}
