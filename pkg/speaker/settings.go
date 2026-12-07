package speaker

import (
	"crypto/sha256"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"os"
	"regexp"
	"strings"
	"sync"

	"github.com/andrewshaodev/nanit-web/pkg/utils"
	"github.com/rs/zerolog/log"
)

// serialRX - a speaker's serial number, as it appears in its connect path
// (/speakers/<serial>/connect)
var serialRX = regexp.MustCompile(`^[A-Za-z0-9]{4,32}$`)

// maxToken - the longest token kept; real ones are far shorter
const maxToken = 4096

// Settings - which speaker the bridge answers, and the token it has to
// present. Both are set in the dashboard; the token is secret.
type Settings struct {
	Serial string `json:"serial"`
	Token  string `json:"token"`
}

// Configured - whether there is a speaker to answer
func (s Settings) Configured() bool { return s.Serial != "" && s.Token != "" }

// Store - the settings, kept in a file in the data folder (readable only by
// its owner)
type Store struct {
	path string

	mu       sync.RWMutex
	settings Settings
	// changed is closed, and replaced, whenever the settings change, so a
	// connection made under the old ones can be dropped
	changed chan struct{}
}

// OpenStore - loads the settings from path. A missing file means none are
// set; an unreadable one is logged and treated the same.
func OpenStore(path string) *Store {
	st := &Store{path: path, changed: make(chan struct{})}
	data, err := os.ReadFile(path)
	if err != nil {
		if !errors.Is(err, os.ErrNotExist) {
			log.Error().Err(err).Str("path", path).Msg("Failed to read the speaker settings")
		}
		return st
	}
	if err := json.Unmarshal(data, &st.settings); err != nil {
		log.Error().Err(err).Str("path", path).Msg("Failed to read the speaker settings")
		st.settings = Settings{}
	}
	return st
}

// Get - the current settings
func (st *Store) Get() Settings {
	st.mu.RLock()
	defer st.mu.RUnlock()
	return st.settings
}

// Changed - a channel closed the next time the settings change
func (st *Store) Changed() <-chan struct{} {
	st.mu.RLock()
	defer st.mu.RUnlock()
	return st.changed
}

// Set - changes the serial and/or the token (nil leaves one as it is). A
// value that fails the checks changes nothing.
func (st *Store) Set(serial, token *string) error {
	if serial != nil {
		if !serialRX.MatchString(strings.TrimSpace(*serial)) {
			return errors.New("the serial number is 4 to 32 letters and digits, as in /speakers/<serial>/connect")
		}
	}
	if token != nil {
		if t := *token; strings.TrimSpace(t) == "" || len(t) > maxToken || t != strings.TrimSpace(t) || strings.ContainsAny(t, "\r\n\x00") {
			return errors.New("the token must be 1 to 4096 characters, without line breaks or spaces around it")
		}
	}

	st.mu.Lock()
	defer st.mu.Unlock()
	next := st.settings
	if serial != nil {
		next.Serial = strings.TrimSpace(*serial)
	}
	if token != nil {
		next.Token = *token
	}
	if next == st.settings {
		return nil
	}
	data, err := json.Marshal(next)
	if err != nil {
		return err
	}
	if err := utils.WriteFileAtomic(st.path, data); err != nil {
		return err
	}
	st.settings = next
	close(st.changed)
	st.changed = make(chan struct{})
	return nil
}

// Clear - forgets the speaker, so no connection is accepted
func (st *Store) Clear() error {
	st.mu.Lock()
	defer st.mu.Unlock()
	if st.settings == (Settings{}) {
		return nil
	}
	if err := os.Remove(st.path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	st.settings = Settings{}
	close(st.changed)
	st.changed = make(chan struct{})
	return nil
}

// tokenMatches - whether got is the configured token, compared in constant
// time. Nothing matches while no token is set.
func (s Settings) tokenMatches(got string) bool {
	if s.Token == "" {
		return false
	}
	a, b := sha256.Sum256([]byte(got)), sha256.Sum256([]byte(s.Token))
	return subtle.ConstantTimeCompare(a[:], b[:]) == 1
}
