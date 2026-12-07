package app

import (
	"fmt"
	"os"
	"path/filepath"
	"sync/atomic"
	"time"

	"github.com/andrewshaodev/nanit-web/pkg/baby"
	"github.com/andrewshaodev/nanit-web/pkg/camera"
	"github.com/andrewshaodev/nanit-web/pkg/client"
	"github.com/andrewshaodev/nanit-web/pkg/frigate"
	"github.com/andrewshaodev/nanit-web/pkg/history"
	"github.com/andrewshaodev/nanit-web/pkg/mqtt"
	"github.com/andrewshaodev/nanit-web/pkg/oidcauth"
	"github.com/andrewshaodev/nanit-web/pkg/relay"
	"github.com/andrewshaodev/nanit-web/pkg/rtmpserver"
	"github.com/andrewshaodev/nanit-web/pkg/rtspserver"
	"github.com/andrewshaodev/nanit-web/pkg/session"
	"github.com/andrewshaodev/nanit-web/pkg/snapshot"
	"github.com/andrewshaodev/nanit-web/pkg/soundschedule"
	"github.com/andrewshaodev/nanit-web/pkg/speaker"
	"github.com/andrewshaodev/nanit-web/pkg/streamauth"
	"github.com/andrewshaodev/nanit-web/pkg/streaming"
	"github.com/andrewshaodev/nanit-web/pkg/streamsource"
	"github.com/andrewshaodev/nanit-web/pkg/talk"
	"github.com/andrewshaodev/nanit-web/pkg/utils"
	"github.com/andrewshaodev/nanit-web/pkg/webauth"
	"github.com/rs/zerolog/log"
)

// App - application container
type App struct {
	Opts             Opts
	SessionStore     *session.Store
	BabyStateManager *baby.StateManager
	RestClient       *client.NanitClient
	MQTTConnection   *mqtt.Connection
	HLSManager       *streaming.HLSManager
	// Relay - each camera's live stream, for every output
	Relay *relay.Hub
	// Talk - talking through the cameras' speakers
	Talk *talk.Service
	// Snapshots - still pictures from the cameras' streams
	Snapshots *snapshot.Service
	// SoundSchedules - sounds played between set times of day
	SoundSchedules *soundschedule.Store
	// StreamAuth - the optional password on the RTSP and RTMP outputs
	StreamAuth *streamauth.Store
	// StreamSource - where a viewer takes its video from; nil on the stream
	// server
	StreamSource   *streamsource.Store
	HistoryTracker *history.Tracker
	// SSO - signing in to the dashboard through an OpenID Connect provider
	SSO *oidcauth.SSO
	// Frigate - crying spells from Frigate; nil without it
	Frigate *frigate.Service
	// Speaker - the Nanit Sound + Light that dials into the bridge; nil when
	// NANIT_SPEAKER_ADDR isn't set
	Speaker     *speaker.Service
	WebAuth     *webauth.WebAuth
	Cameras     *camera.Registry
	mainContext utils.GracefulContext // Store main application context

	// Set once RTMP and MQTT have been started. Signing in again used to
	// start them, and every camera, a second time.
	servicesStarted atomic.Bool

	// fail stops the app with an error (set by Run)
	fail func(error)

	// State changes waiting to be written to the history database
	historyQueue chan historyUpdate

	startedAt time.Time
}

