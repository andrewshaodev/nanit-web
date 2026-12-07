package speaker

import (
	"context"
	"crypto/tls"
	"encoding/hex"
	"errors"
	"fmt"
	"net"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/andrewshaodev/nanit-web/pkg/utils"
	"github.com/gorilla/websocket"
	"github.com/rs/zerolog/log"
)

const (
	// DefaultMaxVolume - the loudest volume the bridge will set unless it is
	// told otherwise. The speaker goes in a nursery, so the default is half
	// of what it can do.
	DefaultMaxVolume float32 = 0.5

	defaultRequestTimeout = 10 * time.Second
	defaultPollInterval   = time.Minute
	defaultReadTimeout    = 5 * time.Minute
	writeTimeout          = 5 * time.Second
	// maxFrame - the largest frame read; real ones are a few hundred bytes
	maxFrame = 64 << 10
	// firstID - our request ids start here; the speaker numbers its own
	firstID = 9000
)

var (
	// ErrNotConnected - the speaker isn't connected
	ErrNotConnected = errors.New("the speaker isn't connected")
	// ErrInvalid - a request the speaker would reject or misread, so it wasn't sent
	ErrInvalid = errors.New("invalid request")
	// ErrOverLimit - a volume above the configured limit
	ErrOverLimit = errors.New("that is louder than the limit set for this speaker")
	// ErrUnknownSound - a sound the speaker doesn't offer
	ErrUnknownSound = errors.New("the speaker doesn't have a sound with that name")
)

// StatusError - the speaker answered a request with something other than OK
type StatusError struct {
	Status  int32
	Message string
}

func (e *StatusError) Error() string {
	return fmt.Sprintf("the speaker answered %d: %s", e.Status, e.Message)
}

// Options - how the service runs
type Options struct {
	// ListenAddr - where the speaker's connection is accepted (host:port);
	// required, there is no default. The speaker dials port 443 whatever
	// its name resolves to, so this is usually behind something that
	// forwards 443 here.
	ListenAddr string
	// CertFile and KeyFile - the TLS certificate; made if both are missing
	CertFile, KeyFile string
	// MaxVolume - the loudest volume that can be set, 0 to 1; 0 means
	// DefaultMaxVolume
	MaxVolume float32
	// RequestTimeout - how long a request waits for the speaker's answer
	RequestTimeout time.Duration
	// PollInterval - how often the speaker is asked for its state, which
	// also shows a dead connection; ReadTimeout - how long it may go silent
	PollInterval time.Duration
	ReadTimeout  time.Duration
	// Trace - log every frame to and from the speaker (hex, no token), to
	// see what it does
	Trace bool
}

func (o Options) withDefaults() Options {
	if o.MaxVolume <= 0 || o.MaxVolume > MaxVolume {
		o.MaxVolume = DefaultMaxVolume
	}
	if o.RequestTimeout <= 0 {
		o.RequestTimeout = defaultRequestTimeout
	}
	if o.PollInterval <= 0 {
		o.PollInterval = defaultPollInterval
	}
	if o.ReadTimeout <= 0 {
		o.ReadTimeout = defaultReadTimeout
	}
	return o
}

// Status - what the dashboard shows
type Status struct {
	Configured bool `json:"configured"`
	// Serial - the speaker answered, as in its connect path
	Serial    string `json:"serial,omitempty"`
	TokenSet  bool   `json:"token_set"`
	Connected bool   `json:"connected"`
	// Error - why the server can't accept the speaker, such as a port that
	// is already taken; empty when it is listening
	Error string `json:"error,omitempty"`
	// Playing - the sound started from here and not stopped since. The
	// speaker doesn't say whether a sound is playing, so this is what the
	// bridge last did: it is empty after a stop, when the speaker
	// disconnects, and until something is played. A sound that ends by
	// itself, or is stopped with the speaker's buttons, still shows here.
	Playing   string     `json:"playing,omitempty"`
	State     State      `json:"state"`
	UpdatedAt *time.Time `json:"updated_at,omitempty"`
	MaxVolume float32    `json:"max_volume"`
}

// Service - accepts the speaker's connection and controls it. It answers
// only the speaker in its Settings, under the path and token they give.
type Service struct {
	store *Store
	opts  Options

	nextID atomic.Int32

	mu        sync.Mutex
	conn      *conn
	state     State
	updated   time.Time
	listenErr string
	playing   string // see Status.Playing
	gen       uint64 // counts connections, so a reconnect can be told
}

