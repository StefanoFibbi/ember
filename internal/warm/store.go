// Package warm keeps chosen Claude Code sessions' prompt caches warm by
// pinging a forked copy of each session shortly before its cache expires.
package warm

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/StefanoFibbi/ember/internal/events"
)

// Config holds the warmer's settings, stored in ~/.ember/config.json.
type Config struct {
	// MaxWarm is how long a session is kept warm after you turn warming on.
	MaxWarm Duration `json:"max_warm"`
	// Lead is how long before the cache expires ember pings. The ping's API
	// request must start before expiry, and Claude Code takes a few seconds
	// to start, so this is a margin, not a delay.
	Lead Duration `json:"lead"`
	// MinReadShare is the share of input tokens a ping must read from the
	// cache. Below it, the ping missed (and paid for a rebuild), so the
	// session stops being warmed.
	MinReadShare float64 `json:"min_read_share"`
	// StopOnExit stops warming when the Claude Code process for the session exits.
	StopOnExit bool `json:"stop_on_exit"`
	// KeepWarmAfterQuit keeps warming sessions after you close the ember
	// terminal UI. When false (the default), closing ember stops them all.
	KeepWarmAfterQuit bool `json:"keep_warm_after_quit"`
	// Logo sets how the header's logo is drawn: LogoAnimated, LogoStill
	// or LogoHidden. The flame follows it unless HideFlame is set.
	Logo string `json:"logo"`
	// HideFlame leaves the flame out, keeping the "ember" text.
	HideFlame bool `json:"hide_flame"`
	// Older logo settings. LoadConfig turns them into Logo and HideFlame,
	// and they are dropped on the next save.
	LogoFlame string `json:"logo_flame,omitempty"`
	LogoText  string `json:"logo_text,omitempty"`
	StillLogo bool   `json:"still_logo,omitempty"`
	HideLogo  bool   `json:"hide_logo,omitempty"`
	// HideAfter hides sessions from the list once their last activity is
	// older than this. 0 shows every session ember scans. Sessions being
	// kept warm or waiting on you are never hidden.
	HideAfter Duration `json:"hide_after"`
	// HideEnded hides sessions whose Claude Code process exited. Sessions
	// being kept warm are never hidden.
	HideEnded bool `json:"hide_ended,omitempty"`
	// NoUpdateCheck stops ember from asking GitHub for a newer release
	// when it starts.
	NoUpdateCheck bool `json:"no_update_check,omitempty"`
	// SetupDone is set once you finish the first-run setup in ember.
	SetupDone bool `json:"setup_done"`
	// Claude is the path to the claude binary (found on PATH when empty).
	Claude string `json:"claude,omitempty"`
}

// How the logo is drawn.
const (
	LogoAnimated = "animated"
	LogoStill    = "still"
	LogoHidden   = "hidden"
)

// DefaultConfig is used for any setting missing from config.json.
func DefaultConfig() Config {
	return Config{
		MaxWarm:      Duration(4 * time.Hour),
		Lead:         Duration(10 * time.Second),
		MinReadShare: 0.9,
		StopOnExit:   false,
		HideAfter:    Duration(3 * 24 * time.Hour),
		Logo:         LogoAnimated,
	}
}

func configPath() string { return filepath.Join(events.Dir(), "config.json") }

// LoadConfig reads config.json, filling in defaults. A missing file is fine.
func LoadConfig() (Config, error) {
	c := DefaultConfig()
	raw, err := os.ReadFile(configPath())
	if errors.Is(err, os.ErrNotExist) {
		return c, nil
	}
	if err != nil {
		return c, err
	}
	// Leave the logo empty unless the file sets it, so older logo
	// settings can fill it in below.
	c.Logo = ""
	if err := json.Unmarshal(raw, &c); err != nil {
		return DefaultConfig(), err
	}
	d := DefaultConfig()
	if c.MaxWarm <= 0 {
		c.MaxWarm = d.MaxWarm
	}
	if c.Lead <= 0 {
		c.Lead = d.Lead
	}
	legacy := LogoAnimated
	switch {
	case c.HideLogo:
		legacy = LogoHidden
	case c.StillLogo:
		legacy = LogoStill
	}
	if !validLogo(c.Logo) {
		// From logo_text and logo_flame (each animated/still/hidden), or
		// still_logo and hide_logo before them.
		c.Logo = legacy
		switch {
		case validLogo(c.LogoText) && c.LogoText != LogoHidden:
			c.Logo = c.LogoText
		case validLogo(c.LogoFlame) && c.LogoFlame != LogoHidden && c.LogoText == LogoHidden:
			// Only the flame showed; the closest is the text alone in its mode.
			c.Logo = c.LogoFlame
		case c.LogoText == LogoHidden && c.LogoFlame == LogoHidden:
			c.Logo = LogoHidden
		}
		if c.LogoFlame == LogoHidden {
			c.HideFlame = true
		}
	}
	c.LogoFlame, c.LogoText, c.StillLogo, c.HideLogo = "", "", false, false
	if c.HideAfter < 0 {
		c.HideAfter = d.HideAfter
	}
	if c.MinReadShare <= 0 || c.MinReadShare > 1 {
		c.MinReadShare = d.MinReadShare
	}
	return c, nil
}

