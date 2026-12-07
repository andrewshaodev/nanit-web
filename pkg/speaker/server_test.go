package speaker

import (
	"bytes"
	"context"
	"crypto/tls"
	"errors"
	"math"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gorilla/websocket"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/encoding/protowire"
)

const (
	testSerial  = "L151TEST0001"
	testToken   = "s3cret-token"
	connectPath = "/speakers/" + testSerial + "/connect"
)

var testSounds = []string{"Lullaby", "Rain", "Brown Noise"}

// stateBytes - a State as the speaker sends it
func stateBytes(brightness, volume float32, sound string, sounds []string) []byte {
	var st []byte
	st = append(st, fixed32Field(1, brightness)...)
	st = append(st, fixed32Field(3, volume)...)
	var selected []byte
	selected = protowire.AppendTag(selected, 2, protowire.BytesType)
	selected = protowire.AppendString(selected, sound)
	st = protowire.AppendTag(st, 4, protowire.BytesType)
	st = protowire.AppendBytes(st, selected)
	st = protowire.AppendTag(st, 5, protowire.VarintType)
	st = protowire.AppendVarint(st, 0)
	if len(sounds) > 0 {
		var list []byte
		for _, name := range sounds {
			list = protowire.AppendTag(list, 1, protowire.BytesType)
			list = protowire.AppendString(list, name)
		}
		st = protowire.AppendTag(st, 6, protowire.BytesType)
		st = protowire.AppendBytes(st, list)
	}
	return st
}

// response - Message{2: Response{id, status, text, state}}
func response(id, status int32, text string, state []byte) []byte {
	var res []byte
	res = protowire.AppendTag(res, 1, protowire.VarintType)
	res = protowire.AppendVarint(res, uint64(id))
	res = protowire.AppendTag(res, 2, protowire.VarintType)
	res = protowire.AppendVarint(res, uint64(status))
	if text != "" {
		res = protowire.AppendTag(res, 3, protowire.BytesType)
		res = protowire.AppendString(res, text)
	}
	if state != nil {
		res = protowire.AppendTag(res, 4, protowire.BytesType)
		res = protowire.AppendBytes(res, state)
	}
	var msg []byte
	msg = protowire.AppendTag(msg, 2, protowire.BytesType)
	return protowire.AppendBytes(msg, res)
}

// newTestService - a service answering testSerial, behind a TLS test server
func newTestService(t *testing.T, configured bool, mutate func(*Options)) (*Service, *httptest.Server, *Store) {
	t.Helper()
	store := OpenStore(filepath.Join(t.TempDir(), "speaker.json"))
	if configured {
		require.NoError(t, store.Set(str(testSerial), str(testToken)))
	}
	opts := Options{PollInterval: time.Hour} // the poll on connecting is enough
	if mutate != nil {
		mutate(&opts)
	}
	svc := New(store, opts)
	ts := httptest.NewTLSServer(svc.Handler())
	t.Cleanup(ts.Close)
	return svc, ts, store
}

func dialAs(ts *httptest.Server, path, auth, origin string) (*websocket.Conn, *http.Response, error) {
	d := websocket.Dialer{
		TLSClientConfig:  &tls.Config{InsecureSkipVerify: true}, //nolint:gosec // a test server's own certificate
		HandshakeTimeout: 3 * time.Second,
	}
	h := http.Header{}
	if auth != "" {
		h.Set("Authorization", auth)
	}
	if origin != "" {
		h.Set("Origin", origin)
	}
	return d.Dial("wss"+strings.TrimPrefix(ts.URL, "https")+path, h)
}

// fakeOpts - how a fake speaker misbehaves
type fakeOpts struct {
	silent   bool  // never answers
	failWith int32 // answers everything but a state read with this status
}

// fakeSpeaker - a speaker that answers like the real one did
type fakeSpeaker struct {
	ws     *websocket.Conn
	opts   fakeOpts
	frames chan []byte   // every frame the service sent
	closed chan struct{} // closed when the connection ends

	writeMu sync.Mutex

	mu                 sync.Mutex
	brightness, volume float32
	hue, saturation    float32
	sound              string
	routines           []Routine
}

