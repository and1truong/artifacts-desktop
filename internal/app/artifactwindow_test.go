package app

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo"

	"devtools/artifacts/internal/library"
	"devtools/core/artifactfs"
)

// R5: the window of an artifact goes to the files of that artifact only.
func TestArtifactWindowNavigation(t *testing.T) {
	own := "artifact://" + testKey.Host("demo")
	win := "http://" + testKey.Host("demo") + ".artifact.localhost"
	for _, u := range []string{
		own + "/a/demo/",
		own + "/a/demo/index.html",
		own + "/a/demo/sub/page.html?q=1#top",
		own + "/a/demo/#section",
	} {
		for _, goos := range []string{"darwin", "windows"} {
			if !AllowArtifactNavigation(goos, testKey, "demo", u) {
				t.Errorf("%s refused %q", goos, u)
			}
		}
	}
	if !AllowArtifactNavigation("windows", testKey, "demo", win+"/a/demo/") || AllowArtifactNavigation("darwin", testKey, "demo", win+"/a/demo/") {
		t.Error("the http form of the origin is that of Windows only")
	}
	for _, u := range []string{
		"",
		own,
		own + "/",
		own + "/a/demo",
		own + "/a/demo2/",
		own + "/a/other/",
		own + "/_vendor/0123456789ab/manifest.json",
		own + "/a/demo/../other/",
		own + "/a/demo/%2e%2e/other/",
		own + "/a/demo/..%2fother/",
		own + "/a/demo/./x",
		own + ":80/a/demo/",
		"artifact://user@" + testKey.Host("demo") + "/a/demo/",
		"artifact://" + testKey.Host("other") + "/a/demo/",
		"artifact://files/a/demo/",
		// The host anyone can work out from the id (R12).
		"artifact://h2a97516c354b6884/a/demo/",
		"artifact:/a/demo/",
		"mygo://localhost/",
		"mygo://localhost/a/demo/",
		"http://mygo.localhost/",
		"https://" + testKey.Host("demo") + ".artifact.localhost/a/demo/",
		"https://example.invalid/a/demo/",
		"file:///etc/hosts",
		"about:blank",
		"about:srcdoc",
		"data:text/html,<p>x</p>",
		"blob:" + own + "/3b1e",
		"javascript:alert(1)",
		"/a/demo/",
		"%zz",
	} {
		for _, goos := range []string{"darwin", "windows"} {
			if AllowArtifactNavigation(goos, testKey, "demo", u) {
				t.Errorf("%s allowed %q", goos, u)
			}
		}
	}
}

