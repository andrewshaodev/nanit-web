package apitypes

// SpeakerStatus - GET /api/speaker, and what every speaker action answers
// with: whether a Nanit Sound + Light is set up and connected, and what it
// last reported. Enabled is false when the bridge isn't listening for a
// speaker at all (NANIT_SPEAKER_ADDR is unset); the rest is then empty.
type SpeakerStatus struct {
	Enabled bool `json:"enabled"`
	// Configured - a serial and token are set
	Configured bool `json:"configured"`
	// Serial - the speaker answered; the token is never sent back
	Serial    string `json:"serial"`
	TokenSet  bool   `json:"token_set"`
	Connected bool   `json:"connected"`
	// Error - why the bridge can't accept the speaker, such as a port that
	// is already taken; "" when it is listening
	Error string `json:"error"`
	// MaxVolume - the loudest volume that can be set (0 to 1)
	MaxVolume float32 `json:"max_volume"`
	// What the speaker last reported; null for what it hasn't
	// PowerOn - the speaker's master on/off, which the light and the sound
	// both depend on. LightOn - the light is lit: the master power is on and
	// the light hasn't been given "no color". Null while either is unknown.
	PowerOn    *bool    `json:"power_on" tstype:"boolean | null"`
	LightOn    *bool    `json:"light_on" tstype:"boolean | null"`
	Brightness *float32 `json:"brightness" tstype:"number | null"`
	Volume     *float32 `json:"volume" tstype:"number | null"`
	// Hue and Saturation - the light's color as the speaker reports it, each 0
	// to 1 (a warm amber is about 0.11 and 0.84); null until it has reported
	Hue        *float32 `json:"hue" tstype:"number | null"`
	Saturation *float32 `json:"saturation" tstype:"number | null"`
	// Sound - the selected sound, not necessarily playing
	Sound string `json:"sound"`
	// Sounds - the sounds it offers
	Sounds []string `json:"sounds"`
	// Playing - the sound the bridge started and hasn't stopped since, or "".
	// The speaker doesn't say whether a sound is playing, so this is what the
	// bridge last did: a sound that ends by itself still shows here.
	Playing string `json:"playing"`
	// UpdatedAt - Unix seconds of the last report; null if none yet
	UpdatedAt *int64 `json:"updated_at" tstype:"number | null"`
}

// SpeakerSettingsRequest - PUT /api/speaker/settings. A field left out is
// left as it is.
type SpeakerSettingsRequest struct {
	Serial *string `json:"serial" tstype:"string | null"`
	Token  *string `json:"token" tstype:"string | null"`
}

// SpeakerVolumeRequest - POST /api/speaker/volume, 0 up to max_volume
type SpeakerVolumeRequest struct {
	Volume *float32 `json:"volume" tstype:"number"`
}

// SpeakerBrightnessRequest - POST /api/speaker/brightness, 0.01 to 1
type SpeakerBrightnessRequest struct {
	Brightness *float32 `json:"brightness" tstype:"number"`
}

// SpeakerPowerRequest - POST /api/speaker/power: the speaker's master on/off,
// the one its own power button and the app's flip
type SpeakerPowerRequest struct {
	On *bool `json:"on" tstype:"boolean"`
}

// SpeakerColorRequest - POST /api/speaker/color: the light's color as a hue
// and a saturation, each 0 to 1. Experimental: the speaker reports its color
// this way, but a capture of the app setting it has not been seen.
type SpeakerColorRequest struct {
	Hue        *float32 `json:"hue" tstype:"number"`
	Saturation *float32 `json:"saturation" tstype:"number"`
}

// SpeakerPlayRequest - POST /api/speaker/play: one of the speaker's sounds,
// at a volume up to max_volume
type SpeakerPlayRequest struct {
	Name   string   `json:"name"`
	Volume *float32 `json:"volume" tstype:"number"`
}

// SpeakerRoutine - one of the speaker's own routines. The speaker keeps and
// runs these itself, so they work with the bridge off. id is null for a
// routine that doesn't exist yet.
type SpeakerRoutine struct {
	ID      *int   `json:"id" tstype:"number | null"`
	Name    string `json:"name"`
	Enabled bool   `json:"enabled"`
	// Light - "off", "default" (on, in its default color) or "color" (on, in
	// hue and saturation, each 0 to 1)
	Light      string  `json:"light"`
	Hue        float32 `json:"hue"`
	Saturation float32 `json:"saturation"`
	Brightness float32 `json:"brightness"`
	// Sound - one of the speaker's sounds; empty plays none, which also stops
	// one that is playing
	Sound  string  `json:"sound"`
	Volume float32 `json:"volume"`
	// Start - "HH:MM", 24-hour
	Start string `json:"start"`
	// Days - seven flags, Monday first (the speaker's own order)
	Days []bool `json:"days"`
	// EndEnabled - the routine ends at End; otherwise it lasts until the
	// speaker is turned off. End - "HH:MM", kept even when it's off.
	EndEnabled bool   `json:"end_enabled"`
	End        string `json:"end"`
}

// SpeakerRoutines - GET /api/speaker/routines, and what saving or deleting
// one answers with. Loaded is false until the speaker has sent its list,
// which it does shortly after it connects.
type SpeakerRoutines struct {
	Loaded   bool             `json:"loaded"`
	Routines []SpeakerRoutine `json:"routines"`
}

// SpeakerLightRequest - POST /api/speaker/light: the light's own on/off, the
// app's "no color" and color picker, leaving the master power and the sound
// alone. On puts the light's last color back.
type SpeakerLightRequest struct {
	On *bool `json:"on" tstype:"boolean"`
}
