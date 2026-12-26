package app

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo"

	"devtools/artifacts/internal/library"
	"devtools/artifacts/internal/nav"
	"devtools/core/artifacts"
)

func TestServicesBeforeStartup(t *testing.T) {
	ctx := context.Background()
	holder := &Holder{}
	service := NewArtifacts(holder, NewWindows(false))
	info := NewAppInfo(holder, NewWindows(false))
	_, list := service.List(ctx)
	_, view := service.Get(ctx, "demo")
	_, source := service.Source(ctx, "demo")
	_, update := service.Update(ctx, "demo", library.Patch{})
	_, network := service.SetNetwork(ctx, "demo", true)
	_, own := service.SetOwnWindow(ctx, "demo", true)
	_, get := info.Get()
	_, url := info.ArtifactURL("demo")
	_, inspect := service.Inspect(ctx, nil)
	_, made := service.Create(ctx, artifacts.ArtifactCreate{}, 0)
	_, listTrash := service.ListTrash(ctx)
	_, trash := service.Trash(ctx, "demo")
	_, restore := service.Restore(ctx, "demo")
	_, found := service.Search(ctx, "demo", 0)
	_, snippets := service.Snippets(ctx, "demo", nil)
	_, versions := service.Versions(ctx, "demo")
	_, versionSource := service.VersionSource(ctx, "demo", 1)
	_, restoreVersion := service.RestoreVersion(ctx, "demo", 1, "")
	_, uploaded := service.Revise(ctx, "demo", nil)
	_, historyAddress := info.HistoryURL("demo", 1)
	claude := NewClaude(holder)
	_, asked := claude.Create(ctx, ClaudeCreate{}, nil)
	_, revised := claude.Revise(ctx, "demo", "", nil)
	for i, err := range []error{list, view, source, update, network, own, snippets, service.OpenWindow(ctx, "demo"), get, url, info.OpenWindow("/"),
		inspect, made, listTrash, trash, restore, found, service.Delete(ctx, "demo"),
		versions, versionSource, restoreVersion, historyAddress, asked, revised, uploaded} {
		if !errors.Is(err, ErrStarting) {
			t.Errorf("call %d: %v", i, err)
		}
	}
}

func TestArtifactsService(t *testing.T) {
	ctx := context.Background()
	holder, d := testDeps(t)
	ws, panes := fakeWindows()
	service := NewArtifacts(holder, ws)

	empty, err := service.List(ctx)
	if err != nil || empty.Artifacts == nil || empty.Tags == nil || empty.ItemsDir != d.Library.ItemsDir() {
		t.Fatalf("%+v, %v", empty, err)
	}
	md := create(t, d, library.AuthorUser, "page.md", "# Hello")
	html := create(t, d, library.AuthorUser, "page.html", "x")
	gone := create(t, d, library.AuthorUser, "page.html", "y")
	for id, tags := range map[string][]string{md.ID: {"b", "a"}, html.ID: {"b"}, gone.ID: {"c"}} {
		if got, err := service.Update(ctx, id, library.Patch{Tags: &tags}); err != nil || len(got.Tags) != len(tags) {
			t.Fatalf("%+v, %v", got, err)
		}
	}
	if _, err := d.Library.Trash(ctx, gone.ID); err != nil {
		t.Fatal(err)
	}
	list, err := service.List(ctx)
	if err != nil || len(list.Artifacts) != 2 || list.TrashCount != 1 || len(list.Tags) != 2 ||
		list.Tags[0].Name != "b" || list.Tags[0].Count != 2 || list.Tags[1].Name != "a" {
		t.Errorf("%+v, %v", list, err)
	}

	for id, state := range map[string]string{md.ID: "ok", gone.ID: "trashed", "nothing": "not_found", "../x": "not_found"} {
		view, err := service.Get(ctx, id)
		if err != nil || view.State != state || (view.Artifact != nil) != (state != "not_found") {
			t.Errorf("%s: %+v, %v", id, view, err)
		}
	}
	if source, err := service.Source(ctx, md.ID); err != nil || source.Text != "# Hello" || source.Truncated {
		t.Errorf("%+v, %v", source, err)
	}
	if _, err := service.Source(ctx, html.ID); !errors.Is(err, library.ErrNotMarkdown) {
		t.Errorf("source of HTML: %v", err)
	}
	if _, err := service.Source(ctx, "nothing"); !errors.Is(err, library.ErrNotFound) {
		t.Errorf("source of nothing: %v", err)
	}

	if a, err := service.SetNetwork(ctx, md.ID, false); err != nil || a.Network {
		t.Errorf("%+v, %v", a, err)
	}
	if a, err := service.SetOwnWindow(ctx, md.ID, true); err != nil || !a.OwnWindow {
		t.Errorf("%+v, %v", a, err)
	}
	if err := service.OpenWindow(ctx, gone.ID); err != nil || len(*panes) != 1 {
		t.Errorf("in Trash: %v", err)
	}
}

