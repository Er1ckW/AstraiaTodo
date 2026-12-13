package main

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"runtime"

	"astraia-todo/pkg/protocol"

	"github.com/egoist/mygo"
)

// ClientConfig stores local-only client configuration (never synced).
type ClientConfig struct {
	DBPath         string              `json:"db_path"`
	ServerURL      string              `json:"server_url"`
	AuthToken      string              `json:"auth_token"`
	KeyID          string              `json:"key_id"`
	KeyBundle      *protocol.KeyBundle `json:"key_bundle,omitempty"`
	Theme             string              `json:"theme"`                         // "system" | "light" | "dark"
	ShowInspector     *bool               `json:"show_inspector,omitempty"`      // nil defaults to true
	DefaultCalView    string              `json:"default_cal_view,omitempty"`    // "month" | "week" | "day"
	HiddenCalendarIDs []string            `json:"hidden_calendar_ids,omitempty"` // local-only hidden self-created calendar IDs in unified calendar
}

// ShowInspectorDefault reports whether the right inspector should be visible on launch.
// Defaults to false so desktop starts with a clean list view until an entity is selected.
func (c ClientConfig) ShowInspectorDefault() bool {
	return c.ShowInspector != nil && *c.ShowInspector
}

func calViewModeFromString(v string) int {
	switch v {
	case "month":
		return calModeMonth
	case "day":
		return calModeDay
	default:
		return calModeWeek
	}
}

func calViewStringFromMode(mode int) string {
	switch mode {
	case calModeMonth:
		return "month"
	case calModeDay:
		return "day"
	default:
		return "week"
	}
}

// DefaultDataDir returns the default per-user configuration directory for AstraiaTodo.
// On iOS and Android it prefers MyGo's sandboxed PathUserData container.
func DefaultDataDir() string {
	if runtime.GOOS == "ios" || runtime.GOOS == "android" {
		if dir, err := mygo.App.Path(mygo.PathUserData); err == nil && dir != "" {
			return dir
		}
	}
	dir, err := os.UserConfigDir()
	if err == nil && dir != "" {
		return filepath.Join(dir, "AstraiaTodo")
	}
	if fallback, fErr := mygo.App.Path(mygo.PathUserData); fErr == nil && fallback != "" {
		return fallback
	}
	return "."
}

// LoadConfig loads ClientConfig from path, returning sensible defaults if the file does not exist yet.
func LoadConfig(path string) (ClientConfig, error) {
	dir := filepath.Dir(path)
	cfg := ClientConfig{
		DBPath:         filepath.Join(dir, "astraia-client.db"),
		KeyID:          "k_2026_01",
		Theme:          "system",
		DefaultCalView: "week",
	}
	b, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return cfg, nil
	}
	if err != nil {
		return cfg, err
	}
	if err := json.Unmarshal(b, &cfg); err != nil {
		return cfg, err
	}
	if cfg.DBPath == "" {
		cfg.DBPath = filepath.Join(dir, "astraia-client.db")
	}
	if cfg.KeyID == "" {
		cfg.KeyID = "k_2026_01"
	}
	if cfg.Theme == "" {
		cfg.Theme = "system"
	}
	if cfg.DefaultCalView == "" {
		cfg.DefaultCalView = "week"
	}
	return cfg, nil
}

// SaveConfig atomically writes ClientConfig to path with restricted permissions.
func SaveConfig(path string, cfg ClientConfig) error {
	if path == "" {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	b, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, b, 0o600)
}
