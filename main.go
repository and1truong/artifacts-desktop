// Command artifacts is the Artifacts desktop app (docs/artifacts/00-overview.md).
//
// Startup has two phases (docs/plan/02-architecture.md section 2). `mygo
// generate` and `mygo build` execute main() to write the TypeScript client, so
// main(), init() functions and package-level variables do no I/O: they only
// register. Everything else is startup(), run once the application is ready.
package main

import (
	"context"
	"log"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"syscall"

	"github.com/egoist/mygo"

	"devtools/artifacts/internal/app"
	"devtools/artifacts/internal/datadir"
	"devtools/artifacts/internal/inbox"
	"devtools/core/artifactfs"
	"devtools/core/redact"
	"devtools/core/tsxvendor"
)

func main() {
	// Phase A: registration only.
	log.SetOutput(redact.Writer(os.Stderr))
	state := &instance{}
	// Here and not in startup: App.Run opens crash.log in PathLogs before the
	// app is ready.
	isolatePaths(os.Getenv, mygo.App.SetPath)
	// The same for the webview's storage, which SetPath does not move. A value
	// that startup is going to refuse counts too: it opens no window.
	_, overridden, _ := datadir.Override(os.Getenv)
	windows := app.NewWindows(overridden)

	claude := app.NewClaude(&state.deps)

	mygo.Intercept(app.RedactErrors)
	mygo.Bind(app.NewAppInfo(&state.deps, windows), app.NewArtifacts(&state.deps, windows), app.NewAppSettings(&state.deps, windows),
		app.NewImports(&state.deps, os.Getenv, os.UserConfigDir),
		app.NewOrganize(&state.deps), claude)
	// Nothing, except in e2e builds.
	if services := app.E2EServices(os.Getenv("MYGO_GENERATE") != ""); len(services) > 0 {
		mygo.Bind(services...)
	}

	// Before any window is created. It answers 503 until startup is done.
	if err := registerArtifactScheme(mygo.Protocol.Handle, &state.deps, windows); err != nil {
		log.Fatal(err)
	}

	mygo.App.OnSecondInstance(func([]string, string) { windows.Focus() })
	mygo.App.OnActivate(func(bool) { windows.Reopen() })
	// Before the windows close, so that no capture opens one among them.
	logDir := func() (string, error) { return mygo.App.Path(mygo.PathLogs) }
	// MyGo quits on these two and does not say so; listened to once it does.
	signals := make(chan os.Signal, 1)
	mygo.App.OnBeforeQuit(func(e *mygo.QuitEvent) {
		var received os.Signal
		select {
		case received = <-signals:
		default:
		}
		logLine(logDir, "quitting: "+quitReason(e.SessionEnding, len(mygo.Windows()), received))
		windows.StopThumbnails()
	})
	mygo.App.OnQuit(func() {
		logLine(logDir, "quit")
		// First: a run ends by writing to the library, or by killing claude.
		app.StopClaude(claude)
		shutdown(state)
	})
	mygo.App.WhenReady(func() {
		signal.Notify(signals, syscall.SIGINT, syscall.SIGTERM)
		// Only macOS has a menu bar by default; elsewhere this would add one.
		if runtime.GOOS == "darwin" {
			mygo.App.SetMenu(windows.Menu())
		}
		// Off the main thread, which has to keep running the event loop.
		go startup(context.Background(), nativeHost(windows), state)
	})
	if err := mygo.App.Run(); err != nil {
		logLine(logDir, "the app stopped: "+redact.String(err.Error()))
		os.Exit(1)
	}
}

// registerArtifactScheme serves the files of artifacts. It must stay the only
// mygo.Protocol.Handle call: MyGo trusts a top-level page of every handled
// scheme (docs/plan/04-security.md R1). It does no I/O. handle is that call,
// and windows are those whose lock the scheme asks about.
func registerArtifactScheme(handle func(string, http.Handler) error, holder *app.Holder, windows *app.Windows) error {
	return handle(artifactfs.Scheme, app.SchemeHandler(holder, windows.WebViewsLocked))
}

// isolatePaths moves the directories MyGo itself writes to (window state, logs,
// caches) under ART_DATA_DIR when that is set, so that a sandbox or test run
// leaves those of the real app alone. It does no I/O. A value that startup is
// going to refuse changes nothing.
func isolatePaths(getenv func(string) string, setPath func(mygo.PathName, string)) {
	dir, set, err := datadir.Override(getenv)
	if !set || err != nil {
		return
	}
	setPath(mygo.PathUserData, dir)
	setPath(mygo.PathLogs, filepath.Join(dir, "logs"))
	setPath(mygo.PathCache, filepath.Join(dir, "cache"))
}

// nativeHost is the host of the running application.
func nativeHost(windows *app.Windows) host {
	return host{
		getenv: os.Getenv,
		vendor: tsxvendor.Dist,
		follow: func(d *app.Deps) { d.Follow(windows) },
		serveInbox: func(ctx context.Context, d *app.Deps, dir string) {
			windows.ServeInbox(ctx, inbox.NewApplier(d.Library, dir), dir, app.WatchInbox)
		},
		userData:       func() (string, error) { return mygo.App.Path(mygo.PathUserData) },
		logDir:         func() (string, error) { return mygo.App.Path(mygo.PathLogs) },
		singleInstance: mygo.App.RequestSingleInstanceLock,
		dialog:         nativeDialog{},
		openMainWindow: windows.OpenMain,
		quit:           mygo.App.Quit,
		exit:           os.Exit,
	}
}

type nativeDialog struct{}

func (nativeDialog) ShowError(title, detail string) {
	_, err := mygo.Dialog.Message(mygo.MessageOptions{Type: mygo.MessageError, Message: title, Detail: detail})
	if err != nil {
		log.Printf("cannot show the error dialog: %v", err)
	}
}

// shutdown releases what startup took.
func shutdown(state *instance) {
	if err := state.close(); err != nil {
		log.Printf("releasing the lock: %v", err)
	}
}
