//go:build unix

package agent

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"
)

// fake is a claude of the test: a script that knows the flags, notes its
// arguments and prompt, and prints what answer put there. The real one is never
// run: a configured path is the only one looked at.
type fake struct {
	t    *testing.T
	dir  string
	path string
}

func newFake(t *testing.T) fake {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("HOME", dir)
	t.Setenv("SHELL", filepath.Join(dir, "no-shell"))
	script := `#!/bin/sh
cd '` + dir + `' || exit 1
if [ "$1" = --help ]; then
	for f in --print --output-format --no-session-persistence --safe-mode --tools --strict-mcp-config --system-prompt --model; do
		echo "  $f"
	done
	exit 0
fi
printf '%s\n' "$@" > args
/bin/cat > prompt
[ -f sleep ] && exec /bin/sleep 30
/bin/cat answer
`
	f := fake{t, dir, filepath.Join(dir, "claude")}
	if err := os.WriteFile(f.path, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	return f
}

func (f fake) agent() *Agent { return New(Options{ClaudePath: f.path, Timeout: time.Minute}) }

func (f fake) answer(text string) {
	f.t.Helper()
	data, err := json.Marshal(map[string]any{"type": "result", "subtype": "success", "result": text})
	if err != nil {
		f.t.Fatal(err)
	}
	write(f.t, filepath.Join(f.dir, "answer"), string(data))
}

func (f fake) read(name string) string {
	data, _ := os.ReadFile(filepath.Join(f.dir, name))
	return string(data)
}

func write(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestParse(t *testing.T) {
	files, err := parse("\n=== file: index.html ===\r\n<p>a</p>\n\n=== file: a/b.js ===\nx\n=== end ===\n\n", nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(files) != 2 || files[0].Path != "index.html" || string(files[0].Data) != "<p>a</p>\n\n" ||
		files[1].Path != "a/b.js" || string(files[1].Data) != "x\n" {
		t.Errorf("files = %q", files)
	}
}

func TestParseRefuses(t *testing.T) {
	block := func(paths ...string) string {
		var b strings.Builder
		for _, p := range paths {
			b.WriteString("=== file: " + p + " ===\nx\n")
		}
		return b.String() + "=== end ===\n"
	}
	bad := map[string]string{
		"empty":             "",
		"no block":          "Here you are.",
		"text before":       "Sure:\n" + block("index.html"),
		"fence around":      "```\n" + block("index.html") + "```\n",
		"text after":        block("index.html") + "Done.\n",
		"block after end":   block("index.html") + block("a.js"),
		"no end marker":     "=== file: index.html ===\nx\n",
		"no entry":          block("a.html"),
		"entry in a folder": block("a/index.html"),
		"duplicate":         block("index.html", "index.html"),
		"case duplicate":    block("index.html", "A.js", "a.js"),
		"NFD duplicate":     block("index.html", "\u00e9.js", "e\u0301.js"),
		"file and folder":   block("index.html", "a", "a/b"),
		"folder and file":   block("index.html", "a/b", "a"),
	}
	for _, p := range []string{
		"", ".", "..", "../x", "a/../../x", "/etc/passwd", `a\b`, "a//b", "a/", "./a", "C:x", " a", "a\x00b", "a\tb",
		".env", "a/.git/config", "node_modules/x.js", "__MACOSX/x",
		strings.Repeat("a", 241), strings.Repeat("a/", 16) + "a",
	} {
		bad["path "+p] = block("index.html", p)
	}
	for name, text := range bad {
		if files, err := parse(text, nil); !errors.Is(err, ErrBadAnswer) || files != nil {
			t.Errorf("%s: %q, %v", name, files, err)
		}
	}
	if _, err := parse(block("index.html", "Logo.png"), []string{"logo.png"}); !errors.Is(err, ErrBadAnswer) {
		t.Errorf("a kept file named: %v", err)
	}
}

func TestCreate(t *testing.T) {
	f := newFake(t)
	f.answer("=== file: index.html ===\n<h1>Hi</h1>\n=== file: a/b.css ===\np{}\n=== end ===")
	got, err := f.agent().Create(context.Background(), Request{Text: "a greeting", Language: "Vietnamese"})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"a greeting", "Output language: Vietnamese"} {
		if !strings.Contains(f.read("prompt"), want) {
			t.Errorf("the prompt has no %q", want)
		}
	}
	args := f.read("args")
	for _, want := range []string{"--tools\n\n", "--model\nsonnet\n", "=== end ===", "# Writing an artifact", "nav.json"} {
		if !strings.Contains(args, want) {
			t.Errorf("the arguments have no %q", want)
		}
	}
	dir := filepath.Join(t.TempDir(), "out")
	if err := got.Write(dir); err != nil {
		t.Fatal(err)
	}
	if data, err := os.ReadFile(filepath.Join(dir, "a", "b.css")); err != nil || string(data) != "p{}\n" {
		t.Errorf("b.css = %q, %v", data, err)
	}
	if err := got.Write(dir); err == nil {
		t.Error("wrote into a folder that exists")
	}
}

func TestWriteStaysInside(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "out")
	r := Result{Files: []File{{Path: "index.html"}, {Path: "../escape"}}}
	if err := r.Write(dir); err == nil {
		t.Fatal("no error")
	}
	for _, p := range []string{dir, filepath.Join(root, "escape")} {
		if _, err := os.Lstat(p); !os.IsNotExist(err) {
			t.Errorf("%s is there: %v", p, err)
		}
	}
}

func TestRevise(t *testing.T) {
	f := newFake(t)
	old := t.TempDir()
	write(t, filepath.Join(old, "index.html"), "<p>old</p>")
	write(t, filepath.Join(old, "img", "a.png"), "\x89PNG\x00")
	f.answer("=== file: index.html ===\n<p>new</p>\n=== end ===\n")
	got, err := f.agent().Revise(context.Background(), old, Request{Text: "say new"})
	if err != nil {
		t.Fatal(err)
	}
	prompt := f.read("prompt")
	for _, want := range []string{"=== file: index.html ===\n<p>old</p>\n=== end ===\n", `"img/a.png"`, "say new", "Output language: "} {
		if !strings.Contains(prompt, want) {
			t.Errorf("the prompt has no %q:\n%s", want, prompt)
		}
	}
	if !slices.Equal(got.Kept, []string{"img/a.png"}) {
		t.Errorf("kept = %v", got.Kept)
	}
	dir := filepath.Join(t.TempDir(), "out")
	if err := got.Write(dir); err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]string{"index.html": "<p>new</p>\n", "img/a.png": "\x89PNG\x00"} {
		if data, err := os.ReadFile(filepath.Join(dir, name)); err != nil || string(data) != want {
			t.Errorf("%s = %q, %v", name, data, err)
		}
	}
}

