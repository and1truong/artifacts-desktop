package app

import (
	"context"
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/egoist/mygo"
)

// The windows lock and block with the functions of weblock_darwin.go.
func TestWindowsAreWiredToTheLock(t *testing.T) {
	ws := NewWindows(true)
	same := func(a, b any) bool { return reflect.ValueOf(a).Pointer() == reflect.ValueOf(b).Pointer() }
	if !same(ws.lockView, lockWebView) {
		t.Error("lockView is not lockWebView")
	}
	if !same(ws.blockView, proxyNowhere) {
		t.Error("blockView is not proxyNowhere")
	}
}

// fakeViews are windows without an application: nothing of theirs can be
// called, so whatever goes on to load a page panics.
type fakeViews struct {
	lockError, blockError      error
	locked, blocked, destroyed []*mygo.Window
}

func (f *fakeViews) windows() *Windows {
	ws := NewWindows(true)
	ws.all = func() []*mygo.Window { return nil }
	ws.createWindow = func(mygo.WindowOptions) *mygo.Window { return &mygo.Window{} }
	ws.destroyWindow = func(w *mygo.Window) { f.destroyed = append(f.destroyed, w) }
	ws.lockView = func(w *mygo.Window) error {
		f.locked = append(f.locked, w)
		return f.lockError
	}
	ws.blockView = func(w *mygo.Window) error {
		f.blocked = append(f.blocked, w)
		return f.blockError
	}
	return ws
}

func TestNewWindowRecordsTheLock(t *testing.T) {
	f := &fakeViews{}
	ws := f.windows()
	first := ws.newWindow(mygo.WindowOptions{})
	if !slices.Equal(f.locked, []*mygo.Window{first}) {
		t.Fatalf("locked %d windows, want the new one", len(f.locked))
	}
	if !ws.WebViewsLocked() {
		t.Error("not locked after a window was")
	}
	f.lockError = errors.New("no lock")
	ws.newWindow(mygo.WindowOptions{})
	if ws.WebViewsLocked() {
		t.Error("locked after a window could not be")
	}
}

// capture runs a capture that must end before its window is asked for its page.
func capture(t *testing.T, ws *Windows) (err error) {
	t.Helper()
	defer func() {
		if r := recover(); r != nil {
			t.Fatalf("the capture went on to load: %v", r)
		}
	}()
	_, err = ws.captureWindow(context.Background(), "artifact://h0123456789abcdef/a/demo/", false)
	return err
}

func TestCaptureStopsWithoutTheLock(t *testing.T) {
	f := &fakeViews{lockError: errors.New("no lock")}
	ws := f.windows()
	if err := capture(t, ws); err == nil || !strings.Contains(err.Error(), "not locked down") {
		t.Errorf("%v", err)
	}
	if ws.WebViewsLocked() {
		t.Error("locked")
	}
	if len(f.destroyed) != 1 {
		t.Errorf("destroyed %d windows, want the one of the capture", len(f.destroyed))
	}

	// A failure of an earlier window stops the captures after it too.
	f.lockError = nil
	if err := capture(t, ws); err == nil || !strings.Contains(err.Error(), "not locked down") {
		t.Errorf("after an earlier failure: %v", err)
	}
}

func TestCaptureStopsWithoutTheDeadProxy(t *testing.T) {
	blocked := errors.New("no proxy")
	f := &fakeViews{blockError: blocked}
	ws := f.windows()
	if err := capture(t, ws); !errors.Is(err, blocked) {
		t.Errorf("%v, want %v", err, blocked)
	}
	if len(f.blocked) != 1 || len(f.destroyed) != 1 || f.blocked[0] != f.destroyed[0] {
		t.Errorf("blocked %d, destroyed %d, want the window of the capture", len(f.blocked), len(f.destroyed))
	}
}
