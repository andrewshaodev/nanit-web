package app

import (
	"github.com/andrewshaodev/nanit-web/pkg/frigate"
	"github.com/andrewshaodev/nanit-web/pkg/mqtt"
	"time"
)

// Opts - application run options
type Opts struct {
	NanitCredentials NanitCredentials
	SessionFile      string
	DataDirectories  DataDirectories
	HTTPPort         int
	// Version - the commit the binary was built from, when CI stamped it
	Version string
	// WebDir - the built dashboard (index.html and assets/)
	WebDir string
	// AllowedOrigins - addresses (scheme://host[:port]) that may make
	// requests that change something, besides the one the dashboard is
	// reached at; for a reverse proxy that changes the host name
	AllowedOrigins []string
	MQTT           *mqtt.Opts
	RTMP           *RTMPOpts
	RTSP           *RTSPOpts
	// StreamServer - this instance asks the cameras to stream; only one
	// may. Others are viewers, taking the server's stream from the stream
	// server set in the dashboard.
	StreamServer bool
	EventPolling EventPollingOpts
	History      HistoryOpts
	// Frigate - where crying spells come from; nil without Frigate
	Frigate *frigate.Opts
	// Speaker - where a Nanit Sound + Light connects to; nil when the bridge
	// isn't listening for one
	Speaker *SpeakerOpts
	WebAuth WebAuthOpts
}

// SpeakerOpts - the server a Nanit Sound + Light dials into
type SpeakerOpts struct {
	// ListenAddr - host:port to accept the speaker on. It has no default: the
	// speaker dials port 443 on whatever its name resolves to, so this is
	// usually behind something that forwards 443 here.
	ListenAddr string
	// MaxVolume - the loudest volume the dashboard can set, 0 to 1; 0 means
	// the speaker package's default (half)
	MaxVolume float32
	// Trace - log every frame to and from the speaker, to see what it does
	Trace bool
}

// NanitCredentials - user credentials for Nanit account
type NanitCredentials struct {
	Email        string
	Password     string
	RefreshToken string
}

// DataDirectories - dictionary of dir paths
type DataDirectories struct {
	BaseDir    string
	HistoryDir string
}

// RTMPOpts - options for RTMP streaming
// RTSPOpts - the RTSP output, for camera software
type RTSPOpts struct {
	// :Port, or IP:Port, to listen on
	ListenAddr string

	// IP:Port players use, shown in the dashboard; "" when unknown
	PublicAddr string
}

// RTMPOpts - options for RTMP streaming
type RTMPOpts struct {
	// IP:Port of the interface on which we should listen
	ListenAddr string

	// IP:Port under which can Cam reach the RTMP server
	PublicAddr string

	// Automatically start streaming when baby comes online
	AutoStart bool
}

type EventPollingOpts struct {
	Enabled         bool
	PollingInterval time.Duration
	MessageTimeout  time.Duration
}

// HistoryOpts - options for historical data tracking
type HistoryOpts struct {
	Enabled        bool
	RetentionDays  int
	CleanupEnabled bool
}

// WebAuthOpts - options for web interface authentication
type WebAuthOpts struct {
	PasswordFile string
}
