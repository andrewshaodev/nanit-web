package httpapi

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"time"

	"github.com/andrewshaodev/nanit-web/pkg/httpapi/apitypes"
	"github.com/andrewshaodev/nanit-web/pkg/speaker"
	"github.com/rs/zerolog/log"
)

// SpeakerService - the Nanit Sound + Light the bridge answers; the API's
// view of speaker.Service
type SpeakerService interface {
	Status() speaker.Status
	Refresh(ctx context.Context) error
	SetVolume(ctx context.Context, v float32) error
	SetBrightness(ctx context.Context, v float32) error
	SetColor(ctx context.Context, hue, saturation float32) error
	SetPower(ctx context.Context, on bool) error
	SetLight(ctx context.Context, on bool) error
	PlaySound(ctx context.Context, name string, volume float32) error
	Stop(ctx context.Context) error
	SaveRoutine(ctx context.Context, r speaker.Routine) error
	DeleteRoutine(ctx context.Context, id int) error
	Configure(serial, token *string) error
	Forget() error
}

// speakerTimeout - how long an action waits for the speaker's answer
const speakerTimeout = 15 * time.Second

// speakerStatus - the API's view of the speaker's status
func speakerStatus(st speaker.Status) apitypes.SpeakerStatus {
	out := apitypes.SpeakerStatus{
		Enabled:    true,
		Configured: st.Configured,
		Serial:     st.Serial,
		TokenSet:   st.TokenSet,
		Connected:  st.Connected,
		Error:      st.Error,
		MaxVolume:  st.MaxVolume,
		PowerOn:    st.State.PowerOn,
		LightOn:    lightOn(st.State),
		Brightness: st.State.Brightness,
		Volume:     st.State.Volume,
		Hue:        st.State.Hue,
		Saturation: st.State.Saturation,
		Sound:      st.State.Sound,
		Sounds:     st.State.Sounds,
		Playing:    st.Playing,
	}
	if out.Sounds == nil {
		out.Sounds = []string{}
	}
	if st.UpdatedAt != nil {
		t := st.UpdatedAt.Unix()
		out.UpdatedAt = &t
	}
	return out
}

// lightOn - whether the light is lit: the master power is on and the light
// has a color. Nil while either is unknown.
func lightOn(st speaker.State) *bool {
	if st.PowerOn == nil || st.LightOff == nil {
		return nil
	}
	on := *st.PowerOn && !*st.LightOff
	return &on
}

// withSpeaker answers 503 when the bridge isn't listening for a speaker
func (s *Server) withSpeaker(next func(w http.ResponseWriter, r *http.Request, sp SpeakerService)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if s.Speaker == nil {
			writeError(w, http.StatusServiceUnavailable, "speaker_disabled",
				"The bridge isn't listening for a Sound + Light speaker. Set NANIT_SPEAKER_ADDR to turn it on.")
			return
		}
		next(w, r, s.Speaker)
	}
}

// handleSpeakerGet - GET /api/speaker. It answers when the speaker is
// disabled too, so the dashboard can tell and show nothing.
func (s *Server) handleSpeakerGet(w http.ResponseWriter, r *http.Request) {
	if s.Speaker == nil {
		writeJSON(w, apitypes.SpeakerStatus{Sounds: []string{}})
		return
	}
	writeJSON(w, speakerStatus(s.Speaker.Status()))
}

// speakerAction runs one command against the speaker and answers with its
// status, or with why it didn't go through
func speakerAction(w http.ResponseWriter, r *http.Request, sp SpeakerService, what string, do func(context.Context) error) {
	ctx, cancel := context.WithTimeout(r.Context(), speakerTimeout)
	defer cancel()
	start := time.Now()
	if err := do(ctx); err != nil {
		speakerFailed(w, what, err)
		return
	}
	// took is from sending the command to the speaker's answer: how long the
	// speaker itself takes to acknowledge it, apart from anything it does after
	log.Info().Str("action", what).Dur("took", time.Since(start).Round(time.Millisecond)).Msg("Speaker command sent")
	writeJSON(w, speakerStatus(sp.Status()))
}

func speakerFailed(w http.ResponseWriter, what string, err error) {
	var fromSpeaker *speaker.StatusError
	switch {
	case errors.Is(err, speaker.ErrNotConnected):
		writeError(w, http.StatusServiceUnavailable, "speaker_not_connected", err.Error())
	case errors.Is(err, speaker.ErrOverLimit):
		writeError(w, http.StatusBadRequest, "over_limit", err.Error())
	case errors.Is(err, speaker.ErrInvalid):
		writeError(w, http.StatusBadRequest, "invalid", err.Error())
	case errors.Is(err, speaker.ErrUnknownSound):
		writeError(w, http.StatusBadRequest, "unknown_sound", err.Error())
	case errors.As(err, &fromSpeaker):
		log.Warn().Err(err).Str("action", what).Msg("The speaker refused a command")
		writeError(w, http.StatusBadGateway, "speaker_error", err.Error())
	default:
		log.Warn().Err(err).Str("action", what).Msg("A speaker command failed")
		writeError(w, http.StatusBadGateway, "speaker_failed", err.Error())
	}
}

