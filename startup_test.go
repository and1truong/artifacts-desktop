package main

import (
	"context"
	"errors"
	"io"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
	"testing/fstest"
	"time"

	"github.com/egoist/mygo"

	"devtools/artifacts/internal/app"
	"devtools/artifacts/internal/inbox"
	"devtools/artifacts/internal/library"
	"devtools/core/appcore"
	"devtools/core/tsxvendor/tsxvendortest"
)

// fakeHost records what the startup sequence does instead of doing it.
type fakeHost struct {
	root   string // holds everything a test run may write
	events []string
	second bool // another instance already runs
	// vendor replaces the synthetic TSX vendor bundle.
	vendor fs.FS
	title  string
	detail string
}

// quietWatch is a watch of the inbox that never sees anything.
type quietWatch struct{}

func (quietWatch) Next(ctx context.Context) ([]mygo.FileEvent, error) {
	<-ctx.Done()
	return nil, ctx.Err()
}

func (quietWatch) Close() error { return nil }

// What waited for the app to start is applied, and quitting waits for the end
// of that work before the library closes.
func TestStartupAppliesTheInbox(t *testing.T) {
	f := newFakeHost(t)
	data := filepath.Join(f.root, "data")
	page := filepath.Join(f.root, "report.md")
	if err := os.WriteFile(page, []byte("# Report\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	id, _, err := inbox.Submit(context.Background(), data, inbox.Request{Op: inbox.OpAdd}, page)
	if err != nil {
		t.Fatal(err)
	}
	stopped := false
	h := f.host(t)
	serve := h.serveInbox
	h.serveInbox = func(ctx context.Context, d *app.Deps, dir string) {
		serve(ctx, d, dir)
		stopped = true
	}
	state := &instance{}
	startup(context.Background(), h, state)
	var result inbox.Result
	for deadline := time.Now().Add(5 * time.Second); ; time.Sleep(5 * time.Millisecond) {
		var found bool
		if result, found, err = inbox.TakeResult(data, id); err != nil {
			t.Fatal(err)
		} else if found {
			break
		} else if time.Now().After(deadline) {
			t.Fatal("no result")
		}
	}
	if result.Status != inbox.StatusApplied || result.ArtifactID != "report" {
		t.Errorf("result = %+v", result)
	}
	shutdown(state)
	if !stopped {
		t.Error("the inbox was still served after shutdown")
	}
}

// newFakeHost has ART_DATA_DIR set to <root>/data, and HOME inside root should
// the override not take.
func newFakeHost(t *testing.T) *fakeHost {
	t.Helper()
	root := t.TempDir()
	t.Setenv("HOME", filepath.Join(root, "home"))
	t.Setenv("ART_DATA_DIR", filepath.Join(root, "data"))
	log.SetOutput(io.Discard)
	t.Cleanup(func() { log.SetOutput(os.Stderr) })
	return &fakeHost{root: root}
}

func (f *fakeHost) ShowError(title, detail string) {
	f.events = append(f.events, "dialog")
	f.title, f.detail = title, detail
}

func (f *fakeHost) host(t *testing.T) host {
	t.Helper()
	return host{
		getenv: os.Getenv,
		vendor: func() fs.FS {
			if f.vendor != nil {
				return f.vendor
			}
			return tsxvendortest.Bundle()
		},
		follow: func(d *app.Deps) { d.Follow(app.NewWindows(true)) },
		serveInbox: func(ctx context.Context, d *app.Deps, dir string) {
			app.NewWindows(true).ServeInbox(ctx, inbox.NewApplier(d.Library, dir), dir,
				func(context.Context, string) (app.InboxWatcher, error) { return quietWatch{}, nil })
		},
		userData: func() (string, error) { return filepath.Join(f.root, "system-data"), nil },
		logDir:   func() (string, error) { return filepath.Join(f.root, "logs"), nil },
		singleInstance: func() bool {
			f.events = append(f.events, "lock")
			return !f.second
		},
		dialog:         f,
		openMainWindow: func() { f.events = append(f.events, "window") },
		quit:           func() { f.events = append(f.events, "quit") },
		exit: func(code int) {
			if code != 1 {
				t.Errorf("exit code %d", code)
			}
			f.events = append(f.events, "exit")
		},
	}
}

func (f *fakeHost) run(t *testing.T) *instance {
	t.Helper()
	state := &instance{}
	startup(context.Background(), f.host(t), state)
	t.Cleanup(func() { shutdown(state) })
	return state
}

func wantMode(t *testing.T, path string, mode os.FileMode) {
	t.Helper()
	info, err := os.Stat(path)
	if err != nil {
		t.Error(err)
		return
	}
	if got := info.Mode().Perm(); got != mode {
		t.Errorf("%s has mode %o, want %o", path, got, mode)
	}
}

func TestStartup(t *testing.T) {
	f := newFakeHost(t)
	data := filepath.Join(f.root, "data")
	if err := os.Mkdir(data, 0o755); err != nil {
		t.Fatal(err)
	}
	state := f.run(t)

	// No single-instance lock: the data directory is overridden.
	if want := []string{"window"}; !slices.Equal(f.events, want) {
		t.Fatalf("events = %v (%s), want %v", f.events, f.detail, want)
	}
	wantMode(t, data, 0o700)
	deps, err := state.deps.Get()
	if err != nil {
		t.Fatal(err)
	}
	if list, err := deps.Library.List(context.Background()); err != nil || len(list) != 0 {
		t.Errorf("library: %v, %v", list, err)
	}
	if _, err := os.Stat(filepath.Join(f.root, "system-data")); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("the system's data directory was touched: %v", err)
	}

	// The directory is one app's at a time, until it quits.
	other := &fakeHost{root: f.root}
	other.run(t)
	if want := []string{"dialog", "exit"}; !slices.Equal(other.events, want) {
		t.Fatalf("a second app on the directory: %v", other.events)
	}
	if !strings.Contains(other.detail, "in use by another Artifacts") || strings.Contains(other.detail, "CC Viewer") {
		t.Errorf("detail = %q", other.detail)
	}
	shutdown(state)
	lock, err := appcore.LockFile(filepath.Join(data, "artifacts.lock"))
	if err != nil {
		t.Fatalf("still locked after shutdown: %v", err)
	}
	lock.Close()
}

func TestStartupDefaultLocation(t *testing.T) {
	f := newFakeHost(t)
	t.Setenv("ART_DATA_DIR", "")
	f.run(t)
	if want := []string{"lock", "window"}; !slices.Equal(f.events, want) {
		t.Fatalf("events = %v (%s), want %v", f.events, f.detail, want)
	}
	wantMode(t, filepath.Join(f.root, "system-data"), 0o700)
}

func TestStartupSecondInstance(t *testing.T) {
	f := newFakeHost(t)
	t.Setenv("ART_DATA_DIR", "")
	f.second = true
	f.run(t)
	if want := []string{"lock", "quit"}; !slices.Equal(f.events, want) {
		t.Errorf("events = %v, want %v", f.events, want)
	}
	// Why it is gone is on record.
	if logged, err := os.ReadFile(filepath.Join(f.root, "logs", "artifacts.log")); err != nil || !strings.Contains(string(logged), "another Artifacts is running") {
		t.Errorf("log = %q, %v", logged, err)
	}
	if _, err := os.Stat(filepath.Join(f.root, "system-data")); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("the second instance touched the data directory: %v", err)
	}
}

