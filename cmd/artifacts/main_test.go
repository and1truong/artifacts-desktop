package main

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"devtools/artifacts/internal/datadir"
	"devtools/artifacts/internal/guide"
	"devtools/artifacts/internal/inbox"
	"devtools/artifacts/internal/library"
	"devtools/core/appcore"
)

// testCLI is a command on a temp data directory. It never launches anything.
type testCLI struct {
	cli
	data           string
	stdout, stderr strings.Builder
	launches       atomic.Int32
}

func newCLI(t *testing.T) *testCLI {
	t.Helper()
	c := &testCLI{data: filepath.Join(t.TempDir(), "data")}
	c.cli = cli{
		stdout:   &c.stdout,
		stderr:   &c.stderr,
		getenv:   func(string) string { return "" },
		userData: func() (string, error) { return c.data, nil },
		launch:   func() error { c.launches.Add(1); return nil },
	}
	return c
}

func (c *testCLI) do(args ...string) int {
	c.stdout.Reset()
	c.stderr.Reset()
	return c.run(context.Background(), args)
}

// app applies requests as the running app would, until the test ends.
func (c *testCLI) app(t *testing.T) {
	t.Helper()
	if err := os.MkdirAll(c.data, 0o700); err != nil {
		t.Fatal(err)
	}
	lib, err := library.Open(context.Background(), c.data)
	if err != nil {
		t.Fatal(err)
	}
	applier := inbox.NewApplier(lib, c.data)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		for ctx.Err() == nil {
			if _, err := applier.Scan(ctx); err != nil && ctx.Err() == nil {
				t.Error(err)
				return
			}
			time.Sleep(10 * time.Millisecond)
		}
	}()
	t.Cleanup(func() {
		cancel()
		<-done
		lib.Close()
	})
}