func TestAppInfo(t *testing.T) {
	holder, d := testDeps(t)
	info := NewAppInfo(holder, NewWindows(false))
	got, err := info.Get()
	if err != nil || got.ItemsDir != d.Library.ItemsDir() || got.Platform == "" {
		t.Errorf("%+v, %v", got, err)
	}
	one, err := info.ArtifactURL("one")
	if two, err2 := info.ArtifactURL("two"); err != nil || err2 != nil || one == two {
		t.Errorf("%q, %q: %v, %v", one, two, err, err2)
	}
	if _, err := info.ArtifactURL("../x"); err == nil {
		t.Error("a URL for a bad id")
	}
	if err := info.OpenExternal("file:///etc/hosts"); err == nil {
		t.Error("a file was handed to the system")
	}
}

// What Follow hears of is found at once.
func TestSearchFollowsTheLibrary(t *testing.T) {
	ctx := context.Background()
	holder, d := testDeps(t)
	service := NewArtifacts(holder, NewWindows(true))
	before := create(t, d, library.AuthorUser, "page.md", "Đường dẫn")
	found := func(query string) []string {
		t.Helper()
		ids, err := service.Search(ctx, query, 0)
		if err != nil || ids == nil {
			t.Fatalf("%v, %v", ids, err)
		}
		if hits, err := service.Snippets(ctx, query, ids); err != nil || len(hits) != len(ids) {
			t.Fatalf("%v, %v", hits, err)
		}
		return ids
	}

	if got := found("duong"); len(got) != 0 {
		t.Errorf("indexed with nothing following: %v", got)
	}
	d.SyncSearch(ctx)
	if got := found("duong"); !slices.Equal(got, []string{before.ID}) {
		t.Errorf("after the sync: %v", got)
	}

	d.Follow(NewWindows(true))
	a := create(t, d, library.AuthorUser, "page.html", "<p>zebra</p>")
	if got := found("zebra"); !slices.Equal(got, []string{a.ID}) {
		t.Errorf("new: %v", got)
	}
	if _, _, err := d.Library.Revise(ctx, a.ID, library.Revision{Paths: upload(t, "page.html", "<p>giraffe</p>"), Author: library.AuthorCLI}); err != nil {
		t.Fatal(err)
	}
	if old, new := found("zebra"), found("giraffe"); len(old) != 0 || !slices.Equal(new, []string{a.ID}) {
		t.Errorf("new version: %v, %v", old, new)
	}
	if _, err := d.Library.Trash(ctx, a.ID); err != nil {
		t.Fatal(err)
	}
	if got := found("giraffe"); len(got) != 0 {
		t.Errorf("in Trash: %v", got)
	}
}