// NewApp - constructor
func NewApp(opts Opts) (*App, error) {
	if opts.WebDir == "" {
		opts.WebDir = "web"
	}
	sessionStore, err := session.InitSessionStore(opts.SessionFile)
	if err != nil {
		return nil, fmt.Errorf("failed to initialize session store: %w", err)
	}

	instance := &App{
		startedAt:        time.Now(),
		Opts:             opts,
		BabyStateManager: baby.NewStateManager(),
		SessionStore:     sessionStore,
		RestClient: &client.NanitClient{
			Email:        opts.NanitCredentials.Email,
			Password:     opts.NanitCredentials.Password,
			RefreshToken: opts.NanitCredentials.RefreshToken,
			SessionStore: sessionStore,
		},
		HLSManager: streaming.NewHLSManager(opts.DataDirectories.BaseDir + "/hls"),
		WebAuth:    webauth.NewWebAuth(opts.WebAuth.PasswordFile),
		SSO:        oidcauth.Open(filepath.Join(opts.DataDirectories.BaseDir, "sso.json")),
		StreamAuth: streamauth.Open(filepath.Join(opts.DataDirectories.BaseDir, "stream_auth.json")),
	}
	// A viewer's stream server, set in the dashboard
	if !opts.StreamServer {
		instance.StreamSource = streamsource.Open(filepath.Join(opts.DataDirectories.BaseDir, "stream_source.json"))
	}

	instance.Relay = relay.NewHub(instance.BabyStateManager)
	instance.Talk = talk.New()
	instance.Snapshots = snapshot.New(instance.Relay)
	instance.SoundSchedules = soundschedule.Open(filepath.Join(opts.DataDirectories.BaseDir, "sound_schedules.json"))

	if opts.MQTT != nil {
		instance.MQTTConnection = mqtt.NewConnection(*opts.MQTT)
	}

	// The speaker's serial and token are set in the dashboard and kept in the
	// data folder, with the certificate it is served under
	if opts.Speaker != nil {
		base := opts.DataDirectories.BaseDir
		instance.Speaker = speaker.New(speaker.OpenStore(filepath.Join(base, "speaker.json")), speaker.Options{
			ListenAddr: opts.Speaker.ListenAddr,
			CertFile:   filepath.Join(base, "speaker.crt"),
			KeyFile:    filepath.Join(base, "speaker.key"),
			MaxVolume:  opts.Speaker.MaxVolume,
			Trace:      opts.Speaker.Trace,
		})
	}

	cameraOpts := camera.Options{StreamServer: opts.StreamServer, EventPolling: camera.EventPollingOptions{
		Enabled:        opts.EventPolling.Enabled,
		Interval:       opts.EventPolling.PollingInterval,
		MessageTimeout: opts.EventPolling.MessageTimeout,
	}}
	if opts.RTMP != nil {
		cameraOpts.RTMP = &camera.RTMPOptions{
			PublicAddr:  opts.RTMP.PublicAddr,
			ListenAddr:  opts.RTMP.ListenAddr,
			InternalKey: instance.StreamAuth.InternalKey(),
			AutoStart:   opts.RTMP.AutoStart,
		}
	}
	instance.Cameras = camera.NewRegistry(cameraOpts, camera.Deps{
		State:  instance.BabyStateManager,
		Nanit:  instance.RestClient,
		HLS:    instance.HLSManager,
		MQTT:   instance.MQTTConnection,
		Relay:  instance.Relay,
		Source: instance.StreamSource,
	})

	// Initialize historical data tracker
	if historyTracker, err := history.NewTracker(opts.DataDirectories.HistoryDir, opts.History.Enabled); err != nil {
		log.Error().Err(err).Msg("Failed to initialize historical data tracker")
		// Continue without historical tracking
		instance.HistoryTracker = &history.Tracker{}
	} else {
		instance.HistoryTracker = historyTracker
	}

	// Recordings older versions downloaded; they now play straight from Frigate
	_ = os.RemoveAll(filepath.Join(opts.DataDirectories.BaseDir, "cry_clips"))

	// Spells are kept in the history database, and arrive over MQTT
	if opts.Frigate != nil {
		if !instance.HistoryTracker.IsEnabled() {
			log.Warn().Msg("NANIT_FRIGATE_URL is set, but crying spells need history tracking on (NANIT_HISTORY_ENABLED)")
		} else if service, err := frigate.New(*opts.Frigate, instance.HistoryTracker); err != nil {
			log.Error().Err(err).Msg("Not recording crying spells")
		} else {
			instance.Frigate = service
			if instance.MQTTConnection != nil {
				instance.MQTTConnection.Listen(instance.Frigate.ReviewsTopic(), instance.Frigate.HandleReview)
			} else {
				log.Warn().Msg("Without MQTT, crying spells only show up when Frigate is checked, every few minutes")
			}
			log.Info().Interface("cameras", opts.Frigate.Cameras).Msg("Recording crying spells from Frigate")
		}
	}

	return instance, nil
}