// colorBlock - the light's color as the speaker reports it in its state:
// field 2, {2: hue, 3: saturation}
func colorBlock(hue, saturation float32) []byte {
	inner := append(fixed32Field(2, hue), fixed32Field(3, saturation)...)
	out := protowire.AppendTag(nil, 2, protowire.BytesType)
	return protowire.AppendBytes(out, inner)
}

func connectFake(t *testing.T, ts *httptest.Server, opts fakeOpts) *fakeSpeaker {
	t.Helper()
	ws, _, err := dialAs(ts, connectPath, "token: "+testToken, "")
	require.NoError(t, err)
	f := &fakeSpeaker{
		ws: ws, opts: opts, frames: make(chan []byte, 64), closed: make(chan struct{}),
		brightness: 0.15, volume: 0.1, sound: "Brown Noise", hue: 0.109, saturation: 0.843,
	}
	t.Cleanup(func() { _ = ws.Close() })
	go f.run()
	return f
}

func (f *fakeSpeaker) send(frame []byte) {
	f.writeMu.Lock()
	defer f.writeMu.Unlock()
	_ = f.ws.WriteMessage(websocket.BinaryMessage, frame)
}

func (f *fakeSpeaker) run() {
	defer close(f.closed)
	for {
		_, frame, err := f.ws.ReadMessage()
		if err != nil {
			return
		}
		select {
		case f.frames <- frame:
		default:
		}
		msg, err := Parse(frame)
		if err != nil || msg.Request == nil || f.opts.silent {
			continue
		}
		req := msg.Request
		isRead := bytes.Equal(frame, ReadState(req.ID))

		f.mu.Lock()
		var reply []byte
		routineState, isRoutine := f.handleRoutine(frame)
		switch {
		case isRoutine && f.opts.failWith == 0:
			reply = response(req.ID, 200, "OK", routineState)
		case f.opts.failWith != 0 && !isRead:
			reply = response(req.ID, f.opts.failWith, "boom", nil)
		case isRead:
			state := append(stateBytes(f.brightness, f.volume, f.sound, testSounds), colorBlock(f.hue, f.saturation)...)
			reply = response(req.ID, 200, "OK", state)
		case req.State != nil:
			if req.State.Volume != nil {
				f.volume = *req.State.Volume
			}
			if req.State.Brightness != nil {
				f.brightness = *req.State.Brightness
			}
			if req.State.Hue != nil {
				f.hue = *req.State.Hue
			}
			if req.State.Saturation != nil {
				f.saturation = *req.State.Saturation
			}
			state := append(stateBytes(f.brightness, f.volume, f.sound, nil), colorBlock(f.hue, f.saturation)...)
			reply = response(req.ID, 200, "OK", state)
		default: // a play command: the speaker says OK and nothing else
			reply = response(req.ID, 200, "OK", nil)
		}
		f.mu.Unlock()
		f.send(reply)
	}
}

// failFrom - from now on, answers everything but a state read with status
func (f *fakeSpeaker) failFrom(status int32) {
	f.mu.Lock()
	f.opts.failWith = status
	f.mu.Unlock()
}

// waitForFrame - the first frame, from those still to come, that match accepts
func (f *fakeSpeaker) waitForFrame(t *testing.T, match func([]byte) bool) []byte {
	t.Helper()
	deadline := time.After(3 * time.Second)
	for {
		select {
		case frame := <-f.frames:
			if match(frame) {
				return frame
			}
		case <-deadline:
			t.Fatal("the speaker never got the frame it should have")
			return nil
		}
	}
}

// drainFrames - throws away what has come in so far, and reports how many
func (f *fakeSpeaker) drainFrames() int {
	n := 0
	for {
		select {
		case <-f.frames:
			n++
		default:
			return n
		}
	}
}

func volumeFrame(v float32) func([]byte) bool {
	return func(frame []byte) bool {
		msg, err := Parse(frame)
		return err == nil && msg.Request != nil && msg.Request.State != nil &&
			msg.Request.State.Volume != nil && math.Abs(float64(*msg.Request.State.Volume-v)) < 1e-4
	}
}

func waitFor(t *testing.T, what string, cond func() bool) {
	t.Helper()
	require.Eventually(t, cond, 3*time.Second, 10*time.Millisecond, what)
}

func ready(svc *Service) func() bool {
	return func() bool {
		st := svc.Status()
		return st.Connected && st.State.Volume != nil && len(st.State.Sounds) > 0
	}
}