func write(t *testing.T, path, content string) string {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestRun(t *testing.T) {
	c := newCLI(t)
	for _, tc := range []struct {
		args           []string
		code           int
		stdout, stderr string // "" means nothing is written
	}{
		{nil, 1, "", usage},
		{[]string{"help"}, 0, usage, ""},
		{[]string{"-h"}, 0, usage, ""},
		{[]string{"--help"}, 0, usage, ""},
		{[]string{"add", "--help"}, 0, usage, ""},
		{[]string{"guide"}, 0, guide.Text, ""},
		{[]string{"guide", "x"}, 1, "", "takes no arguments"},
		{[]string{"nope"}, 1, "", `unknown command "nope"`},
		{[]string{"add"}, 1, "", "wrong number of arguments"},
		{[]string{"add", "a.html", "--base", "1"}, 1, "", "not defined"},
		{[]string{"revise", "id", "a.html", "--title", "t"}, 1, "", "not defined"},
		{[]string{"revise", "a/b", "a.html"}, 1, "", "bad id"},
		{[]string{"add", filepath.Join(c.data, "missing.html")}, 1, "", "could not be read"},
		{[]string{"get", "x"}, 1, "", "--out"},
		{[]string{"get", "x", "--out", "y"}, 1, "", "artifact not found"},
		{[]string{"list"}, 0, "", ""},
		{[]string{"list", "--json"}, 0, "[]\n", ""},
	} {
		if code := c.do(tc.args...); code != tc.code {
			t.Errorf("%q: exit %d, want %d (%s)", tc.args, code, tc.code, c.stderr.String())
		}
		if c.stdout.String() != tc.stdout {
			t.Errorf("%q: stdout %q", tc.args, c.stdout.String())
		}
		if got := c.stderr.String(); !strings.Contains(got, tc.stderr) || (tc.stderr == "") != (got == "") {
			t.Errorf("%q: stderr %q", tc.args, got)
		}
	}
	if n := c.launches.Load(); n != 0 {
		t.Errorf("%d launches", n)
	}
}

func TestAddReviseListGet(t *testing.T) {
	c := newCLI(t)
	c.app(t)
	c.grace = time.Hour
	source := write(t, filepath.Join(t.TempDir(), "report.html"), "<title>Sales</title>one")

	// Options go before and after the path.
	if code := c.do("add", "--tag", "Q1", source, "--folder", "work/2026", "--collection", "Reports"); code != 0 {
		t.Fatalf("add: exit %d: %s", code, c.stderr.String())
	}
	if got := c.stdout.String(); got != "applied: sales version 1\n" {
		t.Fatalf("add: %q", got)
	}

	folder := t.TempDir()
	write(t, filepath.Join(folder, "index.html"), "two")
	write(t, filepath.Join(folder, "sub", "a.js"), "js")
	write(t, filepath.Join(folder, ".env"), "SECRET=1")
	if code := c.do("revise", "sales", folder, "--base", "1", "--note", "again"); code != 0 {
		t.Fatalf("revise: exit %d: %s", code, c.stderr.String())
	}
	if got := c.stdout.String(); !strings.Contains(got, "note: Skipped 1 hidden") || !strings.Contains(got, "applied: sales version 2\n") {
		t.Fatalf("revise: %q", got)
	}
	if code := c.do("revise", "sales", folder, "--base", "1"); code != 1 || !strings.Contains(c.stderr.String(), "version 2, not 1") {
		t.Fatalf("stale revise: exit %d: %s", code, c.stderr.String())
	}

	if code := c.do("list", "q1 SALES"); code != 0 || c.stdout.String() != "sales\thtml\tv2\tSales\n" {
		t.Errorf("list: exit %d: %q %s", code, c.stdout.String(), c.stderr.String())
	}
	if code := c.do("list", "nothing"); code != 0 || c.stdout.String() != "" {
		t.Errorf("list: exit %d: %q", code, c.stdout.String())
	}
	var list []library.Artifact
	if code := c.do("list", "--json"); code != 0 || json.Unmarshal([]byte(c.stdout.String()), &list) != nil || len(list) != 1 {
		t.Errorf("list --json: exit %d: %q", code, c.stdout.String())
	}

	out := filepath.Join(t.TempDir(), "out")
	if code := c.do("get", "sales", "--out", out); code != 0 {
		t.Fatalf("get: exit %d: %s", code, c.stderr.String())
	}
	for name, want := range map[string]string{"index.html": "two", "sub/a.js": "js"} {
		if got, err := os.ReadFile(filepath.Join(out, name)); err != nil || string(got) != want {
			t.Errorf("%s: %q, %v", name, got, err)
		}
	}
	if _, err := os.Stat(filepath.Join(out, ".env")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf(".env: %v", err)
	}
	if code := c.do("get", "sales", "--out", out); code != 1 || !strings.Contains(c.stderr.String(), "not empty") {
		t.Errorf("second get: exit %d: %s", code, c.stderr.String())
	}
	if n := c.launches.Load(); n != 0 {
		t.Errorf("%d launches with an app that answers", n)
	}
}

// get still exports an artifact in Trash, and says that it is there.
func TestGetTrashed(t *testing.T) {
	c := newCLI(t)
	c.app(t)
	c.grace = time.Hour
	source := write(t, filepath.Join(t.TempDir(), "a.md"), "# A")
	if code := c.do("add", source); code != 0 {
		t.Fatalf("add: exit %d: %s", code, c.stderr.String())
	}
	out := filepath.Join(t.TempDir(), "in-use")
	if code := c.do("get", "a", "--out", out); code != 0 || c.stderr.String() != "" {
		t.Fatalf("get: exit %d: %s", code, c.stderr.String())
	}
	lib, err := library.Open(context.Background(), c.data)
	if err != nil {
		t.Fatal(err)
	}
	defer lib.Close()
	if _, err := lib.Trash(context.Background(), "a"); err != nil {
		t.Fatal(err)
	}
	out = filepath.Join(t.TempDir(), "trashed")
	if code := c.do("get", "a", "--out", out); code != 0 {
		t.Fatalf("get from Trash: exit %d: %s", code, c.stderr.String())
	}
	if got := c.stderr.String(); got != "artifacts get: warning: a is in the Trash\n" {
		t.Errorf("stderr %q", got)
	}
	if _, err := os.Stat(filepath.Join(out, "index.md")); err != nil {
		t.Error(err)
	}
}

// Without an app the request stays queued. The app is launched once, except
// with --no-launch or under ART_DATA_DIR.
func TestQueued(t *testing.T) {
	source := write(t, filepath.Join(t.TempDir(), "a.md"), "# A")
	for _, tc := range []struct {
		name     string
		args     []string
		override bool
		launches int32
	}{
		{"launch", nil, false, 1},
		{"no-launch", []string{"--no-launch"}, false, 0},
		{"ART_DATA_DIR", nil, true, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := newCLI(t)
			dir := c.data
			if tc.override {
				c.getenv = func(name string) string {
					if name == datadir.Env {
						return dir
					}
					return ""
				}
				c.userData = func() (string, error) {
					t.Error("asked for the user's data directory")
					return "", errors.New("no")
				}
			}
			args := append([]string{"add", source, "--wait", "120ms"}, tc.args...)
			if code := c.do(args...); code != 3 {
				t.Fatalf("exit %d: %s", code, c.stderr.String())
			}
			if got := c.stdout.String(); !strings.HasPrefix(got, "queued: ") {
				t.Errorf("stdout %q", got)
			}
			if n := c.launches.Load(); n != tc.launches {
				t.Errorf("%d launches, want %d", n, tc.launches)
			}
			ready, err := filepath.Glob(filepath.Join(dir, "inbox", "*.ready"))
			if err != nil || len(ready) != 1 {
				t.Errorf("requests %v, %v", ready, err)
			}
		})
	}
}

