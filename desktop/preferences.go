package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"
	"regexp"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/rbenzing/meshbridge/internal/application"
)

// Desktop preferences (docs/ux/07-implementation-plan.md §5.1): appearance, experience level, onboarding state and
// the last location, plus the Go-owned window geometry. The file holds no secrets, radio identities or message
// content; it lives beside the profile database, is bounded, strictly validated and written atomically.
const (
	preferencesFileName = "desktop-preferences.json"
	preferencesVersion  = 1
	maxPreferencesSize  = 16 << 10
	maxLastByRadio      = 32
)

var (
	// The radio session ID rule of internal/radios/hub.go (idPattern).
	radioIDPattern  = regexp.MustCompile(`^[a-zA-Z0-9_-]{1,40}$`)
	pageIDPattern   = regexp.MustCompile(`^[a-z-]{1,32}$`)
	tabIDPattern    = regexp.MustCompile(`^[a-z-]{0,32}$`)
	reasonIDPattern = regexp.MustCompile(`^[a-z0-9-]{0,32}$`)
)

type onboardingRecord struct {
	State  string `json:"state"`
	Reason string `json:"reason"`
	At     string `json:"at"`
}

type pageLocation struct {
	Page string `json:"page"`
	Tab  string `json:"tab"`
}

// rendererPreferences is everything GetPreferences returns and SetPreferences accepts. Empty values mean "the
// default" (theme system, level standard, start page last).
type rendererPreferences struct {
	Version          int                     `json:"version"`
	Theme            string                  `json:"theme,omitempty"`
	ExperienceLevel  string                  `json:"experienceLevel,omitempty"`
	SidebarCollapsed bool                    `json:"sidebarCollapsed,omitempty"`
	Onboarding       *onboardingRecord       `json:"onboarding,omitempty"`
	LastRadio        string                  `json:"lastRadio,omitempty"`
	LastByRadio      map[string]pageLocation `json:"lastByRadio,omitempty"`
	StartPage        string                  `json:"startPage,omitempty"`
}

// windowGeometry is owned by Go: the renderer can neither read nor write it. A width or height of 0 means that no
// normal (restored) size has been recorded yet.
type windowGeometry struct {
	X         int  `json:"x"`
	Y         int  `json:"y"`
	Width     int  `json:"width"`
	Height    int  `json:"height"`
	Maximised bool `json:"maximised"`
}

type storedPreferences struct {
	rendererPreferences
	Window *windowGeometry `json:"window,omitempty"`
}

func oneOf(v string, allowed ...string) bool {
	for _, a := range allowed {
		if v == a {
			return true
		}
	}
	return false
}

func (p *rendererPreferences) validate() error {
	if p.Version != preferencesVersion {
		return fmt.Errorf("preferences version must be %d", preferencesVersion)
	}
	if !oneOf(p.Theme, "", "system", "light", "dark") {
		return errors.New("theme must be system, light or dark")
	}
	if !oneOf(p.ExperienceLevel, "", "standard", "advanced") {
		return errors.New("experienceLevel must be standard or advanced")
	}
	if !oneOf(p.StartPage, "", "last", "overview") {
		return errors.New("startPage must be last or overview")
	}
	if o := p.Onboarding; o != nil {
		if !oneOf(o.State, "completed", "dismissed") {
			return errors.New("onboarding.state must be completed or dismissed")
		}
		if !reasonIDPattern.MatchString(o.Reason) {
			return errors.New("onboarding.reason must be at most 32 lowercase letters, digits or hyphens")
		}
		if _, err := time.Parse(time.RFC3339, o.At); err != nil || len(o.At) > 40 {
			return errors.New("onboarding.at must be an RFC 3339 time")
		}
	}
	if p.LastRadio != "" && !radioIDPattern.MatchString(p.LastRadio) {
		return errors.New("lastRadio must be a radio session ID")
	}
	if len(p.LastByRadio) > maxLastByRadio {
		return fmt.Errorf("lastByRadio holds at most %d radios", maxLastByRadio)
	}
	for radio, l := range p.LastByRadio {
		if !radioIDPattern.MatchString(radio) || !pageIDPattern.MatchString(l.Page) || !tabIDPattern.MatchString(l.Tab) {
			return errors.New("lastByRadio entries must map a radio session ID to a page and tab ID (lowercase letters and hyphens, at most 32)")
		}
	}
	return nil
}

func (g *windowGeometry) validate() error {
	const limit = 1 << 16
	if g.X < -limit || g.X > limit || g.Y < -limit || g.Y > limit || g.Width < 0 || g.Width > limit || g.Height < 0 || g.Height > limit {
		return errors.New("window geometry out of range")
	}
	return nil
}

// hasNormalSize reports whether a restored-window size was recorded (the window minimum is 800×600).
func (g *windowGeometry) hasNormalSize() bool {
	return g != nil && g.Width >= minWindowWidth && g.Height >= minWindowHeight
}

