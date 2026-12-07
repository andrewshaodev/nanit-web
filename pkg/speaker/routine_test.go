package speaker

import (
	"encoding/hex"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/encoding/protowire"
)

func intp(n int) *int { return &n }

// What the Nanit app sent to create a routine (read from its traffic, minus
// the session tag the cloud adds, which also changes the outer length byte): a light off, Brown Noise at half volume,
// from 20:00 every day, with the end switched off and 7:00 stored.
const capturedCreate = "0a54085f4a500a4e0a001209526f7574696e6520311801221f121d0a020801" +
	"150000003f1a0d120b42726f776e204e6f697365250000003f" +
	"2a140a020814120e0801100118012001280130013801" + "3000" + "3a040a020807"

func TestSaveRoutineMatchesTheApp(t *testing.T) {
	got, err := SaveRoutine(0x5f, Routine{
		Name: "Routine 1", Enabled: true, Light: LightOff, Brightness: 0.5,
		Sound: "Brown Noise", Volume: 0.5,
		StartHour: 20, Days: [7]bool{true, true, true, true, true, true, true},
		EndHour: 7,
	})
	require.NoError(t, err)
	assert.Equal(t, capturedCreate, hex.EncodeToString(got))
}

func TestDeleteRoutineMatchesTheApp(t *testing.T) {
	// {9:{2:{1:2}}} with the request id 0x71
	got, err := DeleteRoutine(0x71, 2)
	require.NoError(t, err)
	assert.Equal(t, "0a08087"+"14a041202"+"0802", hex.EncodeToString(got))
	_, err = DeleteRoutine(1, -1)
	assert.Error(t, err)
}

// Routines as the speaker lists them (the first has id 0)
func TestParseRoutinesFromTheSpeaker(t *testing.T) {
	b, err := hex.DecodeString("0a510a020800120a4f4b20746f2057616b65180022251223" +
		"0a0a153333b33e1d0000803f150000803e1a0b080112074c756c6c616279259a99993e" +
		"2a100a020808120a0801100118012001280130003a0042000a520a0208021209526f7574696e6520311801" +
		"221f121d0a020801150000003f1a0d120b42726f776e204e6f697365250000003f" +
		"2a140a020814120e0801100118012001280130013801" + "3000" + "3a040a020807" + "4200")
	require.NoError(t, err)
	routines, err := parseRoutines(b)
	require.NoError(t, err)
	require.Len(t, routines, 2)

	wake := routines[0]
	require.NotNil(t, wake.ID)
	assert.Equal(t, 0, *wake.ID, "an id can be 0")
	assert.Equal(t, "OK to Wake", wake.Name)
	assert.False(t, wake.Enabled)
	assert.Equal(t, LightColor, wake.Light)
	assert.InDelta(t, 0.35, wake.Hue, 0.001)
	assert.InDelta(t, 1.0, wake.Saturation, 0.001)
	assert.InDelta(t, 0.25, wake.Brightness, 0.001)
	assert.Equal(t, "Lullaby", wake.Sound)
	assert.Equal(t, 8, wake.StartHour)
	assert.Equal(t, [7]bool{true, true, true, true, true, false, false}, wake.Days, "Monday to Friday")
	assert.False(t, wake.EndEnabled)

	mine := routines[1]
	assert.Equal(t, 2, *mine.ID)
	assert.True(t, mine.Enabled)
	assert.Equal(t, LightOff, mine.Light)
	assert.Equal(t, "Brown Noise", mine.Sound)
	assert.Equal(t, 20, mine.StartHour)
	assert.Equal(t, 7, mine.EndHour)
	assert.Equal(t, [7]bool{true, true, true, true, true, true, true}, mine.Days)
}

func TestRoutineRoundTrip(t *testing.T) {
	for name, r := range map[string]Routine{
		"sound off, sunday only": {ID: intp(2), Name: "Quiet", Enabled: true, Light: LightDefault,
			Brightness: 0.5, Volume: 0.5, StartHour: 17, Days: [7]bool{6: true}},
		"color with minutes and an end": {ID: intp(0), Name: "Wake", Enabled: true, Light: LightColor,
			Hue: 0.1, Saturation: 0.8, Brightness: 0.6, Sound: "Birds", Volume: 0.3,
			StartHour: 6, StartMinute: 45, Days: [7]bool{true, true, true, true, true},
			EndEnabled: true, EndHour: 8, EndMinute: 15},
		"midnight": {Name: "Night", Light: LightOff, Sound: "Rain", Volume: 0.2},
	} {
		t.Run(name, func(t *testing.T) {
			// A routine inside a state list, as the speaker sends it
			list := protowire.AppendTag(nil, 1, protowire.BytesType)
			list = protowire.AppendBytes(list, routineBytes(r))
			got, err := parseRoutines(list)
			require.NoError(t, err)
			require.Len(t, got, 1)
			assert.Equal(t, r, got[0])
		})
	}
}

func TestRoutineValidation(t *testing.T) {
	ok := Routine{Name: "A", Light: LightOff, Brightness: 0.5, Volume: 0.2}
	assert.NoError(t, ok.Validate())
	for name, f := range map[string]func(*Routine){
		"no name":     func(r *Routine) { r.Name = " " },
		"long name":   func(r *Routine) { r.Name = "xxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxx" },
		"bad light":   func(r *Routine) { r.Light = "blue" },
		"loud":        func(r *Routine) { r.Volume = 1.5 },
		"bad time":    func(r *Routine) { r.StartHour = 24 },
		"bad end":     func(r *Routine) { r.EndMinute = 60 },
		"bad bright":  func(r *Routine) { r.Brightness = -1 },
		"negative id": func(r *Routine) { r.ID = intp(-1) },
	} {
		r := ok
		f(&r)
		assert.Error(t, r.Validate(), name)
	}
}

// A state that carries the routines list, and one that doesn't
func TestStateRoutinesMerge(t *testing.T) {
	var st State
	st.Merge(State{Routines: []Routine{{Name: "A"}}, HasRoutines: true})
	require.Len(t, st.Routines, 1)
	st.Merge(State{}) // a push after a button press carries none
	require.Len(t, st.Routines, 1, "a state without the list leaves it alone")
	st.Merge(State{Routines: []Routine{}, HasRoutines: true})
	assert.Empty(t, st.Routines, "an empty list means there are none")
}
