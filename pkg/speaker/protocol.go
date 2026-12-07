// Package speaker - talking to a Nanit Sound + Light speaker.
//
// The speaker dials out to Nanit's cloud (wss://remote.nanit.com/speakers/
// <serial>/connect) and waits for commands, so for the bridge to control it,
// the bridge has to be the server it dials. This file is the messages that
// travel over that connection; nothing here touches the network.
//
// The protocol is protobuf without a published schema. Only what has been
// confirmed against a real speaker is modelled. The wire format:
//
//	Message{1: Request, 2: Response}
//	Request{1: id, <one command field>}      either side sends these
//	Response{1: id, 2: status, 3: text, 4: State}
//	State{1: brightness float32 0..1, 2: {2: hue, 3: saturation float32 0..1},
//	      3: volume float32 0..1, 4: {2: selected sound name}, 5: light on/off,
//	      6: {1: sound name, repeated, ...}}
//
// Commands (Request fields) used here:
//
//	5:{1:1}                         read all state
//	6:{3: float}                    set volume
//	6:{1: float}                    set brightness
//	6:{2:{2: float, 3: float}}      set the light's color: hue, saturation (unconfirmed)
//	6:{5: 0|1}                      the light's on/off (also the app's power button)
//	8:{1:{2: name, 3: float}}       play a sound at a volume
//
// The speaker also pushes Request{1: id, 6: State} when a button on it is
// pressed, and numbers its own requests; ids belong to whoever sent them.
//
// Confirmed on a real speaker: 6:{5: 0}, the app's off button, stops a sound
// that is playing (and whether it also switches the light off is not known).
// There is no separate stop message here.
//
// Not modelled, because it hasn't been confirmed: light color, routines, and
// the fields the state holds beyond those above. The speaker doesn't report
// whether a sound is playing, so that can only be tracked from what was sent.
package speaker

import (
	"fmt"
	"math"

	"google.golang.org/protobuf/encoding/protowire"
)

const (
	// MinBrightness - the lowest light level the speaker takes (one button step)
	MinBrightness float32 = 0.01
	MaxBrightness float32 = 1
	MinVolume     float32 = 0
	MaxVolume     float32 = 1

	// maxSoundName - longer names can't be the speaker's
	maxSoundName = 64
)

// State - what the speaker last said about itself. A field it hasn't
// reported is nil or empty.
type State struct {
	// PowerOn - the speaker's master on/off, which the light and the sound
	// both depend on (state field 5; the app's power button flips it)
	PowerOn *bool `json:"power_on,omitempty"`
	// LightOff - the light's own off, the color block {1:1} ("no color"),
	// false when the block carries a hue and saturation
	LightOff *bool `json:"light_off,omitempty"`
	// SoundOff - no sound is selected ({1:1} with no name), as after "No sound"
	SoundOff   *bool    `json:"sound_off,omitempty"`
	Brightness *float32 `json:"brightness,omitempty"`
	Volume     *float32 `json:"volume,omitempty"`
	// Hue and Saturation - the light's color, as the speaker reports it: two
	// numbers from 0 to 1 in state field 2 (a warm amber is about 0.11 and
	// 0.84). That they are a hue and a saturation is a reading of the numbers,
	// matched against the light's color, not something the speaker says.
	Hue        *float32 `json:"hue,omitempty"`
	Saturation *float32 `json:"saturation,omitempty"`
	// Sound - the sound that is selected (not necessarily playing)
	Sound string `json:"sound,omitempty"`
	// Sounds - the sounds the speaker offers
	Sounds []string `json:"sounds,omitempty"`
	// Routines - the routines it runs on its own schedule; HasRoutines tells
	// a list that is empty from one it didn't send
	Routines    []Routine `json:"routines,omitempty"`
	HasRoutines bool      `json:"has_routines,omitempty"`
}

// Merge - overlays what o reports on s. Sounds is replaced only when o has a
// list, since a push after a button press carries none.
func (s *State) Merge(o State) {
	if o.PowerOn != nil {
		s.PowerOn = o.PowerOn
	}
	if o.Brightness != nil {
		s.Brightness = o.Brightness
	}
	if o.Volume != nil {
		s.Volume = o.Volume
	}
	if o.LightOff != nil {
		s.LightOff = o.LightOff
	}
	if o.SoundOff != nil {
		s.SoundOff = o.SoundOff
		if *o.SoundOff {
			s.Sound = ""
		}
	}
	if o.Hue != nil {
		s.Hue = o.Hue
	}
	if o.Saturation != nil {
		s.Saturation = o.Saturation
	}
	if o.Sound != "" {
		s.Sound = o.Sound
	}
	if len(o.Sounds) > 0 {
		s.Sounds = append([]string(nil), o.Sounds...)
	}
	if o.HasRoutines {
		s.Routines = append([]Routine(nil), o.Routines...)
		s.HasRoutines = true
	}
}

