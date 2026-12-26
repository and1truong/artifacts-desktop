package nav

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"syscall"
	"testing"
)

// version makes <tmp>/v1 with a few files and returns it. secret.html is next to
// it, outside the version.
func version(t *testing.T) string {
	t.Helper()
	tmp := t.TempDir()
	dir := filepath.Join(tmp, "v1")
	if err := os.MkdirAll(filepath.Join(dir, "sub"), 0o700); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"v1/index.html", "v1/a.html", "v1/sub/index.html", "secret.html"} {
		write(t, filepath.Join(tmp, name), "x")
	}
	if err := os.Symlink("../secret.html", filepath.Join(dir, "out.html")); err != nil {
		t.Fatal(err)
	}
	return dir
}

func write(t *testing.T, name, content string) {
	t.Helper()
	if err := os.WriteFile(name, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

// doc is a nav.json with these items.
func doc(items ...string) string {
	return `{"version":1,"items":[` + strings.Join(items, ",") + `]}`
}

func entry(path string) string { return `{"title":"T","path":"` + path + `"}` }

func repeat(item string, n int) []string {
	items := make([]string, n)
	for i := range items {
		items[i] = item
	}
	return items
}

// nested is one item at each depth down to depth.
func nested(depth int) string {
	item := entry("a.html")
	for range depth - 1 {
		item = `{"title":"T","path":"a.html","children":[` + item + `]}`
	}
	return item
}

// padded is a valid nav.json of exactly size bytes.
func padded(size int) string {
	d := doc(entry("a.html"))
	return d + strings.Repeat(" ", size-len(d))
}

func TestLoad(t *testing.T) {
	dir := version(t)
	write(t, filepath.Join(dir, FileName), doc(
		`{"title":"A","path":"./a.html","fragment":"s2","children":[`+entry("sub/")+`]}`,
		entry("sub/../index.html"),
	))
	got, err := Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	want := []Item{
		{Title: "A", Path: "a.html", Fragment: "s2", Children: []Item{{Title: "T", Path: "sub/"}}},
		{Title: "T", Path: "index.html"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %#v, want %#v", got, want)
	}
}

func TestLoadContent(t *testing.T) {
	dir := version(t)
	cases := []struct {
		name, content string
		ok            bool
	}{
		{"no items", doc(), true},
		{"items at the limit", doc(repeat(entry("a.html"), MaxItems)...), true},
		{"too many items", doc(repeat(entry("a.html"), MaxItems+1)...), false},
		{"too many items, nested", doc(append(repeat(entry("a.html"), MaxItems-1), nested(2))...), false},
		{"depth at the limit", doc(nested(MaxDepth)), true},
		{"too deep", doc(nested(MaxDepth + 1)), false},
		{"size at the limit", padded(MaxBytes), true},
		{"too large", padded(MaxBytes + 1), false},

		{"parent", doc(entry("../secret.html")), false},
		{"parent inside", doc(entry("sub/../../secret.html")), false},
		{"parent in a child", doc(`{"title":"T","path":"a.html","children":[` + entry("../secret.html") + `]}`), false},
		{"absolute", doc(entry("/etc/hosts")), false},
		{"backslash", doc(entry(`sub\\index.html`)), false},
		{"backslash parent", doc(entry(`..\\secret.html`)), false},
		{"symlink out", doc(entry("out.html")), false},
		{"NUL", doc(entry(`a.html\u0000`)), false},
		{"URL", doc(entry("https://example.com/")), false},
		{"percent encoded", doc(entry("%2e%2e/secret.html")), false},
		{"query", doc(entry("a.html?x=1")), false},
		{"missing file", doc(entry("b.html")), false},
		{"folder without slash", doc(entry("sub")), false},
		{"root", doc(entry(".")), false},
		{"empty path", doc(entry("")), false},
		{"no path", doc(`{"title":"T"}`), false},

		{"no title", doc(`{"path":"a.html"}`), false},
		{"blank title", doc(`{"title":" ","path":"a.html"}`), false},
		{"unknown field", doc(`{"title":"T","path":"a.html","url":"x"}`), false},
		{"wrong type", doc(`{"title":1,"path":"a.html"}`), false},
		{"no version", `{"items":[]}`, false},
		{"other version", `{"version":2,"items":[]}`, false},
		{"not an object", `[]`, false},
		{"null", `null`, false},
		{"empty", ``, false},
		{"truncated", `{"version":1,`, false},
		{"trailing value", doc() + `{}`, false},
		{"trailing junk", doc() + `]`, false},
		{"deeply nested JSON", strings.Repeat("[", 100_000), false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			write(t, filepath.Join(dir, FileName), c.content)
			items, err := Load(dir)
			if c.ok && err != nil {
				t.Fatal(err)
			}
			if !c.ok && (!errors.Is(err, ErrInvalid) || items != nil) {
				t.Fatalf("got %d items, error %v; want none and ErrInvalid", len(items), err)
			}
		})
	}
}

func TestLoadFile(t *testing.T) {
	cases := []struct {
		name    string
		make    func(name string) error
		invalid bool
	}{
		{"absent", func(string) error { return nil }, false},
		{"folder", func(name string) error { return os.Mkdir(name, 0o700) }, true},
		{"pipe", func(name string) error { return syscall.Mkfifo(name, 0o600) }, true},
		{"symlink out", func(name string) error { return os.Symlink("../secret.html", name) }, true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			dir := version(t)
			if err := c.make(filepath.Join(dir, FileName)); err != nil {
				t.Fatal(err)
			}
			items, err := Load(dir)
			if items != nil || errors.Is(err, ErrInvalid) != c.invalid || (!c.invalid && err != nil) {
				t.Fatalf("got %v, %v", items, err)
			}
		})
	}
	if _, err := Load(filepath.Join(t.TempDir(), "v9")); err == nil {
		t.Error("a missing version folder gave no error")
	}
}