// Run - application main loop. It returns once ctx is cancelled and
// everything it started has shut down.
func (app *App) Run(ctx utils.GracefulContext) {
	// Failing the root context stops the whole app, and main then exits
	app.fail = ctx.Fail

	// Everything but the final cleanup runs under services, so shutdown can
	// wait for all of it before closing the history database
	services := ctx.RunAsChild(func(servicesCtx utils.GracefulContext) {
		// Signing in from the dashboard starts the cameras under this too
		app.mainContext = servicesCtx

		app.setupHistoryTracking(servicesCtx)

		if app.Frigate != nil {
			servicesCtx.RunAsChild(app.Frigate.Run)
		}

		servicesCtx.RunAsChild(app.serveHTTP)

		// Independent of signing in to Nanit: the speaker doesn't use that
		// account. A failure (the port is taken) is shown in the dashboard and
		// logged, and doesn't stop the cameras.
		if app.Speaker != nil {
			servicesCtx.RunAsChild(func(ctx utils.GracefulContext) {
				if err := app.Speaker.Serve(ctx); err != nil {
					log.Error().Err(err).Str("addr", app.Opts.Speaker.ListenAddr).
						Msg("The speaker server isn't running, so no Sound + Light can connect")
				}
			})
		}

		if app.hasSavedSession() {
			app.startServices(servicesCtx, app.SessionStore.Babies())
			log.Info().Msg("All services started with authentication")
		} else {
			log.Info().Int("port", app.Opts.HTTPPort).Msg("Waiting for sign-in: open the dashboard to connect a Nanit account")
		}

		<-servicesCtx.Done()
	})

	<-ctx.Done()
	log.Info().Msg("Shutting down application...")

	// Stop ffmpeg first, so it doesn't retry as the RTMP server goes away
	if app.HLSManager != nil {
		app.HLSManager.StopAll()
	}
	// Wait for the cameras to be told to stop streaming, the servers to
	// close and queued history to be written
	services.Wait()
	// The history database used to be closed alongside all that, while the
	// cameras could still be writing to it
	if app.HistoryTracker != nil {
		if err := app.HistoryTracker.Close(); err != nil {
			log.Error().Err(err).Msg("Failed to close history tracker")
		}
	}
	log.Info().Msg("Application cleanup completed")
}

// hasSavedSession reports whether a saved Nanit session still works:
// signed in (renewing the token if needed) and the cameras known
func (app *App) hasSavedSession() bool {
	if app.SessionStore == nil || app.SessionStore.RefreshToken() == "" {
		log.Info().Msg("No saved Nanit session")
		return false
	}
	if err := app.RestClient.MaybeAuthorize(false); err != nil {
		log.Error().Err(err).Msg("Saved Nanit session no longer works")
		return false
	}
	// Asked for again at every start: the saved list used to be kept for
	// good, so a camera added to the account later never showed up
	if _, err := app.RestClient.FetchBabies(); err != nil {
		if _, err := app.RestClient.EnsureBabies(); err != nil {
			log.Error().Err(err).Msg("Failed to fetch babies")
			return false
		}
		log.Warn().Err(err).Msg("Couldn't refresh the camera list from Nanit, using the saved one")
	}
	return true
}

