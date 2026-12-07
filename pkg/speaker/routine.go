package speaker

import (
	"errors"
	"fmt"
	"math"
	"strings"

	"google.golang.org/protobuf/encoding/protowire"
)

// A routine is a schedule the speaker keeps and runs itself, so it works with
// the bridge off. The Nanit app creates one by sending the whole routine, and
// edits (including the on/off switch) by sending it again with its id. Ids
// start at 0, so "no id" is what marks a new one.
//
//	Routine{1:{1: id} (empty when new), 2: name, 3: enabled 0|1,
//	        4:{2:{1: light, 2: brightness f32, 3: sound, 4: volume f32}},
//	        5:{1:{1: hour, 2: minute}, 2:{1..7: day flags, 1 = Monday, 7 = Sunday}},
//	        6: end on|off, 7:{1:{1: hour, 2: minute}}}
//	light:  {1:1} off, {} on with the default color, {2: hue, 3: saturation}
//	sound:  {1:1} none, {2: name}
//
// A zero field is left out, as protobuf does: an hour of 0, a day flag that is
// off. Requests:
//
//	9:{1: routine}        create (no id) or replace (with id)
//	9:{2:{1: id}}         delete
//
// The state lists them as 12:{1: routine, repeated}, in the speaker's pushes
// and in the answer to a create, replace or delete.

// LightMode - what a routine does with the light
type LightMode string

const (
	// LightOff - the routine leaves the light off
	LightOff LightMode = "off"
	// LightDefault - the light comes on in its default color
	LightDefault LightMode = "default"
	// LightColor - the light comes on in Hue and Saturation
	LightColor LightMode = "color"
)

// Routine - one of the speaker's scheduled routines
type Routine struct {
	// ID - the speaker's number for it, which can be 0; nil for one that
	// doesn't exist yet
	ID      *int   `json:"id"`
	Name    string `json:"name"`
	Enabled bool   `json:"enabled"`

	Light      LightMode `json:"light"`
	Hue        float32   `json:"hue"`
	Saturation float32   `json:"saturation"`
	Brightness float32   `json:"brightness"`
	// Sound - one of the speaker's sounds; empty means the routine plays none
	// (which stops one that is playing)
	Sound  string  `json:"sound"`
	Volume float32 `json:"volume"`

	StartHour   int `json:"start_hour"`
	StartMinute int `json:"start_minute"`
	// Days - Monday first, as the speaker numbers them
	Days       [7]bool `json:"days"`
	EndEnabled bool    `json:"end_enabled"`
	EndHour    int     `json:"end_hour"`
	EndMinute  int     `json:"end_minute"`
}

const maxRoutineName = 32

// Validate - checks what the speaker would reject or misread
func (r Routine) Validate() error {
	name := strings.TrimSpace(r.Name)
	switch {
	case name == "" || len(name) > maxRoutineName:
		return fmt.Errorf("a routine's name is 1 to %d characters", maxRoutineName)
	case r.ID != nil && *r.ID < 0:
		return errors.New("a routine's id can't be negative")
	case r.Light != LightOff && r.Light != LightDefault && r.Light != LightColor:
		return errors.New("light is off, default or color")
	case !inUnit(r.Hue) || !inUnit(r.Saturation):
		return errors.New("hue and saturation are each 0 to 1")
	case !inUnit(r.Brightness):
		return errors.New("brightness is 0 to 1")
	case !inUnit(r.Volume):
		return errors.New("volume is 0 to 1")
	case len(r.Sound) > maxSoundName:
		return errors.New("that sound name is too long")
	case !validTime(r.StartHour, r.StartMinute) || !validTime(r.EndHour, r.EndMinute):
		return errors.New("a time is 00:00 to 23:59")
	}
	return nil
}

func inUnit(v float32) bool { return v >= 0 && v <= 1 && !math.IsNaN(float64(v)) }

func validTime(h, m int) bool { return h >= 0 && h <= 23 && m >= 0 && m <= 59 }