// New - a service that answers the speaker in store
func New(store *Store, opts Options) *Service {
	s := &Service{store: store, opts: opts.withDefaults()}
	s.nextID.Store(firstID)
	return s
}

// conn - the speaker's connection
type conn struct {
	ws     *websocket.Conn
	remote string

	writeMu sync.Mutex

	mu      sync.Mutex
	pending map[int32]chan Response

	// done is closed when the connection has ended
	done chan struct{}
}

func (c *conn) write(frame []byte) error {
	c.writeMu.Lock()
	defer c.writeMu.Unlock()
	_ = c.ws.SetWriteDeadline(time.Now().Add(writeTimeout))
	return c.ws.WriteMessage(websocket.BinaryMessage, frame)
}

func (c *conn) expect(id int32) chan Response {
	ch := make(chan Response, 1)
	c.mu.Lock()
	c.pending[id] = ch
	c.mu.Unlock()
	return ch
}

func (c *conn) forget(id int32) {
	c.mu.Lock()
	delete(c.pending, id)
	c.mu.Unlock()
}

func (c *conn) deliver(res Response) {
	c.mu.Lock()
	ch := c.pending[res.ID]
	c.mu.Unlock()
	if ch != nil {
		select {
		case ch <- res:
		default:
		}
	}
}

var upgrader = websocket.Upgrader{
	ReadBufferSize:  4096,
	WriteBufferSize: 4096,
	// No subprotocols: the speaker offers "chat" and Nanit's cloud never
	// selects it. The default origin check stays: the speaker sends no
	// Origin header, a browser does.
}

// Handler - the speaker's endpoint, /speakers/<serial>/connect
func (s *Service) Handler() http.Handler {
	return http.HandlerFunc(s.handleConnect)
}

func (s *Service) handleConnect(w http.ResponseWriter, r *http.Request) {
	set := s.store.Get()
	// Nothing says why a request is refused until it has the right path
	if !set.Configured() || r.URL.Path != "/speakers/"+set.Serial+"/connect" {
		http.NotFound(w, r)
		return
	}
	if !set.tokenMatches(bearerToken(r.Header.Get("Authorization"))) {
		log.Warn().Str("remote", remoteHost(r)).Msg("Speaker connection refused: wrong or missing token")
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}

	ws, err := upgrader.Upgrade(w, r, nil)
	if err != nil {
		log.Warn().Err(err).Str("remote", remoteHost(r)).Msg("Speaker connection could not be upgraded")
		return
	}
	ws.SetReadLimit(maxFrame)
	c := &conn{ws: ws, remote: remoteHost(r), pending: map[int32]chan Response{}, done: make(chan struct{})}

	s.mu.Lock()
	old := s.conn
	s.conn = c
	s.gen++
	s.playing = "" // whatever was playing on the old connection isn't known to be
	s.mu.Unlock()
	if old != nil {
		_ = old.ws.Close() // a speaker that reconnects replaces its old connection
	}
	log.Info().Str("remote", c.remote).Msg("Speaker connected")

	go s.poll(c)
	s.readLoop(c)

	s.mu.Lock()
	if s.conn == c {
		s.conn = nil
		s.playing = ""
	}
	s.mu.Unlock()
	log.Info().Str("remote", c.remote).Msg("Speaker disconnected")
}

// bearerToken - the token in "token: <token>", the header the speaker sends
// trace - with Options.Trace, logs every frame to or from the speaker as hex
// (cut short), for working out what it does. The token is in a header, never
// in a frame.
func (s *Service) trace(direction, remote string, frame []byte) {
	if !s.opts.Trace {
		return
	}
	shown := frame
	if len(shown) > 1024 {
		shown = shown[:1024]
	}
	log.Info().Str("remote", remote).Int("bytes", len(frame)).Str("hex", hex.EncodeToString(shown)).
		Msgf("Frame %s the speaker", direction)
}

func bearerToken(header string) string {
	header = strings.TrimSpace(header)
	if len(header) < 6 || !strings.EqualFold(header[:6], "token:") {
		return ""
	}
	return strings.TrimSpace(header[6:])
}

