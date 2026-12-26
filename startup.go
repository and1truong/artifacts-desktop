package main

// Phase B of the startup sequence (docs/plan/02-architecture.md section 2):
// everything that does I/O, run once the application is ready.

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"sync"
	"time"

	"devtools/artifacts/internal/agent"
	"devtools/artifacts/internal/app"
	"devtools/artifacts/internal/datadir"
	"devtools/artifacts/internal/library"
	"devtools/core/appcore"
	"devtools/core/config"
	"devtools/core/redact"
)

// errorDialog shows the reason the app cannot start.
type errorDialog interface {
	ShowError(title, detail string)
}

// host is what the startup sequence needs from the system, so that tests can
// run it without an application, a window or the real directories.
type host struct {
	getenv func(string) string
	// vendor holds the TSX vendor bundle, the one built into the program.
	vendor func() fs.FS
	// follow keeps what is open in step with the library.
	follow func(*app.Deps)
	// serveInbox applies the requests of the command line in the data
	// directory dir until ctx is done.
	serveInbox func(ctx context.Context, d *app.Deps, dir string)
	// userData is the system's data directory for the app.
	userData func() (string, error)
	logDir   func() (string, error)
	// singleInstance reports whether this is the only instance; otherwise
	// the other one has been asked to come forward. It is one per user,
	// whatever the data directory.
	singleInstance func() bool
	dialog         errorDialog
	openMainWindow func()
	quit           func()
	exit           func(code int)
}

// instance is what a started app holds until it quits.
type instance struct {
	// deps is what the services and the artifact scheme read.
	deps app.Holder

	mu   sync.Mutex
	lock *appcore.FileLock // of the data directory
	lib  *library.Library
	// stop ends the work that writes to the library, and waits for it.
	stop func()
}

// publish makes the services and the scheme live, and keeps the lock reachable:
// a lock that is collected is released.
func (i *instance) publish(lock *appcore.FileLock, deps *app.Deps) {
	i.mu.Lock()
	defer i.mu.Unlock()
	i.lock, i.lib = lock, deps.Library
	i.deps.Publish(deps)
}

// serve runs work beside the app until it quits.
func (i *instance) serve(ctx context.Context, work func(context.Context)) {
	i.mu.Lock()
	defer i.mu.Unlock()
	if i.lock == nil {
		return // quit already
	}
	ctx, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	i.stop = func() {
		cancel()
		<-done
	}
	go func() {
		defer close(done)
		work(ctx)
	}()
}

func (i *instance) close() error {
	i.mu.Lock()
	defer i.mu.Unlock()
	if i.lock == nil {
		return nil // never started
	}
	if i.stop != nil {
		i.stop()
		i.stop = nil
	}
	// The lock last: another process may take over from there.
	err := errors.Join(i.lib.Close(), i.lock.Close())
	i.lock, i.lib = nil, nil
	return err
}

// startup runs the sequence and either opens the library of the data directory
// and the main window, or reports why it cannot and exits.
func startup(ctx context.Context, h host, state *instance) {
	// A second launch of the app brings the first one forward. With an
	// overridden data directory this is a separate run (sandbox, test), which
	// must neither hand over to the user's app nor receive its launches. The
	// lock of prepare keeps two processes off the same data either way.
	if _, overridden, _ := datadir.Override(h.getenv); !overridden && !h.singleInstance() {
		logLine(h.logDir, "quit: another Artifacts is running and was asked to come forward")
		h.quit()
		return
	}
	lock, deps, dir, err := prepare(ctx, h)
	if err != nil {
		fatal(h, err)
		return
	}
	h.follow(deps)
	state.publish(lock, deps)
	h.openMainWindow()
	// After the window, which so hears of what waited for the app to start.
	state.serve(ctx, func(ctx context.Context) {
		var indexing sync.WaitGroup
		indexing.Go(func() { deps.SyncSearch(ctx) })
		defer indexing.Wait()
		h.serveInbox(ctx, deps, dir)
	})
}

