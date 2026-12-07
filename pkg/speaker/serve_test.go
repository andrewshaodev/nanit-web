package speaker

import (
	"crypto/tls"
	"encoding/json"
	"net"
	"net/http"
	"path/filepath"
	"testing"
	"time"

	"github.com/andrewshaodev/nanit-web/pkg/utils"
	"github.com/gorilla/websocket"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// testCtx - a GracefulContext that Serve can run under
type testCtx struct{ done chan struct{} }

func (c testCtx) Done() <-chan struct{}                                       { return c.done }
func (c testCtx) RunAsChild(func(utils.GracefulContext)) utils.GracefulRunner { return nil }
func (c testCtx) Fail(error)                                                  {}

// freeAddr - a loopback address nothing is listening on right now
func freeAddr(t *testing.T) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	defer ln.Close()
	return ln.Addr().String()
}

func serveOptions(t *testing.T, addr string) Options {
	dir := t.TempDir()
	return Options{ListenAddr: addr, CertFile: filepath.Join(dir, "s.crt"), KeyFile: filepath.Join(dir, "s.key")}
}

func TestStatusShowsTheSerialButNeverTheToken(t *testing.T) {
	store := OpenStore(filepath.Join(t.TempDir(), "speaker.json"))
	svc := New(store, Options{})
	assert.False(t, svc.Status().Configured)
	assert.False(t, svc.Status().TokenSet)

	require.NoError(t, svc.Configure(str(testSerial), str(testToken)))
	st := svc.Status()
	assert.True(t, st.Configured)
	assert.True(t, st.TokenSet)
	assert.Equal(t, testSerial, st.Serial)

	out, err := json.Marshal(st)
	require.NoError(t, err)
	assert.NotContains(t, string(out), testToken)

	require.NoError(t, svc.Forget())
	st = svc.Status()
	assert.False(t, st.Configured)
	assert.Empty(t, st.Serial)
}

// If the speaker's port is taken, Serve says so, and so does Status
func TestServeReportsAListenError(t *testing.T) {
	occupied, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	defer occupied.Close()

	svc := New(OpenStore(filepath.Join(t.TempDir(), "speaker.json")), serveOptions(t, occupied.Addr().String()))
	err = svc.Serve(testCtx{done: make(chan struct{})})
	require.Error(t, err)
	assert.Contains(t, svc.Status().Error, "address already in use")
}

func TestServeNeedsAnAddress(t *testing.T) {
	svc := New(OpenStore(filepath.Join(t.TempDir(), "speaker.json")), Options{})
	err := svc.Serve(testCtx{done: make(chan struct{})})
	require.Error(t, err)
	assert.Contains(t, svc.Status().Error, "listen address")
}

// Over real TLS, with the certificate it makes itself: a speaker connects,
// and shutting down ends the connection and returns nil
func TestServeAcceptsASpeakerOverTLS(t *testing.T) {
	addr := freeAddr(t)
	svc := New(OpenStore(filepath.Join(t.TempDir(), "speaker.json")), serveOptions(t, addr))
	require.NoError(t, svc.Configure(str(testSerial), str(testToken)))

	done := make(chan struct{})
	served := make(chan error, 1)
	go func() { served <- svc.Serve(testCtx{done: done}) }()

	d := websocket.Dialer{
		TLSClientConfig:  &tls.Config{InsecureSkipVerify: true}, //nolint:gosec // a self-signed certificate, like the speaker accepts
		HandshakeTimeout: 2 * time.Second,
	}
	var ws *websocket.Conn
	require.Eventually(t, func() bool {
		var err error
		ws, _, err = d.Dial("wss://"+addr+connectPath, http.Header{"Authorization": {"token: " + testToken}})
		return err == nil
	}, 5*time.Second, 50*time.Millisecond, "the server never accepted a connection")
	defer ws.Close()
	waitFor(t, "connected", func() bool { return svc.Status().Connected })
	assert.Empty(t, svc.Status().Error)

	close(done)
	select {
	case err := <-served:
		assert.NoError(t, err, "a clean shutdown is not an error")
	case <-time.After(5 * time.Second):
		t.Fatal("Serve didn't return after shutdown")
	}
	waitFor(t, "disconnected on shutdown", func() bool { return !svc.Status().Connected })
}
