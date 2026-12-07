package speaker

import (
	"context"
	"encoding/hex"
	"math"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// The color the speaker reports in a real state reply: a warm amber, hue 0.109
// and saturation 0.843, in state field 2
func TestParseReportedColor(t *testing.T) {
	msg, err := Parse(unhex(t, realStateReply))
	require.NoError(t, err)
	st := msg.Response.State
	require.NotNil(t, st.Hue)
	require.NotNil(t, st.Saturation)
	assert.InDelta(t, 0.1086, *st.Hue, 0.001)
	assert.InDelta(t, 0.8431, *st.Saturation, 0.001)
}

// SetColor sends the color in the layout the speaker reports it (unconfirmed
// as a command): Request{id, 6:{2:{2: hue, 3: saturation}}}
func TestSetColorBuilder(t *testing.T) {
	// Message{1: Request{1: 9202, 6: {2: {2: 0.25f, 3: 0.5f}}}}, by hand:
	// the floats are 0000803e and 0000003f, little-endian
	assert.Equal(t, "0a1108f247320c120a150000803e1d0000003f", hex.EncodeToString(SetColor(9202, 0.25, 0.5)))

	msg, err := Parse(SetColor(7, 0.25, 0.5))
	require.NoError(t, err)
	require.NotNil(t, msg.Request)
	assert.Equal(t, int32(7), msg.Request.ID)
	assert.InDelta(t, 0.25, *msg.Request.State.Hue, 1e-6)
	assert.InDelta(t, 0.5, *msg.Request.State.Saturation, 1e-6)
	assert.Nil(t, msg.Request.State.Brightness, "only the color is set")
	assert.Nil(t, msg.Request.State.Volume)
	assert.Nil(t, msg.Request.State.PowerOn)

	// Out of range values are clamped, and NaN becomes 0
	clamped, err := Parse(SetColor(1, 9, -3))
	require.NoError(t, err)
	assert.Equal(t, float32(1), *clamped.Request.State.Hue)
	assert.Equal(t, float32(0), *clamped.Request.State.Saturation)
	nan, err := Parse(SetColor(1, float32(math.NaN()), 0.5))
	require.NoError(t, err)
	assert.Equal(t, float32(0), *nan.Request.State.Hue)
}

func TestSetColorThroughTheService(t *testing.T) {
	svc, ts, _ := newTestService(t, true, nil)
	f := connectFake(t, ts, fakeOpts{})
	waitFor(t, "state read", ready(svc))
	ctx := context.Background()

	// What it starts with comes from the speaker's own state
	st := svc.Status().State
	require.NotNil(t, st.Hue)
	assert.InDelta(t, 0.109, *st.Hue, 1e-4)

	f.drainFrames()
	require.NoError(t, svc.SetColor(ctx, 0.6, 0.9))
	f.waitForFrame(t, func(frame []byte) bool {
		msg, err := Parse(frame)
		return err == nil && msg.Request != nil && msg.Request.State != nil &&
			msg.Request.State.Hue != nil && math.Abs(float64(*msg.Request.State.Hue-0.6)) < 1e-5
	})
	st = svc.Status().State
	assert.InDelta(t, 0.6, *st.Hue, 1e-5, "the speaker's reply updates the color we show")
	assert.InDelta(t, 0.9, *st.Saturation, 1e-5)

	// Values that aren't a hue and a saturation are refused, and nothing is sent
	f.drainFrames()
	for _, bad := range [][2]float32{{-0.1, 0.5}, {1.1, 0.5}, {0.5, -0.1}, {0.5, 1.1}, {float32(math.NaN()), 0.5}, {0.5, float32(math.NaN())}} {
		assert.Error(t, svc.SetColor(ctx, bad[0], bad[1]), "%v", bad)
	}
	assert.Zero(t, f.drainFrames())
}

func TestSetColorWithNoSpeaker(t *testing.T) {
	svc, _, _ := newTestService(t, true, nil)
	assert.ErrorIs(t, svc.SetColor(context.Background(), 0.5, 0.5), ErrNotConnected)
}