func TestReviseRefuses(t *testing.T) {
	f := newFake(t)
	revise := func(content string) error {
		dir := t.TempDir()
		write(t, filepath.Join(dir, "index.md"), content)
		_, err := f.agent().Revise(context.Background(), dir, Request{Text: "x"})
		return err
	}
	if err := revise(strings.Repeat("a", maxSourceBytes+1)); !errors.Is(err, ErrTooLarge) {
		t.Errorf("too large: %v", err)
	}
	if err := revise("# T\n=== end ===\n"); err == nil || !strings.Contains(err.Error(), "file marker") {
		t.Errorf("marker: %v", err)
	}
	if f.read("prompt") != "" {
		t.Error("claude was run")
	}
	f.answer("=== file: index.md ===\n# T\n=== end ===\n")
	if err := revise(strings.Repeat("a", maxSourceBytes)); err != nil {
		t.Errorf("at the cap: %v", err)
	}
}

// A file that is not regular would be left out of the next version unnoticed.
func TestReviseRefusesNonRegular(t *testing.T) {
	f := newFake(t)
	f.answer("=== file: index.html ===\nx\n=== end ===\n")
	for name, put := range map[string]func(path string) error{
		"symlink": func(path string) error { return os.Symlink("index.html", path) },
		"fifo":    func(path string) error { return syscall.Mkfifo(path, 0o600) },
	} {
		dir := t.TempDir()
		write(t, filepath.Join(dir, "index.html"), "<p>old</p>")
		if err := put(filepath.Join(dir, "odd.js")); err != nil {
			t.Fatal(err)
		}
		_, err := f.agent().Revise(context.Background(), dir, Request{Text: "x"})
		if err == nil || !strings.Contains(err.Error(), `"odd.js"`) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if f.read("prompt") != "" {
		t.Error("claude was run")
	}
}

func TestEnds(t *testing.T) {
	f := newFake(t)
	if _, err := f.agent().Create(context.Background(), Request{Text: " "}); !errors.Is(err, ErrNoRequest) {
		t.Errorf("no brief: %v", err)
	}
	write(t, filepath.Join(f.dir, "sleep"), "")
	short := New(Options{ClaudePath: f.path, Timeout: 2 * time.Second})
	if _, err := short.Create(context.Background(), Request{Text: "x"}); !errors.Is(err, ErrTimeout) {
		t.Errorf("time limit: %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	time.AfterFunc(time.Second, cancel)
	if _, err := f.agent().Create(ctx, Request{Text: "x"}); !errors.Is(err, context.Canceled) {
		t.Errorf("cancelled: %v", err)
	}
}

func TestLoadOptions(t *testing.T) {
	home := func() (string, error) { return "/home/u", nil }
	dir := t.TempDir()
	if got, err := LoadOptions(dir, home); err != nil || got != (Options{}) {
		t.Errorf("no file: %+v, %v", got, err)
	}
	config := filepath.Join(dir, ConfigName)
	write(t, config, "claude_path: ~/bin/claude\nagent_model: opus\n")
	want := Options{ClaudePath: filepath.Join("/home/u", "bin", "claude"), Model: "opus"}
	if got, err := LoadOptions(dir, home); err != nil || got != want {
		t.Errorf("got %+v, %v", got, err)
	}
	for _, bad := range []string{"model: opus\n", "claude_path: bin/claude\n", "agent_model: a\n---\nagent_model: b\n"} {
		write(t, config, bad)
		if _, err := LoadOptions(dir, home); err == nil {
			t.Errorf("%q was accepted", bad)
		}
	}
}