// lockWait is how long a start waits for a held lock. The command line takes it
// for a moment to see whether an app runs (cmd/artifacts, running).
const lockWait = 500 * time.Millisecond

// lockData locks the file at path, waiting up to lockWait for who holds it.
func lockData(path string) (*appcore.FileLock, error) {
	deadline := time.Now().Add(lockWait)
	for {
		lock, err := appcore.LockFile(path)
		if !errors.Is(err, appcore.ErrLocked) || time.Now().After(deadline) {
			return lock, err
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// prepare makes the data directory private, locks it and opens what is in it.
// The caller owns the lock and the library. dir is the data directory.
func prepare(ctx context.Context, h host) (lock *appcore.FileLock, deps *app.Deps, dir string, err error) {
	dir, err = datadir.Resolve(h.getenv, h.userData)
	if err != nil {
		return nil, nil, "", err
	}
	if err := config.PrivateDir(dir); err != nil {
		return nil, nil, "", fmt.Errorf("data directory: %w", err)
	}
	path := filepath.Join(dir, "artifacts.lock")
	lock, err = lockData(path)
	// The message of core's error names CC Viewer.
	if errors.Is(err, appcore.ErrLocked) {
		return nil, nil, "", fmt.Errorf("%s is in use by another Artifacts; quit it first (%w: %s)", dir, appcore.ErrLocked, path)
	}
	if err != nil {
		return nil, nil, "", fmt.Errorf("data directory: %w", err)
	}
	options, err := agent.LoadOptions(dir, os.UserHomeDir)
	if err != nil {
		lock.Close()
		return nil, nil, "", err
	}
	lib, err := library.Open(ctx, dir)
	if err != nil {
		lock.Close()
		return nil, nil, "", fmt.Errorf("database: %w", err)
	}
	deps, err = app.NewDeps(ctx, lib, h.vendor())
	if err != nil {
		lib.Close()
		lock.Close()
		return nil, nil, "", err
	}
	deps.Agent = agent.New(options)
	return lock, deps, dir, nil
}

// fatal logs the reason, shows it in a dialog and exits. Only phase B may use
// it: dialogs need the running application.
func fatal(h host, cause error) {
	msg := logFailure(h, "cannot start", cause)
	h.dialog.ShowError("Artifacts could not start", msg)
	h.exit(1)
}

// logFailure records what failed and why, on standard error and in the log
// file. It returns the reason as it was recorded, with tokens masked.
func logFailure(h host, what string, cause error) string {
	msg := redact.String(cause.Error())
	logLine(h.logDir, what+": "+msg)
	return msg
}

// logLine records a line, already redacted, on standard error and in the log
// file.
func logLine(logDir func() (string, error), line string) {
	log.Print(line)
	if err := appendLog(logDir, line); err != nil {
		log.Printf("cannot write the log file: %v", err)
	}
}

// quitReason says why a quit started, for the log: an app that is gone leaves
// no other trace. windows is how many there are, sig the signal received, nil
// for none.
func quitReason(sessionEnding bool, windows int, sig os.Signal) string {
	switch {
	case sessionEnding:
		return "the system is ending the session"
	case sig != nil:
		return "signal: " + sig.String()
	case windows == 0:
		return "no window is open"
	}
	return "asked to quit (menu or Dock)"
}

// appendLog adds a line, already redacted, to artifacts.log in the log
// directory.
func appendLog(logDir func() (string, error), line string) error {
	dir, err := logDir()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	f, err := os.OpenFile(filepath.Join(dir, "artifacts.log"), os.O_WRONLY|os.O_APPEND|os.O_CREATE, 0o600)
	if err != nil {
		return err
	}
	_, err = fmt.Fprintf(f, "%s %s\n", time.Now().Format(time.RFC3339), line)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	return err
}