func remoteHost(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

func (s *Service) readLoop(c *conn) {
	defer func() {
		_ = c.ws.Close()
		close(c.done)
	}()
	for {
		_ = c.ws.SetReadDeadline(time.Now().Add(s.opts.ReadTimeout))
		typ, data, err := c.ws.ReadMessage()
		if err != nil {
			log.Debug().Err(err).Str("remote", c.remote).Msg("Speaker connection ended")
			return
		}
		if typ != websocket.BinaryMessage {
			continue
		}
		s.trace("from", c.remote, data)
		msg, err := Parse(data)
		if err != nil {
			log.Debug().Err(err).Int("bytes", len(data)).Msg("Ignoring a frame from the speaker that didn't parse")
			continue
		}
		// The speaker's own requests (a button press, sent on connecting) get
		// no answer: that is what has worked so far, and what an answer
		// should hold hasn't been confirmed.
		if msg.Request != nil && msg.Request.State != nil {
			s.merge(*msg.Request.State)
		}
		if msg.Response != nil {
			if msg.Response.State != nil {
				s.merge(*msg.Response.State)
			}
			c.deliver(*msg.Response)
		}
	}
}

// poll - asks for the state when the speaker connects, then now and then,
// which keeps the state fresh and the read deadline from running out
func (s *Service) poll(c *conn) {
	ticker := time.NewTicker(s.opts.PollInterval)
	defer ticker.Stop()
	for {
		ctx, cancel := context.WithTimeout(context.Background(), s.opts.RequestTimeout)
		_, err := s.doOn(ctx, c, func(id int32) ([]byte, error) { return ReadState(id), nil })
		cancel()
		if err != nil {
			log.Debug().Err(err).Msg("Reading the speaker's state failed")
		}
		select {
		case <-c.done:
			return
		case <-ticker.C:
		}
	}
}

func (s *Service) merge(st State) {
	s.mu.Lock()
	s.state.Merge(st)
	s.updated = time.Now()
	s.mu.Unlock()
}

func (s *Service) current() *conn {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.conn
}

// do - sends the request build makes to the connected speaker, and waits for
// its answer
func (s *Service) do(ctx context.Context, build func(id int32) ([]byte, error)) (Response, error) {
	c := s.current()
	if c == nil {
		return Response{}, ErrNotConnected
	}
	return s.doOn(ctx, c, build)
}

func (s *Service) doOn(ctx context.Context, c *conn, build func(id int32) ([]byte, error)) (Response, error) {
	id := s.nextID.Add(1)
	frame, err := build(id)
	if err != nil {
		return Response{}, err
	}
	answer := c.expect(id)
	defer c.forget(id)
	if err := c.write(frame); err != nil {
		return Response{}, fmt.Errorf("sending to the speaker: %w", err)
	}
	s.trace("to", c.remote, frame)

	timer := time.NewTimer(s.opts.RequestTimeout)
	defer timer.Stop()
	select {
	case res := <-answer:
		if res.Status != 200 {
			return res, &StatusError{Status: res.Status, Message: res.Message}
		}
		return res, nil
	case <-c.done:
		return Response{}, ErrNotConnected
	case <-timer.C:
		return Response{}, errors.New("the speaker didn't answer")
	case <-ctx.Done():
		return Response{}, ctx.Err()
	}
}

// Status - whether a speaker is set up and connected, and what it last said
func (s *Service) Status() Status {
	set := s.store.Get()
	s.mu.Lock()
	defer s.mu.Unlock()
	st := Status{
		Configured: set.Configured(),
		Serial:     set.Serial,
		TokenSet:   set.Token != "",
		Connected:  s.conn != nil,
		Error:      s.listenErr,
		Playing:    s.playing,
		State:      s.state,
		MaxVolume:  s.opts.MaxVolume,
	}
	if !s.updated.IsZero() {
		t := s.updated
		st.UpdatedAt = &t
	}
	st.State.Sounds = append([]string(nil), s.state.Sounds...)
	st.State.Routines = append([]Routine(nil), s.state.Routines...)
	return st
}

// Configure - sets the serial and/or token the service answers (nil leaves
// one as it is). A speaker connected under the old ones is dropped.
func (s *Service) Configure(serial, token *string) error { return s.store.Set(serial, token) }

// Forget - clears the settings, so no speaker is answered
func (s *Service) Forget() error { return s.store.Clear() }

func (s *Service) setListenError(err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err == nil {
		s.listenErr = ""
		return
	}
	s.listenErr = err.Error()
}

// Refresh - asks the speaker for its state now
func (s *Service) Refresh(ctx context.Context) error {
	_, err := s.do(ctx, func(id int32) ([]byte, error) { return ReadState(id), nil })
	return err
}

// SetVolume - sets the volume, 0 up to the limit
func (s *Service) SetVolume(ctx context.Context, v float32) error {
	if err := s.checkVolume(v); err != nil {
		return err
	}
	res, err := s.do(ctx, func(id int32) ([]byte, error) { return SetVolume(id, v), nil })
	if err == nil && res.State == nil {
		s.merge(State{Volume: &v})
	}
	return err
}

// SetBrightness - sets the light's brightness, 0.01 to 1
func (s *Service) SetBrightness(ctx context.Context, v float32) error {
	if !(v >= MinBrightness && v <= MaxBrightness) {
		return fmt.Errorf("brightness is %g to %g", MinBrightness, MaxBrightness)
	}
	res, err := s.do(ctx, func(id int32) ([]byte, error) { return SetBrightness(id, v), nil })
	if err == nil && res.State == nil {
		s.merge(State{Brightness: &v})
	}
	return err
}

// SetColor - sets the light's color as a hue and a saturation, each 0 to 1.
// The command is unconfirmed (see the SetColor builder): the speaker's answer
// shows whether it took.
func (s *Service) SetColor(ctx context.Context, hue, saturation float32) error {
	if !(hue >= 0 && hue <= 1) || !(saturation >= 0 && saturation <= 1) {
		return errors.New("hue and saturation are each 0 to 1")
	}
	res, err := s.do(ctx, func(id int32) ([]byte, error) { return SetColor(id, hue, saturation), nil })
	if err != nil {
		return err
	}
	if res.State == nil {
		on := false
		s.merge(State{Hue: &hue, Saturation: &saturation, LightOff: &on})
	}
	s.commit(ctx) // the app follows a color choice with this too
	return nil
}

// DefaultHue and DefaultSaturation - the color the light comes on in when it
// has none to go back to (the page's warm default)
const (
	DefaultHue        float32 = 35.0 / 360
	DefaultSaturation float32 = 0.88
)

// SetLight - the light's own on/off, as the app's "no color" and color picker
// do, leaving the master power and the sound alone. Off is "no color". On
// puts the light's last color back, or the default one if it has none.
func (s *Service) SetLight(ctx context.Context, on bool) error {
	if on {
		st := s.Status().State
		hue, sat := DefaultHue, DefaultSaturation
		if st.Hue != nil && st.Saturation != nil {
			hue, sat = *st.Hue, *st.Saturation
		}
		return s.SetColor(ctx, hue, sat)
	}
	if _, err := s.do(ctx, func(id int32) ([]byte, error) { return SelectNoColor(id), nil }); err != nil {
		return err
	}
	off := true
	s.merge(State{LightOff: &off})
	s.commit(ctx)
	return nil
}

// SetPower - the speaker's master on/off, the app's power button. The light
// and the sound both depend on it: a sound chosen while it is off is accepted
// but not played. Off also stops a sound that is playing.
func (s *Service) SetPower(ctx context.Context, on bool) error {
	res, err := s.do(ctx, func(id int32) ([]byte, error) { return SetPower(id, on), nil })
	if err == nil {
		if res.State == nil {
			s.merge(State{PowerOn: &on})
		}
		if !on {
			s.setPlaying("")
		}
	}
	return err
}

// Stop - stops the sound that is playing, as the app's "No sound" does: the
// light and the master power stay as they are. (SetPower off also stops a
// sound, and puts the light out with it.)
func (s *Service) Stop(ctx context.Context) error {
	if _, err := s.do(ctx, func(id int32) ([]byte, error) { return SelectNoSound(id), nil }); err != nil {
		return err
	}
	s.setPlaying("")
	s.commit(ctx)
	return nil
}

// commit - the follow-up the app sends after a selection. A failure is only
// logged: the selection itself was acknowledged.
func (s *Service) commit(ctx context.Context) {
	if _, err := s.do(ctx, func(id int32) ([]byte, error) { return Commit(id), nil }); err != nil {
		log.Warn().Err(err).Msg("The speaker didn't acknowledge the follow-up to a sound change")
	}
}

// SaveRoutine - creates a routine (no id) or replaces one (with its id) on the
// speaker, which then runs it by itself. The sound has to be one the speaker
// has and its volume within the limit, as for PlaySound. The speaker's answer
// carries its routines, so Status shows the result.
func (s *Service) SaveRoutine(ctx context.Context, r Routine) error {
	if err := r.Validate(); err != nil {
		return fmt.Errorf("%w: %v", ErrInvalid, err)
	}
	if r.Sound != "" {
		if err := s.checkVolume(r.Volume); err != nil {
			return err
		}
		known := false
		for _, have := range s.Status().State.Sounds {
			if have == r.Sound {
				known = true
				break
			}
		}
		if !known {
			return ErrUnknownSound
		}
	}
	_, err := s.do(ctx, func(id int32) ([]byte, error) { return SaveRoutine(id, r) })
	return err
}

// DeleteRoutine - removes the routine with this id from the speaker
func (s *Service) DeleteRoutine(ctx context.Context, routineID int) error {
	_, err := s.do(ctx, func(id int32) ([]byte, error) { return DeleteRoutine(id, routineID) })
	return err
}

// Connection - whether the speaker is connected, and a number that changes
// each time it connects, so a caller can tell a reconnect from the same session
func (s *Service) Connection() (bool, uint64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.conn != nil, s.gen
}

// Playing - the sound this service started and hasn't stopped, or empty
func (s *Service) Playing() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.playing
}