// StartMonitoringServices - start all monitoring services after authentication
func (app *App) StartMonitoringServices() {
	// Use the main application context stored during Run()
	ctx := app.mainContext
	if ctx == nil {
		log.Error().Msg("Cannot start monitoring services: main context not available")
		return
	}
	log.Info().Msg("Starting monitoring services after authentication...")

	// Sign-in has just stored fresh tokens; renew only if they're somehow stale
	if err := app.RestClient.MaybeAuthorize(false); err != nil {
		log.Error().Err(err).Msg("Failed to refresh authorization")
		return
	}
	if _, err := app.RestClient.EnsureBabies(); err != nil {
		log.Error().Err(err).Msg("Failed to ensure babies after authorization")
		return
	}

	babies := app.SessionStore.Babies()
	if len(babies) == 0 {
		log.Warn().Msg("No babies found after authentication")
		return
	}

	log.Info().Int("babies_count", len(babies)).Msg("Found babies, starting services")
	app.startServices(ctx, babies)
	log.Info().Msg("All monitoring services started successfully")
}

// startServices starts the RTMP server and MQTT, the first time, and a
// camera for each baby that doesn't have one running
func (app *App) startServices(ctx utils.GracefulContext, babies []baby.Baby) {
	if app.servicesStarted.CompareAndSwap(false, true) {
		app.startSharedServices(ctx)
	}
	app.Cameras.Sync(ctx, babies)
}

// startSharedServices - the RTMP server and MQTT, which all cameras share
func (app *App) startSharedServices(ctx utils.GracefulContext) {
	if app.Opts.RTMP != nil {
		ctx.RunAsChild(func(childCtx utils.GracefulContext) {
			// Logged rather than stopping the app: in a container that would
			// restart it, reconnecting to Nanit, in a loop
			if err := rtmpserver.Serve(childCtx, app.Opts.RTMP.ListenAddr, app.Relay, app.StreamAuth, app.Talk.Hub); err != nil {
				log.Error().Err(err).Msg("RTMP server failed; video is unavailable")
			}
		})
	}

	if app.Opts.RTSP != nil {
		ctx.RunAsChild(func(childCtx utils.GracefulContext) {
			if err := rtspserver.Serve(childCtx, app.Opts.RTSP.ListenAddr, app.Relay, app.StreamAuth); err != nil {
				log.Error().Err(err).Msg("RTSP server failed; RTSP players can't connect")
			}
		})
	}

	if app.MQTTConnection != nil {
		ctx.RunAsChild(func(childCtx utils.GracefulContext) {
			app.MQTTConnection.Run(app.BabyStateManager, childCtx)
		})
	}

	// Only the stream server runs the sound schedules, so two bridges
	// don't both send them
	if app.Opts.StreamServer {
		runner := &soundschedule.Runner{Store: app.SoundSchedules, Camera: func(babyUID string) (soundschedule.Player, bool) {
			cam, ok := app.Cameras.Get(babyUID)
			return cam, ok
		}}
		ctx.RunAsChild(runner.Run)
	}

	ctx.RunAsChild(func(childCtx utils.GracefulContext) {
		app.refreshBabies(ctx, childCtx)
	})
}

// babiesRefreshInterval - how often the account's cameras are listed again,
// so one added or removed in the Nanit app is picked up
const babiesRefreshInterval = 6 * time.Hour

// refreshBabies lists the account's cameras every so often, starting and
// stopping cameras to match, until loopCtx ends. Cameras run under ctx.
func (app *App) refreshBabies(ctx, loopCtx utils.GracefulContext) {
	ticker := time.NewTicker(babiesRefreshInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ticker.C:
		case <-loopCtx.Done():
			return
		}
		babies, err := app.RestClient.FetchBabies()
		if err != nil {
			log.Warn().Err(err).Msg("Couldn't refresh the camera list from Nanit")
			continue
		}
		// An empty list is more likely a hiccup than every camera removed,
		// and would stop them all
		if len(babies) == 0 {
			log.Warn().Msg("Nanit listed no cameras; keeping the current ones")
			continue
		}
		app.Cameras.Sync(ctx, babies)
	}
}

// setupHistoryTracking configures historical data tracking for state changes
// historyUpdate - a state change to record
type historyUpdate struct {
	babyUID string
	state   baby.State
}

// historyQueueSize - how many state changes can wait to be written. Updates
// come a few a second at most, so a full queue means the database is stuck.
const historyQueueSize = 256