// Only a path the dialog returned or one dropped on a window is imported.
func TestImportTakesGrantedPathsOnly(t *testing.T) {
	ctx := context.Background()
	holder, d := testDeps(t)
	ws, _ := fakeWindows()
	service := NewArtifacts(holder, ws)

	file := func(name, content string) string {
		t.Helper()
		path := filepath.Join(t.TempDir(), name)
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
		return path
	}
	picked, dropped, other := file("picked.html", "<title>Picked</title>"), file("dropped.md", "# Dropped"), file("other.html", "x")
	service.open = func(mygo.OpenDialogOptions) ([]string, error) { return []string{picked}, nil }

	for _, paths := range [][]string{{picked}, {other}, {"relative.html"}, nil} {
		_, inspect := service.Inspect(ctx, paths)
		_, make := service.Create(ctx, artifacts.ArtifactCreate{Paths: paths}, 0)
		if inspect == nil || make == nil {
			t.Errorf("%v: imported without a grant: %v, %v", paths, inspect, make)
		}
	}
	if got, err := service.PickFiles(ctx, "file"); err != nil || len(got) != 1 {
		t.Fatalf("%v, %v", got, err)
	}
	if _, err := service.PickFiles(ctx, "anything"); err == nil {
		t.Error("a bad mode")
	}
	ws.fileDropped(&mygo.FileDropEvent{Paths: []string{dropped}})

	found, err := service.Inspect(ctx, []string{picked})
	if err != nil || found.Kind != artifacts.KindHTML || found.Title != "Picked" || found.PreviewHTML == "" {
		t.Errorf("%+v, %v", found, err)
	}
	if _, err := service.Inspect(ctx, []string{other}); !errors.Is(err, artifacts.ErrBadPath) {
		t.Errorf("not granted: %v", err)
	}
	folder, err := d.Library.CreateFolder(ctx, 0, "Work")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := service.Create(ctx, artifacts.ArtifactCreate{Paths: []string{dropped}}, folder.ID+1); !errors.Is(err, library.ErrNoFolder) {
		t.Errorf("into no folder: %v", err)
	}
	made, err := service.Create(ctx, artifacts.ArtifactCreate{Paths: []string{dropped}, Slug: "asked", Tags: []string{"One"}}, folder.ID)
	if err != nil || made.Notes == nil || made.Artifact.ID != "asked" || made.Artifact.Title != "Dropped" ||
		!made.Artifact.Network || len(made.Artifact.Tags) != 1 || made.Artifact.FolderID != folder.ID {
		t.Fatalf("%+v, %v", made, err)
	}
	versions, err := d.Library.Versions(ctx, made.Artifact.ID)
	if err != nil || len(versions) != 1 || versions[0].Author != library.AuthorUser {
		t.Errorf("%+v, %v", versions, err)
	}
}

func TestTrashAndBack(t *testing.T) {
	ctx := context.Background()
	holder, d := testDeps(t)
	ws, _ := fakeWindows()
	service := NewArtifacts(holder, ws)
	a := create(t, d, library.AuthorUser, "page.html", "x")

	if err := service.Delete(ctx, a.ID); !errors.Is(err, library.ErrNotInTrash) {
		t.Errorf("deleted out of Trash: %v", err)
	}
	if got, err := service.Trash(ctx, a.ID); err != nil || got.DeletedAt == 0 {
		t.Fatalf("%+v, %v", got, err)
	}
	if list, err := service.ListTrash(ctx); err != nil || len(list) != 1 {
		t.Errorf("%+v, %v", list, err)
	}
	if got, err := service.Restore(ctx, a.ID); err != nil || got.DeletedAt != 0 {
		t.Fatalf("%+v, %v", got, err)
	}
	if _, err := service.Trash(ctx, a.ID); err != nil {
		t.Fatal(err)
	}
	if err := service.Delete(ctx, a.ID); err != nil {
		t.Fatal(err)
	}
	if list, err := service.ListTrash(ctx); err != nil || list == nil || len(list) != 0 {
		t.Errorf("%+v, %v", list, err)
	}
}

// Version history (00-overview §5): a preview is served on a host of its own,
// and a restore makes the next version with the network off.
func TestHistoryService(t *testing.T) {
	ctx := context.Background()
	holder, d := testDeps(t)
	service := NewArtifacts(holder, NewWindows(false))
	info := NewAppInfo(holder, NewWindows(false))
	a := create(t, d, library.AuthorUser, "page.md", "# one")
	if _, _, err := d.Library.Revise(ctx, a.ID, library.Revision{Paths: upload(t, "page.md", "# two"), Author: library.AuthorUser}); err != nil {
		t.Fatal(err)
	}

	old, err := service.VersionSource(ctx, a.ID, 1)
	if err != nil || old.Text != "# one" {
		t.Errorf("%+v, %v", old, err)
	}
	for _, n := range []int{0, 3} {
		if _, err := service.VersionSource(ctx, a.ID, n); !errors.Is(err, library.ErrNoVersion) {
			t.Errorf("version %d: %v", n, err)
		}
	}

	preview, err := info.HistoryURL(a.ID, 1)
	current, _ := info.ArtifactURL(a.ID)
	if err != nil || preview == current {
		t.Fatalf("%q, %q, %v", preview, current, err)
	}
	// The scheme answers that address with the old version and the policy.
	if w := get(SchemeHandler(holder, locked), "GET", preview); w.Body.String() != "# one" || w.Header().Get(csp) == "" {
		t.Errorf("preview: %d %q %q", w.Code, w.Body, w.Header().Get(csp))
	}
	for _, bad := range []struct {
		id string
		n  int
	}{{"../x", 1}, {a.ID, 0}} {
		if url, err := info.HistoryURL(bad.id, bad.n); err == nil {
			t.Errorf("%+v: %q", bad, url)
		}
	}

	restored, err := service.RestoreVersion(ctx, a.ID, 1, "back")
	if err != nil || restored.Version != 3 || restored.Network {
		t.Errorf("%+v, %v", restored, err)
	}
	versions, err := service.Versions(ctx, a.ID)
	if err != nil || len(versions) != 3 || versions[0].N != 3 || versions[0].Note != "back" || versions[0].Author != library.AuthorUser {
		t.Errorf("%+v, %v", versions, err)
	}
}

