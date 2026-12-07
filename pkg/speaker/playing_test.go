package speaker

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func powerOffFrame(frame []byte) bool {
	msg, err := Parse(frame)
	return err == nil && msg.Request != nil && msg.Request.State != nil &&
		msg.Request.State.PowerOn != nil && !*msg.Request.State.PowerOn
}

// What is playing is what the bridge last started and hasn't stopped: the
// speaker doesn't say. Stopping is the app's "No sound".
func TestPlayingFollowsPlayAndStop(t *testing.T) {
	svc, ts, _ := newTestService(t, true, nil)
	f := connectFake(t, ts, fakeOpts{})
	waitFor(t, "state read", ready(svc))
	ctx := context.Background()
	assert.Empty(t, svc.Status().Playing)

	require.NoError(t, svc.PlaySound(ctx, "Rain", 0.25))
	assert.Equal(t, "Rain", svc.Status().Playing)

	f.drainFrames()
	require.NoError(t, svc.Stop(ctx))
	assert.Empty(t, svc.Status().Playing)
	f.waitForFrame(t, frameIs(SelectNoSound)) // the app's "No sound", which leaves the light on
	f.waitForFrame(t, frameIs(Commit))

	// Turning the speaker on doesn't start or stop a sound; turning it off does
	require.NoError(t, svc.PlaySound(ctx, "Lullaby", 0.25))
	require.NoError(t, svc.SetPower(ctx, true))
	assert.Equal(t, "Lullaby", svc.Status().Playing)
	require.NoError(t, svc.SetPower(ctx, false))
	assert.Empty(t, svc.Status().Playing)
}

// A stop that fails leaves it showing what is still playing; a play that
// fails never shows anything
func TestPlayingIsNotChangedByFailures(t *testing.T) {
	svc, ts, _ := newTestService(t, true, nil)
	f := connectFake(t, ts, fakeOpts{})
	waitFor(t, "state read", ready(svc))
	ctx := context.Background()

	require.NoError(t, svc.PlaySound(ctx, "Rain", 0.25))
	f.failFrom(500)
	var status *StatusError
	require.True(t, errors.As(svc.Stop(ctx), &status))
	assert.Equal(t, "Rain", svc.Status().Playing, "the stop didn't go through, so it may still be playing")

	// And a play the speaker refuses, on a speaker that fails every command
	refusing, tsRefusing, _ := newTestService(t, true, nil)
	connectFake(t, tsRefusing, fakeOpts{failWith: 500})
	waitFor(t, "state read", ready(refusing))
	require.Error(t, refusing.PlaySound(ctx, "Rain", 0.25))
	assert.Empty(t, refusing.Status().Playing)
}

func TestPlayingIsClearedWhenTheSpeakerGoesAway(t *testing.T) {
	svc, ts, _ := newTestService(t, true, nil)
	first := connectFake(t, ts, fakeOpts{})
	waitFor(t, "state read", ready(svc))
	require.NoError(t, svc.PlaySound(context.Background(), "Rain", 0.25))
	require.Equal(t, "Rain", svc.Status().Playing)

	// It disconnects: nothing is known to be playing
	require.NoError(t, first.ws.Close())
	waitFor(t, "disconnected", func() bool { return !svc.Status().Connected })
	assert.Empty(t, svc.Status().Playing)

	// And a reconnect doesn't bring it back
	connectFake(t, ts, fakeOpts{})
	waitFor(t, "reconnected", ready(svc))
	assert.Empty(t, svc.Status().Playing)
}

func TestStopWithNoSpeaker(t *testing.T) {
	svc, _, _ := newTestService(t, true, nil)
	assert.True(t, errors.Is(svc.Stop(context.Background()), ErrNotConnected))
}