func (s *Service) setPlaying(name string) {
	s.mu.Lock()
	s.playing = name
	s.mu.Unlock()
}

// PlaySound - plays one of the speaker's sounds, at a volume up to the limit,
// until it is stopped or another is chosen
func (s *Service) PlaySound(ctx context.Context, name string, volume float32) error {
	if err := s.checkVolume(volume); err != nil {
		return err
	}
	if len(s.Status().State.Sounds) == 0 {
		if err := s.Refresh(ctx); err != nil {
			return err
		}
	}
	known := false
	for _, have := range s.Status().State.Sounds {
		if have == name {
			known = true
			break
		}
	}
	if !known {
		return ErrUnknownSound
	}
	// A sound chosen while the master power is off is accepted and not played
	if on := s.Status().State.PowerOn; on != nil && !*on {
		if err := s.SetPower(ctx, true); err != nil {
			return err
		}
	}
	// What the app does when a sound is chosen and set: the volume, the
	// sound, then the follow-up. A preview is what plays for ten seconds.
	if _, err := s.do(ctx, func(id int32) ([]byte, error) { return SetVolume(id, volume), nil }); err != nil {
		return err
	}
	s.merge(State{Volume: &volume})
	if _, err := s.do(ctx, func(id int32) ([]byte, error) { return SelectSound(id, name) }); err != nil {
		return err
	}
	s.setPlaying(name)
	s.commit(ctx)
	return nil
}