func TestNavService(t *testing.T) {
	ctx := context.Background()
	holder, d := testDeps(t)
	service := NewArtifacts(holder, NewWindows(false))
	a := create(t, d, library.AuthorUser, "page.md", "# one")

	none, err := service.Nav(ctx, a.ID, 1)
	if err != nil || none.Items == nil || len(none.Items) != 0 || none.Note != "" {
		t.Errorf("without nav.json: %+v, %v", none, err)
	}
	file := filepath.Join(d.Library.VersionDir(a.ID, 1), nav.FileName)
	write := func(content string) NavTree {
		t.Helper()
		if err := os.WriteFile(file, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
		got, err := service.Nav(ctx, a.ID, 1)
		if err != nil || got.Items == nil {
			t.Fatalf("%+v, %v", got, err)
		}
		return got
	}
	if got := write(`{"version":1,"items":[{"title":"One","path":"` + a.Entry + `","fragment":"one"}]}`); got.Note != "" || len(got.Items) != 1 || got.Items[0].Fragment != "one" {
		t.Errorf("%+v", got)
	}
	if got := write(`{"version":2}`); len(got.Items) != 0 || !strings.HasPrefix(got.Note, nav.ErrInvalid.Error()) {
		t.Errorf("invalid: %+v", got)
	}
	for _, n := range []int{0, 2} {
		if _, err := service.Nav(ctx, a.ID, n); !errors.Is(err, library.ErrNoVersion) {
			t.Errorf("version %d: %v", n, err)
		}
	}
	if _, err := service.Nav(ctx, "../x", 1); err == nil {
		t.Error("bad id")
	}
}

// The page filters what is found, by tag and folder: a search that left some out
// would lose matches.
func TestSearchReturnsEveryHit(t *testing.T) {
	ctx := context.Background()
	holder, d := testDeps(t)
	service := NewArtifacts(holder, NewWindows(true))
	const total = 501
	for range total {
		create(t, d, library.AuthorUser, "page.md", "zebra")
	}
	d.SyncSearch(ctx)
	if ids, err := service.Search(ctx, "zebra", 0); err != nil || len(ids) != total {
		t.Errorf("%d of %d, %v", len(ids), total, err)
	}
}

// Neither is what the user chooses or drops imported when it is in the data of
// the app or holds it: an artifact would hold the database, and its script
// could send that away.
func TestImportRefusesTheDataOfTheApp(t *testing.T) {
	ctx := context.Background()
	holder, d := testDeps(t)
	ws, _ := fakeWindows()
	service := NewArtifacts(holder, ws)
	data := filepath.Dir(d.Library.ItemsDir())
	outer := filepath.Dir(data)
	if err := os.WriteFile(filepath.Join(outer, "index.html"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	a := create(t, d, library.AuthorUser, "page.html", "x")
	inside := d.Library.VersionDir(a.ID, 1)
	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(outer, link); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{outer, data, inside, filepath.Join(inside, "index.html"), link} {
		paths := []string{path}
		ws.fileDropped(&mygo.FileDropEvent{Paths: paths})
		_, inspect := service.Inspect(ctx, paths)
		_, made := service.Create(ctx, artifacts.ArtifactCreate{Paths: paths}, 0)
		_, revised := service.Revise(ctx, a.ID, paths)
		for _, err := range []error{inspect, made, revised} {
			if err == nil || !strings.Contains(err.Error(), "the data of Artifacts") {
				t.Errorf("%s: %v", path, err)
			}
		}
	}
	if list, err := d.Library.List(ctx); err != nil || len(list) != 1 {
		t.Errorf("%d artifacts, %v", len(list), err)
	}
}

// A new version uploaded by hand (M6) takes a granted path only, is by the user,
// and leaves the network as it is.
func TestReviseByHand(t *testing.T) {
	ctx := context.Background()
	holder, d := testDeps(t)
	ws, _ := fakeWindows()
	service := NewArtifacts(holder, ws)
	a := create(t, d, library.AuthorUser, "page.html", "one")

	paths := upload(t, "page.html", "two")
	if _, err := service.Revise(ctx, a.ID, paths); !errors.Is(err, artifacts.ErrBadPath) {
		t.Errorf("not granted: %v", err)
	}
	service.open = func(mygo.OpenDialogOptions) ([]string, error) { return paths, nil }
	if _, err := service.PickFiles(ctx, "file"); err != nil {
		t.Fatal(err)
	}
	got, err := service.Revise(ctx, a.ID, paths)
	if err != nil || got.Notes == nil || got.Artifact.Version != 2 || !got.Artifact.Network {
		t.Fatalf("%+v, %v", got, err)
	}
	if _, err := service.SetNetwork(ctx, a.ID, false); err != nil {
		t.Fatal(err)
	}
	if got, err = service.Revise(ctx, a.ID, paths); err != nil || got.Artifact.Version != 3 || got.Artifact.Network {
		t.Errorf("%+v, %v", got, err)
	}
	versions, err := service.Versions(ctx, a.ID)
	if err != nil || len(versions) != 3 || versions[0].Author != library.AuthorUser {
		t.Errorf("%+v, %v", versions, err)
	}
	if _, err := service.Trash(ctx, a.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := service.Revise(ctx, a.ID, paths); !errors.Is(err, library.ErrInTrash) {
		t.Errorf("in Trash: %v", err)
	}
}

// bigPage is the size of an upload whose copy lasts long enough to be caught.
const bigPage = 64 << 20

// midCopy runs write, and then once part of a copy of bigPage bytes is in the
// staging folder of d.
func midCopy(t *testing.T, d *Deps, then, write func()) {
	t.Helper()
	// The data directory of a library is the parent of its items.
	staged := filepath.Join(filepath.Dir(d.Library.ItemsDir()), "staging", "*", "content", "*")
	stop, seen := make(chan struct{}), make(chan bool)
	go func() {
		for {
			found, _ := filepath.Glob(staged)
			for _, path := range found {
				if info, err := os.Stat(path); err == nil && info.Size() > 0 && info.Size() < bigPage {
					then()
					seen <- true
					return
				}
			}
			select {
			case <-stop:
				seen <- false
				return
			case <-time.After(50 * time.Microsecond):
			}
		}
	}()
	write()
	close(stop)
	if !<-seen {
		t.Fatal("the copy was over before it was seen")
	}
}

// A write the app has accepted outlives its page: a quit closes the windows,
// which ends their contexts, before the library waits for the writes.
func TestAcceptedWritesOutliveTheirPage(t *testing.T) {
	holder, d := testDeps(t)
	ws, _ := fakeWindows()
	service := NewArtifacts(holder, ws)
	big := upload(t, "page.html", strings.Repeat("a", bigPage))
	service.grants.Add(big)

	// write makes a version while the page goes away.
	write := func(name string, call func(context.Context) error) {
		t.Helper()
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		midCopy(t, d, cancel, func() {
			if err := call(ctx); err != nil {
				t.Errorf("%s: %v", name, err)
			}
		})
	}
	var id string
	write("Create", func(ctx context.Context) error {
		got, err := service.Create(ctx, artifacts.ArtifactCreate{Paths: big, Title: "Big"}, 0)
		id = got.Artifact.ID
		return err
	})
	write("Revise", func(ctx context.Context) error {
		_, err := service.Revise(ctx, id, big)
		return err
	})
	write("RestoreVersion", func(ctx context.Context) error {
		_, err := service.RestoreVersion(ctx, id, 1, "")
		return err
	})
}

// The Cancel button of the create form is the one thing that ends an upload.
func TestCancelCreate(t *testing.T) {
	ctx := context.Background()
	holder, d := testDeps(t)
	ws, _ := fakeWindows()
	service := NewArtifacts(holder, ws)
	big := upload(t, "page.html", strings.Repeat("a", bigPage))
	service.grants.Add(big)
	// With nothing under way there is nothing to give up.
	service.CancelCreate(ctx)

	req := artifacts.ArtifactCreate{Paths: big, Title: "Big"}
	midCopy(t, d, func() { service.CancelCreate(ctx) }, func() {
		if _, err := service.Create(ctx, req, 0); !errors.Is(err, context.Canceled) {
			t.Errorf("cancelled: %v", err)
		}
	})
	if list, err := d.Library.List(ctx); err != nil || len(list) != 0 {
		t.Errorf("%+v, %v", list, err)
	}
	// The next upload is not the one given up.
	if _, err := service.Create(ctx, req, 0); err != nil {
		t.Error(err)
	}
}
