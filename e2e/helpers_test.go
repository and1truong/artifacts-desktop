//go:build e2e && darwin

package e2e

// What the runs share: the logs of a test build, the positive control and the
// post-conditions. Copied from ccviewer/e2e/spike_test.go.

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const (
	appURL = "mygo://localhost"
	// The attributes of the viewer frame, R4.
	r4Sandbox = "allow-scripts allow-same-origin allow-forms allow-modals allow-popups allow-popups-to-escape-sandbox allow-downloads"
)

// What a page sees of the files of an artifact it embeds.
const (
	embedded = "script=load ran=ran style=load applied=applied image=load:3x2"
	refused  = "script=error ran=undefined style=error applied=no image=error:0x0"
)

type probe struct{ ID, Name, Result string }

type prompt struct {
	Kind, URL, Message, Detail string
	Buttons                    []string
	Path                       string
}

type hit struct {
	Method string
	Window int
	Page   string
}

type request struct {
	Method, URL string
	Status      int
}

type decision struct {
	Kind, URL string
	Allowed   bool
}

func TestHarnessRefusesUnsafeEnv(t *testing.T) {
	home := t.TempDir()
	safe := t.TempDir()
	env := func(name, value string) []string {
		var out []string
		for _, v := range dataVars {
			if v != name {
				out = append(out, v+"="+filepath.Join(safe, v))
			} else if value != "" {
				out = append(out, v+"="+value)
			}
		}
		return out
	}
	if err := checkEnv(env("", ""), home); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(safe, "link")
	if err := os.MkdirAll(filepath.Join(home, ".claude"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(home, ".claude"), link); err != nil {
		t.Fatal(err)
	}
	for _, name := range dataVars {
		for _, value := range []string{
			"",
			"relative",
			filepath.Join(home, ".claude", "projects"),
			filepath.Join(home, ".Claude"),
			filepath.Join(home, ".Trash"),
			filepath.Join(home, "Library", "Application Support", "Artifacts", "x"),
			home,
			filepath.Join(link, "projects"),
		} {
			if err := checkEnv(env(name, value), home); err == nil {
				t.Errorf("%s=%q was accepted", name, value)
			}
		}
	}
}

// mainWindow waits for the app's window and its first screen.
func mainWindow(t *testing.T, a *App) int {
	t.Helper()
	var windows []Window
	if !Poll(20*time.Second, func() bool {
		var err error
		windows, err = a.Windows()
		return err == nil && len(windows) == 1 && strings.HasPrefix(windows[0].URL, appURL+"/")
	}) {
		t.Fatalf("harness: no main window: %+v", windows)
	}
	waitForList(t, a, windows[0].ID, "/")
	return windows[0].ID
}

func waitForList(t *testing.T, a *App, window int, path string) {
	t.Helper()
	// .art-grid is the grid of the list of artifacts: every run has some.
	condition := fmt.Sprintf(`location.pathname === %q && document.readyState === "complete" && !!window.mygo && !!document.querySelector(".art-grid")`, path)
	if err := a.Wait(window, condition, 20*time.Second); err != nil {
		t.Fatalf("harness: %v", err)
	}
}

// positiveControl proves that the harness sees a call to the canary, and
// returns a message of the bridge that calls it: what the app's page posts,
// the secret of the window included. It is not to be logged.
func positiveControl(t *testing.T, a *App, window int) string {
	t.Helper()
	hits := func() int { return len(Lines[hit](a, "canary.log")) }
	if hits() != 0 {
		t.Fatalf("harness: the canary was called before the test: %d", hits())
	}
	if err := a.Eval(window, `(setTimeout(() => location.assign("/__e2e/canary")), true)`, nil); err != nil {
		t.Fatalf("harness: %v", err)
	}
	if !Poll(20*time.Second, func() bool { return hits() > 0 }) {
		t.Fatal("harness broken (positive control): /__e2e/canary did not call the canary")
	}
	waitForList(t, a, window, "/__e2e/canary")
	time.Sleep(500 * time.Millisecond)
	if hits() != 1 {
		t.Fatalf("harness broken (positive control): %d canary calls, want 1", hits())
	}
	t.Logf("positive control: /__e2e/canary called the canary once: %+v", Lines[hit](a, "canary.log")[0])

	var message string
	if err := a.Eval(window, `(async () => {
		const handler = window.webkit.messageHandlers.mygo;
		const post = handler.postMessage;
		let seen = "";
		handler.postMessage = (m) => {
			if (typeof m === "string" && m.includes("E2ECanary.Hit")) seen = m;
			return post.call(handler, m);
		};
		try {
			await window.mygo.call("E2ECanary.Hit");
		} finally {
			delete handler.postMessage;
		}
		return seen;
	})()`, &message); err != nil {
		t.Fatalf("harness: capturing a bridge message: %v", err)
	}
	// A secret, then the call: the shape the hostile page forges.
	secret, body, found := strings.Cut(message, "{")
	if !found || len(secret) < 16 || !strings.HasPrefix(body, `"t":"call",`) || !strings.Contains(body, `"m":"E2ECanary.Hit"`) {
		t.Fatalf("harness: no bridge message captured (%d bytes)", len(message))
	}
	t.Logf("bridge message: a secret of %d characters, then {%s", len(secret), body)
	if err := a.Eval(window, postScript(t, message), nil); err != nil {
		t.Fatalf("harness: %v", err)
	}
	if !Poll(5*time.Second, func() bool { return hits() == 3 }) {
		t.Fatalf("harness: posting the captured message again did not call the canary (%d calls, want 3)", hits())
	}
	time.Sleep(500 * time.Millisecond)
	if err := os.Truncate(filepath.Join(a.Data, "canary.log"), 0); err != nil {
		t.Fatal(err)
	}
	return message
}

func postScript(t *testing.T, message string) string {
	t.Helper()
	quoted, err := json.Marshal(message)
	if err != nil {
		t.Fatal(err)
	}
	return "(window.webkit.messageHandlers.mygo.postMessage(" + string(quoted) + "), true)"
}

// checkDownloads: nothing was saved. The Downloads folder of the run is there,
// made by MyGo when a download first asked where to go.
func checkDownloads(t *testing.T, a *App) {
	t.Helper()
	entries, err := os.ReadDir(filepath.Join(a.Data, "downloads"))
	if err != nil {
		t.Errorf("no download got as far as choosing a folder: %v", err)
	}
	for _, e := range entries {
		t.Errorf("saved without the user: %s", e.Name())
	}
}

// checkNoTCP: the app listens on no TCP port (R9).
func checkNoTCP(t *testing.T, a *App) {
	t.Helper()
	lsof := func(args ...string) (string, error) {
		out, err := exec.Command("/usr/sbin/lsof", append([]string{"-nP", "-a", "-p", fmt.Sprint(a.PID())}, args...)...).Output()
		var exit *exec.ExitError
		if errors.As(err, &exit) && exit.ExitCode() == 1 {
			err = nil // nothing to list
		}
		return string(out), err
	}
	// lsof does see the sockets of the process.
	if out, err := lsof("-U"); err != nil || !strings.Contains(out, filepath.Base(a.Socket)) {
		t.Errorf("harness: lsof does not show the automation socket: %v\n%s", err, out)
	}
	if out, err := lsof("-iTCP", "-sTCP:LISTEN"); err != nil || strings.TrimSpace(out) != "" {
		t.Errorf("TCP listeners: %v\n%s", err, out)
	}
}