func (s *Service) checkVolume(v float32) error {
	if !(v >= MinVolume) || v > MaxVolume {
		return fmt.Errorf("volume is %g to %g", MinVolume, MaxVolume)
	}
	if v > s.opts.MaxVolume {
		return fmt.Errorf("%w (%g)", ErrOverLimit, s.opts.MaxVolume)
	}
	return nil
}

// Serve - accepts the speaker's connections until ctx ends. If it can't
// (the port is taken, say) the reason is kept in Status.Error as well as
// returned, so the dashboard can say why no speaker connects.
func (s *Service) Serve(ctx utils.GracefulContext) error {
	s.setListenError(nil)
	err := s.serve(ctx)
	if err != nil && !errors.Is(err, http.ErrServerClosed) {
		s.setListenError(err)
		return err
	}
	return nil
}

func (s *Service) serve(ctx utils.GracefulContext) error {
	if s.opts.ListenAddr == "" {
		return errors.New("the speaker's listen address isn't set")
	}
	if err := EnsureCert(s.opts.CertFile, s.opts.KeyFile); err != nil {
		return fmt.Errorf("speaker certificate: %w", err)
	}
	srv := &http.Server{
		Addr:              s.opts.ListenAddr,
		Handler:           s.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
		// WebSocket upgrades need HTTP/1.1
		TLSNextProto: map[string]func(*http.Server, *tls.Conn, http.Handler){},
		TLSConfig:    &tls.Config{MinVersion: tls.VersionTLS12, NextProtos: []string{"http/1.1"}},
	}

	serveErr := make(chan error, 1)
	go func() {
		log.Info().Str("addr", s.opts.ListenAddr).Msg("Speaker server listening")
		serveErr <- srv.ListenAndServeTLS(s.opts.CertFile, s.opts.KeyFile)
	}()
	go s.watchSettings(ctx.Done())

	select {
	case err := <-serveErr:
		return err
	case <-ctx.Done():
	}
	if c := s.current(); c != nil {
		_ = c.ws.Close()
	}
	shutdown, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	return srv.Shutdown(shutdown)
}

// watchSettings - drops the connection when the settings change, so the
// speaker reconnects under the new ones (or not at all, if they're cleared)
func (s *Service) watchSettings(done <-chan struct{}) {
	for {
		select {
		case <-done:
			return
		case <-s.store.Changed():
			if c := s.current(); c != nil {
				log.Info().Msg("Speaker settings changed, dropping its connection")
				_ = c.ws.Close()
			}
		}
	}
}
