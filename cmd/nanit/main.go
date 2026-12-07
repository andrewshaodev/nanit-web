package main

import (
	"flag"
	"fmt"
	"net"
	"os"
	"os/signal"
	"path/filepath"
	"regexp"
	"strconv"
	"syscall"
	"time"

	"github.com/andrewshaodev/nanit-web/pkg/app"
	"github.com/andrewshaodev/nanit-web/pkg/frigate"
	"github.com/andrewshaodev/nanit-web/pkg/mqtt"
	"github.com/andrewshaodev/nanit-web/pkg/oidcauth"
	"github.com/andrewshaodev/nanit-web/pkg/utils"
	"github.com/andrewshaodev/nanit-web/pkg/webauth"
	"github.com/rs/zerolog/log"
)

func main() {
	// Parse command line arguments
	var resetPassword = flag.Bool("reset-password", false, "Reset web password protection (removes password file)")
	var disableSSO = flag.Bool("disable-sso", false, "Turn off signing in to the dashboard with SSO")
	flag.Parse()

	initLogger()
	logAppVersion()
	utils.LoadDotEnvFile()
	setLogLevel()

	// Handle CLI commands
	if *resetPassword {
		handleResetPassword()
		return
	}
	if *disableSSO {
		handleDisableSSO()
		return
	}

	dirs, err := ensureDataDirectories()
	if err != nil {
		log.Error().Err(err).Msg("Failed to ensure data directories")
		os.Exit(1)
	}

	opts := app.Opts{
		NanitCredentials: app.NanitCredentials{
			Email:        utils.EnvVarStr("NANIT_EMAIL", ""),
			Password:     utils.EnvVarStr("NANIT_PASSWORD", ""),
			RefreshToken: utils.EnvVarStr("NANIT_REFRESH_TOKEN", ""),
		},
		SessionFile:     utils.EnvVarStr("NANIT_SESSION_FILE", filepath.Join(dirs.BaseDir, "session.json")),
		DataDirectories: dirs,
		HTTPPort:        utils.EnvVarInt("NANIT_HTTP_PORT", 8080),
		// The built dashboard. The image has it at /app/web, its working dir.
		WebDir: utils.EnvVarStr("NANIT_WEB_DIR", "web"),
		// Addresses besides its own that may make requests that change
		// something, for a reverse proxy that changes the host name
		AllowedOrigins: utils.EnvVarList("NANIT_ALLOWED_ORIGINS"),
		Version:        GitCommit,
		EventPolling: app.EventPollingOpts{
			// Event message polling disabled by default
			Enabled: utils.EnvVarBool("NANIT_EVENTS_POLLING", false),
			// 30 second default polling interval
			PollingInterval: utils.EnvVarSeconds("NANIT_EVENTS_POLLING_INTERVAL", 30*time.Second),
			// 300 second (5 min) default message timeout (unseen messages are ignored once they are this old)
			MessageTimeout: utils.EnvVarSeconds("NANIT_EVENTS_MESSAGE_TIMEOUT", 300*time.Second),
		},
		History: app.HistoryOpts{
			// Historical tracking enabled by default
			Enabled: utils.EnvVarBool("NANIT_HISTORY_ENABLED", true),
			// Keep data for 30 days by default
			RetentionDays: utils.EnvVarInt("NANIT_HISTORY_RETENTION_DAYS", 30),
			// Auto-cleanup enabled by default
			CleanupEnabled: utils.EnvVarBool("NANIT_HISTORY_CLEANUP_ENABLED", true),
		},
		WebAuth: app.WebAuthOpts{
			PasswordFile: passwordFile(dirs.BaseDir),
		},
	}

	if utils.EnvVarBool("NANIT_RTMP_ENABLED", true) {
		publicAddr := utils.EnvVarReqStr("NANIT_RTMP_ADDR")
		m := regexp.MustCompile("(:[0-9]+)$").FindStringSubmatch(publicAddr)
		if len(m) != 2 {
			log.Error().
				Str("value", publicAddr).
				Msg("Invalid NANIT_RTMP_ADDR format. Expected format: 'hostname:port' (e.g., '192.168.1.100:1935')")
			os.Exit(1)
		}

		opts.RTMP = &app.RTMPOpts{
			ListenAddr: m[1],
			PublicAddr: publicAddr,
			AutoStart:  utils.EnvVarBool("NANIT_RTMP_AUTO_START", true),
		}
	}

	// Only one instance asks the cameras to stream; the others watch it
	opts.StreamServer = utils.EnvVarBool("NANIT_STREAM_SERVER", false)
	if opts.StreamServer {
		log.Info().Msg("Stream server: this instance asks the cameras to stream")
	} else {
		log.Info().Msg("Viewer: video comes from the stream server set in Settings → Streaming")
	}
	if os.Getenv("NANIT_STREAM_FROM") != "" {
		log.Warn().Msg("NANIT_STREAM_FROM is no longer used: set the stream server in the dashboard, under Settings → Streaming")
	}

	if utils.EnvVarBool("NANIT_RTSP_ENABLED", true) {
		listen := utils.EnvVarStr("NANIT_RTSP_ADDR", ":8554")
		opts.RTSP = &app.RTSPOpts{ListenAddr: listen}
		// Players reach it on the host the camera reaches RTMP on
		if opts.RTMP != nil {
			host, _, err1 := net.SplitHostPort(opts.RTMP.PublicAddr)
			_, port, err2 := net.SplitHostPort(listen)
			if err1 == nil && err2 == nil {
				opts.RTSP.PublicAddr = net.JoinHostPort(host, port)
			}
		}
	}

	if utils.EnvVarBool("NANIT_MQTT_ENABLED", false) {
		opts.MQTT = &mqtt.Opts{
			BrokerURL:   utils.EnvVarReqStr("NANIT_MQTT_BROKER_URL"),
			ClientID:    utils.EnvVarStr("NANIT_MQTT_CLIENT_ID", "nanit"),
			Username:    utils.EnvVarStr("NANIT_MQTT_USERNAME", ""),
			Password:    utils.EnvVarStr("NANIT_MQTT_PASSWORD", ""),
			TopicPrefix: utils.EnvVarStr("NANIT_MQTT_PREFIX", "nanit"),
		}
	}

	// A Nanit Sound + Light dials into this, so the bridge can control it
	if addr := utils.EnvVarStr("NANIT_SPEAKER_ADDR", ""); addr != "" {
		if _, _, err := net.SplitHostPort(addr); err != nil {
			log.Error().Str("value", addr).Msg("Invalid NANIT_SPEAKER_ADDR. Expected 'host:port' or ':port' (e.g., ':8443')")
			os.Exit(1)
		}
		maxVolume, err := strconv.ParseFloat(utils.EnvVarStr("NANIT_SPEAKER_MAX_VOLUME", "0"), 32)
		if err != nil || maxVolume < 0 || maxVolume > 1 {
			log.Error().Msg("Invalid NANIT_SPEAKER_MAX_VOLUME. Expected a number from 0 to 1 (default 0.5)")
			os.Exit(1)
		}
		opts.Speaker = &app.SpeakerOpts{
			ListenAddr: addr,
			MaxVolume:  float32(maxVolume),
			// Every frame to and from the speaker, for seeing what it does
			Trace: utils.EnvVarBool("NANIT_SPEAKER_TRACE", false),
		}
	}

	// Crying spells from Frigate's audio detection
	if frigateURL := utils.EnvVarStr("NANIT_FRIGATE_URL", ""); frigateURL != "" {
		cameras, err := frigate.ParseCameras(utils.EnvVarStr("NANIT_FRIGATE_CAMERAS", ""))
		if err != nil {
			log.Error().Err(err).Msg("Invalid NANIT_FRIGATE_CAMERAS. Expected Frigate camera names and baby UIDs, such as 'nursery=bb36bfe3'")
			os.Exit(1)
		}
		opts.Frigate = &frigate.Opts{
			URL:         frigateURL,
			TopicPrefix: utils.EnvVarStr("NANIT_FRIGATE_PREFIX", "frigate"),
			Cameras:     cameras,
		}
	}

	if opts.EventPolling.Enabled {
		log.Info().Msgf("Event polling enabled with an interval of %v", opts.EventPolling.PollingInterval)
	}

	// docker stop sends SIGTERM, then kills the process 10 s later. Only
	// Ctrl-C was handled, so in a container the camera, ffmpeg and SQLite
	// were never shut down cleanly.
	interrupt := make(chan os.Signal, 1)
	signal.Notify(interrupt, os.Interrupt, syscall.SIGTERM)

	instance, err := app.NewApp(opts)
	if err != nil {
		log.Error().Err(err).Msg("Failed to initialize application")
		os.Exit(1)
	}

	runner := utils.RunWithGracefulCancel(instance.Run)

	// The app can also stop itself, if the dashboard's server can't start.
	// main used to keep waiting for a signal after that, doing nothing.
	stopped := make(chan error, 1)
	go func() {
		_, err := runner.Wait()
		stopped <- err
	}()

	select {
	case err := <-stopped:
		log.Error().Err(err).Msg("Stopped")
		os.Exit(1)
	case <-interrupt:
	}
	log.Warn().Msg("Received a stop signal, shutting down")

	waitForCleanup := make(chan struct{}, 1)

	go func() {
		runner.Cancel()
		close(waitForCleanup)
	}()

	select {
	case <-interrupt:
		log.Fatal().Msg("Received another interrupt signal, forcing termination without clean up")
	case <-waitForCleanup:
		log.Info().Msg("Clean exit")
		return
	}
}

