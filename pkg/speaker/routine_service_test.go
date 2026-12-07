package speaker

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestSaveAndDeleteRoutines(t *testing.T) {
	svc, ts, _ := newTestService(t, true, nil)
	f := connectFake(t, ts, fakeOpts{})
	waitFor(t, "state read", ready(svc))
	ctx := context.Background()

	// Created: the speaker gives it an id, and the answer lists it
	require.NoError(t, svc.SaveRoutine(ctx, Routine{
		Name: "Bedtime", Enabled: true, Light: LightOff, Brightness: 0.5,
		Sound: "Rain", Volume: 0.25, StartHour: 19, StartMinute: 30,
		Days: [7]bool{true, true, true, true, true, true, true},
	}))
	routines := svc.Status().State.Routines
	require.Len(t, routines, 1)
	require.NotNil(t, routines[0].ID)
	id := *routines[0].ID
	assert.Equal(t, "Bedtime", routines[0].Name)
	assert.Equal(t, 19, routines[0].StartHour)

	// Replaced with its id: the on/off switch, as the app does it
	edited := routines[0]
	edited.Enabled = false
	require.NoError(t, svc.SaveRoutine(ctx, edited))
	routines = svc.Status().State.Routines
	require.Len(t, routines, 1, "the same routine, not a new one")
	assert.False(t, routines[0].Enabled)
	assert.Equal(t, id, *routines[0].ID)

	// A second one, then the first is deleted
	require.NoError(t, svc.SaveRoutine(ctx, Routine{Name: "Quiet", Light: LightDefault, Brightness: 0.5, StartHour: 7}))
	require.Len(t, svc.Status().State.Routines, 2)
	require.NoError(t, svc.DeleteRoutine(ctx, id))
	routines = svc.Status().State.Routines
	require.Len(t, routines, 1)
	assert.Equal(t, "Quiet", routines[0].Name)

	// Refused before anything is sent: a sound the speaker lacks, too loud,
	// a bad routine
	f.drainFrames()
	assert.True(t, errors.Is(svc.SaveRoutine(ctx, Routine{Name: "X", Light: LightOff, Sound: "Thunder", Volume: 0.2}), ErrUnknownSound))
	assert.True(t, errors.Is(svc.SaveRoutine(ctx, Routine{Name: "X", Light: LightOff, Sound: "Rain", Volume: 0.9}), ErrOverLimit))
	assert.Error(t, svc.SaveRoutine(ctx, Routine{Name: ""}))
	time.Sleep(100 * time.Millisecond)
	assert.Zero(t, f.drainFrames())
}

func TestRoutinesWithNoSpeaker(t *testing.T) {
	svc, _, _ := newTestService(t, true, nil)
	assert.True(t, errors.Is(svc.SaveRoutine(context.Background(), Routine{Name: "A", Light: LightOff}), ErrNotConnected))
	assert.True(t, errors.Is(svc.DeleteRoutine(context.Background(), 1), ErrNotConnected))
}