// An app that runs is left alone, however long it takes: opening it again would
// bring its library window up over what the user is doing.
func TestRunningAppIsNotLaunched(t *testing.T) {
	c := newCLI(t)
	// The lock the app holds on its data directory while it runs.
	lock, err := appcore.LockFile(filepath.Join(c.data, "artifacts.lock"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { lock.Close() })
	source := write(t, filepath.Join(t.TempDir(), "a.md"), "# A")
	if code := c.do("add", source, "--wait", "120ms"); code != 3 {
		t.Fatalf("exit %d: %s", code, c.stderr.String())
	}
	if n := c.launches.Load(); n != 0 {
		t.Errorf("%d launches of a running app", n)
	}
	// Once it has quit, its lock file stays and means nothing.
	if err := lock.Close(); err != nil {
		t.Fatal(err)
	}
	if code := c.do("add", source, "--wait", "120ms"); code != 3 {
		t.Fatalf("exit %d: %s", code, c.stderr.String())
	}
	if n := c.launches.Load(); n != 1 {
		t.Errorf("%d launches of an app that has quit, want 1", n)
	}
}

func TestRelativeDataDir(t *testing.T) {
	c := newCLI(t)
	c.getenv = func(string) string { return "relative" }
	source := write(t, filepath.Join(t.TempDir(), "a.md"), "# A")
	if code := c.do("add", source); code != 1 || !strings.Contains(c.stderr.String(), "absolute") {
		t.Errorf("exit %d: %s", code, c.stderr.String())
	}
}

// An app that was quitting when the request was sent still holds its lock at
// the first look, and is launched once it has let go.
func TestAppThatQuitsIsLaunched(t *testing.T) {
	c := newCLI(t)
	if err := os.MkdirAll(c.data, 0o700); err != nil {
		t.Fatal(err)
	}
	lock, err := appcore.LockFile(filepath.Join(c.data, "artifacts.lock"))
	if err != nil {
		t.Fatal(err)
	}
	quit := time.AfterFunc(200*time.Millisecond, func() { lock.Close() })
	defer quit.Stop()
	source := write(t, filepath.Join(t.TempDir(), "a.md"), "# A")
	if code := c.do("add", source, "--wait", "600ms"); code != 3 {
		t.Fatalf("exit %d: %s", code, c.stderr.String())
	}
	if n := c.launches.Load(); n != 1 {
		t.Errorf("%d launches, want 1", n)
	}
}