func TestRefusesWrongRequests(t *testing.T) {
	svc, ts, _ := newTestService(t, true, nil)
	for name, tc := range map[string]struct {
		path, auth, origin string
		want               int
	}{
		"another speaker's path": {"/speakers/OTHER0000001/connect", "token: " + testToken, "", 404},
		"the root":               {"/", "token: " + testToken, "", 404},
		"no token":               {connectPath, "", "", 401},
		"wrong token":            {connectPath, "token: nope", "", 401},
		"a Bearer token":         {connectPath, "Bearer " + testToken, "", 401},
		"a browser's page":       {connectPath, "token: " + testToken, "https://evil.example", 403},
	} {
		_, resp, err := dialAs(ts, tc.path, tc.auth, tc.origin)
		require.Error(t, err, name)
		require.NotNil(t, resp, name)
		assert.Equal(t, tc.want, resp.StatusCode, name)
	}
	assert.False(t, svc.Status().Connected)
}

func TestAnswersNobodyUntilConfigured(t *testing.T) {
	svc, ts, store := newTestService(t, false, nil)
	assert.False(t, svc.Status().Configured)

	_, resp, err := dialAs(ts, connectPath, "token: "+testToken, "")
	require.Error(t, err)
	assert.Equal(t, 404, resp.StatusCode)

	// An empty token never matches an empty header either
	_, resp, err = dialAs(ts, "/speakers//connect", "token:", "")
	require.Error(t, err)
	assert.Equal(t, 404, resp.StatusCode)

	require.NoError(t, store.Set(str(testSerial), str(testToken)))
	assert.True(t, svc.Status().Configured)
	connectFake(t, ts, fakeOpts{})
	waitFor(t, "connected", func() bool { return svc.Status().Connected })
}

func TestConnectsAndReadsState(t *testing.T) {
	svc, ts, _ := newTestService(t, true, nil)
	connectFake(t, ts, fakeOpts{})
	waitFor(t, "state read", ready(svc))

	st := svc.Status()
	assert.True(t, st.Configured)
	assert.Equal(t, DefaultMaxVolume, st.MaxVolume)
	assert.InDelta(t, 0.1, *st.State.Volume, 1e-4)
	assert.InDelta(t, 0.15, *st.State.Brightness, 1e-4)
	assert.Equal(t, "Brown Noise", st.State.Sound)
	assert.Equal(t, testSounds, st.State.Sounds)
	assert.NotNil(t, st.UpdatedAt)
}

func TestSetVolumeAndItsLimit(t *testing.T) {
	svc, ts, _ := newTestService(t, true, nil)
	f := connectFake(t, ts, fakeOpts{})
	waitFor(t, "state read", ready(svc))
	ctx := context.Background()

	require.NoError(t, svc.SetVolume(ctx, 0.3))
	f.waitForFrame(t, volumeFrame(0.3))
	assert.InDelta(t, 0.3, *svc.Status().State.Volume, 1e-4, "the speaker's reply updates the state")

	// Above the limit, or not a volume at all: refused, and nothing is sent
	f.drainFrames()
	err := svc.SetVolume(ctx, 0.6)
	assert.True(t, errors.Is(err, ErrOverLimit), "got %v", err)
	assert.Error(t, svc.SetVolume(ctx, -0.1))
	assert.Error(t, svc.SetVolume(ctx, 1.5))
	assert.Error(t, svc.SetVolume(ctx, float32(math.NaN())))
	time.Sleep(100 * time.Millisecond)
	assert.Zero(t, f.drainFrames(), "a refused volume never reaches the speaker")
}

func TestConfiguredVolumeLimit(t *testing.T) {
	svc, ts, _ := newTestService(t, true, func(o *Options) { o.MaxVolume = 0.8 })
	connectFake(t, ts, fakeOpts{})
	waitFor(t, "state read", ready(svc))
	assert.NoError(t, svc.SetVolume(context.Background(), 0.8))
	assert.True(t, errors.Is(svc.SetVolume(context.Background(), 0.81), ErrOverLimit))
	assert.Equal(t, float32(0.8), svc.Status().MaxVolume)
}