// routineBytes - a routine as the speaker takes it
func routineBytes(r Routine) []byte {
	var out []byte
	// 1: id
	var id []byte
	if r.ID != nil {
		id = protowire.AppendTag(id, 1, protowire.VarintType)
		id = protowire.AppendVarint(id, uint64(*r.ID))
	}
	out = protowire.AppendTag(out, 1, protowire.BytesType)
	out = protowire.AppendBytes(out, id)
	// 2: name, 3: enabled
	out = protowire.AppendTag(out, 2, protowire.BytesType)
	out = protowire.AppendString(out, strings.TrimSpace(r.Name))
	out = protowire.AppendTag(out, 3, protowire.VarintType)
	out = protowire.AppendVarint(out, b2u(r.Enabled))

	// 4: {2: {light, brightness, sound, volume}}
	var set []byte
	var light []byte
	switch r.Light {
	case LightOff:
		light = protowire.AppendTag(light, 1, protowire.VarintType)
		light = protowire.AppendVarint(light, 1)
	case LightColor:
		light = append(fixed32Field(2, r.Hue), fixed32Field(3, r.Saturation)...)
	}
	set = protowire.AppendTag(set, 1, protowire.BytesType)
	set = protowire.AppendBytes(set, light)
	set = append(set, fixed32Field(2, r.Brightness)...)
	var snd []byte
	if r.Sound == "" {
		snd = protowire.AppendTag(snd, 1, protowire.VarintType)
		snd = protowire.AppendVarint(snd, 1)
	} else {
		snd = protowire.AppendTag(snd, 2, protowire.BytesType)
		snd = protowire.AppendString(snd, r.Sound)
	}
	set = protowire.AppendTag(set, 3, protowire.BytesType)
	set = protowire.AppendBytes(set, snd)
	set = append(set, fixed32Field(4, r.Volume)...)
	var wrap []byte
	wrap = protowire.AppendTag(wrap, 2, protowire.BytesType)
	wrap = protowire.AppendBytes(wrap, set)
	out = protowire.AppendTag(out, 4, protowire.BytesType)
	out = protowire.AppendBytes(out, wrap)

	// 5: schedule
	var sched []byte
	sched = protowire.AppendTag(sched, 1, protowire.BytesType)
	sched = protowire.AppendBytes(sched, clockBytes(r.StartHour, r.StartMinute))
	var days []byte
	for i, on := range r.Days {
		if on {
			days = protowire.AppendTag(days, protowire.Number(i+1), protowire.VarintType)
			days = protowire.AppendVarint(days, 1)
		}
	}
	sched = protowire.AppendTag(sched, 2, protowire.BytesType)
	sched = protowire.AppendBytes(sched, days)
	out = protowire.AppendTag(out, 5, protowire.BytesType)
	out = protowire.AppendBytes(out, sched)
	// 6: end on|off, 7: {1: end time}, which belong to the routine, not to
	// the schedule block
	out = protowire.AppendTag(out, 6, protowire.VarintType)
	out = protowire.AppendVarint(out, b2u(r.EndEnabled))
	var end []byte
	if r.EndEnabled || r.EndHour != 0 || r.EndMinute != 0 {
		end = protowire.AppendTag(end, 1, protowire.BytesType)
		end = protowire.AppendBytes(end, clockBytes(r.EndHour, r.EndMinute))
	}
	out = protowire.AppendTag(out, 7, protowire.BytesType)
	out = protowire.AppendBytes(out, end)
	return out
}

// clockBytes - {1: hour, 2: minute}, leaving out a zero
func clockBytes(h, m int) []byte {
	var b []byte
	if h != 0 {
		b = protowire.AppendTag(b, 1, protowire.VarintType)
		b = protowire.AppendVarint(b, uint64(h))
	}
	if m != 0 {
		b = protowire.AppendTag(b, 2, protowire.VarintType)
		b = protowire.AppendVarint(b, uint64(m))
	}
	return b
}

func b2u(b bool) uint64 {
	if b {
		return 1
	}
	return 0
}

// SaveRoutine - Request.9 = {1: routine}: creates the routine when it has no
// id, and replaces the one with that id otherwise
func SaveRoutine(id int32, r Routine) ([]byte, error) {
	if err := r.Validate(); err != nil {
		return nil, err
	}
	var inner []byte
	inner = protowire.AppendTag(inner, 1, protowire.BytesType)
	inner = protowire.AppendBytes(inner, routineBytes(r))
	return frame(id, request9(inner)), nil
}

// DeleteRoutine - Request.9 = {2: {1: routine id}}
func DeleteRoutine(id int32, routineID int) ([]byte, error) {
	if routineID < 0 {
		return nil, errors.New("a routine's id can't be negative")
	}
	var which []byte
	which = protowire.AppendTag(which, 1, protowire.VarintType)
	which = protowire.AppendVarint(which, uint64(routineID))
	var inner []byte
	inner = protowire.AppendTag(inner, 2, protowire.BytesType)
	inner = protowire.AppendBytes(inner, which)
	return frame(id, request9(inner)), nil
}

func request9(inner []byte) []byte {
	var cmd []byte
	cmd = protowire.AppendTag(cmd, 9, protowire.BytesType)
	return protowire.AppendBytes(cmd, inner)
}