// Request - a request from the speaker, such as a state push after a button
// press. State is nil when it carries none.
type Request struct {
	ID    int32
	State *State
}

// Response - the speaker's answer to one of our requests. Status is an HTTP
// style code (200 for OK). State is nil when the answer carries none, as
// with the answer to a play command.
type Response struct {
	ID      int32
	Status  int32
	Message string
	State   *State
}

// Message - one WebSocket frame from the speaker; either part may be nil
type Message struct {
	Request  *Request
	Response *Response
}

// Parse - reads a frame from the speaker. It never panics on bad input.
func Parse(b []byte) (Message, error) {
	var msg Message
	top, err := parseFields(b)
	if err != nil {
		return Message{}, fmt.Errorf("message: %w", err)
	}
	for _, f := range top {
		if f.typ != protowire.BytesType {
			continue
		}
		switch f.num {
		case 1:
			req, err := parseRequest(f.b)
			if err != nil {
				return Message{}, fmt.Errorf("request: %w", err)
			}
			msg.Request = &req
		case 2:
			res, err := parseResponse(f.b)
			if err != nil {
				return Message{}, fmt.Errorf("response: %w", err)
			}
			msg.Response = &res
		}
	}
	return msg, nil
}

func parseRequest(b []byte) (Request, error) {
	fields, err := parseFields(b)
	if err != nil {
		return Request{}, err
	}
	var req Request
	for _, f := range fields {
		switch {
		case f.num == 1 && f.typ == protowire.VarintType:
			req.ID = int32(f.u)
		case f.num == 6 && f.typ == protowire.BytesType:
			st, err := parseState(f.b)
			if err != nil {
				return Request{}, fmt.Errorf("state: %w", err)
			}
			req.State = &st
		}
	}
	return req, nil
}

func parseResponse(b []byte) (Response, error) {
	fields, err := parseFields(b)
	if err != nil {
		return Response{}, err
	}
	var res Response
	for _, f := range fields {
		switch {
		case f.num == 1 && f.typ == protowire.VarintType:
			res.ID = int32(f.u)
		case f.num == 2 && f.typ == protowire.VarintType:
			res.Status = int32(f.u)
		case f.num == 3 && f.typ == protowire.BytesType:
			res.Message = string(f.b)
		case f.num == 4 && f.typ == protowire.BytesType:
			st, err := parseState(f.b)
			if err != nil {
				return Response{}, fmt.Errorf("state: %w", err)
			}
			res.State = &st
		}
	}
	return res, nil
}

func parseState(b []byte) (State, error) {
	fields, err := parseFields(b)
	if err != nil {
		return State{}, err
	}
	var st State
	for _, f := range fields {
		switch {
		case f.num == 1 && f.typ == protowire.Fixed32Type:
			v := math.Float32frombits(uint32(f.u))
			st.Brightness = &v
		case f.num == 3 && f.typ == protowire.Fixed32Type:
			v := math.Float32frombits(uint32(f.u))
			st.Volume = &v
		case f.num == 5 && f.typ == protowire.VarintType:
			on := f.u != 0
			st.PowerOn = &on
		case f.num == 2 && f.typ == protowire.BytesType:
			inner, err := parseFields(f.b)
			if err != nil {
				return State{}, fmt.Errorf("color: %w", err)
			}
			off := false
			for _, g := range inner {
				if g.typ == protowire.VarintType && g.num == 1 && g.u != 0 {
					off = true // "no color"
				}
				if g.typ != protowire.Fixed32Type {
					continue
				}
				v := math.Float32frombits(uint32(g.u))
				switch g.num {
				case 2:
					st.Hue = &v
				case 3:
					st.Saturation = &v
				}
			}
			st.LightOff = &off
		case f.num == 4 && f.typ == protowire.BytesType:
			inner, err := parseFields(f.b)
			if err != nil {
				return State{}, fmt.Errorf("sound: %w", err)
			}
			none := false
			for _, g := range inner {
				if g.num == 2 && g.typ == protowire.BytesType {
					st.Sound = string(g.b)
				}
				if g.num == 1 && g.typ == protowire.VarintType && g.u != 0 {
					none = true
				}
			}
			if st.Sound != "" {
				none = false // a type marker beside a name is a selected sound
			}
			st.SoundOff = &none
		case f.num == 12 && f.typ == protowire.BytesType:
			routines, err := parseRoutines(f.b)
			if err != nil {
				return State{}, err
			}
			st.Routines, st.HasRoutines = routines, true
		case f.num == 6 && f.typ == protowire.BytesType:
			inner, err := parseFields(f.b)
			if err != nil {
				return State{}, fmt.Errorf("sounds: %w", err)
			}
			for _, g := range inner {
				if g.num == 1 && g.typ == protowire.BytesType && len(g.b) > 0 {
					st.Sounds = append(st.Sounds, string(g.b))
				}
			}
		}
	}
	return st, nil
}

