package library

import (
	"bytes"
	"context"
	"errors"
	"io"
	"io/fs"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"testing"
	"time"

	"devtools/core/artifactfs"
	"devtools/core/store"
)

var ctx = context.Background()

func open(t *testing.T, dir string) *Library {
	t.Helper()
	l, err := Open(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	return l
}

func newLibrary(t *testing.T) *Library {
	t.Helper()
	return open(t, filepath.Join(t.TempDir(), "data"))
}

// file writes a file to import into its own temp dir.
func file(t *testing.T, name, content string) []string {
	t.Helper()
	path := filepath.Join(t.TempDir(), name)
	write(t, path, content)
	return []string{path}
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

func create(t *testing.T, l *Library, req New) Artifact {
	t.Helper()
	if req.Paths == nil {
		req.Paths = file(t, "page.html", "<title>Page</title><p>one</p>")
	}
	if req.Author == "" {
		req.Author = AuthorUser
	}
	a, _, err := l.Create(ctx, req)
	if err != nil {
		t.Fatal(err)
	}
	return a
}

func revise(t *testing.T, l *Library, id, content, author string) Artifact {
	t.Helper()
	a, _, err := l.Revise(ctx, id, Revision{Paths: file(t, "page.html", content), Author: author})
	if err != nil {
		t.Fatal(err)
	}
	return a
}

func read(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func wantErr(t *testing.T, err, want error) {
	t.Helper()
	if !errors.Is(err, want) {
		t.Errorf("err = %v, want %v", err, want)
	}
}

func wantGone(t *testing.T, path string) {
	t.Helper()
	if _, err := os.Lstat(path); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("%s is still there (%v)", path, err)
	}
}

func count(t *testing.T, l *Library, table string) (n int) {
	t.Helper()
	if err := l.DB().QueryRow("SELECT count(*) FROM " + table).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func wantEmptyStaging(t *testing.T, l *Library) {
	t.Helper()
	entries, err := os.ReadDir(l.stagingDir())
	if err != nil || len(entries) != 0 {
		t.Errorf("staging = %v, %v", entries, err)
	}
}

func TestCreate(t *testing.T) {
	l := newLibrary(t)
	a := create(t, l, New{Paths: file(t, "notes.md", "# Đường dẫn\n\ntext\n"), Tags: []string{"B", "a"}, Description: " d "})
	if a.ID != "duong-dan" || a.Title != "Đường dẫn" || a.Version != 1 || a.Kind != "md" || a.Entry != "index.md" {
		t.Errorf("artifact = %+v", a)
	}
	if !slices.Equal(a.Tags, []string{"a", "b"}) || a.Description != "d" || a.OwnWindow || !a.Network {
		t.Errorf("artifact = %+v", a)
	}
	if a.MDPreview == nil || a.OriginName != "notes.md" || a.Files != 1 {
		t.Errorf("artifact = %+v", a)
	}
	if got := read(t, filepath.Join(l.VersionDir(a.ID, 1), "index.md")); got != "# Đường dẫn\n\ntext\n" {
		t.Errorf("content = %q", got)
	}
	text, truncated, err := l.Source(ctx, a.ID, 0)
	if err != nil || truncated || text != "# Đường dẫn\n\ntext\n" {
		t.Errorf("source = %q, %v, %v", text, truncated, err)
	}
	for author, want := range map[string]bool{AuthorUser: true, AuthorImport: true, AuthorCLI: false, AuthorAgent: false} {
		if got := create(t, l, New{Author: author}).Network; got != want {
			t.Errorf("network of %s = %v", author, got)
		}
	}
	_, _, err = l.Create(ctx, New{Paths: file(t, "a.html", "<p>x"), Author: "web"})
	wantErr(t, err, ErrBadAuthor)
	list, err := l.List(ctx)
	if err != nil || len(list) != 5 {
		t.Errorf("list = %d, %v", len(list), err)
	}
	wantEmptyStaging(t, l)
}

func TestCreateInFolderAndCollection(t *testing.T) {
	l := newLibrary(t)
	for _, q := range []string{
		"INSERT INTO folders (id, name, name_key) VALUES (7, 'F', 'f')",
		"INSERT INTO collections (id, name, name_key) VALUES (3, 'C', 'c')",
	} {
		if _, err := l.DB().Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	a := create(t, l, New{FolderID: 7, CollectionID: 3})
	b := create(t, l, New{CollectionID: 3})
	if a.FolderID != 7 || b.FolderID != 0 {
		t.Errorf("folders = %d, %d", a.FolderID, b.FolderID)
	}
	var position int
	if err := l.DB().QueryRow("SELECT position FROM collection_items WHERE artifact_id = ?", b.ID).Scan(&position); err != nil || position != 1 {
		t.Errorf("position = %d, %v", position, err)
	}
	_, _, err := l.Create(ctx, New{Paths: file(t, "x.html", "<p>x"), Author: AuthorCLI, FolderID: 99, RequestID: "r"})
	wantErr(t, err, ErrNoFolder)
	_, _, err = l.Create(ctx, New{Paths: file(t, "x.html", "<p>x"), Author: AuthorCLI, CollectionID: 99, RequestID: "r"})
	wantErr(t, err, ErrNoCollection)
	// Nothing is left of the two refused.
	entries, err := os.ReadDir(l.ItemsDir())
	if err != nil || len(entries) != 2 || count(t, l, "artifacts") != 2 || count(t, l, "requests") != 0 {
		t.Errorf("items = %v, %v", entries, err)
	}
}

func TestReviseAndRestoreVersion(t *testing.T) {
	l := newLibrary(t)
	a := create(t, l, New{Title: "Kept", Tags: []string{"t"}})
	b := revise(t, l, a.ID, "<p>two</p>", AuthorUser)
	if b.Version != 2 || !b.Network || b.Title != "Kept" || !slices.Equal(b.Tags, []string{"t"}) {
		t.Errorf("after the user: %+v", b)
	}
	if c := revise(t, l, a.ID, "<p>three</p>", AuthorCLI); c.Network {
		t.Error("a CLI revision kept the network")
	}
	// A user's revision does not switch it back on.
	if c := revise(t, l, a.ID, "<p>four</p>", AuthorUser); c.Network {
		t.Error("the network came back")
	}
	if _, err := l.SetNetwork(ctx, a.ID, true); err != nil {
		t.Fatal(err)
	}
	if c := revise(t, l, a.ID, "<p>five</p>", AuthorAgent); c.Network {
		t.Error("an agent revision kept the network")
	}

	_, _, err := l.Revise(ctx, a.ID, Revision{Paths: file(t, "x.html", "<p>x"), Author: AuthorCLI, Base: 2})
	var stale *StaleError
	if !errors.As(err, &stale) || stale.Base != 2 || stale.Current != 5 {
		t.Errorf("stale: %v", err)
	}
	if _, _, err := l.Revise(ctx, a.ID, Revision{Paths: file(t, "n.md", "# md\n"), Author: AuthorCLI, Base: 5, Note: "as text"}); err != nil {
		t.Fatal(err)
	}

	if _, err := l.SetNetwork(ctx, a.ID, true); err != nil {
		t.Fatal(err)
	}
	r, err := l.RestoreVersion(ctx, a.ID, 2, "back")
	if err != nil {
		t.Fatal(err)
	}
	if r.Version != 7 || r.Kind != "html" || r.Network {
		t.Errorf("restored: %+v", r)
	}
	if got := read(t, filepath.Join(l.VersionDir(a.ID, 7), "index.html")); got != "<p>two</p>" {
		t.Errorf("content = %q", got)
	}
	versions, err := l.Versions(ctx, a.ID)
	if err != nil || len(versions) != 7 {
		t.Fatalf("versions = %d, %v", len(versions), err)
	}
	if v := versions[0]; v.N != 7 || v.Author != AuthorUser || v.Note != "back" || v.MDPreview != nil {
		t.Errorf("version 7: %+v", v)
	}
	if v := versions[1]; v.Kind != "md" || v.MDPreview == nil || v.Note != "as text" || v.Author != AuthorCLI {
		t.Errorf("version 6: %+v", v)
	}
	record, ok, err := l.FindVersion(ctx, a.ID, 6)
	if err != nil || !ok || record.Dir != "v6" || record.Entry != "index.md" || record.TSX {
		t.Errorf("record = %+v, %v, %v", record, ok, err)
	}
	if record, ok, err = l.Find(ctx, a.ID); err != nil || !ok || record.Dir != "v7" || record.Title != "Kept" {
		t.Errorf("record = %+v, %v, %v", record, ok, err)
	}
	if _, ok, err := l.FindVersion(ctx, a.ID, 8); ok || err != nil {
		t.Errorf("version 8: %v, %v", ok, err)
	}
	_, err = l.RestoreVersion(ctx, a.ID, 8, "")
	wantErr(t, err, ErrNoVersion)
	_, err = l.RestoreVersion(ctx, a.ID, 0, "")
	wantErr(t, err, ErrNoVersion)
	_, _, err = l.Revise(ctx, "nothing", Revision{Paths: file(t, "x.html", "<p>x"), Author: AuthorUser})
	wantErr(t, err, ErrNotFound)
	wantEmptyStaging(t, l)
}

// Through the real handler: the webview asks again with the time of the copy it
// has, and must not be told that it is still good.
func TestVersionsAreNotServedStale(t *testing.T) {
	l := newLibrary(t)
	// Frozen: every version is made within one second.
	now := time.Now()
	l.now = func() time.Time { return now }
	folder := t.TempDir()
	write(t, filepath.Join(folder, "index.html"), "<p>one</p>")
	write(t, filepath.Join(folder, "sub", "a.js"), "1")
	// A source older than anything.
	old := time.Date(2000, 1, 1, 0, 0, 0, 0, time.UTC)
	if err := os.Chtimes(filepath.Join(folder, "sub", "a.js"), old, old); err != nil {
		t.Fatal(err)
	}
	a := create(t, l, New{Paths: []string{folder}})

	key, err := l.OriginKey(ctx)
	if err != nil {
		t.Fatal(err)
	}
	origin, err := artifactfs.NewOriginKey(key)
	if err != nil {
		t.Fatal(err)
	}
	handler := artifactfs.Handler(func() (artifactfs.Source, bool) {
		return artifactfs.Source{Items: l.ItemsDir(), Find: l.Find, Key: origin}, true
	})
	since := map[string]string{}
	get := func(path, want string) {
		t.Helper()
		r := httptest.NewRequest(http.MethodGet, "artifact://"+origin.Host(a.ID)+"/a/"+a.ID+"/"+path, nil)
		if since[path] != "" {
			r.Header.Set("If-Modified-Since", since[path])
		}
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		body, _ := io.ReadAll(w.Body)
		if w.Code != http.StatusOK || string(body) != want {
			t.Errorf("%q: %d %q, want %q", path, w.Code, body, want)
		}
		since[path] = w.Header().Get("Last-Modified")
	}
	get("", "<p>one</p>")
	get("sub/a.js", "1")

	write(t, filepath.Join(folder, "index.html"), "<p>two</p>")
	write(t, filepath.Join(folder, "sub", "a.js"), "2")
	if _, _, err := l.Revise(ctx, a.ID, Revision{Paths: []string{folder}, Author: AuthorUser}); err != nil {
		t.Fatal(err)
	}
	get("", "<p>two</p>")
	get("sub/a.js", "2")

	// The clock was set back.
	now = now.Add(-time.Hour)
	if _, err := l.RestoreVersion(ctx, a.ID, 1, ""); err != nil {
		t.Fatal(err)
	}
	get("", "<p>one</p>")
	get("sub/a.js", "1")
}

func TestRequests(t *testing.T) {
	l := newLibrary(t)
	paths := file(t, "page.html", "<p>x</p>")
	a := create(t, l, New{Paths: paths, Author: AuthorCLI, RequestID: "one"})
	_, _, err := l.Create(ctx, New{Paths: paths, Author: AuthorCLI, RequestID: "one"})
	wantErr(t, err, ErrRequestApplied)
	_, _, err = l.Revise(ctx, a.ID, Revision{Paths: paths, Author: AuthorCLI, RequestID: "one"})
	wantErr(t, err, ErrRequestApplied)
	// A replay is told apart before the base, which has moved on by then.
	rev := Revision{Paths: paths, Author: AuthorCLI, RequestID: "two", Base: 1}
	if _, _, err := l.Revise(ctx, a.ID, rev); err != nil {
		t.Fatal(err)
	}
	_, _, err = l.Revise(ctx, a.ID, rev)
	wantErr(t, err, ErrRequestApplied)
	applied, ok, err := l.Request(ctx, "two")
	if err != nil || !ok || applied != (Applied{ArtifactID: a.ID, Version: 2}) {
		t.Errorf("request = %+v, %v, %v", applied, ok, err)
	}
	if _, ok, err := l.Request(ctx, "three"); ok || err != nil {
		t.Errorf("unknown request: %v, %v", ok, err)
	}
	if count(t, l, "artifacts") != 1 || count(t, l, "versions") != 2 {
		t.Error("a replay changed the library")
	}
}

func TestUpdateAndFlags(t *testing.T) {
	l := newLibrary(t)
	a := create(t, l, New{Tags: []string{"old"}})
	title, tags := " New ", []string{"x"}
	b, err := l.Update(ctx, a.ID, Patch{Title: &title, Tags: &tags})
	if err != nil || b.Title != "New" || !slices.Equal(b.Tags, tags) || b.ID != a.ID {
		t.Errorf("update = %+v, %v", b, err)
	}
	empty := ""
	if _, err := l.Update(ctx, a.ID, Patch{Title: &empty}); err == nil {
		t.Error("an empty title was taken")
	}
	if b, err = l.SetOwnWindow(ctx, a.ID, true); err != nil || !b.OwnWindow {
		t.Errorf("own window: %+v, %v", b, err)
	}
	if got := revise(t, l, a.ID, "<p>2</p>", AuthorCLI); !got.OwnWindow {
		t.Error("a revision dropped own window")
	}
	if b, err = l.SetOwnWindow(ctx, a.ID, false); err != nil || b.OwnWindow {
		t.Errorf("own window: %+v, %v", b, err)
	}
	if b, err = l.SetNetwork(ctx, a.ID, false); err != nil || b.Network {
		t.Errorf("network: %+v, %v", b, err)
	}
	_, err = l.SetNetwork(ctx, "../x", true)
	wantErr(t, err, ErrBadID)
}

func TestTrashAndDelete(t *testing.T) {
	l := newLibrary(t)
	var changes []Change
	l.SetChangeHook(func(c Change) {
		changes = append(changes, c)
		// The hook may call the library.
		if _, err := l.List(ctx); err != nil {
			t.Error(err)
		}
	})
	a := create(t, l, New{Title: "Same", Tags: []string{"t"}})
	wantErr(t, l.Delete(ctx, a.ID), ErrNotInTrash)
	_, err := l.Untrash(ctx, a.ID)
	wantErr(t, err, ErrNotInTrash)
	b, err := l.Trash(ctx, a.ID)
	if err != nil || b.DeletedAt == 0 {
		t.Fatalf("trash: %+v, %v", b, err)
	}
	_, err = l.Trash(ctx, a.ID)
	wantErr(t, err, ErrInTrash)
	_, err = l.SetNetwork(ctx, a.ID, false)
	wantErr(t, err, ErrInTrash)
	_, _, err = l.Revise(ctx, a.ID, Revision{Paths: file(t, "x.html", "<p>x"), Author: AuthorUser})
	wantErr(t, err, ErrInTrash)
	_, err = l.RestoreVersion(ctx, a.ID, 1, "")
	wantErr(t, err, ErrInTrash)
	list, _ := l.List(ctx)
	trash, _ := l.ListTrash(ctx)
	if len(list) != 0 || len(trash) != 1 {
		t.Errorf("list %d, trash %d", len(list), len(trash))
	}
	if b, err = l.Untrash(ctx, a.ID); err != nil || b.DeletedAt != 0 || !b.Network {
		t.Errorf("untrash: %+v, %v", b, err)
	}
	if _, err := l.Trash(ctx, a.ID); err != nil {
		t.Fatal(err)
	}
	if err := l.Delete(ctx, a.ID); err != nil {
		t.Fatal(err)
	}
	wantGone(t, filepath.Join(l.ItemsDir(), a.ID))
	_, err = l.Get(ctx, a.ID)
	wantErr(t, err, ErrNotFound)
	for _, table := range []string{"versions", "artifact_tags"} {
		if n := count(t, l, table); n != 0 {
			t.Errorf("%s has %d rows", table, n)
		}
	}
	if c := create(t, l, New{Title: "Same"}); c.ID != "same-2" {
		t.Errorf("id = %s, the old one must not be given again", c.ID)
	}
	want := []Change{{a.ID, OpCreate}, {a.ID, OpTrash}, {a.ID, OpUntrash}, {a.ID, OpTrash}, {a.ID, OpDelete}, {"same-2", OpCreate}}
	if !slices.Equal(changes, want) {
		t.Errorf("changes = %v", changes)
	}
}

func TestCrashCleanup(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "data")
	l := open(t, dir)
	a := create(t, l, New{})
	revise(t, l, a.ID, "<p>2</p>", AuthorUser)
	l.Close()

	leftovers := []string{
		filepath.Join(dir, "staging", "v-1", "content", "index.html"),
		filepath.Join(dir, "items", a.ID, "v3", "index.html"),
		filepath.Join(dir, "items", "no-row", "v1", "index.html"),
	}
	for _, path := range leftovers {
		write(t, path, "x")
	}
	// Not ours to remove.
	kept := filepath.Join(dir, "items", a.ID, "note.txt")
	write(t, kept, "x")

	l = open(t, dir)
	wantEmptyStaging(t, l)
	wantGone(t, filepath.Join(dir, "items", a.ID, "v3"))
	wantGone(t, filepath.Join(dir, "items", "no-row"))
	// Moved, not removed.
	orphan(t, dir, a.ID, "v3", "index.html")
	orphan(t, dir, "no-row", "v1", "index.html")
	read(t, kept)
	read(t, filepath.Join(l.VersionDir(a.ID, 1), "index.html"))
	read(t, filepath.Join(l.VersionDir(a.ID, 2), "index.html"))

	// A leftover made while running is replaced by the next version.
	write(t, filepath.Join(l.VersionDir(a.ID, 3), "stale.txt"), "x")
	if b := revise(t, l, a.ID, "<p>3</p>", AuthorUser); b.Version != 3 {
		t.Errorf("version = %d", b.Version)
	}
	wantGone(t, filepath.Join(l.VersionDir(a.ID, 3), "stale.txt"))
	orphan(t, dir, a.ID, "v3", "stale.txt")
}

// orphan returns the content of the one file set aside from items/<path>.
// A Trash that lands while a version is being published, after the check made
// before the files are moved, still refuses the version.
func TestNoVersionForAnArtifactTrashedMeanwhile(t *testing.T) {
	for name, publish := range map[string]func(l *Library, id string) error{
		"revise": func(l *Library, id string) error {
			_, _, err := l.Revise(ctx, id, Revision{Paths: file(t, "page.html", "<p>two</p>"), Author: AuthorCLI, RequestID: "r1"})
			return err
		},
		"restore": func(l *Library, id string) error {
			_, err := l.RestoreVersion(ctx, id, 1, "")
			return err
		},
	} {
		t.Run(name, func(t *testing.T) {
			l := newLibrary(t)
			a := create(t, l, New{})
			trashed := false
			// The clock is first read when the files get their time, which is
			// between the check and the transaction.
			l.now = func() time.Time {
				if !trashed {
					trashed = true
					if _, err := l.Trash(ctx, a.ID); err != nil {
						t.Error(err)
					}
				}
				return time.Now()
			}
			wantErr(t, publish(l, a.ID), ErrInTrash)
			got, err := l.Get(ctx, a.ID)
			if err != nil || got.Version != 1 || !got.Network {
				t.Errorf("version %d, network %v, %v", got.Version, got.Network, err)
			}
			if n := count(t, l, "versions"); n != 1 {
				t.Errorf("%d versions", n)
			}
			if n := count(t, l, "requests"); n != 0 {
				t.Errorf("%d requests recorded", n)
			}
			wantGone(t, l.VersionDir(a.ID, 2))
			wantEmptyStaging(t, l)
		})
	}
}

// Close, which quitting the app ends with, waits for a write under way: a bound
// call runs on a goroutine of its own, which nothing else waits for.
func TestCloseWaitsForWrites(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "data")
	l := open(t, dir)
	paths := file(t, "page.html", "<p>one</p>")
	entered, release := make(chan struct{}), make(chan struct{})
	var once sync.Once
	l.now = func() time.Time {
		once.Do(func() {
			close(entered)
			<-release
		})
		return time.Now()
	}
	var a Artifact
	created := make(chan error, 1)
	go func() {
		var err error
		a, _, err = l.Create(ctx, New{Paths: paths, Author: AuthorUser})
		created <- err
	}()
	<-entered
	closed := make(chan error, 1)
	go func() { closed <- l.Close() }()
	select {
	case <-closed:
		t.Error("closed with a write under way")
	case <-time.After(100 * time.Millisecond):
	}
	close(release)
	if err := <-created; err != nil {
		t.Fatalf("create: %v", err)
	}
	if err := <-closed; err != nil && !t.Failed() {
		t.Fatalf("close: %v", err)
	}
	// Nothing starts once it is closing.
	_, _, err := l.Create(ctx, New{Paths: paths, Author: AuthorUser})
	wantErr(t, err, ErrClosed)
	_, _, err = l.Revise(ctx, a.ID, Revision{Paths: paths, Author: AuthorUser})
	wantErr(t, err, ErrClosed)
	_, err = l.RestoreVersion(ctx, a.ID, 1, "")
	wantErr(t, err, ErrClosed)
	_, _, err = l.Import(ctx, Old{Source: "s", ID: "old", Dir: filepath.Dir(paths[0]), Title: "Old"})
	wantErr(t, err, ErrClosed)
	wantErr(t, l.Delete(ctx, a.ID), ErrClosed)
	if _, err := open(t, dir).Get(ctx, a.ID); err != nil {
		t.Errorf("after reopening: %v", err)
	}
}

// The change hook is not part of the write: what it waits for, such as the main
// thread, may be what waits in Close.
func TestCloseDoesNotWaitForTheHook(t *testing.T) {
	l := newLibrary(t)
	closed := make(chan struct{})
	l.SetChangeHook(func(Change) {
		go func() {
			l.Close()
			close(closed)
		}()
		select {
		case <-closed:
		case <-time.After(5 * time.Second):
			t.Error("Close waits for the hook")
		}
	})
	create(t, l, New{})
}

func orphan(t *testing.T, dir string, path ...string) string {
	t.Helper()
	found, err := filepath.Glob(filepath.Join(dir, "orphans", "*", filepath.Join(path...)))
	if err != nil || len(found) != 1 {
		t.Fatalf("orphans of %v = %v, %v", path, found, err)
	}
	return read(t, found[0])
}

func removeDatabase(t *testing.T, dir string) {
	t.Helper()
	for _, suffix := range []string{"", "-wal", "-shm"} {
		if err := os.Remove(filepath.Join(dir, DatabaseName+suffix)); err != nil && !errors.Is(err, fs.ErrNotExist) {
			t.Fatal(err)
		}
	}
}

func TestLostDatabaseKeepsItems(t *testing.T) {
	log.SetOutput(io.Discard)
	t.Cleanup(func() { log.SetOutput(os.Stderr) })
	dir := filepath.Join(t.TempDir(), "data")
	l := open(t, dir)
	a := create(t, l, New{Title: "Kept"})
	revise(t, l, a.ID, "<p>2</p>", AuthorUser)
	l.Close()
	removeDatabase(t, dir)

	l = open(t, dir)
	if count(t, l, "artifacts") != 0 {
		t.Fatal("the database was not lost")
	}
	if got := orphan(t, dir, a.ID, "v2", "index.html"); got != "<p>2</p>" {
		t.Errorf("version 2 = %q", got)
	}
	orphan(t, dir, a.ID, "v1", "index.html")
	// The new library may use the id again, and leaves the orphans alone.
	if b := create(t, l, New{Title: "Kept"}); b.ID != a.ID {
		t.Errorf("id = %s", b.ID)
	}
	l.Close()
	open(t, dir)
	orphan(t, dir, a.ID, "v2", "index.html")
}

func TestOlderDatabaseKeepsNewerVersions(t *testing.T) {
	log.SetOutput(io.Discard)
	t.Cleanup(func() { log.SetOutput(os.Stderr) })
	dir := filepath.Join(t.TempDir(), "data")
	l := open(t, dir)
	a := create(t, l, New{})
	l.Close()
	backup := read(t, filepath.Join(dir, DatabaseName))
	l = open(t, dir)
	revise(t, l, a.ID, "<p>2</p>", AuthorUser)
	l.Close()
	removeDatabase(t, dir)
	write(t, filepath.Join(dir, DatabaseName), backup)

	l = open(t, dir)
	if got := orphan(t, dir, a.ID, "v2", "index.html"); got != "<p>2</p>" {
		t.Errorf("version 2 = %q", got)
	}
	read(t, filepath.Join(l.VersionDir(a.ID, 1), "index.html"))
}

func TestReadOnly(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "data")
	_, err := OpenReadOnly(ctx, dir)
	wantErr(t, err, fs.ErrNotExist)
	wantGone(t, dir)

	l := open(t, dir)
	a := create(t, l, New{})
	check := func() {
		t.Helper()
		r, err := OpenReadOnly(ctx, dir)
		if err != nil {
			t.Fatal(err)
		}
		defer r.Close()
		list, err := r.List(ctx)
		if err != nil || len(list) != 1 || list[0].ID != a.ID {
			t.Errorf("list = %v, %v", list, err)
		}
		_, err = r.Trash(ctx, a.ID)
		wantErr(t, err, ErrReadOnly)
		wantErr(t, r.Delete(ctx, a.ID), ErrReadOnly)
		if _, err := r.DB().Exec("DELETE FROM artifacts"); err == nil {
			t.Error("a reader wrote")
		}
	}
	check() // beside the writer
	l.Close()
	check() // and without it

	l = open(t, dir)
	if _, err := l.DB().Exec("PRAGMA user_version = 99"); err != nil {
		t.Fatal(err)
	}
	var newer *store.NewerSchemaError
	if _, err := OpenReadOnly(ctx, dir); !errors.As(err, &newer) {
		t.Errorf("err = %v", err)
	}
}

func TestImport(t *testing.T) {
	l := newLibrary(t)
	log.SetOutput(io.Discard)
	t.Cleanup(func() { log.SetOutput(os.Stderr) })
	folder := t.TempDir()
	write(t, filepath.Join(folder, "index.html"), "<p>old</p>")
	old := Old{Source: "ccviewer", ID: "report", Dir: folder, Title: "Report", Tags: []string{"t"},
		Supplied: "file", OriginName: "r.html", CreatedAt: 1000, UpdatedAt: 2000, DeletedAt: 3000}

	key := bytes.Repeat([]byte{7}, 32)
	if _, err := l.OriginKey(ctx); err != nil { // made at startup
		t.Fatal(err)
	}
	if taken, err := l.AdoptOriginKey(ctx, key); err != nil || !taken {
		t.Fatalf("adopt: %v, %v", taken, err)
	}

	id, skipped, err := l.Import(ctx, old)
	if err != nil || skipped || id != "report" {
		t.Fatalf("import = %q, %v, %v", id, skipped, err)
	}
	a, err := l.Get(ctx, id)
	if err != nil || a.CreatedAt != 1000 || a.UpdatedAt != 2000 || a.DeletedAt != 3000 || !a.Network ||
		a.Source != "file" || a.OriginName != "r.html" || a.Version != 1 {
		t.Errorf("imported = %+v, %v", a, err)
	}
	other := old
	other.Source = "ccweb"
	if id, _, err = l.Import(ctx, other); err != nil || id != "report-2" {
		t.Errorf("clash = %q, %v", id, err)
	}
	if err := l.Delete(ctx, "report"); err != nil {
		t.Fatal(err)
	}
	if id, skipped, err = l.Import(ctx, old); err != nil || !skipped || id != "report" {
		t.Errorf("again = %q, %v, %v", id, skipped, err)
	}
	if err := l.AddDeletedIDs(ctx, []string{"gone", "../bad"}); err != nil {
		t.Fatal(err)
	}
	if b := create(t, l, New{Title: "Gone"}); b.ID != "gone-2" {
		t.Errorf("id = %s", b.ID)
	}

	if taken, err := l.AdoptOriginKey(ctx, bytes.Repeat([]byte{9}, 32)); err != nil || taken {
		t.Errorf("adopt into a library with artifacts: %v, %v", taken, err)
	}
	if got, err := l.OriginKey(ctx); err != nil || !bytes.Equal(got, key) {
		t.Error("the key changed", err)
	}
}

// A setting survives a relaunch: close the library and open it again.
func TestSettingsPersist(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "data")
	first := open(t, dir)
	on := true
	if _, err := first.UpdateSettings(ctx, SettingsPatch{ViewWidthControl: &on}); err != nil {
		t.Fatal(err)
	}
	if err := first.Close(); err != nil {
		t.Fatal(err)
	}
	got, err := open(t, dir).Settings(ctx)
	if err != nil || !got.ViewWidthControl {
		t.Errorf("after reopening: %+v, %v", got, err)
	}
}
