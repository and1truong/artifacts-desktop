package migrate

import (
	"bytes"
	"context"
	"errors"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"devtools/artifacts/internal/library"
	"devtools/core/appcore"
	"devtools/core/store"
)

var ctx = context.Background()

// old is a data directory of ccviewer or ccweb, its database left open so that
// what was written is still in the log.
type old struct {
	t   *testing.T
	src Source
	db  *store.Store
}

func newOld(t *testing.T, name string) old {
	t.Helper()
	dir := t.TempDir()
	db, err := store.Open(ctx, filepath.Join(dir, "ccviewer.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	write(t, filepath.Join(dir, "ccviewer.lock"), "")
	return old{t: t, src: Source{Name: name, Dir: dir}, db: db}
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

func (o old) exec(query string, args ...any) {
	o.t.Helper()
	if _, err := o.db.DB().Exec(query, args...); err != nil {
		o.t.Fatal(err)
	}
}

func (o old) record(id, title string, deletedAt int64) {
	o.t.Helper()
	o.exec(`INSERT INTO artifacts (id, title, description, kind, entry, source, origin_name, created_at, updated_at, deleted_at)
		VALUES (?, ?, 'about it', 'html', 'index.html', 'zip', 'site.zip', 1000, 2000, ?)`, id, title, deletedAt)
}

func (o old) add(id, title string, deletedAt int64) {
	o.t.Helper()
	o.record(id, title, deletedAt)
	items := filepath.Join(o.src.Dir, "artifacts", "items", id)
	write(o.t, filepath.Join(items, "index.html"), "<p>"+o.src.Name+" "+id+"</p>")
	write(o.t, filepath.Join(items, "assets", "a.js"), "1")
}

// snapshot is every file of a source with its bytes and mtime.
func snapshot(t *testing.T, dir string) map[string]string {
	t.Helper()
	files := map[string]string{}
	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		state := info.Mode().String() + " " + info.ModTime().Format(time.RFC3339Nano)
		if d.Type().IsRegular() {
			data, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			state += " " + string(data)
		}
		files[path] = state
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return files
}

func newLibrary(t *testing.T) *library.Library {
	t.Helper()
	l, err := library.Open(ctx, filepath.Join(t.TempDir(), "data"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	return l
}

func run(t *testing.T, l *library.Library, sources ...Source) Report {
	t.Helper()
	report, err := Run(ctx, l, sources)
	if err != nil {
		t.Fatal(err)
	}
	return report
}

// outcomes is "source/id status newID" of every item.
func outcomes(r Report) []string {
	list := []string{}
	for _, i := range r.Items {
		list = append(list, i.Source+"/"+i.ID+" "+i.Status+" "+i.NewID)
	}
	return list
}

func get(t *testing.T, l *library.Library, id string) library.Artifact {
	t.Helper()
	a, err := l.Get(ctx, id)
	if err != nil {
		t.Fatal(id, err)
	}
	return a
}

func originKey(t *testing.T, l *library.Library) []byte {
	t.Helper()
	key, err := l.OriginKey(ctx)
	if err != nil {
		t.Fatal(err)
	}
	return key
}

func TestImport(t *testing.T) {
	viewer, web := newOld(t, CCViewer), newOld(t, CCWeb)
	viewer.add("notes", "Notes", 0)
	viewer.add("gone", "In Trash", 3000)
	viewer.exec("INSERT INTO artifact_tags VALUES ('notes', 'b'), ('notes', 'a')")
	viewer.exec("INSERT INTO deleted_artifact_ids VALUES ('purged'), ('web-only')")
	viewerKey, webKey := bytes.Repeat([]byte{1}, 32), bytes.Repeat([]byte{2}, 32)
	viewer.exec("INSERT INTO app_settings VALUES ('artifact_origin_key', ?)", viewerKey)
	web.exec("INSERT INTO app_settings VALUES ('artifact_origin_key', ?)", webKey)
	web.add("notes", "Web notes", 0)
	web.add("web-only", "Web only", 0)
	if info, err := os.Stat(filepath.Join(viewer.src.Dir, "ccviewer.sqlite-wal")); err != nil || info.Size() == 0 {
		t.Fatal("the test needs what is only in the log:", err)
	}
	before := []map[string]string{snapshot(t, viewer.src.Dir), snapshot(t, web.src.Dir)}

	l := newLibrary(t)
	report := run(t, l, viewer.src, web.src)
	want := []string{
		"ccviewer/gone imported gone", "ccviewer/notes imported notes",
		"ccweb/notes imported notes-2", "ccweb/web-only imported web-only",
	}
	if got := outcomes(report); !slices.Equal(got, want) {
		t.Fatalf("items = %q", got)
	}
	for _, s := range report.Sources {
		if !s.Found || s.Error != "" {
			t.Errorf("source %+v", s)
		}
	}
	a := get(t, l, "notes")
	if a.Title != "Notes" || a.Description != "about it" || !slices.Equal(a.Tags, []string{"a", "b"}) ||
		a.CreatedAt != 1000 || a.UpdatedAt != 2000 || a.DeletedAt != 0 || a.Version != 1 || !a.Network ||
		a.Source != "zip" || a.OriginName != "site.zip" || a.Files != 2 {
		t.Errorf("imported = %+v", a)
	}
	if got := get(t, l, "gone").DeletedAt; got != 3000 {
		t.Errorf("DeletedAt = %d", got)
	}
	data, err := os.ReadFile(filepath.Join(l.VersionDir("notes-2", 1), "index.html"))
	if err != nil || string(data) != "<p>ccweb notes</p>" {
		t.Errorf("files of notes-2: %q, %v", data, err)
	}
	if !bytes.Equal(originKey(t, l), viewerKey) {
		t.Error("the origin key of the first source was not taken")
	}
	var purged bool
	if err := l.DB().QueryRow("SELECT EXISTS (SELECT 1 FROM deleted_artifact_ids WHERE id = 'purged')").Scan(&purged); err != nil || !purged {
		t.Error("deleted ids not carried:", err)
	}
	staged, err := os.ReadDir(filepath.Join(filepath.Dir(l.ItemsDir()), "staging"))
	if err != nil || len(staged) != 0 {
		t.Errorf("staging: %v, %v", staged, err)
	}

	// Again, with one deleted for good since and its old files missing.
	if _, err := l.Trash(ctx, "notes"); err != nil {
		t.Fatal(err)
	}
	if err := l.Delete(ctx, "notes"); err != nil {
		t.Fatal(err)
	}
	want = []string{
		"ccviewer/gone skipped gone", "ccviewer/notes skipped notes",
		"ccweb/notes skipped notes-2", "ccweb/web-only skipped web-only",
	}
	if got := outcomes(run(t, l, viewer.src, web.src)); !slices.Equal(got, want) {
		t.Errorf("second run = %q", got)
	}
	if list, err := l.List(ctx); err != nil || len(list) != 2 {
		t.Errorf("after the second run: %d artifacts, %v", len(list), err)
	}

	for i, dir := range []string{viewer.src.Dir, web.src.Dir} {
		if after := snapshot(t, dir); !maps.Equal(after, before[i]) {
			t.Errorf("the source %s changed", dir)
		}
	}
}

func TestInUse(t *testing.T) {
	viewer, web := newOld(t, CCViewer), newOld(t, CCWeb)
	viewer.add("one", "One", 0)
	web.add("two", "Two", 0)
	lock, err := appcore.LockFile(filepath.Join(web.src.Dir, "ccviewer.lock"))
	if err != nil {
		t.Fatal(err)
	}
	l := newLibrary(t)
	report, err := Run(ctx, l, []Source{viewer.src, web.src})
	var inUse *InUseError
	if !errors.As(err, &inUse) || inUse.Source != web.src || !errors.Is(err, appcore.ErrLocked) {
		t.Fatalf("err = %v", err)
	}
	if list, _ := l.List(ctx); len(list) != 0 || len(report.Items) != 0 {
		t.Errorf("imported while in use: %v", list)
	}
	// The lock of the other source was given back, and both run after.
	lock.Close()
	if got := len(run(t, l, viewer.src, web.src).Items); got != 2 {
		t.Errorf("items = %d", got)
	}
	again, err := appcore.LockFile(filepath.Join(viewer.src.Dir, "ccviewer.lock"))
	if err != nil {
		t.Fatal("still locked after the run:", err)
	}
	again.Close()
}

func TestUnreadableAndAbsentSources(t *testing.T) {
	newer, web := newOld(t, CCViewer), newOld(t, CCWeb)
	newer.add("one", "One", 0)
	newer.exec("PRAGMA user_version = 5")
	web.add("two", "Two", 0)
	absent := Source{Name: "absent", Dir: filepath.Join(t.TempDir(), "none")}
	before := snapshot(t, newer.src.Dir)

	l := newLibrary(t)
	report := run(t, l, newer.src, absent, web.src)
	if got := outcomes(report); !slices.Equal(got, []string{"ccweb/two imported two"}) {
		t.Errorf("items = %q", got)
	}
	s := report.Sources
	if len(s) != 3 || !s[0].Found || s[0].Error == "" || s[1].Found || s[1].Error != "" || s[2].Error != "" {
		t.Errorf("sources = %+v", s)
	}
	if _, err := os.Stat(absent.Dir); !errors.Is(err, fs.ErrNotExist) {
		t.Error("the absent source was created")
	}
	if !maps.Equal(snapshot(t, newer.src.Dir), before) {
		t.Error("the newer source changed")
	}
}

func TestFailedArtifacts(t *testing.T) {
	viewer := newOld(t, CCViewer)
	viewer.record("no-files", "No files", 0)
	viewer.record("linked", "Linked", 0)
	viewer.record("../bad", "Bad id", 0)
	viewer.add("fine", "Fine", 0)
	outside := t.TempDir()
	write(t, filepath.Join(outside, "index.html"), "<p>outside</p>")
	if err := os.Symlink(outside, filepath.Join(viewer.src.Dir, "artifacts", "items", "linked")); err != nil {
		t.Fatal(err)
	}
	l := newLibrary(t)
	report := run(t, l, viewer.src)
	want := []string{
		"ccviewer/../bad failed ", "ccviewer/fine imported fine",
		"ccviewer/linked failed ", "ccviewer/no-files failed ",
	}
	if got := outcomes(report); !slices.Equal(got, want) {
		t.Fatalf("items = %q", got)
	}
	for _, i := range report.Items {
		if (i.Status == Failed) != (i.Error != "") {
			t.Errorf("item %+v", i)
		}
	}
}

func TestOriginKeyOnlyWhileEmpty(t *testing.T) {
	viewer := newOld(t, CCViewer)
	viewer.add("one", "One", 0)
	viewer.exec("INSERT INTO app_settings VALUES ('artifact_origin_key', ?)", bytes.Repeat([]byte{1}, 32))
	l := newLibrary(t)
	page := filepath.Join(t.TempDir(), "page.html")
	write(t, page, "<p>mine</p>")
	if _, _, err := l.Create(ctx, library.New{Paths: []string{page}, Author: library.AuthorUser}); err != nil {
		t.Fatal(err)
	}
	key := originKey(t, l)
	run(t, l, viewer.src)
	if !bytes.Equal(originKey(t, l), key) {
		t.Error("the key of a library with artifacts changed")
	}
}

func TestDefaultSources(t *testing.T) {
	base := t.TempDir()
	viewer, web := filepath.Join(base, "v"), filepath.Join(base, "w")
	for name, test := range map[string]struct {
		env  map[string]string
		want []Source
	}{
		"defaults": {nil, []Source{
			{CCViewer, filepath.Join(base, "CC Viewer")}, {CCWeb, filepath.Join(base, "ccweb")}}},
		"overrides": {map[string]string{EnvCCViewerDir: viewer, EnvCCWebDir: web},
			[]Source{{CCViewer, viewer}, {CCWeb, web}}},
		"data dir set": {map[string]string{"ART_DATA_DIR": base}, []Source{}},
		"data dir and one override": {map[string]string{"ART_DATA_DIR": base, EnvCCWebDir: web},
			[]Source{{CCWeb, web}}},
	} {
		got, err := DefaultSources(func(k string) string { return test.env[k] },
			func() (string, error) { return base, nil })
		if err != nil || !slices.Equal(got, test.want) {
			t.Errorf("%s: %+v, %v", name, got, err)
		}
	}
	_, err := DefaultSources(func(k string) string {
		return map[string]string{EnvCCViewerDir: "relative"}[k]
	}, func() (string, error) { return base, nil })
	if err == nil {
		t.Error("a relative override was accepted")
	}
}