// R13: a refused navigation to the web or to a mail address is asked about,
// with the same limits as window.open, whose gate it shares.
func TestArtifactWindowAsksAboutLinks(t *testing.T) {
	p := &fakePrompter{asking: make(chan mygo.MessageOptions), answer: make(chan bool)}
	g, pass := clockGate()
	guard := guardArtifactNavigation("darwin", testKey, "demo", nil, p, g)
	open := openHandler(nil, p, g)
	navigate := func(u string) (prevented bool) {
		e := &mygo.NavigateEvent{URL: u}
		guard(e)
		return e.DefaultPrevented()
	}
	asked := func() {
		t.Helper()
		select {
		case <-p.asking:
		case <-time.After(5 * time.Second):
			t.Fatal("no question")
		}
	}
	reply := func(yes bool) {
		t.Helper()
		p.answer <- yes
		answered(t, g)
	}
	const link, mail = "https://example.invalid/x", "mailto:a@example.invalid"

	own := ArtifactURL("darwin", testKey, "demo") + "page.html"
	if navigate(own) {
		t.Error("the artifact's own page was refused")
	}
	// Neither asked about nor let through.
	for _, u := range []string{"file:///etc/hosts", "mygo://localhost/", "data:text/html,x", ArtifactURL("darwin", testKey, "other")} {
		if !navigate(u) {
			t.Errorf("%q was let through", u)
		}
	}
	if !navigate(link) {
		t.Error("the link took the window with it")
	}
	asked()
	// While that question is open.
	if !navigate(mail) {
		t.Error("the mail address took the window with it")
	}
	open(mygo.WindowOpenRequest{URL: mail})
	reply(false)
	// Right after the Cancel.
	if !navigate(link) {
		t.Error("the link took the window with it")
	}
	pass(cancelPause)
	if !navigate(mail) {
		t.Error("the mail address took the window with it")
	}
	asked()
	reply(true)
	want := []string{"confirm " + link, "confirm " + mail, "open " + mail}
	for range 1000 {
		if len(p.log()) >= len(want) {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	if got := p.log(); !slices.Equal(got, want) {
		t.Errorf("%q, want %q", got, want)
	}
}

// R5: the page cannot name the window.
func TestArtifactWindowKeepsItsTitle(t *testing.T) {
	e := &mygo.TitleEvent{Title: "CC Viewer"}
	keepTitle(e)
	if !e.DefaultPrevented() {
		t.Error("the page's title went through")
	}
}

// R5: untrusted, with the storage of the app's windows.
func TestArtifactWindowOptions(t *testing.T) {
	for _, isolated := range []bool{false, true} {
		ws := NewWindows(isolated)
		o := ws.artifactOptions("Report")
		page := o.Page
		if !page.Untrusted || len(page.TrustedOrigins) != 0 || page.PreloadScript != "" || page.BackgroundThrottling != ws.options().Page.BackgroundThrottling || o.URL != "" || o.Title != "Report — Artifact" {
			t.Errorf("options = %+v", o)
		}
		if page.Session != ws.options().Page.Session || isolated != (page.Session != nil) {
			t.Errorf("isolated %v: session %+v", isolated, page.Session)
		}
	}
	// Refused before any window is made: this test has no application.
	for _, file := range []string{"..", "../other/", "sub/../../x"} {
		if _, err := NewWindows(false).newArtifactWindow(testKey, "demo", "x", file); err == nil || err.Error() != "bad path" {
			t.Errorf("a window was opened for %q: %v", file, err)
		}
	}
}

// fakePane stands for the window of an artifact.
type fakePane struct {
	id, title, file string
	destroyed       bool
}

func (p *fakePane) SetTitle(title string) { p.title = title }
func (p *fakePane) Destroy()              { p.destroyed = true }
func (p *fakePane) IsDestroyed() bool     { return p.destroyed }

// fakeWindows makes fake panes, listed in the order they were opened.
func fakeWindows() (*Windows, *[]*fakePane) {
	ws := NewWindows(true)
	panes := &[]*fakePane{}
	ws.newPane = func(_ artifactfs.OriginKey, id, title, file string) (artifactPane, error) {
		p := &fakePane{id: id, title: artifactTitle(title), file: file}
		*panes = append(*panes, p)
		return p, nil
	}
	return ws, panes
}

func TestOpenArtifact(t *testing.T) {
	ctx := context.Background()
	_, d := testDeps(t)
	ws, panes := fakeWindows()
	a := create(t, d, library.AuthorUser, "page.html", "x")
	for _, rel := range [][]string{nil, {""}, {"index.html"}, {"./index.html"}} {
		if err := ws.OpenArtifact(ctx, d, a.ID, rel...); err != nil {
			t.Fatalf("%q: %v", rel, err)
		}
	}
	var files []string
	for _, p := range *panes {
		files = append(files, p.file)
	}
	if want := []string{"", "", "index.html", "index.html"}; !slices.Equal(files, want) {
		t.Errorf("files %q, want %q", files, want)
	}
	for _, rel := range [][]string{{".."}, {"../v1/index.html"}, {"gone.md"}, {"index.html", "index.html"}} {
		if err := ws.OpenArtifact(ctx, d, a.ID, rel...); err == nil || err.Error() != "bad path" {
			t.Errorf("%q: %v", rel, err)
		}
	}
	if err := ws.OpenArtifact(ctx, d, "gone"); !errors.Is(err, library.ErrNotFound) {
		t.Errorf("unknown: %v", err)
	}
	if err := ws.OpenArtifact(ctx, d, "../x"); err == nil || err.Error() != "bad id" {
		t.Errorf("bad id: %v", err)
	}
	if len(*panes) != 4 {
		t.Errorf("%d windows", len(*panes))
	}
}

// A page that is loaded keeps its policy: a change of the switch or of the
// content replaces the window.
func TestArtifactWindowsFollowTheLibrary(t *testing.T) {
	ctx := context.Background()
	_, d := testDeps(t)
	ws, panes := fakeWindows()
	a := create(t, d, library.AuthorUser, "page.html", "x")
	b := create(t, d, library.AuthorUser, "page.html", "y")
	for _, id := range []string{a.ID, b.ID} {
		if err := ws.OpenArtifact(ctx, d, id, "index.html"); err != nil {
			t.Fatal(err)
		}
	}
	changed := func() { ws.artifactChanged(ctx, d, a.ID) }
	last := func() *fakePane { return (*panes)[len(*panes)-1] }
	replaced := func(what string, count int) {
		t.Helper()
		if len(*panes) != count || last().id != a.ID || last().destroyed {
			t.Fatalf("%s: %d windows", what, len(*panes))
		}
		for _, p := range (*panes)[:count-1] {
			if p.destroyed != (p.id == a.ID) {
				t.Fatalf("%s: window of %s destroyed: %v", what, p.id, p.destroyed)
			}
		}
	}

	changed()
	if len(*panes) != 2 {
		t.Fatal("replaced without a change")
	}
	title := "Renamed"
	if _, err := d.Library.Update(ctx, a.ID, library.Patch{Title: &title}); err != nil {
		t.Fatal(err)
	}
	changed()
	if len(*panes) != 2 || (*panes)[0].title != "Renamed — Artifact" {
		t.Fatalf("title %q, %d windows", (*panes)[0].title, len(*panes))
	}
	if _, err := d.Library.SetNetwork(ctx, a.ID, false); err != nil {
		t.Fatal(err)
	}
	changed()
	replaced("network off", 3)
	if last().file != "index.html" {
		t.Errorf("file %q", last().file)
	}
	// The new version has no such file: the page of the artifact.
	if _, _, err := d.Library.Revise(ctx, a.ID, library.Revision{Paths: upload(t, "page.md", "# z"), Author: library.AuthorUser}); err != nil {
		t.Fatal(err)
	}
	changed()
	replaced("new version", 4)
	if last().file != "" {
		t.Errorf("file %q", last().file)
	}
	// In Trash it stays; deleted it closes.
	if _, err := d.Library.Trash(ctx, a.ID); err != nil {
		t.Fatal(err)
	}
	changed()
	replaced("trash", 4)
	if err := d.Library.Delete(ctx, a.ID); err != nil {
		t.Fatal(err)
	}
	changed()
	if !last().destroyed || (*panes)[1].destroyed || len(ws.shown) != 1 {
		t.Errorf("after delete: %d shown", len(ws.shown))
	}
}

// Follow is what calls it, on every change of an artifact.
func TestFollow(t *testing.T) {
	ctx := context.Background()
	_, d := testDeps(t)
	ws, panes := fakeWindows()
	a := create(t, d, library.AuthorUser, "page.html", "x")
	if err := ws.OpenArtifact(ctx, d, a.ID); err != nil {
		t.Fatal(err)
	}
	d.Follow(ws)
	if _, err := d.Library.SetNetwork(ctx, a.ID, false); err != nil {
		t.Fatal(err)
	}
	for range 1000 {
		ws.artifactsMu.Lock()
		n := len(*panes)
		ws.artifactsMu.Unlock()
		if n == 2 {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	ws.artifactsMu.Lock()
	defer ws.artifactsMu.Unlock()
	if len(*panes) != 2 || !(*panes)[0].destroyed {
		t.Errorf("%d windows", len(*panes))
	}

	// A migration takes over the key of another app: read again at once.
	_, empty := testDeps(t)
	empty.Follow(NewWindows(true))
	before := empty.Key().Host("demo")
	if taken, err := empty.Library.AdoptOriginKey(ctx, []byte(strings.Repeat("k", 32))); err != nil || !taken {
		t.Fatal(taken, err)
	}
	if empty.Key().Host("demo") == before {
		t.Error("the old key is still used")
	}
}