// decodeStrict accepts exactly one JSON object of at most maxPreferencesSize bytes with no unknown keys.
func decodeStrict(data []byte, v any) error {
	if len(data) > maxPreferencesSize {
		return fmt.Errorf("preferences exceed %d bytes", maxPreferencesSize)
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		return fmt.Errorf("invalid preferences: %w", err)
	}
	if _, err := dec.Token(); err != io.EOF {
		return errors.New("invalid preferences: trailing data")
	}
	return nil
}

// parseRendererPreferences validates what the renderer sends. The window geometry is refused explicitly.
func parseRendererPreferences(text string) (rendererPreferences, error) {
	var in struct {
		rendererPreferences
		Window json.RawMessage `json:"window"`
	}
	if err := decodeStrict([]byte(text), &in); err != nil {
		return rendererPreferences{}, err
	}
	if in.Window != nil {
		return rendererPreferences{}, errors.New("window geometry is managed by MeshBridge and cannot be set")
	}
	return in.rendererPreferences, in.rendererPreferences.validate()
}

// preferenceStore serialises every read-modify-write of one preferences file.
type preferenceStore struct {
	mu   sync.Mutex
	path string
}

// preferencesPath places the file beside the profile database: os.UserConfigDir()/MeshBridge by default, or
// next to Desktop.profilePath in isolated runs (application.Paths applies the same rule to every data file).
func preferencesPath(profilePath string) (string, error) {
	_, profiles, err := application.Paths("", profilePath)
	if err != nil {
		return "", err
	}
	return filepath.Join(filepath.Dir(profiles), preferencesFileName), nil
}

// load returns the stored preferences; a missing file yields the zero value (Version 0).
func (s *preferenceStore) load() (storedPreferences, error) {
	var out storedPreferences
	f, err := os.Open(s.path)
	if errors.Is(err, os.ErrNotExist) {
		return out, nil
	}
	if err != nil {
		return out, fmt.Errorf("read preferences: %w", err)
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, maxPreferencesSize+1))
	if err != nil {
		return out, fmt.Errorf("read preferences: %w", err)
	}
	if err = decodeStrict(data, &out); err == nil {
		err = out.rendererPreferences.validate()
	}
	if err == nil && out.Window != nil {
		err = out.Window.validate()
	}
	if err != nil {
		return storedPreferences{}, fmt.Errorf("%s is not valid (%v); defaults are used until preferences are saved again", s.path, err)
	}
	return out, nil
}

// update applies change to the stored preferences and writes the result atomically (temporary file in the same
// directory, then rename). An unreadable or invalid file is replaced rather than blocking every later save.
func (s *preferenceStore) update(change func(*storedPreferences) error) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	current, err := s.load()
	if err != nil {
		log.Print(err)
		current = storedPreferences{}
	}
	if err = change(&current); err != nil {
		return err
	}
	current.Version = preferencesVersion
	data, err := json.MarshalIndent(current, "", "  ")
	if err != nil {
		return err
	}
	if len(data) > maxPreferencesSize {
		return fmt.Errorf("preferences exceed %d bytes", maxPreferencesSize)
	}
	return writeFileAtomic(s.path, data)
}

func (s *preferenceStore) read() (storedPreferences, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.load()
}

func writeFileAtomic(path string, data []byte) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, ".desktop-preferences-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if err = f.Chmod(0o600); err == nil {
		_, err = f.Write(data)
	}
	if err == nil {
		err = f.Sync()
	}
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}

func (d *Desktop) preferenceStore() (*preferenceStore, error) {
	if d.prefs == nil {
		return nil, errors.New("desktop preferences unavailable")
	}
	return d.prefs, nil
}

// GetPreferences returns the renderer-visible preferences as JSON ({} when nothing has been saved yet). The
// window geometry is never included.
func (d *Desktop) GetPreferences() (string, error) {
	store, err := d.preferenceStore()
	if err != nil {
		return "", err
	}
	stored, err := store.read()
	if err != nil {
		return "", err
	}
	if stored.Version == 0 {
		return "{}", nil
	}
	b, err := json.Marshal(stored.rendererPreferences)
	return string(b), err
}

// SetPreferences validates and stores the renderer-visible preferences (replacing them as a whole; the window
// geometry is kept) and applies a changed theme to the native window.
func (d *Desktop) SetPreferences(prefs string) error {
	if !utf8.ValidString(prefs) {
		return errors.New("invalid preferences: not UTF-8")
	}
	next, err := parseRendererPreferences(prefs)
	if err != nil {
		return err
	}
	store, err := d.preferenceStore()
	if err != nil {
		return err
	}
	previous := ""
	if err = store.update(func(s *storedPreferences) error {
		previous = s.Theme
		s.rendererPreferences = next
		return nil
	}); err != nil {
		return err
	}
	if themeOrSystem(previous) != themeOrSystem(next.Theme) {
		if ctx, err := d.window(); err == nil {
			d.win.setTheme(ctx, themeOrSystem(next.Theme))
		}
	}
	return nil
}

func themeOrSystem(theme string) string {
	if theme == "" {
		return "system"
	}
	return theme
}