func (s *Server) handleSpeakerRefresh(w http.ResponseWriter, r *http.Request, sp SpeakerService) {
	speakerAction(w, r, sp, "refresh", sp.Refresh)
}

func (s *Server) handleSpeakerVolume(w http.ResponseWriter, r *http.Request, sp SpeakerService) {
	var req apitypes.SpeakerVolumeRequest
	if !decode(w, r, &req) {
		return
	}
	if req.Volume == nil {
		writeError(w, http.StatusBadRequest, "missing_volume", "volume is required")
		return
	}
	speakerAction(w, r, sp, "volume", func(ctx context.Context) error { return sp.SetVolume(ctx, *req.Volume) })
}

func (s *Server) handleSpeakerBrightness(w http.ResponseWriter, r *http.Request, sp SpeakerService) {
	var req apitypes.SpeakerBrightnessRequest
	if !decode(w, r, &req) {
		return
	}
	if req.Brightness == nil {
		writeError(w, http.StatusBadRequest, "missing_brightness", "brightness is required")
		return
	}
	speakerAction(w, r, sp, "brightness", func(ctx context.Context) error { return sp.SetBrightness(ctx, *req.Brightness) })
}

// handleSpeakerColor - POST /api/speaker/color, with {"hue", "saturation"}
func (s *Server) handleSpeakerColor(w http.ResponseWriter, r *http.Request, sp SpeakerService) {
	var req apitypes.SpeakerColorRequest
	if !decode(w, r, &req) {
		return
	}
	if req.Hue == nil || req.Saturation == nil {
		writeError(w, http.StatusBadRequest, "missing_color", "hue and saturation are required")
		return
	}
	speakerAction(w, r, sp, "color", func(ctx context.Context) error { return sp.SetColor(ctx, *req.Hue, *req.Saturation) })
}

func (s *Server) handleSpeakerPower(w http.ResponseWriter, r *http.Request, sp SpeakerService) {
	var req apitypes.SpeakerPowerRequest
	if !decode(w, r, &req) {
		return
	}
	if req.On == nil {
		writeError(w, http.StatusBadRequest, "missing_on", "on is required")
		return
	}
	speakerAction(w, r, sp, "power", func(ctx context.Context) error { return sp.SetPower(ctx, *req.On) })
}

func (s *Server) handleSpeakerPlay(w http.ResponseWriter, r *http.Request, sp SpeakerService) {
	var req apitypes.SpeakerPlayRequest
	if !decode(w, r, &req) {
		return
	}
	if req.Name == "" || req.Volume == nil {
		writeError(w, http.StatusBadRequest, "missing_fields", "name and volume are required")
		return
	}
	speakerAction(w, r, sp, "play", func(ctx context.Context) error { return sp.PlaySound(ctx, req.Name, *req.Volume) })
}

// handleSpeakerStop - POST /api/speaker/stop: stops the sound that is playing
// and leaves the light as it is.
func (s *Server) handleSpeakerStop(w http.ResponseWriter, r *http.Request, sp SpeakerService) {
	speakerAction(w, r, sp, "stop", sp.Stop)
}

// handleSpeakerSettingsSet - PUT /api/speaker/settings. The token is never
// logged, and never sent back; the status only says whether one is set.
func (s *Server) handleSpeakerSettingsSet(w http.ResponseWriter, r *http.Request, sp SpeakerService) {
	var req apitypes.SpeakerSettingsRequest
	if !decode(w, r, &req) {
		return
	}
	if req.Serial == nil && req.Token == nil {
		writeError(w, http.StatusBadRequest, "nothing_to_set", "Send a serial and/or a token")
		return
	}
	if err := sp.Configure(req.Serial, req.Token); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_speaker_settings", err.Error())
		return
	}
	log.Info().Bool("serial_set", req.Serial != nil).Bool("token_set", req.Token != nil).Msg("Speaker settings changed")
	writeJSON(w, speakerStatus(sp.Status()))
}

// handleSpeakerSettingsClear - DELETE /api/speaker/settings
func (s *Server) handleSpeakerSettingsClear(w http.ResponseWriter, r *http.Request, sp SpeakerService) {
	if err := sp.Forget(); err != nil {
		log.Error().Err(err).Msg("Failed to clear the speaker settings")
		writeError(w, http.StatusInternalServerError, "clear_failed", "Failed to clear the speaker settings")
		return
	}
	log.Info().Msg("Speaker settings cleared")
	writeJSON(w, speakerStatus(sp.Status()))
}

