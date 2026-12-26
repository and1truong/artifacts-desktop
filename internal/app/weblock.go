package app

// The lock on the web views (docs/artifacts/00-overview.md §6). Two ways out of
// a page that no content security policy covers are preferences of its web
// view: the preconnect of a link, which a script can click, and WebRTC. They
// are turned off in every window of the app before it loads anything, which
// covers the artifacts in frames too (weblock_darwin.go). Without the lock an
// artifact with the network off is not served (scheme.go).

import (
	"log"
	"sync"

	"github.com/egoist/mygo"
)

// webLock is what the locking of the windows came to.
type webLock struct {
	mu             sync.Mutex
	locked, failed bool
}

// record takes the result of locking one window.
func (l *webLock) record(err error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if err != nil {
		l.failed = true
		return
	}
	l.locked = true
}

// held reports whether a window has been locked and none has failed to be.
func (l *webLock) held() bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.locked && !l.failed
}

// newWindow creates a window and locks its web view. Every window of the app is
// made here (window_test.go), and loads nothing before this returns.
func (ws *Windows) newWindow(opts mygo.WindowOptions) *mygo.Window {
	create := mygo.NewWindow
	if ws.createWindow != nil {
		create = ws.createWindow
	}
	w := create(opts)
	err := ws.lockView(w)
	// A window that is gone, as when the app quits, says nothing of the others.
	if err != nil && w.IsDestroyed() {
		return w
	}
	ws.lock.record(err)
	if err != nil {
		log.Printf("locking the web view, artifacts with the network off are not shown: %v", err)
	}
	return w
}

// WebViewsLocked reports whether the web views of the windows are locked.
func (ws *Windows) WebViewsLocked() bool { return ws.lock.held() }