func (app *App) setupHistoryTracking(ctx utils.GracefulContext) {
	if !app.HistoryTracker.IsEnabled() {
		log.Debug().Msg("Historical tracking disabled")
		return
	}

	// Each state change used to be written from a goroutine of its own, so
	// writes piled up against SQLite's single writer. They're queued now,
	// for one writer.
	app.historyQueue = make(chan historyUpdate, historyQueueSize)
	app.BabyStateManager.SetHistoryCallback(func(babyUID string, state baby.State) {
		select {
		case app.historyQueue <- historyUpdate{babyUID, state}:
		default:
			log.Warn().Str("baby_uid", babyUID).Msg("History queue full, dropping an update")
		}
	})
	ctx.RunAsChild(app.writeHistory)

	log.Info().Msg("Historical data tracking enabled")

	// Set up periodic cleanup if enabled
	if app.Opts.History.CleanupEnabled {
		app.setupHistoryCleanup(ctx)
	}
}

// writeHistory records queued state changes until ctx ends, then writes
// what's still queued. Run closes the database only after this returns.
func (app *App) writeHistory(ctx utils.GracefulContext) {
	for {
		select {
		case update := <-app.historyQueue:
			app.recordHistory(update)
		case <-ctx.Done():
			for {
				select {
				case update := <-app.historyQueue:
					app.recordHistory(update)
				default:
					return
				}
			}
		}
	}
}

// recordHistory writes one state change to the history database
func (app *App) recordHistory(update historyUpdate) {
	babyUID, state := update.babyUID, update.state

	// Track sensor data (temperature, humidity, night mode)
	if state.TemperatureMilli != nil || state.HumidityMilli != nil || state.IsNight != nil {
		if err := app.HistoryTracker.TrackSensorData(babyUID, state); err != nil {
			log.Error().Err(err).Str("baby_uid", babyUID).Msg("Failed to track sensor data")
		}
	}

	// Track motion events
	if state.MotionTimestamp != nil {
		if err := app.HistoryTracker.TrackEvent(babyUID, "motion", int64(*state.MotionTimestamp)); err != nil {
			log.Error().Err(err).Str("baby_uid", babyUID).Msg("Failed to track motion event")
		}
	}

	// Track sound events
	if state.SoundTimestamp != nil {
		if err := app.HistoryTracker.TrackEvent(babyUID, "sound", int64(*state.SoundTimestamp)); err != nil {
			log.Error().Err(err).Str("baby_uid", babyUID).Msg("Failed to track sound event")
		}
	}

	// Track night light state changes
	if state.NightLight != nil {
		if err := app.HistoryTracker.TrackStateChange(babyUID, "night_light", *state.NightLight); err != nil {
			log.Error().Err(err).Str("baby_uid", babyUID).Msg("Failed to track night light state change")
		}
	}

	// Track standby state changes
	if state.Standby != nil {
		if err := app.HistoryTracker.TrackStateChange(babyUID, "standby", *state.Standby); err != nil {
			log.Error().Err(err).Str("baby_uid", babyUID).Msg("Failed to track standby state change")
		}
	}
}

// setupHistoryCleanup starts a background routine for cleaning up old historical data
func (app *App) setupHistoryCleanup(ctx utils.GracefulContext) {
	if !app.HistoryTracker.IsEnabled() {
		return
	}

	ctx.RunAsChild(func(childCtx utils.GracefulContext) {
		ticker := time.NewTicker(24 * time.Hour) // Run cleanup daily
		defer ticker.Stop()

		log.Info().Int("retention_days", app.Opts.History.RetentionDays).
			Msg("Starting historical data cleanup routine")

		for {
			select {
			case <-ticker.C:
				if err := app.HistoryTracker.Cleanup(app.Opts.History.RetentionDays); err != nil {
					log.Error().Err(err).Msg("Failed to cleanup historical data")
				}

			case <-childCtx.Done():
				log.Info().Msg("Historical data cleanup routine stopped")
				return
			}
		}
	})
}
