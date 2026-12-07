package speaker

import (
	"context"
	"encoding/hex"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// The app's "no color" (read from its traffic, minus the cloud's session tag)
func TestSelectNoColorMatchesTheApp(t *testing.T) {
	// {6:{2:{1:1}}} with the request id 0x3f
	assert.Equal(t, "0a0808"+"3f32041202"+"0801", hex.EncodeToString(SelectNoColor(0x3f)))
}

// What the speaker reports after "no color", and after "No sound": the
// color block and the sound block each carry {1:1}, the power stays on
func TestStateShowsLightAndSoundOff(t *testing.T) {
	// brightness 1.0, color {1:1}, volume 1.0, sound {1:1}, power 1
	b, err := hex.DecodeString("0d0000803f1202080" + "11d0000803f22020801" + "2801")
	require.NoError(t, err)
	st, err := parseState(b)
	require.NoError(t, err)
	require.NotNil(t, st.LightOff)
	assert.True(t, *st.LightOff)
	require.NotNil(t, st.SoundOff)
	assert.True(t, *st.SoundOff)
	assert.Empty(t, st.Sound)
	require.NotNil(t, st.PowerOn)
	assert.True(t, *st.PowerOn, "master power is on while the light and sound are off")

	// A color and a named sound ({1:1} beside a name still names a sound)
	on, err := hex.DecodeString("120a15721cc73d1dae47613f" + "220b080112074c756c6c616279")
	require.NoError(t, err)
	st, err = parseState(on)
	require.NoError(t, err)
	assert.False(t, *st.LightOff)
	assert.False(t, *st.SoundOff)
	assert.Equal(t, "Lullaby", st.Sound)
}

func TestSetLightUsesTheLightsOwnSwitch(t *testing.T) {
	svc, ts, _ := newTestService(t, true, nil)
	f := connectFake(t, ts, fakeOpts{})
	waitFor(t, "state read", ready(svc))
	ctx := context.Background()
	f.drainFrames()

	// Off: "no color", then the follow-up. Never the master power.
	require.NoError(t, svc.SetLight(ctx, false))
	f.waitForFrame(t, frameIs(SelectNoColor))
	f.waitForFrame(t, frameIs(Commit))
	off := svc.Status().State.LightOff
	require.NotNil(t, off)
	assert.True(t, *off)

	// On: its last color comes back (the fake reported 0.109 / 0.843)
	f.drainFrames()
	require.NoError(t, svc.SetLight(ctx, true))
	f.waitForFrame(t, func(frame []byte) bool {
		msg, err := Parse(frame)
		return err == nil && msg.Request != nil && msg.Request.State != nil &&
			msg.Request.State.Hue != nil && *msg.Request.State.Hue == 0.109
	})
	f.waitForFrame(t, frameIs(Commit))
	assert.False(t, *svc.Status().State.LightOff)
}

// A sound chosen while the master power is off isn't played, so Play turns
// it on first
func TestPlayTurnsPowerOnFirst(t *testing.T) {
	svc, ts, _ := newTestService(t, true, nil)
	f := connectFake(t, ts, fakeOpts{})
	waitFor(t, "state read", ready(svc))
	require.NotNil(t, svc.Status().State.PowerOn)
	require.False(t, *svc.Status().State.PowerOn, "the fake starts off")
	f.drainFrames()

	require.NoError(t, svc.PlaySound(context.Background(), "Rain", 0.25))
	f.waitForFrame(t, func(frame []byte) bool {
		msg, err := Parse(frame)
		return err == nil && msg.Request != nil && msg.Request.State != nil &&
			msg.Request.State.PowerOn != nil && *msg.Request.State.PowerOn
	})
}
