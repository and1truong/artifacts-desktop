package app

import (
	"errors"
	"runtime"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/transfer"

	"devtools/core/appcore"
	"devtools/core/artifactfs"
)

// AppInfo describes the running app to its pages and does for them what only
// the app can: windows, links, the clipboard.
type AppInfo struct {
	deps    *Holder
	windows *Windows
}

// Info is what AppInfo.Get returns. The address of an artifact is not here:
// each has its own origin, which ArtifactURL gives.
type Info struct {
	// ItemsDir is the folder holding one subfolder per artifact.
	ItemsDir string `json:"itemsDir"`
	// Platform is the operating system, as Go names it: darwin, windows or
	// linux.
	Platform string `json:"platform"`
	Version  string `json:"version"`
}

// NewAppInfo returns the service.
func NewAppInfo(deps *Holder, windows *Windows) *AppInfo {
	return &AppInfo{deps: deps, windows: windows}
}

// Get returns facts about this run of the app.
func (a *AppInfo) Get() (Info, error) {
	d, err := a.deps.Get()
	if err != nil {
		return Info{}, err
	}
	return Info{ItemsDir: d.Library.ItemsDir(), Platform: runtime.GOOS, Version: mygo.App.Version()}, nil
}

// ArtifactURL returns the address of the page of an artifact, on the origin of
// its own, which ends with a slash: the files of the artifact are below it.
func (a *AppInfo) ArtifactURL(id string) (string, error) {
	if !artifactfs.ValidID(id) {
		return "", errors.New("bad id")
	}
	d, err := a.deps.Get()
	if err != nil {
		return "", err
	}
	return ArtifactURL(runtime.GOOS, d.Key(), id), nil
}

// HistoryURL returns the address of the preview of version n of an artifact,
// on an origin of its own, where the network is always off. As ArtifactURL, it
// ends with a slash.
func (a *AppInfo) HistoryURL(id string, n int) (string, error) {
	if !artifactfs.ValidID(id) {
		return "", errors.New("bad id")
	}
	if n < 1 {
		return "", errors.New("bad version")
	}
	d, err := a.deps.Get()
	if err != nil {
		return "", err
	}
	return historyURL(runtime.GOOS, d.Key(), id, n), nil
}

// OpenWindow opens another app window at a route of the app.
func (a *AppInfo) OpenWindow(route string) error {
	if _, err := a.deps.Get(); err != nil {
		return err
	}
	return a.windows.Open(route)
}

// OpenExternal opens an http, https or mailto link with the system. The app's
// own pages call it for a link the user follows: only their main frame can
// reach it, so it asks nothing.
func (a *AppInfo) OpenExternal(url string) error {
	if !appcore.ExternalURL(url) {
		return errors.New("only http, https and mailto links can be opened")
	}
	return a.windows.prompts.openExternal(url)
}

// CopyText puts text on the clipboard.
func (a *AppInfo) CopyText(text string) error {
	return mygo.Clipboard.Write(transfer.TextData(text))
}
