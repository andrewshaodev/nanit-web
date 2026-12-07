package speaker

import (
	"encoding/hex"
	"math"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Frames a real Nanit Sound + Light sent on 2026-12-07, answering our read
// state, set volume 25% and play requests (ids 9201, 9202, 9203). Its state at
// the time: light off, brightness 15%, volume 10%, "Brown Noise" selected.
const (
	realStateReply  = "12890208f14710c8011a024f4b22fc010d9a99193e120c0801157943de3d1dd8d7573f1dcdcccc3d220d120b42726f776e204e6f6973652800328c010a074d6f726e696e670a074c756c6c6162790a0557617665730a0553687573680a0457696e640a0544727965720a045261696e0a0542697264730a0b5768697465204e6f6973650a0a50696e6b204e6f6973650a0b42726f776e204e6f69736512020801120208011202080112020801120208011202080112020801120208011202080112020801120208013d62cfc44145cf8d2d4252005a2c08011216455354354544542c4d332e322e302c4d31312e312e30180120082a0c08f19fdbd80610c0f9d48f026a00720208007a020800"
	realVolumeReply = "123908f24710c8011a024f4b222d0d9a99193e120c0801157943de3d1dd8d7573f1d0000803e220d120b42726f776e204e6f697365280052006a00"
	realPlayReply   = "120a08f34710c8011a024f4b"
	// the speaker's own request, sent just after connecting: id 2, no state
	realSpeakerRequest = "0a08080252040a021001"
)

func unhex(t *testing.T, s string) []byte {
	t.Helper()
	b, err := hex.DecodeString(s)
	require.NoError(t, err)
	return b
}

// The bytes our requests are made of are the ones a real speaker accepted
// (answered 200 OK) on 2026-12-07.
func TestBuildersMatchWhatTheSpeakerAccepted(t *testing.T) {
	play, err := PreviewSound(9206, "Brown Noise", 0.25)
	require.NoError(t, err)

	for name, tc := range map[string]struct {
		got  []byte
		want string
	}{
		"read state":       {ReadState(9201), "0a0708f1472a020801"},
		"volume 25%":       {SetVolume(9202, 0.25), "0a0a08f24732051d0000803e"},
		"volume 10%":       {SetVolume(9205, 0.10), "0a0a08f54732051dcdcccc3d"},
		"play Brown Noise": {play, "0a1908f64742140a12120b42726f776e204e6f6973651d0000803e"},
		"power off":        {SetPower(9207, false), "0a0708f74732022800"},
	} {
		assert.Equal(t, tc.want, hex.EncodeToString(tc.got), name)
	}
}

func TestParseRealStateReply(t *testing.T) {
	msg, err := Parse(unhex(t, realStateReply))
	require.NoError(t, err)
	require.Nil(t, msg.Request)
	res := msg.Response
	require.NotNil(t, res)
	assert.Equal(t, int32(9201), res.ID)
	assert.Equal(t, int32(200), res.Status)
	assert.Equal(t, "OK", res.Message)

	st := res.State
	require.NotNil(t, st)
	require.NotNil(t, st.Brightness)
	assert.InDelta(t, 0.15, *st.Brightness, 0.001)
	require.NotNil(t, st.Volume)
	assert.InDelta(t, 0.10, *st.Volume, 0.001)
	require.NotNil(t, st.PowerOn)
	assert.False(t, *st.PowerOn)
	assert.Equal(t, "Brown Noise", st.Sound)
	assert.Equal(t, []string{
		"Morning", "Lullaby", "Waves", "Shush", "Wind", "Dryer",
		"Rain", "Birds", "White Noise", "Pink Noise", "Brown Noise",
	}, st.Sounds)
}

func TestParseVolumeReplyAndBareOK(t *testing.T) {
	msg, err := Parse(unhex(t, realVolumeReply))
	require.NoError(t, err)
	require.NotNil(t, msg.Response)
	assert.Equal(t, int32(9202), msg.Response.ID)
	require.NotNil(t, msg.Response.State.Volume)
	assert.InDelta(t, 0.25, *msg.Response.State.Volume, 0.001, "the reply echoes the new volume")
	assert.Empty(t, msg.Response.State.Sounds, "a reply without a list has none")

	// The answer to a play command says OK and nothing else
	msg, err = Parse(unhex(t, realPlayReply))
	require.NoError(t, err)
	require.NotNil(t, msg.Response)
	assert.Equal(t, int32(9203), msg.Response.ID)
	assert.Equal(t, int32(200), msg.Response.Status)
	assert.Nil(t, msg.Response.State)
}

func TestParseSpeakersOwnRequest(t *testing.T) {
	msg, err := Parse(unhex(t, realSpeakerRequest))
	require.NoError(t, err)
	require.NotNil(t, msg.Request)
	assert.Nil(t, msg.Response)
	assert.Equal(t, int32(2), msg.Request.ID)
	assert.Nil(t, msg.Request.State)
}

// The speaker pushes Request{id, 6: state} when a button is pressed, which is
// the shape our own setting requests have
func TestParseStatePush(t *testing.T) {
	msg, err := Parse(SetVolume(7, 0.5))
	require.NoError(t, err)
	require.NotNil(t, msg.Request)
	assert.Equal(t, int32(7), msg.Request.ID)
	assert.InDelta(t, 0.5, *msg.Request.State.Volume, 0.0001)

	msg, err = Parse(SetPower(8, true))
	require.NoError(t, err)
	assert.True(t, *msg.Request.State.PowerOn)

	msg, err = Parse(SetBrightness(9, 0.4))
	require.NoError(t, err)
	assert.InDelta(t, 0.4, *msg.Request.State.Brightness, 0.0001)
}

func TestValuesAreClamped(t *testing.T) {
	volume := func(v float32) float32 {
		msg, err := Parse(SetVolume(1, v))
		require.NoError(t, err)
		return *msg.Request.State.Volume
	}
	assert.Equal(t, float32(1), volume(5))
	assert.Equal(t, float32(0), volume(-1))
	assert.Equal(t, float32(0), volume(float32(math.NaN())), "NaN must not reach the speaker")
	assert.Equal(t, float32(1), volume(float32(math.Inf(1))))

	brightness := func(v float32) float32 {
		msg, err := Parse(SetBrightness(1, v))
		require.NoError(t, err)
		return *msg.Request.State.Brightness
	}
	assert.Equal(t, MinBrightness, brightness(0))
	assert.Equal(t, MinBrightness, brightness(float32(math.NaN())))
	assert.Equal(t, MaxBrightness, brightness(2))

	// The volume in a play command is clamped the same way
	play, err := PreviewSound(1, "Rain", 9)
	require.NoError(t, err)
	assert.Contains(t, hex.EncodeToString(play), "1d0000803f", "1.0 as a little-endian float")
}

func TestPlaySoundChecksTheName(t *testing.T) {
	_, err := PreviewSound(1, "", 0.2)
	assert.Error(t, err)
	_, err = PreviewSound(1, strings.Repeat("x", 65), 0.2)
	assert.Error(t, err)
	_, err = PreviewSound(1, strings.Repeat("x", 64), 0.2)
	assert.NoError(t, err)
}

func TestMerge(t *testing.T) {
	var s State
	first, err := Parse(unhex(t, realStateReply))
	require.NoError(t, err)
	s.Merge(*first.Response.State)
	require.Len(t, s.Sounds, 11)

	// A later reply with only a volume changes the volume and keeps the rest
	later, err := Parse(unhex(t, realVolumeReply))
	require.NoError(t, err)
	s.Merge(*later.Response.State)
	assert.InDelta(t, 0.25, *s.Volume, 0.001)
	assert.Equal(t, "Brown Noise", s.Sound)
	assert.Len(t, s.Sounds, 11, "a reply without a list keeps the one we have")
	assert.InDelta(t, 0.15, *s.Brightness, 0.001)
}

// Bad input is an error or ignored, never a panic: every prefix of a real
// frame, and some junk
func TestParseNeverPanicsOnBadInput(t *testing.T) {
	full := unhex(t, realStateReply)
	for i := 0; i <= len(full); i++ {
		assert.NotPanics(t, func() { _, _ = Parse(full[:i]) }, "prefix of %d bytes", i)
	}
	for _, junk := range []string{
		"", "00", "ff", "0a", "0aff", "0a05", "0aff01", "1a00", "0a021200", "0a0408011205", "0b00", "0a03" + "0b0c0d",
	} {
		assert.NotPanics(t, func() { _, _ = Parse(unhex(t, junk)) }, junk)
	}

	_, err := Parse(unhex(t, "0aff"))
	assert.Error(t, err)
	_, err = Parse(unhex(t, "0b00")) // a group start: not protobuf we read
	assert.Error(t, err)
}

func FuzzParse(f *testing.F) {
	for _, s := range []string{realStateReply, realVolumeReply, realPlayReply, realSpeakerRequest} {
		b, _ := hex.DecodeString(s)
		f.Add(b)
	}
	f.Fuzz(func(t *testing.T, b []byte) {
		_, _ = Parse(b)
	})
}

// The three messages the Nanit app sends to set a sound going or end it,
// read from its own traffic (minus the session tag the cloud adds): a
// selection of a sound, "No sound", and the follow-up after each.
func TestAppSoundMessages(t *testing.T) {
	sel, err := SelectSound(0x13, "Brown Noise")
	require.NoError(t, err)
	assert.Equal(t, "0a13081332"+"0f220d120b42726f776e204e6f697365", hex.EncodeToString(sel))
	assert.Equal(t, "0a0808"+"1f32042202"+"0801", hex.EncodeToString(SelectNoSound(0x1f)))
	assert.Equal(t, "0a060811"+"42021a00", hex.EncodeToString(Commit(0x11)))

	_, err = SelectSound(1, "")
	assert.Error(t, err)
}
