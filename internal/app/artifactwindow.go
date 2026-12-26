package app

// The window of one artifact (docs/plan/04-security.md R5). Its page is the
// artifact itself, the top-level page of a custom scheme, which MyGo would
// trust (M4): PageOptions.Untrusted takes that away, so it calls nothing of the
// app. It goes nowhere but its own artifact; links and downloads are asked
// about as in the app's windows (R3, R11, R13). Its title is the app's, so that
// it cannot pass for another window.

import (
	"context"
	"errors"
	"log"
	"net/url"
	"path/filepath"
	"runtime"
	"slices"
	"strings"

	"github.com/egoist/mygo"

	"devtools/artifacts/internal/library"
	"devtools/core/appcore"
	"devtools/core/artifactfs"
	"devtools/core/artifacts"
	"devtools/core/redact"
)

// AllowArtifactNavigation reports whether the main frame of the window of the
// artifact id may go to rawURL: only to a file of that artifact, on its own
// origin.
func AllowArtifactNavigation(goos string, key artifactfs.OriginKey, id, rawURL string) bool {
	u, err := url.Parse(rawURL)
	if err != nil || u.User != nil || u.Opaque != "" {
		return false
	}
	// MyGo reports the pages of a scheme by its own URL on Windows too.
	origin := u.Scheme + "://" + u.Host
	if origin != ArtifactOrigin("", key, id) && origin != ArtifactOrigin(goos, key, id) {
		return false
	}
	// Path is decoded, so an encoded ".." is one here.
	rest, ok := strings.CutPrefix(u.Path, "/a/"+id+"/")
	return ok && !slices.ContainsFunc(strings.Split(rest, "/"), func(s string) bool { return s == "." || s == ".." })
}

// artifactFileURL is the address of a file of an artifact as artifactFile
// returned it. Every segment is escaped, so a name cannot start a query or a
// fragment.
func artifactFileURL(goos string, key artifactfs.OriginKey, id, file string) string {
	segments := strings.Split(file, "/")
	for i, segment := range segments {
		segments[i] = url.PathEscape(segment)
	}
	return ArtifactURL(goos, key, id) + strings.Join(segments, "/")
}

// guardArtifactNavigation keeps the main frame on the artifact. A link or a
// script that would take it to the web or to a mail address asks about that
// address instead (R13). MyGo does not call this for frames inside the page.
func guardArtifactNavigation(goos string, key artifactfs.OriginKey, id string, parent *mygo.Window, p prompter, g *gate) func(*mygo.NavigateEvent) {
	return func(e *mygo.NavigateEvent) {
		allowed := AllowArtifactNavigation(goos, key, id, e.URL)
		observePolicy("navigate-artifact", e.URL, allowed)
		if allowed {
			return
		}
		e.PreventDefault()
		askLink(parent, p, g, e.URL)
	}
}

// artifactTitle is the title of the window of an artifact, by its stored title
// (R5).
func artifactTitle(stored string) string { return stored + " — Artifact" }

// keepTitle refuses the title the page gives itself (R5).
func keepTitle(e *mygo.TitleEvent) { e.PreventDefault() }

// artifactOptions are those of the window of an artifact. No preload script and
// no origin trusted besides: it is somebody else's page.
func (ws *Windows) artifactOptions(title string) mygo.WindowOptions {
	return mygo.WindowOptions{
		Title:     artifactTitle(title),
		Width:     1100,
		Height:    800,
		MinWidth:  320,
		MinHeight: 240,
		// The session of the app's windows, so that a run with its own data
		// directory keeps the storage of artifacts to itself too.
		Page: mygo.PageOptions{Untrusted: true, Session: ws.session, BackgroundThrottling: e2eThrottling},
	}
}

// artifactPane is an open window of an artifact, as far as keeping it in step
// with the library needs one.
type artifactPane interface {
	SetTitle(title string)
	Destroy()
	IsDestroyed() bool
}

// shownArtifact is one window of an artifact and what it was opened with.
type shownArtifact struct {
	pane      artifactPane
	id, title string
	file      string
	version   int
	network   bool
}

// artifactFile checks a path a page gives for a file of version n of the
// artifact and returns it cleaned (appcore.ArtifactFile).
func artifactFile(lib *library.Library, id string, n int, rel string) (string, error) {
	dir := lib.VersionDir(id, n)
	return appcore.ArtifactFile(filepath.Dir(dir), filepath.Base(dir), rel)
}

