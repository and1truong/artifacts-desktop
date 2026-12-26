package app

import (
	"context"

	"devtools/artifacts/internal/library"
)

// AppSettings gives the pages the settings of the app.
type AppSettings struct {
	deps    *Holder
	windows *Windows
}

// NewAppSettings returns the service.
func NewAppSettings(deps *Holder, windows *Windows) *AppSettings {
	return &AppSettings{deps: deps, windows: windows}
}

// Get returns the settings.
func (a *AppSettings) Get(ctx context.Context) (library.Settings, error) {
	d, err := a.deps.Get()
	if err != nil {
		return library.Settings{}, err
	}
	return d.Library.Settings(ctx)
}

// Update changes the settings the patch names and returns all of them.
func (a *AppSettings) Update(ctx context.Context, patch library.SettingsPatch) (library.Settings, error) {
	d, err := a.deps.Get()
	if err != nil {
		return library.Settings{}, err
	}
	settings, err := d.Library.UpdateSettings(ctx, patch)
	if err != nil {
		return library.Settings{}, err
	}
	a.windows.changed(library.Change{Op: opSettings})
	return settings, nil
}