func TestSetBrightnessAndPower(t *testing.T) {
	svc, ts, _ := newTestService(t, true, nil)
	f := connectFake(t, ts, fakeOpts{})
	waitFor(t, "state read", ready(svc))
	ctx := context.Background()

	require.NoError(t, svc.SetBrightness(ctx, 0.4))
	assert.InDelta(t, 0.4, *svc.Status().State.Brightness, 1e-4)
	assert.Error(t, svc.SetBrightness(ctx, 0))
	assert.Error(t, svc.SetBrightness(ctx, 1.1))

	f.drainFrames()
	require.NoError(t, svc.SetPower(ctx, true))
	f.waitForFrame(t, func(frame []byte) bool {
		msg, err := Parse(frame)
		return err == nil && msg.Request != nil && msg.Request.State != nil &&
			msg.Request.State.PowerOn != nil && *msg.Request.State.PowerOn
	})
}

func TestPlaySound(t *testing.T) {
	svc, ts, _ := newTestService(t, true, nil)
	f := connectFake(t, ts, fakeOpts{})
	waitFor(t, "state read", ready(svc))
	ctx := context.Background()
	f.drainFrames()

	require.NoError(t, svc.PlaySound(ctx, "Rain", 0.25))
	// What the app does to set a sound going, in its order: the volume, the
	// sound, then the follow-up. (A preview, the app's tap on a sound, is
	// only heard for ten seconds.)
	f.waitForFrame(t, func(frame []byte) bool {
		msg, err := Parse(frame)
		return err == nil && msg.Request != nil && msg.Request.State != nil &&
			msg.Request.State.Volume != nil && *msg.Request.State.Volume == 0.25
	})
	f.waitForFrame(t, frameIs(func(id int32) []byte {
		b, err := SelectSound(id, "Rain")
		require.NoError(t, err)
		return b
	}))
	f.waitForFrame(t, frameIs(Commit))

	// Not a sound the speaker has, too loud: refused before anything is sent
	f.drainFrames()
	assert.True(t, errors.Is(svc.PlaySound(ctx, "Thunder", 0.2), ErrUnknownSound))
	assert.True(t, errors.Is(svc.PlaySound(ctx, "Rain", 0.9), ErrOverLimit))
	time.Sleep(100 * time.Millisecond)
	assert.Zero(t, f.drainFrames())
}

func TestNothingToSendTo(t *testing.T) {
	svc, _, _ := newTestService(t, true, nil)
	ctx := context.Background()
	assert.False(t, svc.Status().Connected)
	assert.True(t, errors.Is(svc.SetVolume(ctx, 0.2), ErrNotConnected))
	assert.True(t, errors.Is(svc.SetPower(ctx, true), ErrNotConnected))
	assert.True(t, errors.Is(svc.Refresh(ctx), ErrNotConnected))
}

func TestAnErrorFromTheSpeaker(t *testing.T) {
	svc, ts, _ := newTestService(t, true, nil)
	connectFake(t, ts, fakeOpts{failWith: 500})
	waitFor(t, "state read", ready(svc))

	err := svc.SetPower(context.Background(), true)
	var status *StatusError
	require.True(t, errors.As(err, &status), "got %v", err)
	assert.Equal(t, int32(500), status.Status)
	assert.Equal(t, "boom", status.Message)
	on := svc.Status().State.PowerOn
	require.NotNil(t, on, "the first state read reported the light")
	assert.False(t, *on, "a failed command changes nothing we show")
}

func TestASilentSpeakerTimesOut(t *testing.T) {
	svc, ts, _ := newTestService(t, true, func(o *Options) { o.RequestTimeout = 150 * time.Millisecond })
	connectFake(t, ts, fakeOpts{silent: true})
	waitFor(t, "connected", func() bool { return svc.Status().Connected })

	start := time.Now()
	err := svc.Refresh(context.Background())
	require.Error(t, err)
	assert.Contains(t, err.Error(), "didn't answer")
	assert.GreaterOrEqual(t, time.Since(start), 150*time.Millisecond)
	assert.Less(t, time.Since(start), 2*time.Second)

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	assert.True(t, errors.Is(svc.Refresh(ctx), context.DeadlineExceeded), "the caller's own deadline wins")
}

