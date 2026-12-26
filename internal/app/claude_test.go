package app

// Claude is a script of the test here, never the real one.

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"devtools/artifacts/internal/agent"
	"devtools/artifacts/internal/library"
)

// claudeDeps are testDeps whose claude is a script in dir. It waits for a file
// "go" while there is one "wait", then prints the file "answer".
func claudeDeps(t *testing.T) (c *Claude, d *Deps, dir string) {
	t.Helper()
	h, d := testDeps(t)
	dir = t.TempDir()
	t.Setenv("HOME", dir)
	t.Setenv("SHELL", filepath.Join(dir, "no-shell"))
	// What a run makes on the way, to see that it is removed.
	t.Setenv("TMPDIR", t.TempDir())
	script := `#!/bin/sh
cd '` + dir + `' || exit 1
if [ "$1" = --help ]; then
	for f in --print --output-format --no-session-persistence --safe-mode --tools --strict-mcp-config --system-prompt --model; do
		echo "  $f"
	done
	exit 0
fi
/bin/cat > prompt
echo $$ > pid
if [ -f wait ]; then while [ ! -f go ]; do /bin/sleep 0.05; done; fi
/bin/cat answer
`
	path := filepath.Join(dir, "claude")
	if err := os.WriteFile(path, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	d.Agent = agent.New(agent.Options{ClaudePath: path, Timeout: time.Minute})
	c = NewClaude(h)
	t.Cleanup(func() { StopClaude(c) })
	return c, d, dir
}

func answer(t *testing.T, dir, text string) {
	t.Helper()
	data, err := json.Marshal(map[string]any{"type": "result", "subtype": "success", "result": text})
	if err != nil {
		t.Fatal(err)
	}
	put(t, dir, "answer", string(data))
}

func put(t *testing.T, dir, name, content string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

// running waits until claude has its prompt, and returns its process.
func running(t *testing.T, dir string) int {
	t.Helper()
	for range 200 {
		data, _ := os.ReadFile(filepath.Join(dir, "pid"))
		if pid, err := strconv.Atoi(strings.TrimSpace(string(data))); err == nil {
			return pid
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatal("claude did not start")
	return 0
}

// nothingPublished checks that the library holds what it held: count
// artifacts, each at version 1.
func nothingPublished(t *testing.T, d *Deps, count int) {
	t.Helper()
	list, err := d.Library.List(context.Background())
	if err != nil || len(list) != count || slices.ContainsFunc(list, func(a library.Artifact) bool { return a.Version != 1 }) {
		t.Errorf("%+v, %v", list, err)
	}
	if left, _ := os.ReadDir(os.Getenv("TMPDIR")); len(left) != 0 {
		t.Errorf("left behind: %v", left)
	}
}

func TestClaude(t *testing.T) {
	ctx := context.Background()
	c, d, dir := claudeDeps(t)
	answer(t, dir, "=== file: index.html ===\n<title>Release</title><p>one</p>\n=== file: .env ===\nx\n=== end ===")

	var stages []string
	report := func(s string) { stages = append(stages, s) }
	// A name claude may not write at all.
	if _, err := c.create(ctx, ClaudeCreate{Brief: "a list"}, report); !errors.Is(err, agent.ErrBadAnswer) {
		t.Fatalf("hidden file: %v", err)
	}
	nothingPublished(t, d, 0)

	stages = nil
	answer(t, dir, "=== file: index.html ===\n<title>Release</title><p>one</p>\n=== file: server.key ===\nx\n=== end ===")
	made, err := c.create(ctx, ClaudeCreate{Brief: "a\nrelease   list"}, report)
	if err != nil {
		t.Fatal(err)
	}
	a := made.Artifact
	if a.Title != "Release" || a.Version != 1 || a.Network || !slices.Equal(stages, []string{stageAsking, stageSaving}) {
		t.Errorf("%+v, %q", a, stages)
	}
	// What the import leaves out is told.
	if !strings.Contains(strings.Join(made.Notes, " "), "server.key") {
		t.Errorf("notes: %q", made.Notes)
	}
	if v, err := d.Library.Version(ctx, a.ID, 1); err != nil || v.Author != library.AuthorAgent || v.Note != "a release list" {
		t.Errorf("%+v, %v", v, err)
	}
	nothingPublished(t, d, 1)

	if _, err := d.Library.SetNetwork(ctx, a.ID, true); err != nil {
		t.Fatal(err)
	}
	answer(t, dir, "=== file: index.html ===\n<title>Release</title><p>two</p>\n=== end ===")
	revised, err := c.revise(ctx, a.ID, "say two", report)
	if err != nil || revised.Artifact.Version != 2 || revised.Artifact.Network {
		t.Fatalf("%+v, %v", revised, err)
	}
	if page, err := os.ReadFile(filepath.Join(d.Library.VersionDir(a.ID, 2), "index.html")); err != nil || !strings.Contains(string(page), "two") {
		t.Errorf("%q, %v", page, err)
	}
	if prompt, err := os.ReadFile(filepath.Join(dir, "prompt")); err != nil || !strings.Contains(string(prompt), "<p>one</p>") {
		t.Errorf("the current files were not sent: %v", err)
	}

	if _, err := d.Library.Trash(ctx, a.ID); err != nil {
		t.Fatal(err)
	}
	stages = nil
	if _, err := c.revise(ctx, a.ID, "x", report); !errors.Is(err, library.ErrInTrash) || len(stages) != 0 {
		t.Errorf("trashed: %v, %q", err, stages)
	}
}

func TestClaudeRunsThatPublishNothing(t *testing.T) {
	ctx := context.Background()
	c, d, dir := claudeDeps(t)
	a := create(t, d, library.AuthorUser, "page.html", "x")
	silent := func(string) {}

	answer(t, dir, "Sure! Here it is.")
	if _, err := c.revise(ctx, a.ID, "x", silent); !errors.Is(err, agent.ErrBadAnswer) {
		t.Errorf("bad answer: %v", err)
	}
	nothingPublished(t, d, 1)

	answer(t, dir, "=== file: index.html ===\ny\n=== end ===")
	put(t, dir, "wait", "")
	os.Remove(filepath.Join(dir, "pid"))
	cancelled, cancel := context.WithCancel(ctx)
	failed := make(chan error)
	go func() {
		_, err := c.create(cancelled, ClaudeCreate{Brief: "x"}, silent)
		failed <- err
	}()
	running(t, dir)
	cancel()
	if err := <-failed; !errors.Is(err, context.Canceled) {
		t.Errorf("cancelled: %v", err)
	}
	nothingPublished(t, d, 1)

	// The artifact moves on while claude writes: what it wrote is the version
	// after that one.
	var revised ArtifactCreated
	// during runs a revision, and change while claude writes it.
	during := func(change func() error) error {
		t.Helper()
		os.Remove(filepath.Join(dir, "go"))
		os.Remove(filepath.Join(dir, "pid"))
		go func() {
			var err error
			revised, err = c.revise(ctx, a.ID, "say y", silent)
			failed <- err
		}()
		running(t, dir)
		if err := change(); err != nil {
			t.Fatal(err)
		}
		put(t, dir, "go", "")
		return <-failed
	}
	err := during(func() error {
		_, _, err := d.Library.Revise(ctx, a.ID, library.Revision{Paths: upload(t, "page.html", "z"), Author: library.AuthorUser})
		return err
	})
	if err != nil || revised.Artifact.Version != 3 || !strings.Contains(strings.Join(revised.Notes, " "), "made from version 1") {
		t.Errorf("stale: %+v, %v", revised, err)
	}
	if v, err := d.Library.Version(ctx, a.ID, 3); err != nil || v.Note != "say y (made from version 1)" || v.Author != library.AuthorAgent {
		t.Errorf("%+v, %v", v, err)
	}
	// What was published meanwhile is kept.
	if page, err := os.ReadFile(filepath.Join(d.Library.VersionDir(a.ID, 2), "index.html")); err != nil || string(page) != "z" {
		t.Errorf("%q, %v", page, err)
	}

	// Moved to Trash, or deleted, while claude writes: it is not revived.
	err = during(func() error { _, err := d.Library.Trash(ctx, a.ID); return err })
	if !errors.Is(err, library.ErrInTrash) {
		t.Errorf("trashed during the run: %v", err)
	}
	if got, err := d.Library.Get(ctx, a.ID); err != nil || got.Version != 3 || got.DeletedAt == 0 {
		t.Errorf("%+v, %v", got, err)
	}
	if _, err := d.Library.Untrash(ctx, a.ID); err != nil {
		t.Fatal(err)
	}
	err = during(func() error {
		if _, err := d.Library.Trash(ctx, a.ID); err != nil {
			return err
		}
		return d.Library.Delete(ctx, a.ID)
	})
	if !errors.Is(err, library.ErrNotFound) {
		t.Errorf("deleted during the run: %v", err)
	}

	// Quitting kills claude, and starts no other.
	os.Remove(filepath.Join(dir, "go"))
	os.Remove(filepath.Join(dir, "pid"))
	go func() {
		_, err := c.create(ctx, ClaudeCreate{Brief: "x"}, silent)
		failed <- err
	}()
	pid := running(t, dir)
	StopClaude(c)
	if err := syscall.Kill(pid, 0); !errors.Is(err, syscall.ESRCH) {
		t.Errorf("claude is still there: %v", err)
	}
	if err := <-failed; !errors.Is(err, context.Canceled) {
		t.Errorf("quit: %v", err)
	}
	if _, err := c.create(ctx, ClaudeCreate{Brief: "x"}, silent); !errors.Is(err, errQuitting) {
		t.Errorf("after quit: %v", err)
	}
}
