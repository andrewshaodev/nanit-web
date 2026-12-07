package main

import (
	"context"
	"encoding/json"
	"errors"
	"mime"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/andrewshaodev/nanit-web/pkg/speaker"
	"github.com/rs/zerolog/log"
)

const actionTimeout = 15 * time.Second

// controlHandler - the control API: what the speaker service can do, as
// JSON over loopback HTTP
func controlHandler(svc *speaker.Service) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /status", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, svc.Status())
	})
	mux.HandleFunc("POST /refresh", func(w http.ResponseWriter, r *http.Request) {
		act(w, r, svc, "refresh", svc.Refresh)
	})
	mux.HandleFunc("POST /volume", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Volume *float32 `json:"volume"`
		}
		if !decode(w, r, &req) || req.Volume == nil {
			missing(w, "volume")
			return
		}
		act(w, r, svc, "volume", func(c context.Context) error { return svc.SetVolume(c, *req.Volume) })
	})
	mux.HandleFunc("POST /brightness", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Brightness *float32 `json:"brightness"`
		}
		if !decode(w, r, &req) || req.Brightness == nil {
			missing(w, "brightness")
			return
		}
		act(w, r, svc, "brightness", func(c context.Context) error { return svc.SetBrightness(c, *req.Brightness) })
	})
	mux.HandleFunc("POST /power", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			On *bool `json:"on"`
		}
		if !decode(w, r, &req) || req.On == nil {
			missing(w, "on")
			return
		}
		act(w, r, svc, "power", func(c context.Context) error { return svc.SetPower(c, *req.On) })
	})
	mux.HandleFunc("POST /play", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Name   string   `json:"name"`
			Volume *float32 `json:"volume"`
		}
		if !decode(w, r, &req) || req.Name == "" || req.Volume == nil {
			missing(w, "name and volume")
			return
		}
		act(w, r, svc, "play "+req.Name, func(c context.Context) error { return svc.PlaySound(c, req.Name, *req.Volume) })
	})
	return guard(mux)
}

// act - runs one action against the speaker and answers with the outcome
// and the speaker's state
func act(w http.ResponseWriter, r *http.Request, svc *speaker.Service, what string, do func(context.Context) error) {
	c, cancel := context.WithTimeout(r.Context(), actionTimeout)
	defer cancel()
	if err := do(c); err != nil {
		code := http.StatusBadGateway
		switch {
		case errors.Is(err, speaker.ErrNotConnected):
			code = http.StatusConflict
		case errors.Is(err, speaker.ErrOverLimit), errors.Is(err, speaker.ErrUnknownSound):
			code = http.StatusBadRequest
		}
		log.Warn().Err(err).Str("action", what).Msg("Refused or failed")
		writeJSON(w, code, map[string]string{"error": err.Error()})
		return
	}
	log.Info().Str("action", what).Msg("Sent")
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "status": svc.Status()})
}

func missing(w http.ResponseWriter, what string) {
	writeJSON(w, http.StatusBadRequest, map[string]string{"error": "send JSON with " + what})
}

func decode(w http.ResponseWriter, r *http.Request, v any) bool {
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<10)).Decode(v); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid JSON"})
		return false
	}
	return true
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

// guard - only loopback host names (a page on another site can't reach this
// through DNS rebinding), and requests that change something must be JSON
// from no site or this one
func guard(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		host := r.Host
		if h, _, err := net.SplitHostPort(r.Host); err == nil {
			host = h
		}
		host = strings.Trim(strings.ToLower(host), "[]")
		if host != "localhost" && host != "127.0.0.1" && host != "::1" {
			http.Error(w, "forbidden host", http.StatusForbidden)
			return
		}
		if r.Method != http.MethodGet {
			if mt, _, err := mime.ParseMediaType(r.Header.Get("Content-Type")); err != nil || mt != "application/json" {
				http.Error(w, "send application/json", http.StatusUnsupportedMediaType)
				return
			}
			if o := r.Header.Get("Origin"); o != "" {
				if u, err := url.Parse(o); err != nil || !strings.EqualFold(u.Host, r.Host) {
					http.Error(w, "cross-origin request refused", http.StatusForbidden)
					return
				}
			}
		}
		next.ServeHTTP(w, r)
	})
}