// routineClock - "HH:MM" for an hour and minute
func routineClock(h, m int) string { return fmt.Sprintf("%02d:%02d", h, m) }

// parseRoutineClock - the hour and minute of "HH:MM"
func parseRoutineClock(s string) (h, m int, err error) {
	if len(s) != 5 || s[2] != ':' {
		return 0, 0, fmt.Errorf("%q isn't a time like 19:30", s)
	}
	if _, err := fmt.Sscanf(s, "%02d:%02d", &h, &m); err != nil || h < 0 || h > 23 || m < 0 || m > 59 {
		return 0, 0, fmt.Errorf("%q isn't a time like 19:30", s)
	}
	return h, m, nil
}

func apiRoutine(r speaker.Routine) apitypes.SpeakerRoutine {
	return apitypes.SpeakerRoutine{
		ID: r.ID, Name: r.Name, Enabled: r.Enabled,
		Light: string(r.Light), Hue: r.Hue, Saturation: r.Saturation, Brightness: r.Brightness,
		Sound: r.Sound, Volume: r.Volume,
		Start: routineClock(r.StartHour, r.StartMinute), Days: r.Days[:],
		EndEnabled: r.EndEnabled, End: routineClock(r.EndHour, r.EndMinute),
	}
}

func routinesResponse(st speaker.Status) apitypes.SpeakerRoutines {
	out := apitypes.SpeakerRoutines{Loaded: st.State.HasRoutines, Routines: []apitypes.SpeakerRoutine{}}
	for _, r := range st.State.Routines {
		out.Routines = append(out.Routines, apiRoutine(r))
	}
	return out
}

// handleSpeakerRoutinesGet - GET /api/speaker/routines: what the speaker last
// said its routines are
func (s *Server) handleSpeakerRoutinesGet(w http.ResponseWriter, _ *http.Request, sp SpeakerService) {
	writeJSON(w, routinesResponse(sp.Status()))
}

// handleSpeakerRoutineSave - PUT /api/speaker/routines: creates a routine
// (id null) or replaces the one with that id, and answers with the list
func (s *Server) handleSpeakerRoutineSave(w http.ResponseWriter, r *http.Request, sp SpeakerService) {
	var req apitypes.SpeakerRoutine
	if !decode(w, r, &req) {
		return
	}
	routine := speaker.Routine{
		ID: req.ID, Name: req.Name, Enabled: req.Enabled,
		Light: speaker.LightMode(req.Light), Hue: req.Hue, Saturation: req.Saturation, Brightness: req.Brightness,
		Sound: req.Sound, Volume: req.Volume, EndEnabled: req.EndEnabled,
	}
	var err error
	if routine.StartHour, routine.StartMinute, err = parseRoutineClock(req.Start); err != nil {
		writeError(w, http.StatusBadRequest, "invalid", err.Error())
		return
	}
	if routine.EndHour, routine.EndMinute, err = parseRoutineClock(req.End); err != nil {
		writeError(w, http.StatusBadRequest, "invalid", err.Error())
		return
	}
	if len(req.Days) != 7 {
		writeError(w, http.StatusBadRequest, "invalid", "days is seven flags, Monday first")
		return
	}
	copy(routine.Days[:], req.Days)

	ctx, cancel := context.WithTimeout(r.Context(), speakerTimeout)
	defer cancel()
	if err := sp.SaveRoutine(ctx, routine); err != nil {
		speakerFailed(w, "save routine", err)
		return
	}
	log.Info().Str("name", routine.Name).Bool("new", routine.ID == nil).Msg("Speaker routine saved")
	writeJSON(w, routinesResponse(sp.Status()))
}

// handleSpeakerRoutineDelete - DELETE /api/speaker/routines/{id}
func (s *Server) handleSpeakerRoutineDelete(w http.ResponseWriter, r *http.Request, sp SpeakerService) {
	id, err := strconv.Atoi(r.PathValue("id"))
	if err != nil || id < 0 {
		writeError(w, http.StatusBadRequest, "invalid", "a routine id is a number")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), speakerTimeout)
	defer cancel()
	if err := sp.DeleteRoutine(ctx, id); err != nil {
		speakerFailed(w, "delete routine", err)
		return
	}
	log.Info().Int("id", id).Msg("Speaker routine deleted")
	writeJSON(w, routinesResponse(sp.Status()))
}

func (s *Server) handleSpeakerLight(w http.ResponseWriter, r *http.Request, sp SpeakerService) {
	var req apitypes.SpeakerLightRequest
	if !decode(w, r, &req) {
		return
	}
	if req.On == nil {
		writeError(w, http.StatusBadRequest, "missing_on", "on is required")
		return
	}
	speakerAction(w, r, sp, "light", func(ctx context.Context) error { return sp.SetLight(ctx, *req.On) })
}