// field - one decoded protobuf field
type field struct {
	num protowire.Number
	typ protowire.Type
	u   uint64 // varint, or the bits of a fixed32 or fixed64
	b   []byte // length-delimited payload
}

// parseFields - the fields of one message level, or an error for anything
// that isn't well-formed protobuf
func parseFields(b []byte) ([]field, error) {
	var out []field
	for len(b) > 0 {
		num, typ, n := protowire.ConsumeTag(b)
		if n < 0 {
			return nil, protowire.ParseError(n)
		}
		b = b[n:]
		f := field{num: num, typ: typ}
		switch typ {
		case protowire.VarintType:
			f.u, n = protowire.ConsumeVarint(b)
		case protowire.Fixed32Type:
			var v uint32
			v, n = protowire.ConsumeFixed32(b)
			f.u = uint64(v)
		case protowire.Fixed64Type:
			f.u, n = protowire.ConsumeFixed64(b)
		case protowire.BytesType:
			f.b, n = protowire.ConsumeBytes(b)
		default:
			return nil, fmt.Errorf("unsupported wire type %d", typ)
		}
		if n < 0 {
			return nil, protowire.ParseError(n)
		}
		b = b[n:]
		out = append(out, f)
	}
	return out, nil
}

// Builders. Each returns a whole frame, ready to send as one binary
// WebSocket message. id numbers the request, and the speaker's answer
// carries it back.

// ReadState - asks for everything the speaker reports. It changes nothing.
func ReadState(id int32) []byte {
	return frame(id, field5ReadAll())
}

// SetVolume - sets the volume (0 to 1). Values outside it are clamped.
func SetVolume(id int32, v float32) []byte {
	return frame(id, setting(3, fixed32(clamp(v, MinVolume, MaxVolume))))
}

// SetBrightness - sets the light's brightness (0.01 to 1). Values outside it
// are clamped.
func SetBrightness(id int32, v float32) []byte {
	return frame(id, setting(1, fixed32(clamp(v, MinBrightness, MaxBrightness))))
}

// SetColor - sets the light's color as a hue and a saturation, each 0 to 1
// (clamped), in the layout the speaker reports it: state field 2, {2: hue,
// 3: saturation}. UNCONFIRMED: every other setting here sets the field the
// speaker reports it in, so this assumes color does too, but no capture of the
// app changing the color has been seen.
func SetColor(id int32, hue, saturation float32) []byte {
	var color []byte
	color = append(color, fixed32Field(2, clamp(hue, 0, 1))...)
	color = append(color, fixed32Field(3, clamp(saturation, 0, 1))...)
	var st []byte
	st = protowire.AppendTag(st, 2, protowire.BytesType)
	st = protowire.AppendBytes(st, color)
	return frame(id, setting6(st))
}

// SetPower - the light's on/off, the one the speaker's own light button and
// the app's power button flip. Off also stops a sound that is playing.
func SetPower(id int32, on bool) []byte {
	var v uint64
	if on {
		v = 1
	}
	var st []byte
	st = protowire.AppendTag(st, 5, protowire.VarintType)
	st = protowire.AppendVarint(st, v)
	return frame(id, setting6(st))
}

// PreviewSound - the message the Nanit app sends when a sound is tapped to
// hear it: a short sample at a volume (0 to 1, clamped), which the speaker
// ends after about ten seconds. It does not start a sound that keeps going;
// see SelectSound for that. The name has to be one the speaker offers
// (State.Sounds); this only checks that it is plausible.
func PreviewSound(id int32, name string, volume float32) ([]byte, error) {
	if name == "" || len(name) > maxSoundName {
		return nil, fmt.Errorf("sound name must be 1 to %d bytes", maxSoundName)
	}
	var play []byte
	play = protowire.AppendTag(play, 2, protowire.BytesType)
	play = protowire.AppendString(play, name)
	play = append(play, fixed32Field(3, clamp(volume, MinVolume, MaxVolume))...)

	var inner []byte // 8.1 = {2: name, 3: volume}
	inner = protowire.AppendTag(inner, 1, protowire.BytesType)
	inner = protowire.AppendBytes(inner, play)

	var cmd []byte // Request.8 = {1: {...}}
	cmd = protowire.AppendTag(cmd, 8, protowire.BytesType)
	cmd = protowire.AppendBytes(cmd, inner)
	return frame(id, cmd), nil
}