// parseRoutines - the routines in state field 12, {1: routine, repeated}
func parseRoutines(b []byte) ([]Routine, error) {
	fields, err := parseFields(b)
	if err != nil {
		return nil, err
	}
	out := []Routine{}
	for _, f := range fields {
		if f.num != 1 || f.typ != protowire.BytesType {
			continue
		}
		r, err := parseRoutine(f.b)
		if err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, nil
}

func parseRoutine(b []byte) (Routine, error) {
	fields, err := parseFields(b)
	if err != nil {
		return Routine{}, fmt.Errorf("routine: %w", err)
	}
	r := Routine{Light: LightDefault}
	for _, f := range fields {
		switch {
		case f.num == 1 && f.typ == protowire.BytesType:
			inner, err := parseFields(f.b)
			if err != nil {
				return Routine{}, err
			}
			for _, g := range inner {
				if g.num == 1 && g.typ == protowire.VarintType {
					id := int(g.u)
					r.ID = &id
				}
			}
		case f.num == 2 && f.typ == protowire.BytesType:
			r.Name = string(f.b)
		case f.num == 3 && f.typ == protowire.VarintType:
			r.Enabled = f.u != 0
		case f.num == 4 && f.typ == protowire.BytesType:
			if err := parseRoutineSettings(f.b, &r); err != nil {
				return Routine{}, err
			}
		case f.num == 5 && f.typ == protowire.BytesType:
			if err := parseRoutineSchedule(f.b, &r); err != nil {
				return Routine{}, err
			}
		case f.num == 6 && f.typ == protowire.VarintType:
			r.EndEnabled = f.u != 0
		case f.num == 7 && f.typ == protowire.BytesType:
			inner, err := parseFields(f.b)
			if err != nil {
				return Routine{}, fmt.Errorf("routine end: %w", err)
			}
			for _, g := range inner {
				if g.num == 1 && g.typ == protowire.BytesType {
					if r.EndHour, r.EndMinute, err = parseClock(g.b); err != nil {
						return Routine{}, err
					}
				}
			}
		}
	}
	return r, nil
}

// parseRoutineSettings - field 4, {2: {light, brightness, sound, volume}}
func parseRoutineSettings(b []byte, r *Routine) error {
	outer, err := parseFields(b)
	if err != nil {
		return fmt.Errorf("routine settings: %w", err)
	}
	for _, o := range outer {
		if o.num != 2 || o.typ != protowire.BytesType {
			continue
		}
		fields, err := parseFields(o.b)
		if err != nil {
			return fmt.Errorf("routine settings: %w", err)
		}
		for _, f := range fields {
			switch {
			case f.num == 1 && f.typ == protowire.BytesType:
				inner, err := parseFields(f.b)
				if err != nil {
					return err
				}
				r.Light = LightDefault
				for _, g := range inner {
					switch {
					case g.num == 1 && g.typ == protowire.VarintType:
						r.Light = LightOff
					case g.num == 2 && g.typ == protowire.Fixed32Type:
						r.Light, r.Hue = LightColor, math.Float32frombits(uint32(g.u))
					case g.num == 3 && g.typ == protowire.Fixed32Type:
						r.Saturation = math.Float32frombits(uint32(g.u))
					}
				}
			case f.num == 2 && f.typ == protowire.Fixed32Type:
				r.Brightness = math.Float32frombits(uint32(f.u))
			case f.num == 3 && f.typ == protowire.BytesType:
				inner, err := parseFields(f.b)
				if err != nil {
					return err
				}
				for _, g := range inner {
					if g.num == 2 && g.typ == protowire.BytesType {
						r.Sound = string(g.b)
					}
				}
			case f.num == 4 && f.typ == protowire.Fixed32Type:
				r.Volume = math.Float32frombits(uint32(f.u))
			}
		}
	}
	return nil
}

// parseRoutineSchedule - field 5
func parseRoutineSchedule(b []byte, r *Routine) error {
	fields, err := parseFields(b)
	if err != nil {
		return fmt.Errorf("routine schedule: %w", err)
	}
	for _, f := range fields {
		switch {
		case f.num == 1 && f.typ == protowire.BytesType:
			r.StartHour, r.StartMinute, err = parseClock(f.b)
		case f.num == 2 && f.typ == protowire.BytesType:
			var days []field
			if days, err = parseFields(f.b); err == nil {
				for _, d := range days {
					if d.typ == protowire.VarintType && d.num >= 1 && d.num <= 7 {
						r.Days[d.num-1] = d.u != 0
					}
				}
			}
		}
		if err != nil {
			return fmt.Errorf("routine schedule: %w", err)
		}
	}
	return nil
}

// parseClock - {1: hour, 2: minute}
func parseClock(b []byte) (h, m int, err error) {
	fields, err := parseFields(b)
	if err != nil {
		return 0, 0, err
	}
	for _, f := range fields {
		if f.typ != protowire.VarintType {
			continue
		}
		switch f.num {
		case 1:
			h = int(f.u)
		case 2:
			m = int(f.u)
		}
	}
	return h, m, nil
}
