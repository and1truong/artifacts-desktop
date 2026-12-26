package library

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"log"
)

// The settings of the app are one JSON value of app_settings. The zero value of
// a field is its default, so a new setting needs no migration.
const settingsName = "settings"

// Settings are what the user can change on the Settings page.
type Settings struct {
	// ViewWidthControl shows the choice of the width of the frame in the viewer.
	ViewWidthControl bool `json:"viewWidthControl"`
}

// SettingsPatch changes the settings it names and leaves the others.
type SettingsPatch struct {
	ViewWidthControl *bool `json:"viewWidthControl,omitempty"`
}

// Settings returns the stored settings, the defaults where none is stored.
func (l *Library) Settings(ctx context.Context) (Settings, error) {
	var stored []byte
	err := l.db.QueryRowContext(ctx, "SELECT value FROM app_settings WHERE name = ?", settingsName).Scan(&stored)
	if errors.Is(err, sql.ErrNoRows) {
		return Settings{}, nil
	}
	if err != nil {
		return Settings{}, err
	}
	var s Settings
	// Settings that cannot be read must not stop the app.
	if err := json.Unmarshal(stored, &s); err != nil {
		log.Printf("library: settings: %v", err)
		return Settings{}, nil
	}
	return s, nil
}

// UpdateSettings applies patch and returns all the settings.
func (l *Library) UpdateSettings(ctx context.Context, patch SettingsPatch) (Settings, error) {
	// Two changes at once must not lose one.
	l.mu.Lock()
	defer l.mu.Unlock()
	s, err := l.Settings(ctx)
	if err != nil {
		return Settings{}, err
	}
	if patch.ViewWidthControl != nil {
		s.ViewWidthControl = *patch.ViewWidthControl
	}
	value, err := json.Marshal(s)
	if err != nil {
		return Settings{}, err
	}
	if _, err := l.db.ExecContext(ctx, `INSERT INTO app_settings (name, value) VALUES (?, ?)
		ON CONFLICT (name) DO UPDATE SET value = excluded.value`, settingsName, value); err != nil {
		return Settings{}, err
	}
	return s, nil
}