func TestAReconnectingSpeakerReplacesItsOldConnection(t *testing.T) {
	svc, ts, _ := newTestService(t, true, nil)
	first := connectFake(t, ts, fakeOpts{})
	waitFor(t, "first connected", ready(svc))

	second := connectFake(t, ts, fakeOpts{})
	select {
	case <-first.closed:
	case <-time.After(3 * time.Second):
		t.Fatal("the old connection stayed open")
	}
	waitFor(t, "second connected", func() bool { return svc.Status().Connected })

	second.drainFrames()
	require.NoError(t, svc.SetVolume(context.Background(), 0.2))
	second.waitForFrame(t, volumeFrame(0.2))
	assert.True(t, svc.Status().Connected, "the old connection ending must not unseat the new one")
}

func TestChangingTheSettingsDropsTheConnection(t *testing.T) {
	svc, ts, store := newTestService(t, true, nil)
	done := make(chan struct{})
	defer close(done)
	go svc.watchSettings(done)

	f := connectFake(t, ts, fakeOpts{})
	waitFor(t, "connected", func() bool { return svc.Status().Connected })

	require.NoError(t, store.Set(nil, str("a-new-token")))
	select {
	case <-f.closed:
	case <-time.After(3 * time.Second):
		t.Fatal("the connection made under the old token stayed open")
	}
	waitFor(t, "disconnected", func() bool { return !svc.Status().Connected })

	// The old token no longer gets in
	_, resp, err := dialAs(ts, connectPath, "token: "+testToken, "")
	require.Error(t, err)
	assert.Equal(t, 401, resp.StatusCode)
}

// What the speaker sends unprompted is merged, and answered with nothing
func TestSpeakerPushes(t *testing.T) {
	svc, ts, _ := newTestService(t, true, nil)
	f := connectFake(t, ts, fakeOpts{})
	waitFor(t, "state read", ready(svc))

	f.send(SetVolume(77, 0.2)) // a button press: Request{id, 6: state}
	waitFor(t, "push merged", func() bool {
		v := svc.Status().State.Volume
		return v != nil && math.Abs(float64(*v-0.2)) < 1e-4
	})

	f.send(unhex(t, realSpeakerRequest)) // its request on connecting: no state
	f.send([]byte{0xff, 0xff})           // junk
	require.NoError(t, svc.Refresh(context.Background()), "the connection survives both")
	assert.True(t, svc.Status().Connected)
}

// frameIs - matches a frame that is what build makes for the frame's own ID
func frameIs(build func(id int32) []byte) func([]byte) bool {
	return func(frame []byte) bool {
		msg, err := Parse(frame)
		return err == nil && msg.Request != nil && bytes.Equal(frame, build(msg.Request.ID))
	}
}

// handleRoutine - the fake's routines: a create, replace or delete (request
// field 9) changes its list, and the answer is a state carrying the list
func (f *fakeSpeaker) handleRoutine(frame []byte) ([]byte, bool) {
	top, err := parseFields(frame)
	if err != nil {
		return nil, false
	}
	for _, t := range top {
		if t.num != 1 || t.typ != protowire.BytesType {
			continue
		}
		req, err := parseFields(t.b)
		if err != nil {
			return nil, false
		}
		for _, c := range req {
			if c.num != 9 || c.typ != protowire.BytesType {
				continue
			}
			inner, _ := parseFields(c.b)
			for _, op := range inner {
				switch op.num {
				case 1:
					r, err := parseRoutine(op.b)
					if err != nil {
						return nil, false
					}
					if r.ID == nil {
						next := 0
						for _, have := range f.routines {
							if *have.ID >= next {
								next = *have.ID + 1
							}
						}
						r.ID = &next
					}
					replaced := false
					for i := range f.routines {
						if *f.routines[i].ID == *r.ID {
							f.routines[i], replaced = r, true
						}
					}
					if !replaced {
						f.routines = append(f.routines, r)
					}
				case 2:
					which, _ := parseFields(op.b)
					for _, w := range which {
						kept := f.routines[:0]
						for _, have := range f.routines {
							if *have.ID != int(w.u) {
								kept = append(kept, have)
							}
						}
						f.routines = kept
					}
				}
			}
			var list []byte
			for _, r := range f.routines {
				list = protowire.AppendTag(list, 1, protowire.BytesType)
				list = protowire.AppendBytes(list, routineBytes(r))
			}
			st := protowire.AppendTag(nil, 12, protowire.BytesType)
			return protowire.AppendBytes(st, list), true
		}
	}
	return nil, false
}