// passwordFile is where the dashboard password is kept. It was always
// /data/web_password.json, whatever NANIT_DATA_DIR said.
func passwordFile(dataDir string) string {
	return filepath.Join(dataDir, "web_password.json")
}

// handleDisableSSO turns off signing in with SSO (CLI command), for when a
// provider problem locks everyone out
func handleDisableSSO() {
	sso := oidcauth.Open(ssoFile(utils.EnvVarStr("NANIT_DATA_DIR", "/data")))
	if !sso.Enabled() {
		fmt.Println("Sign-in with SSO is already off.")
		return
	}
	if err := sso.Disable(); err != nil {
		fmt.Printf("Error turning off SSO: %v\n", err)
		os.Exit(1)
	}
	fmt.Println("Sign-in with SSO is off. Its settings are kept, to turn it back on from the dashboard.")
}

func ssoFile(dataDir string) string {
	return filepath.Join(dataDir, "sso.json")
}

// handleResetPassword removes the web password file (CLI command)
func handleResetPassword() {
	webAuth := webauth.NewWebAuth(passwordFile(utils.EnvVarStr("NANIT_DATA_DIR", "/data")))

	if !webAuth.IsPasswordSet() {
		fmt.Println("No password is currently set.")
		return
	}

	err := webAuth.RemovePassword()
	if err != nil {
		fmt.Printf("Error removing password: %v\n", err)
		os.Exit(1)
	}

	fmt.Println("Web password protection has been disabled successfully.")
	fmt.Println("You can now access the web interface without a password.")
}
