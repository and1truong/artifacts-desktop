package inbox

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"devtools/artifacts/internal/library"
)

type env struct {
	dir     string
	lib     *library.Library
	applier *Applier
}

func newEnv(t *testing.T) env {
	t.Helper()
	dir := t.TempDir()
	lib, err := library.Open(context.Background(), dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { lib.Close() })
	return env{dir, lib, NewApplier(lib, dir)}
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

func (e env) submit(t *testing.T, req Request, path string) string {
	t.Helper()
	id, _, err := Submit(context.Background(), e.dir, req, path)
	if err != nil {
		t.Fatal(err)
	}
	return id
}

// scan applies what is ready and expects one result.
func (e env) scan(t *testing.T) Result {
	t.Helper()
	results, err := e.applier.Scan(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(results) != 1 {
		t.Fatalf("results %+v", results)
	}
	return results[0]
}

func (e env) ready(id string) string { return filepath.Join(e.dir, "inbox", id+".ready") }

func (e env) empty(t *testing.T) {
	t.Helper()
	artifacts, err := e.lib.List(context.Background())
	folders, ferr := e.lib.Folders(context.Background())
	collections, cerr := e.lib.Collections(context.Background())
	if err != nil || ferr != nil || cerr != nil || len(artifacts)+len(folders)+len(collections) != 0 {
		t.Errorf("library has %v %v %v (%v %v %v)", artifacts, folders, collections, err, ferr, cerr)
	}
}

func TestAdd(t *testing.T) {
	ctx := context.Background()
	e := newEnv(t)
	source := write(t, filepath.Join(t.TempDir(), "My Notes.md"), "text")
	id := e.submit(t, Request{Op: OpAdd, Description: "d", Tags: []string{"B", "a"}, Folder: "Work/Notes",
		Collection: "Read", Note: "first"}, source)

	result := e.scan(t)
	if result.Status != StatusApplied || result.ArtifactID != "my-notes" || result.ArtifactVersion != 1 {
		t.Fatalf("result %+v", result)
	}
	a, err := e.lib.Get(ctx, "my-notes")
	if err != nil {
		t.Fatal(err)
	}
	if a.Title != "My Notes" || a.OriginName != "My Notes.md" || a.Source != "file" || a.Network ||
		strings.Join(a.Tags, ",") != "a,b" {
		t.Errorf("artifact %+v", a)
	}
	v, err := e.lib.Version(ctx, a.ID, 0)
	if err != nil || v.Author != library.AuthorCLI || v.Note != "first" {
		t.Errorf("version %+v, %v", v, err)
	}
	work, err := e.lib.FolderByName(ctx, 0, "work")
	if err != nil {
		t.Fatal(err)
	}
	notes, err := e.lib.FolderByName(ctx, work.ID, "Notes")
	if err != nil || a.FolderID != notes.ID {
		t.Errorf("folder %d, want %+v, %v", a.FolderID, notes, err)
	}
	collection, err := e.lib.CollectionByName(ctx, "Read")
	if err != nil {
		t.Fatal(err)
	}
	if list, err := e.lib.CollectionArtifacts(ctx, collection.ID); err != nil || len(list) != 1 {
		t.Errorf("collection %v, %v", list, err)
	}
	if _, err := os.Lstat(e.ready(id)); !os.IsNotExist(err) {
		t.Errorf("request still there: %v", err)
	}
	got, ok, err := TakeResult(e.dir, id)
	if err != nil || !ok || got.ArtifactID != "my-notes" || got.RequestID != id {
		t.Errorf("result %+v %v %v", got, ok, err)
	}
	if _, ok, _ := TakeResult(e.dir, id); ok {
		t.Error("result not removed")
	}

	// What is there already is used, whatever the case of the names.
	e.submit(t, Request{Op: OpAdd, Folder: "WORK/notes", Collection: "read"}, source)
	if result := e.scan(t); result.Status != StatusApplied {
		t.Fatalf("result %+v", result)
	}
	folders, _ := e.lib.Folders(ctx)
	collections, _ := e.lib.Collections(ctx)
	if len(folders) != 2 || len(collections) != 1 {
		t.Errorf("folders %v, collections %v", folders, collections)
	}
}

// A request seen again, as after a stop before it was removed, applies once.
func TestReplay(t *testing.T) {
	e := newEnv(t)
	source := write(t, filepath.Join(t.TempDir(), "a.html"), "x")
	id := e.submit(t, Request{Op: OpAdd}, source)
	kept := filepath.Join(t.TempDir(), "kept")
	if err := os.CopyFS(kept, os.DirFS(e.ready(id))); err != nil {
		t.Fatal(err)
	}
	first := e.scan(t)
	if err := os.CopyFS(e.ready(id), os.DirFS(kept)); err != nil {
		t.Fatal(err)
	}
	second := e.scan(t)
	if first.Status != StatusApplied || second.Status != StatusApplied ||
		second.ArtifactID != first.ArtifactID || second.ArtifactVersion != 1 {
		t.Errorf("first %+v, second %+v", first, second)
	}
	if list, err := e.lib.List(context.Background()); err != nil || len(list) != 1 {
		t.Errorf("artifacts %v, %v", list, err)
	}
}

func TestOrder(t *testing.T) {
	e := newEnv(t)
	source := write(t, filepath.Join(t.TempDir(), "a.html"), "x")
	e.submit(t, Request{Op: OpAdd}, source)
	e.scan(t)
	var ids []string
	for base := 1; base <= 3; base++ {
		ids = append(ids, e.submit(t, Request{Op: OpRevise, Artifact: "a", Base: base}, source))
		time.Sleep(2 * time.Millisecond)
	}
	results, err := e.applier.Scan(context.Background())
	if err != nil || len(results) != 3 {
		t.Fatalf("results %+v, %v", results, err)
	}
	for i, r := range results {
		if r.RequestID != ids[i] || r.Status != StatusApplied || r.ArtifactVersion != i+2 {
			t.Errorf("result %d: %+v", i, r)
		}
	}
}

func TestSubmitRefused(t *testing.T) {
	e := newEnv(t)
	source := write(t, filepath.Join(t.TempDir(), "a.html"), "x")
	for name, c := range map[string]struct {
		req  Request
		path string
	}{
		"operation":      {Request{Op: "delete"}, source},
		"folder":         {Request{Op: OpAdd, Folder: "a//b"}, source},
		"title":          {Request{Op: OpAdd, Title: "a\nb"}, source},
		"revision title": {Request{Op: OpRevise, Artifact: "a", Title: "t"}, source},
		"secret":         {Request{Op: OpAdd}, write(t, filepath.Join(t.TempDir(), ".env"), "k=v")},
		"no entry":       {Request{Op: OpAdd}, filepath.Dir(write(t, filepath.Join(t.TempDir(), "b.txt"), "x"))},
	} {
		if _, _, err := Submit(context.Background(), e.dir, c.req, c.path); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	left, _ := filepath.Glob(filepath.Join(e.dir, "inbox", "*"))
	if len(left) != 0 {
		t.Errorf("left in the inbox: %v", left)
	}
}

// The data of the app is not imported: not what is in it, and not a folder that
// holds it, which would copy the database into an artifact.
func TestSubmitDataDir(t *testing.T) {
	ctx := context.Background()
	outer := t.TempDir()
	write(t, filepath.Join(outer, "index.html"), "x")
	dir := filepath.Join(outer, "data")
	lib, err := library.Open(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { lib.Close() })
	inside := filepath.Dir(write(t, filepath.Join(dir, "items", "a", "index.html"), "x"))
	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(inside, link); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{outer, dir, inside, filepath.Join(inside, "index.html"), link} {
		if _, _, err := Submit(ctx, dir, Request{Op: OpAdd}, path); err == nil {
			t.Errorf("%s: accepted", path)
		}
	}
	if left, _ := filepath.Glob(filepath.Join(dir, "inbox", "*")); len(left) != 0 {
		t.Errorf("left in the inbox: %v", left)
	}
}

// What did not come from Submit as it is now is refused and removed, and leaves
// the library as it was.
func TestApplyRefused(t *testing.T) {
	const good = `{"version":1,"op":"add","folder":"f","collection":"c"}`
	source := write(t, filepath.Join(t.TempDir(), "outside.html"), "x")
	json := func(text string) func(*testing.T, string) {
		return func(t *testing.T, dir string) { write(t, filepath.Join(dir, "request.json"), text) }
	}
	link := func(target, name string) func(*testing.T, string) {
		return func(t *testing.T, dir string) {
			path := filepath.Join(dir, name)
			if err := os.RemoveAll(path); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(target, path); err != nil {
				t.Fatal(err)
			}
		}
	}
	for name, spoil := range map[string]func(*testing.T, string){
		"unknown field":   json(`{"version":1,"op":"add","author":"user"}`),
		"trailing":        json(good + `{}`),
		"not JSON":        json(`nope`),
		"oversize":        json(`{"version":1,"op":"add","note":"` + strings.Repeat(" ", maxRequestBytes) + `"}`),
		"linked request":  link(source, "request.json"),
		"linked payload":  link(filepath.Dir(source), "payload"),
		"linked file":     link(source, "payload/a.html"),
		"link in folder":  func(t *testing.T, dir string) { link(source, "payload/a.html/x")(t, folder(t, dir)) },
		"two in payload":  func(t *testing.T, dir string) { write(t, filepath.Join(dir, "payload", "b.html"), "x") },
		"no payload":      func(t *testing.T, dir string) { os.RemoveAll(filepath.Join(dir, "payload")) },
		"nothing to show": func(t *testing.T, dir string) { rename(t, dir, "payload/a.html", "payload/a.txt") },
		"large file": func(t *testing.T, dir string) {
			if err := os.Truncate(filepath.Join(dir, "payload", "a.html"), maxPayloadBytes+1); err != nil {
				t.Fatal(err)
			}
		},
	} {
		t.Run(name, func(t *testing.T) {
			e := newEnv(t)
			id := e.submit(t, Request{Op: OpAdd}, write(t, filepath.Join(t.TempDir(), "a.html"), "x"))
			json(good)(t, e.ready(id))
			spoil(t, e.ready(id))
			result := e.scan(t)
			if result.Status != StatusRefused || result.Error == "" || result.ArtifactID != "" {
				t.Errorf("result %+v", result)
			}
			e.empty(t)
			if _, err := os.Lstat(e.ready(id)); !os.IsNotExist(err) {
				t.Errorf("request still there: %v", err)
			}
			// What the app refused for its content is set aside and not destroyed.
			_, err := os.Lstat(filepath.Join(e.dir, "inbox", id+".refused"))
			if kept := err == nil; kept != (name == "nothing to show") {
				t.Errorf("set aside: %v (%q)", kept, result.Error)
			}
			if _, err := os.Stat(source); err != nil {
				t.Errorf("the target of a link: %v", err)
			}
		})
	}
}

// folder turns the single file of a request into a folder holding it.
func folder(t *testing.T, dir string) string {
	t.Helper()
	path := filepath.Join(dir, "payload", "a.html")
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(path, "index.html"), "x")
	return dir
}

func rename(t *testing.T, dir, from, to string) {
	t.Helper()
	if err := os.Rename(filepath.Join(dir, from), filepath.Join(dir, to)); err != nil {
		t.Fatal(err)
	}
}

func TestScanLeftovers(t *testing.T) {
	e := newEnv(t)
	inbox, err := Prepare(e.dir)
	if err != nil {
		t.Fatal(err)
	}
	old := time.Now().Add(-2 * abandonedAfter)
	stale := []string{write(t, filepath.Join(inbox, "x.tmp"), ""), write(t, filepath.Join(inbox, "x.result.json"), "{}")}
	for _, path := range stale {
		if err := os.Chtimes(path, old, old); err != nil {
			t.Fatal(err)
		}
	}
	fresh := write(t, filepath.Join(inbox, "y.tmp"), "")
	other := write(t, filepath.Join(inbox, "not-an-id.ready"), "")
	if results, err := e.applier.Scan(context.Background()); err != nil || len(results) != 0 {
		t.Fatalf("results %v, %v", results, err)
	}
	for _, path := range stale {
		if _, err := os.Stat(path); !os.IsNotExist(err) {
			t.Errorf("%s: %v", path, err)
		}
	}
	for _, path := range []string{fresh, other} {
		if _, err := os.Stat(path); err != nil {
			t.Error(err)
		}
	}
}

// What fails for a reason that may pass keeps the request, and its files, for a
// later scan.
func TestApplyKeptForLater(t *testing.T) {
	e := newEnv(t)
	id := e.submit(t, Request{Op: OpAdd, Folder: "f"}, write(t, filepath.Join(t.TempDir(), "a.html"), "x"))
	staging := filepath.Join(e.dir, "staging")
	if err := os.Chmod(staging, 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(staging, 0o700) })
	results, err := e.applier.Scan(context.Background())
	if err == nil || len(results) != 0 {
		t.Fatalf("results %+v, %v", results, err)
	}
	e.empty(t)
	if _, err := os.Stat(filepath.Join(e.ready(id), "payload", "a.html")); err != nil {
		t.Fatalf("the files are gone: %v", err)
	}
	if _, ok, err := TakeResult(e.dir, id); ok || err != nil {
		t.Fatalf("a result was written: %v, %v", ok, err)
	}
	if err := os.Chmod(staging, 0o700); err != nil {
		t.Fatal(err)
	}
	if result := e.scan(t); result.Status != StatusApplied {
		t.Fatalf("result %+v", result)
	}
}

// A request of a later format is left as it is, for a later app: no result, and
// no error that would have it tried again by this one.
func TestLaterFormatWaits(t *testing.T) {
	e := newEnv(t)
	id := e.submit(t, Request{Op: OpAdd}, write(t, filepath.Join(t.TempDir(), "a.html"), "x"))
	request := filepath.Join(e.ready(id), "request.json")
	write(t, request, `{"version":2,"op":"add","new":true}`)
	for range 2 {
		results, err := e.applier.Scan(context.Background())
		if err != nil || len(results) != 0 {
			t.Fatalf("results %+v, %v", results, err)
		}
	}
	e.empty(t)
	if _, err := os.Stat(filepath.Join(e.ready(id), "payload", "a.html")); err != nil {
		t.Fatalf("the files are gone: %v", err)
	}
	if _, ok, err := TakeResult(e.dir, id); ok || err != nil {
		t.Fatalf("a result was written: %v, %v", ok, err)
	}
	// As an app that understands it finds it at its start.
	write(t, request, `{"version":1,"op":"add"}`)
	e.applier = NewApplier(e.lib, e.dir)
	if result := e.scan(t); result.Status != StatusApplied {
		t.Fatalf("result %+v", result)
	}
}

// A revision that can never apply is removed: of no artifact, of one in Trash,
// or made from an old version.
func TestRevisionRemoved(t *testing.T) {
	e := newEnv(t)
	source := write(t, filepath.Join(t.TempDir(), "a.html"), "x")
	e.submit(t, Request{Op: OpAdd}, source)
	e.scan(t)
	refused := func(req Request) {
		t.Helper()
		id := e.submit(t, req, source)
		if result := e.scan(t); result.Status != StatusRefused {
			t.Fatalf("result %+v", result)
		}
		if left, _ := filepath.Glob(filepath.Join(e.dir, "inbox", id+".*")); len(left) != 1 || !strings.HasSuffix(left[0], resultSuffix) {
			t.Errorf("left of %+v: %v", req, left)
		}
	}
	refused(Request{Op: OpRevise, Artifact: "gone"})
	refused(Request{Op: OpRevise, Artifact: "a", Base: 7})
	if _, err := e.lib.Trash(context.Background(), "a"); err != nil {
		t.Fatal(err)
	}
	refused(Request{Op: OpRevise, Artifact: "a"})
}