func TestStartupFatal(t *testing.T) {
	fakeKey := "sk-ant-" + "api03-notARealKey"
	t.Run("no vendor bundle releases the directory", func(t *testing.T) {
		f := newFakeHost(t)
		f.vendor = fstest.MapFS{}
		state := f.run(t)
		if want := []string{"dialog", "exit"}; !slices.Equal(f.events, want) {
			t.Fatalf("events = %v, want %v", f.events, want)
		}
		if _, err := state.deps.Get(); !errors.Is(err, app.ErrStarting) {
			t.Errorf("published: %v", err)
		}
		lock, err := appcore.LockFile(filepath.Join(f.root, "data", "artifacts.lock"))
		if err != nil {
			t.Fatalf("still locked: %v", err)
		}
		lock.Close()
	})
	t.Run("relative data directory", func(t *testing.T) {
		f := newFakeHost(t)
		// Should it be accepted after all, it lands in a temp dir.
		t.Chdir(f.root)
		t.Setenv("ART_DATA_DIR", "data")
		f.run(t)
		if want := []string{"dialog", "exit"}; !slices.Equal(f.events, want) {
			t.Fatalf("events = %v, want %v", f.events, want)
		}
		if f.title != "Artifacts could not start" || !strings.Contains(f.detail, "ART_DATA_DIR must be an absolute path") {
			t.Errorf("%q: %q", f.title, f.detail)
		}
	})
	t.Run("config.yaml with an unknown key", func(t *testing.T) {
		f := newFakeHost(t)
		dir := filepath.Join(f.root, "data")
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "config.yaml"), []byte("model: opus\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		t.Setenv("ART_DATA_DIR", dir)
		f.run(t)
		if want := []string{"dialog", "exit"}; !slices.Equal(f.events, want) || !strings.Contains(f.detail, "config.yaml") {
			t.Fatalf("events = %v: %q", f.events, f.detail)
		}
	})
	t.Run("directory cannot be made, and the message is redacted", func(t *testing.T) {
		f := newFakeHost(t)
		file := filepath.Join(f.root, fakeKey)
		if err := os.WriteFile(file, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
		t.Setenv("ART_DATA_DIR", filepath.Join(file, "data"))
		f.run(t)
		if want := []string{"dialog", "exit"}; !slices.Equal(f.events, want) {
			t.Fatalf("events = %v, want %v", f.events, want)
		}
		logged, err := os.ReadFile(filepath.Join(f.root, "logs", "artifacts.log"))
		if err != nil {
			t.Fatal(err)
		}
		for _, text := range []string{f.detail, string(logged)} {
			if !strings.Contains(text, "***") || strings.Contains(text, "notARealKey") {
				t.Errorf("not redacted: %q", text)
			}
		}
	})
}

// The real MyGo paths, as main() sets them: the fatal log of a run with
// ART_DATA_DIR goes under it, not to the app's log directory.
func TestFatalLogUnderOverriddenDataDir(t *testing.T) {
	f := newFakeHost(t)
	data := filepath.Join(f.root, "data")
	isolatePaths(os.Getenv, mygo.App.SetPath)
	t.Cleanup(func() {
		for _, name := range []mygo.PathName{mygo.PathUserData, mygo.PathLogs, mygo.PathCache} {
			mygo.App.SetPath(name, "")
		}
	})
	for name, want := range map[mygo.PathName]string{
		mygo.PathUserData: data,
		mygo.PathLogs:     filepath.Join(data, "logs"),
		mygo.PathCache:    filepath.Join(data, "cache"),
	} {
		if got, err := mygo.App.Path(name); err != nil || got != want {
			t.Errorf("%s = %q, %v, want %q", name, got, err, want)
		}
	}

	// Another app holds the directory.
	lock, err := appcore.LockFile(filepath.Join(data, "artifacts.lock"))
	if err != nil {
		t.Fatal(err)
	}
	defer lock.Close()
	h := f.host(t)
	h.logDir = nativeHost(app.NewWindows(true)).logDir
	startup(context.Background(), h, &instance{})

	logged, err := os.ReadFile(filepath.Join(data, "logs", "artifacts.log"))
	if err != nil || !strings.Contains(string(logged), "in use") {
		t.Errorf("log = %q, %v", logged, err)
	}
}

func TestIsolatePathsKeepsDefaults(t *testing.T) {
	for _, value := range []string{"", "  ", filepath.Join("relative", "data")} {
		isolatePaths(func(string) string { return value }, func(name mygo.PathName, path string) {
			t.Errorf("ART_DATA_DIR=%q moved %s to %q", value, name, path)
		})
	}
}

// What was changed while nothing followed the library is indexed beside the app.
func TestStartupIndexesForSearch(t *testing.T) {
	ctx := context.Background()
	f := newFakeHost(t)
	data := filepath.Join(f.root, "data")
	if err := os.MkdirAll(data, 0o700); err != nil {
		t.Fatal(err)
	}
	lib, err := library.Open(ctx, data)
	if err != nil {
		t.Fatal(err)
	}
	page := filepath.Join(f.root, "report.md")
	if err := os.WriteFile(page, []byte("# Zebra\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, _, err := lib.Create(ctx, library.New{Paths: []string{page}, Author: library.AuthorUser}); err != nil {
		t.Fatal(err)
	}
	if err := lib.Close(); err != nil {
		t.Fatal(err)
	}

	state := &instance{}
	startup(ctx, f.host(t), state)
	defer shutdown(state)
	deps, err := state.deps.Get()
	if err != nil {
		t.Fatal(err)
	}
	for deadline := time.Now().Add(5 * time.Second); ; time.Sleep(5 * time.Millisecond) {
		hits, err := deps.Search.Search(ctx, "zebra", 0, 0)
		if err != nil {
			t.Fatal(err)
		}
		if len(hits) == 1 {
			return
		}
		if time.Now().After(deadline) {
			t.Fatal("not indexed")
		}
	}
}

func TestQuitReason(t *testing.T) {
	for want, got := range map[string]string{
		"the system is ending the session": quitReason(true, 0, syscall.SIGTERM),
		"signal: terminated":               quitReason(false, 1, syscall.SIGTERM),
		"no window is open":                quitReason(false, 0, nil),
		"asked to quit (menu or Dock)":     quitReason(false, 1, nil),
	} {
		if got != want {
			t.Errorf("%q, want %q", got, want)
		}
	}
}

// The command line holds the lock of the data directory for a moment to see
// whether an app runs: a start at that moment waits for it.
func TestStartupWaitsForABriefLock(t *testing.T) {
	f := newFakeHost(t)
	data := filepath.Join(f.root, "data")
	if err := os.Mkdir(data, 0o700); err != nil {
		t.Fatal(err)
	}
	lock, err := appcore.LockFile(filepath.Join(data, "artifacts.lock"))
	if err != nil {
		t.Fatal(err)
	}
	released := time.AfterFunc(100*time.Millisecond, func() { lock.Close() })
	defer released.Stop()
	f.run(t)
	if want := []string{"window"}; !slices.Equal(f.events, want) {
		t.Errorf("events = %v (%s), want %v", f.events, f.detail, want)
	}
}