func validLogo(v string) bool {
	return v == LogoAnimated || v == LogoStill || v == LogoHidden
}

// SaveConfig writes config.json.
func SaveConfig(c Config) error { return writeJSON(configPath(), c) }

// Entry is one session that should be kept warm.
type Entry struct {
	SessionID string    `json:"session_id"`
	Since     time.Time `json:"since"`
	Until     time.Time `json:"until"` // stop warming after this
	// LastPing is when the last successful ping was sent; the cache TTL
	// restarts from that moment.
	LastPing    time.Time `json:"last_ping,omitempty"`
	LastPingTTL string    `json:"last_ping_ttl,omitempty"`
	Pings       int       `json:"pings"`
	CostUSD     float64   `json:"cost_usd"`
	// Stopped is set when warming ended on its own, with the reason.
	Stopped    time.Time `json:"stopped,omitempty"`
	StopReason string    `json:"stop_reason,omitempty"`
}

// Active reports whether the entry is still being warmed.
func (e Entry) Active() bool { return e.Stopped.IsZero() }

// Store is the warm list, ~/.ember/warm.json. Every method re-reads the file,
// so the UI and the background warmer can both change it.
type Store struct{ mu sync.Mutex }

func storePath() string { return filepath.Join(events.Dir(), "warm.json") }

// Load returns all entries keyed by session id.
func (s *Store) Load() (map[string]Entry, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return load()
}

func load() (map[string]Entry, error) {
	out := map[string]Entry{}
	raw, err := os.ReadFile(storePath())
	if errors.Is(err, os.ErrNotExist) {
		return out, nil
	}
	if err != nil {
		return nil, err
	}
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &out); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// Update applies fn to the entries and saves the result.
func (s *Store) Update(fn func(map[string]Entry)) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	m, err := load()
	if err != nil {
		return err
	}
	fn(m)
	// Forget entries that stopped more than a week ago.
	for id, e := range m {
		if !e.Active() && time.Since(e.Stopped) > 7*24*time.Hour {
			delete(m, id)
		}
	}
	return writeJSON(storePath(), m)
}

// Enable starts warming a session for the given duration.
func (s *Store) Enable(id string, d time.Duration) error {
	return s.Update(func(m map[string]Entry) {
		now := time.Now()
		e := m[id]
		e.SessionID = id
		if !e.Active() || e.Since.IsZero() {
			// Start a new run, but remember ember's last ping: if it is
			// what kept the cache warm, the cache is still warm now, and
			// forgetting it would make the warmer stop straight away.
			e = Entry{SessionID: id, Since: now, LastPing: e.LastPing, LastPingTTL: e.LastPingTTL}
		}
		e.Until = now.Add(d)
		m[id] = e
	})
}

// DisableAll stops warming every session, with the given reason, and
// returns how many were stopped.
func (s *Store) DisableAll(reason string) (int, error) {
	n := 0
	err := s.Update(func(m map[string]Entry) {
		for id, e := range m {
			if e.Active() {
				e.Stopped, e.StopReason = time.Now(), reason
				m[id] = e
				n++
			}
		}
	})
	return n, err
}

// Disable stops warming a session at your request.
func (s *Store) Disable(id string) error {
	return s.Update(func(m map[string]Entry) {
		if e, ok := m[id]; ok && e.Active() {
			e.Stopped, e.StopReason = time.Now(), "turned off"
			m[id] = e
		}
	})
}

func writeJSON(path string, v any) error {
	raw, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// Duration is a time.Duration stored as a string like "4h", "90s" or "3d".
type Duration time.Duration

const day = 24 * time.Hour

// MarshalJSON writes the duration as a string, in days when it is a
// whole number of them.
func (d Duration) MarshalJSON() ([]byte, error) {
	if v := time.Duration(d); v > 0 && v%day == 0 {
		return json.Marshal(fmt.Sprintf("%dd", v/day))
	}
	return json.Marshal(time.Duration(d).String())
}

// UnmarshalJSON accepts "4h30m" style strings, and whole days like "3d".
func (d *Duration) UnmarshalJSON(b []byte) error {
	var s string
	if err := json.Unmarshal(b, &s); err != nil {
		return err
	}
	v, err := ParseDuration(s)
	if err != nil {
		return err
	}
	*d = Duration(v)
	return nil
}

func ParseDuration(s string) (time.Duration, error) {
	if n, ok := strings.CutSuffix(s, "d"); ok {
		days, err := strconv.Atoi(n)
		if err != nil {
			return 0, fmt.Errorf("invalid duration %q", s)
		}
		return time.Duration(days) * day, nil
	}
	return time.ParseDuration(s)
}
