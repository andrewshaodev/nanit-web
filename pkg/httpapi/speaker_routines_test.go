package httpapi

import (
	"encoding/json"
	"net/http"
	"testing"

	"github.com/andrewshaodev/nanit-web/pkg/httpapi/apitypes"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func routinesCall(t *testing.T, app *Server, mux http.Handler, method, path, body string) (int, apitypes.SpeakerRoutines, string) {
	t.Helper()
	w, _ := speakerCall(t, app, mux, method, path, body)
	var out apitypes.SpeakerRoutines
	_ = json.Unmarshal(w.Body.Bytes(), &out)
	return w.Code, out, w.Body.String()
}

const routineBody = `{"id":null,"name":"Bedtime","enabled":true,"light":"off","hue":0,"saturation":0,
 "brightness":0.5,"sound":"Rain","volume":0.25,"start":"19:30","days":[true,true,true,true,true,true,true],
 "end_enabled":false,"end":"07:00"}`

func TestSpeakerRoutines(t *testing.T) {
	app, mux := newTestServer(t)

	code, _, body := routinesCall(t, app, mux, "GET", "/api/speaker/routines", "")
	assert.Equal(t, http.StatusServiceUnavailable, code, body)

	stub := connectedSpeaker()
	app.Speaker = stub
	code, got, body := routinesCall(t, app, mux, "GET", "/api/speaker/routines", "")
	require.Equal(t, http.StatusOK, code)
	assert.False(t, got.Loaded, "the speaker hasn't sent its list")
	assert.Contains(t, body, `"routines":[]`, "an empty list, not null")

	// Create
	code, got, body = routinesCall(t, app, mux, "PUT", "/api/speaker/routines", routineBody)
	require.Equal(t, http.StatusOK, code, body)
	require.Len(t, got.Routines, 1)
	assert.True(t, got.Loaded)
	r := got.Routines[0]
	require.NotNil(t, r.ID)
	assert.Equal(t, "19:30", r.Start)
	assert.Equal(t, "off", r.Light)
	assert.Len(t, r.Days, 7)
	assert.Contains(t, stub.called(), "routine Bedtime")

	// Replace: the same routine with its id and a new start
	edited := r
	edited.Start = "20:05"
	b, _ := json.Marshal(edited)
	code, got, body = routinesCall(t, app, mux, "PUT", "/api/speaker/routines", string(b))
	require.Equal(t, http.StatusOK, code, body)
	require.Len(t, got.Routines, 1)
	assert.Equal(t, "20:05", got.Routines[0].Start)

	// Refused: a bad time, a wrong number of days, no name
	for name, bad := range map[string]string{
		"time": `{"name":"A","light":"off","start":"25:00","end":"07:00","days":[true,true,true,true,true,true,true]}`,
		"days": `{"name":"A","light":"off","start":"07:00","end":"07:00","days":[true]}`,
		"name": `{"name":" ","light":"off","start":"07:00","end":"07:00","days":[true,true,true,true,true,true,true]}`,
	} {
		code, _, body = routinesCall(t, app, mux, "PUT", "/api/speaker/routines", bad)
		assert.Equal(t, http.StatusBadRequest, code, name+": "+body)
	}

	// Delete
	code, got, _ = routinesCall(t, app, mux, "DELETE", "/api/speaker/routines/"+itoa(*r.ID), "")
	require.Equal(t, http.StatusOK, code)
	assert.Empty(t, got.Routines)
	code, _, _ = routinesCall(t, app, mux, "DELETE", "/api/speaker/routines/abc", "")
	assert.Equal(t, http.StatusBadRequest, code)
}

func itoa(n int) string { b, _ := json.Marshal(n); return string(b) }