// OpenArtifact opens a window of the artifact id, with its stored title, at the
// file relPath names, or else at its page. It is not an app window: Focus
// leaves it alone.
func (ws *Windows) OpenArtifact(ctx context.Context, d *Deps, id string, relPath ...string) error {
	if !artifactfs.ValidID(id) {
		return artifacts.ErrBadID
	}
	if len(relPath) > 1 {
		return artifacts.ErrBadPath
	}
	// Read and listed as one step, so that no change falls between the two and
	// leaves this window behind.
	ws.artifactsMu.Lock()
	defer ws.artifactsMu.Unlock()
	a, err := d.Library.Get(ctx, id)
	if err != nil {
		return err
	}
	file := ""
	if len(relPath) == 1 {
		if file, err = artifactFile(d.Library, id, a.Version, relPath[0]); err != nil {
			return err
		}
	}
	shown, err := ws.showArtifact(d.Key(), a, file)
	if err != nil {
		return err
	}
	ws.shown = slices.DeleteFunc(ws.shown, func(s *shownArtifact) bool { return s.pane.IsDestroyed() })
	ws.shown = append(ws.shown, shown)
	return nil
}

func (ws *Windows) showArtifact(key artifactfs.OriginKey, a library.Artifact, file string) (*shownArtifact, error) {
	pane, err := ws.newPane(key, a.ID, a.Title, file)
	if err != nil {
		return nil, err
	}
	return &shownArtifact{pane: pane, id: a.ID, title: a.Title, file: file, version: a.Version, network: a.Network}, nil
}

// artifactChanged brings the windows of an artifact in step with it. A page
// already loaded keeps the policy it came with, so after a new version or a
// switch of the network its window is replaced by a new one, which also has no
// history to go back to. The windows of an artifact that is gone close.
func (ws *Windows) artifactChanged(ctx context.Context, d *Deps, id string) {
	ws.artifactsMu.Lock()
	defer ws.artifactsMu.Unlock()
	if !slices.ContainsFunc(ws.shown, func(s *shownArtifact) bool { return s.id == id }) {
		return
	}
	a, err := d.Library.Get(ctx, id)
	if err != nil && !errors.Is(err, library.ErrNotFound) {
		// Closed all the same: what the network switch says is not known.
		log.Printf("artifact %s: %s", id, redact.String(err.Error()))
	}
	kept := ws.shown[:0]
	for _, s := range ws.shown {
		switch {
		case s.pane.IsDestroyed():
			continue
		case s.id != id:
		case err != nil:
			s.pane.Destroy()
			continue
		case s.version != a.Version || s.network != a.Network:
			file, fileErr := artifactFile(d.Library, id, a.Version, s.file)
			if fileErr != nil {
				file = "" // not in this version
			}
			// The new one first: the app may quit with its last window.
			next, openErr := ws.showArtifact(d.Key(), a, file)
			s.pane.Destroy()
			if openErr != nil {
				log.Printf("artifact %s: opening the window again: %s", id, redact.String(openErr.Error()))
				continue
			}
			s = next
		case s.title != a.Title:
			s.pane.SetTitle(artifactTitle(a.Title))
			s.title = a.Title
		}
		kept = append(kept, s)
	}
	clear(ws.shown[len(kept):])
	ws.shown = kept
}

// newArtifactWindow creates the window of an artifact at a file of it, "" for
// its page.
func (ws *Windows) newArtifactWindow(key artifactfs.OriginKey, id, title, file string) (artifactPane, error) {
	// LoadURL passes by OnWillNavigate: the same rule is asked here.
	target := artifactFileURL(runtime.GOOS, key, id, file)
	if !AllowArtifactNavigation(runtime.GOOS, key, id, target) {
		return nil, artifacts.ErrBadPath
	}
	w := mygo.NewWindow(ws.artifactOptions(title))
	w.OnClosed(ws.windowClosed)
	page := w.Page()
	page.OnPageTitleUpdated(keepTitle)
	// One question about a link at a time, however the page asked for it.
	links := newGate()
	page.OnWillNavigate(guardArtifactNavigation(runtime.GOOS, key, id, w, ws.prompts, links))
	page.SetWindowOpenHandler(openHandler(w, ws.prompts, links))
	page.OnWillDownload(downloadHandler(w, ws.prompts, newGate()))
	if err := page.LoadURL(target); err != nil {
		w.Destroy()
		return nil, err
	}
	return w, nil
}
