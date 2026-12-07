// Command speakerdev runs the speaker service on its own, to try it against
// a real Nanit Sound + Light before it is part of the bridge. It listens for
// the speaker, and serves a small control API on a loopback address.
//
//	SPEAKER_SERIAL=<serial> SPEAKER_TOKEN=<token> \
//	  go run ./cmd/speakerdev -listen :443 -control 127.0.0.1:18090
//
// The speaker dials port 443 whatever its name resolves to, so for a real
// speaker -listen has to end up on 443. The serial and token come from the
// environment, not flags, so they stay out of the process list and shell
// history. Nothing is changed on the speaker until a control request says so:
//
//	GET  /status
//	POST /refresh
//	POST /volume      {"volume": 0.2}
//	POST /brightness  {"brightness": 0.2}
//	POST /power       {"on": true}
//	POST /play        {"name": "Rain", "volume": 0.2}
//
// Volume is limited to -max-volume (0.5 unless set).
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"github.com/andrewshaodev/nanit-web/pkg/speaker"
	"github.com/andrewshaodev/nanit-web/pkg/utils"
	"github.com/rs/zerolog"
	"github.com/rs/zerolog/log"
)

func main() { os.Exit(run()) }

func run() int {
	listen := flag.String("listen", "", "address the speaker connects to, host:port (required)")
	control := flag.String("control", "", "loopback address for the control API, host:port (required)")
	dataDir := flag.String("data", "", "folder for the certificate and settings (default: a temporary one, removed on exit)")
	maxVolume := flag.Float64("max-volume", 0, "loudest volume the API sets, 0 to 1 (default 0.5)")
	flag.Parse()

	log.Logger = log.Output(zerolog.ConsoleWriter{Out: os.Stderr, TimeFormat: time.RFC822})
	serial, token := os.Getenv("SPEAKER_SERIAL"), os.Getenv("SPEAKER_TOKEN")
	if *listen == "" || *control == "" || serial == "" || token == "" {
		fmt.Fprintln(os.Stderr, "usage: SPEAKER_SERIAL=<serial> SPEAKER_TOKEN=<token> speakerdev -listen host:port -control 127.0.0.1:port")
		return 2
	}
	if !isLoopback(*control) {
		fmt.Fprintln(os.Stderr, "-control must be a loopback address, such as 127.0.0.1:port")
		return 2
	}

	dir := *dataDir
	if dir == "" {
		tmp, err := os.MkdirTemp("", "speakerdev-")
		if err != nil {
			log.Error().Err(err).Msg("Couldn't make a temporary folder")
			return 1
		}
		defer os.RemoveAll(tmp)
		dir = tmp
	}

	store := speaker.OpenStore(filepath.Join(dir, "speaker.json"))
	if err := store.Set(&serial, &token); err != nil {
		log.Error().Err(err).Msg("Invalid speaker settings")
		return 2
	}
	svc := speaker.New(store, speaker.Options{
		ListenAddr: *listen,
		CertFile:   filepath.Join(dir, "speaker.crt"),
		KeyFile:    filepath.Join(dir, "speaker.key"),
		MaxVolume:  float32(*maxVolume),
	})

	runner := utils.RunWithGracefulCancel(func(ctx utils.GracefulContext) {
		if err := svc.Serve(ctx); err != nil {
			log.Error().Err(err).Msg("Speaker server stopped")
			ctx.Fail(err)
		}
	})
	failed := make(chan error, 1)
	go func() {
		_, err := runner.Wait()
		failed <- err
	}()

	api := &http.Server{Addr: *control, Handler: controlHandler(svc), ReadHeaderTimeout: 10 * time.Second}
	go func() {
		log.Info().Str("addr", *control).Msg("Control API listening")
		if err := api.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Error().Err(err).Msg("Control API stopped")
			failed <- err
		}
	}()

	interrupt := make(chan os.Signal, 1)
	signal.Notify(interrupt, os.Interrupt, syscall.SIGTERM)
	code := 0
	select {
	case <-interrupt:
		log.Info().Msg("Stopping")
	case err := <-failed:
		if err != nil {
			code = 1
		}
	}
	runner.Cancel()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = api.Shutdown(ctx)
	return code
}

func isLoopback(addr string) bool {
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		return false
	}
	if host == "localhost" {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}