// SelectSound - chooses a sound, Request.6 = {4: {2: name}}. With the app's
// follow-up (Commit) the speaker plays it until it is changed. The volume is
// not part of it: the app sets that on its own, with SetVolume.
func SelectSound(id int32, name string) ([]byte, error) {
	if name == "" || len(name) > maxSoundName {
		return nil, fmt.Errorf("sound name must be 1 to %d bytes", maxSoundName)
	}
	var sel []byte
	sel = protowire.AppendTag(sel, 2, protowire.BytesType)
	sel = protowire.AppendString(sel, name)
	var st []byte
	st = protowire.AppendTag(st, 4, protowire.BytesType)
	st = protowire.AppendBytes(st, sel)
	return frame(id, setting6(st)), nil
}

// SelectNoColor - the app's "no color": Request.6 = {2: {1: 1}}. It puts the
// light out and leaves the sound alone; the master power stays on.
func SelectNoColor(id int32) []byte {
	var col []byte
	col = protowire.AppendTag(col, 1, protowire.VarintType)
	col = protowire.AppendVarint(col, 1)
	var st []byte
	st = protowire.AppendTag(st, 2, protowire.BytesType)
	st = protowire.AppendBytes(st, col)
	return frame(id, setting6(st))
}

// SelectNoSound - the app's "No sound": Request.6 = {4: {1: 1}}. It stops
// the sound at once and leaves the light as it is (unlike SetPower off).
func SelectNoSound(id int32) []byte {
	var sel []byte
	sel = protowire.AppendTag(sel, 1, protowire.VarintType)
	sel = protowire.AppendVarint(sel, 1)
	var st []byte
	st = protowire.AppendTag(st, 4, protowire.BytesType)
	st = protowire.AppendBytes(st, sel)
	return frame(id, setting6(st))
}

// Commit - Request.8 = {3: ""}, which the app sends about half a second after
// every sound selection and every preview. On its own it does nothing.
func Commit(id int32) []byte {
	var inner []byte
	inner = protowire.AppendTag(inner, 3, protowire.BytesType)
	inner = protowire.AppendBytes(inner, nil)
	var cmd []byte
	cmd = protowire.AppendTag(cmd, 8, protowire.BytesType)
	cmd = protowire.AppendBytes(cmd, inner)
	return frame(id, cmd)
}

// frame - Message{1: Request{1: id, command}}
func frame(id int32, command []byte) []byte {
	var req []byte
	req = protowire.AppendTag(req, 1, protowire.VarintType)
	req = protowire.AppendVarint(req, uint64(id))
	req = append(req, command...)
	var msg []byte
	msg = protowire.AppendTag(msg, 1, protowire.BytesType)
	return protowire.AppendBytes(msg, req)
}

// field5ReadAll - Request.5 = {1: 1}
func field5ReadAll() []byte {
	var inner []byte
	inner = protowire.AppendTag(inner, 1, protowire.VarintType)
	inner = protowire.AppendVarint(inner, 1)
	var cmd []byte
	cmd = protowire.AppendTag(cmd, 5, protowire.BytesType)
	return protowire.AppendBytes(cmd, inner)
}

// setting - Request.6 = {num: a fixed32 float}
func setting(num protowire.Number, value []byte) []byte {
	var st []byte
	st = protowire.AppendTag(st, num, protowire.Fixed32Type)
	st = append(st, value...)
	return setting6(st)
}

// setting6 - Request.6 = state
func setting6(state []byte) []byte {
	var cmd []byte
	cmd = protowire.AppendTag(cmd, 6, protowire.BytesType)
	return protowire.AppendBytes(cmd, state)
}

func fixed32(v float32) []byte {
	return protowire.AppendFixed32(nil, math.Float32bits(v))
}

func fixed32Field(num protowire.Number, v float32) []byte {
	b := protowire.AppendTag(nil, num, protowire.Fixed32Type)
	return protowire.AppendFixed32(b, math.Float32bits(v))
}

// clamp - v within lo and hi; NaN becomes lo
func clamp(v, lo, hi float32) float32 {
	if !(v >= lo) {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}
