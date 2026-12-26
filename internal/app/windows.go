package app

import (
	"log"
	"runtime"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"github.com/egoist/mygo"

	"devtools/artifacts/internal/inbox"
	"devtools/artifacts/internal/library"
	"devtools/core/appcore"
	"devtools/core/artifactfs"
)

// Windows opens the app's own windows, the trusted ones that call the bound
// services, each with the navigation policies of policy.go.
type Windows struct {
	// session holds the webview storage of the windows; nil is the default
	// session of the app.
	session *mygo.Session
	// prompts asks the user before a link opens or a download is saved.
	prompts prompter
	// grants are the paths the pages may import from.
	grants *appcore.PathGrants
	// changed and applied send ArtifactsChanged and InboxApplied to the app's
	// windows. They do not wait for the pages, or for the main thread.
	changed func(library.Change)
	applied func([]inbox.Result)
	// inboxRetry is that of ServeInbox.
	inboxRetry time.Duration

	// thumbs makes the pictures of the cards; capturing is the hidden window
	// of the one under way (thumbwindow.go).
	thumbs    *thumbnails
	capturing atomic.Pointer[mygo.Window]
	// lock is that of the web views of the windows (weblock.go). lockView
	// locks the web view of one, and blockView puts that of a capture behind
	// the dead proxy.
	lock                webLock
	lockView, blockView func(*mygo.Window) error
	// createWindow and destroyWindow stand in for MyGo in tests, which run
	// no application; createWindow is nil for mygo.NewWindow.
	createWindow  func(mygo.WindowOptions) *mygo.Window
	destroyWindow func(*mygo.Window)
	// all lists the windows there are, mygo.Windows in the app.
	all func() []*mygo.Window

	mu      sync.Mutex
	open    []*mygo.Window // oldest first; closed ones are dropped
	started bool           // an app window has been opened
	// openMain opens the main window again, in front.
	openMain func()

	// newPane creates the window of an artifact (artifactwindow.go).
	newPane func(key artifactfs.OriginKey, id, title, file string) (artifactPane, error)
	// artifactsMu guards shown. It is held while windows are made, which waits
	// for the main thread: never take it there.
	artifactsMu sync.Mutex
	shown       []*shownArtifact
}

// NewWindows returns the window opener. It does no I/O.
//
// With isolateStorage the windows share a session that stays in memory: the
// webview keys what it keeps on disk (localStorage, caches) by the identity of
// the app, which SetPath does not move, so a run with its own data directory
// would otherwise read and write that of the user's app.
func NewWindows(isolateStorage bool) *Windows {
	w := &Windows{prompts: newPrompter(), grants: &appcore.PathGrants{}, inboxRetry: inboxRetry, all: mygo.Windows,
		lockView: lockWebView, blockView: proxyNowhere, destroyWindow: (*mygo.Window).Destroy}
	// Broadcast leaves out the windows of artifacts, which are untrusted.
	w.changed = func(c library.Change) {
		if err := ArtifactsChanged.Broadcast(c); err != nil {
			log.Printf("telling the windows of a change: %v", err)
		}
	}
	w.applied = func(results []inbox.Result) {
		if err := InboxApplied.Broadcast(results); err != nil {
			log.Printf("telling the windows of the command line: %v", err)
		}
	}
	w.thumbs = newThumbnails(w.captureWindow, func(made ThumbnailInfo) {
		if err := ThumbnailMade.Broadcast(made); err != nil {
			log.Printf("telling the windows of a thumbnail: %v", err)
		}
	})
	if isolateStorage {
		w.session = mygo.NewEphemeralSession()
	}
	w.newPane = w.newArtifactWindow
	w.openMain = func() {
		w.OpenMain()
		mygo.App.Focus()
	}
	return w
}

// options are those of an app window. It has no URL: Open loads the page once
// the policies are in place.
func (ws *Windows) options() mygo.WindowOptions {
	return mygo.WindowOptions{
		Title:     "Artifacts",
		Width:     1200,
		Height:    800,
		MinWidth:  480,
		MinHeight: 360,
		Page:      mygo.PageOptions{Session: ws.session, PreloadScript: e2ePreload, BackgroundThrottling: e2eThrottling},
	}
}

// Open opens an app window at the route.
func (ws *Windows) Open(route string) error {
	if err := appcore.CheckRoute(route); err != nil {
		return err
	}
	w := ws.newWindow(ws.options())
	page := w.Page()
	page.OnWillNavigate(guardNavigation(runtime.GOOS))
	// Each window has its own gates: what it was asked is no other's business.
	page.SetWindowOpenHandler(openHandler(w, ws.prompts, newGate()))
	page.OnWillDownload(downloadHandler(w, ws.prompts, newGate()))
	// What the user drops may be imported. Learned here, in Go, and not from
	// the page; MyGo calls this before it tells the page.
	w.OnFileDrop(ws.fileDropped)
	w.OnClosed(ws.appWindowClosed)

	ws.mu.Lock()
	ws.open = append(ws.open, w)
	ws.started = true
	ws.mu.Unlock()
	return page.LoadURL(route)
}

// fileDropped records what was dropped on an app window.
func (ws *Windows) fileDropped(e *mygo.FileDropEvent) { ws.grants.Add(e.Paths) }

// appWindowClosed forgets the app windows that are closed, then sees to the
// captures.
func (ws *Windows) appWindowClosed() {
	ws.mu.Lock()
	// Listed under the lock, so that a window just added to open is in it.
	live := ws.all()
	ws.open = slices.DeleteFunc(ws.open, func(w *mygo.Window) bool { return !slices.Contains(live, w) })
	ws.mu.Unlock()
	ws.windowClosed()
}

// OpenMain opens the window the app starts with.
func (ws *Windows) OpenMain() {
	if err := ws.Open("/"); err != nil {
		log.Printf("opening the window: %v", err)
	}
}

// Focus brings the main window forward, for a second launch, or the oldest app
// window left once it is closed, and opens it again once they all are. There is
// none while the app is still starting.
func (ws *Windows) Focus() {
	ws.mu.Lock()
	all, started := slices.Clone(ws.open), ws.started
	ws.mu.Unlock()
	// Not under the lock: these wait for the main thread.
	all = slices.DeleteFunc(all, (*mygo.Window).IsDestroyed)
	if len(all) == 0 {
		if started {
			ws.openMain()
		}
		return
	}
	w := all[0]
	if w.IsMinimized() {
		w.Restore()
	}
	w.Show()
	w.Focus()
	mygo.App.Focus()
}

// Reopen is for a click on the Dock icon, or a launch of the app while it runs
// (macOS): it opens the main window again once every app window is closed,
// since a window of an artifact keeps the app running with no other way back.
// With app windows left, what the system does is enough.
func (ws *Windows) Reopen() {
	ws.mu.Lock()
	none := ws.started && len(ws.open) == 0
	ws.mu.Unlock()
	if none {
		ws.openMain()
	}
}

// guardNavigation keeps the main frame on the app's pages.
func guardNavigation(goos string) func(*mygo.NavigateEvent) {
	return func(e *mygo.NavigateEvent) {
		allowed := AllowNavigation(goos, e.URL)
		observePolicy("navigate", e.URL, allowed)
		if !allowed {
			e.PreventDefault()
		}
	}
}
