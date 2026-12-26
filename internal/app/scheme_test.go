package app

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"devtools/artifacts/internal/library"
	"devtools/core/tsxvendor/tsxvendortest"
)

// testDeps is a library in a temp dir, published.
func testDeps(t *testing.T) (*Holder, *Deps) {
	t.Helper()
	ctx := context.Background()
	lib, err := library.Open(ctx, filepath.Join(t.TempDir(), "data"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { lib.Close() })
	d, err := NewDeps(ctx, lib, tsxvendortest.Bundle())
	if err != nil {
		t.Fatal(err)
	}
	h := &Holder{}
	h.Publish(d)
	return h, d
}

// upload writes a file to import.
func upload(t *testing.T, name, content string) []string {
	t.Helper()
	path := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return []string{path}
}

func create(t *testing.T, d *Deps, author, name, content string) library.Artifact {
	t.Helper()
	a, _, err := d.Library.Create(context.Background(), library.New{Paths: upload(t, name, content), Title: "Demo", Author: author})
	if err != nil {
		t.Fatal(err)
	}
	return a
}

func get(h http.Handler, method, url string, headers ...string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, url, nil)
	for i := 0; i+1 < len(headers); i += 2 {
		r.Header.Set(headers[i], headers[i+1])
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

const csp = "Content-Security-Policy"

// locked and unlocked stand for the lock of the web views.
func locked() bool   { return true }
func unlocked() bool { return false }

// The policy is that of 00-overview §6, word for word.
func TestOfflinePolicyIsThatOfTheDesign(t *testing.T) {
	doc, err := os.ReadFile("../../../docs/artifacts/00-overview.md")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(doc), "`"+offlinePolicy+"`") {
		t.Error("offlinePolicy differs from the design")
	}
	for goos, origin := range map[string]string{
		"darwin":  ArtifactOrigin("darwin", testKey, "demo"),
		"windows": ArtifactOrigin("windows", testKey, "demo"),
	} {
		want := strings.ReplaceAll(offlinePolicy, "<o>", origin)
		if got := offlinePolicyFor(goos, testKey.Host("demo")); got != want {
			t.Errorf("%s: %q", goos, got)
		}
	}
	for _, host := range []string{"", "files", "h0123456789abcdef;script-src", "h0123456789abcdef.example.invalid"} {
		if got := offlinePolicyFor("darwin", host); got != "default-src 'none'" {
			t.Errorf("%q: %q", host, got)
		}
	}
}

func TestSchemePolicyFollowsTheSwitch(t *testing.T) {
	ctx := context.Background()
	for _, kind := range []struct{ name, content string }{
		{"page.html", "<!doctype html><title>x</title>"},
		{"page.tsx", "export default function App() { return <p>x</p> }"},
	} {
		t.Run(kind.name, func(t *testing.T) {
			holder, d := testDeps(t)
			h := schemeHandler("darwin", holder, locked, func(ArtifactPage) {})
			a := create(t, d, library.AuthorCLI, kind.name, kind.content)
			origin := ArtifactOrigin("darwin", d.Key(), a.ID)
			base := ArtifactURL("darwin", d.Key(), a.ID)
			want := strings.ReplaceAll(offlinePolicy, "<o>", origin)
			vendor := origin + "/_vendor/" + d.Vendor.Hash + "/manifest.json"

			// Off: every response, refusals too.
			for _, c := range []struct {
				method, url string
				status      int
			}{
				{"GET", base, 200},
				{"HEAD", base, 200},
				{"GET", base + "missing.js", 404},
				{"GET", vendor, 200},
				{"POST", base, 405},
				{"GET", origin + "/elsewhere", 404},
			} {
				w := get(h, c.method, c.url)
				if w.Code != c.status || w.Header().Get(csp) != want {
					t.Errorf("%s %s: %d, %q", c.method, c.url, w.Code, w.Header().Get(csp))
				}
			}
			if got := get(h, "GET", base, "Range", "bytes=0-3"); got.Code != 206 || got.Header().Get(csp) != want {
				t.Errorf("range: %d, %q", got.Code, got.Header().Get(csp))
			}

			// On: none, for what is served from the record of the artifact.
			if _, err := d.Library.SetNetwork(ctx, a.ID, true); err != nil {
				t.Fatal(err)
			}
			on := get(h, "GET", base)
			if on.Code != 200 || on.Header().Values(csp) != nil {
				t.Errorf("on: %d, %q", on.Code, on.Header().Get(csp))
			}
			// The vendor bundle belongs to no one artifact.
			if got := get(h, "GET", vendor).Header().Get(csp); got != want {
				t.Errorf("vendor with the network on: %q", got)
			}
			// No 304, which would leave the webview the headers it had.
			if _, err := d.Library.SetNetwork(ctx, a.ID, false); err != nil {
				t.Fatal(err)
			}
			again := get(h, "GET", base, "If-Modified-Since", "Fri, 01 Jan 2100 00:00:00 GMT", "If-None-Match", "*")
			if again.Code != 200 || again.Header().Get(csp) != want {
				t.Errorf("revalidation: %d, %q", again.Code, again.Header().Get(csp))
			}
		})
	}
}

func TestSchemeServesTheCurrentVersion(t *testing.T) {
	ctx := context.Background()
	holder, d := testDeps(t)
	h := schemeHandler("darwin", holder, locked, func(ArtifactPage) {})
	a := create(t, d, library.AuthorUser, "page.html", "one")
	other := create(t, d, library.AuthorUser, "page.html", "other")
	base := ArtifactURL("darwin", d.Key(), a.ID)
	if w := get(h, "GET", base); w.Body.String() != "one" || w.Header().Get(csp) != "" {
		t.Fatalf("v1: %q, %q", w.Body, w.Header().Get(csp))
	}
	// A revision by an agent switches the network off with the new content.
	if _, _, err := d.Library.Revise(ctx, a.ID, library.Revision{Paths: upload(t, "page.html", "two"), Author: library.AuthorAgent}); err != nil {
		t.Fatal(err)
	}
	if w := get(h, "GET", base); w.Body.String() != "two" || w.Header().Get(csp) == "" {
		t.Errorf("v2: %q, %q", w.Body, w.Header().Get(csp))
	}
	// Another artifact's files are not on this origin, whatever its switch.
	wrong := ArtifactOrigin("darwin", d.Key(), a.ID) + "/a/" + other.ID + "/"
	if w := get(h, "GET", wrong); w.Code != 404 || w.Header().Get(csp) == "" {
		t.Errorf("wrong host: %d, %q", w.Code, w.Header().Get(csp))
	}
	// Trash is served; a deleted artifact is not.
	if _, err := d.Library.Trash(ctx, a.ID); err != nil {
		t.Fatal(err)
	}
	if w := get(h, "GET", base); w.Code != 200 {
		t.Errorf("in Trash: %d", w.Code)
	}
	if err := d.Library.Delete(ctx, a.ID); err != nil {
		t.Fatal(err)
	}
	if w := get(h, "GET", base); w.Code != 404 || w.Header().Get(csp) == "" {
		t.Errorf("deleted: %d", w.Code)
	}
}

// Only a document of an artifact that was served is told of (spike K4).
func TestSchemeTellsOfDocuments(t *testing.T) {
	holder, d := testDeps(t)
	var told []ArtifactPage
	h := schemeHandler("darwin", holder, locked, func(p ArtifactPage) { told = append(told, p) })
	a := create(t, d, library.AuthorUser, "page.html", "<p>x</p>")
	base := ArtifactURL("darwin", d.Key(), a.ID)
	document := []string{"Accept", "text/html,application/xhtml+xml,*/*;q=0.8", "Upgrade-Insecure-Requests", "1"}

	for _, c := range []struct {
		method, url string
		headers     []string
	}{
		{"GET", base, nil},
		{"GET", base, document[:2]},
		{"GET", base, document[2:]},
		{"GET", base, []string{"Accept", "*/*", "Upgrade-Insecure-Requests", "1"}},
		{"HEAD", base, document},
		{"GET", base + "missing.html", document},
		{"GET", ArtifactOrigin("darwin", d.Key(), a.ID) + "/_vendor/" + d.Vendor.Hash + "/manifest.json", document},
	} {
		get(h, c.method, c.url, c.headers...)
	}
	if told != nil {
		t.Fatalf("told of %+v", told)
	}
	get(h, "GET", base+"?v=1", document...)
	get(h, "GET", historyURL("darwin", d.Key(), a.ID, 1)+strings.Replace(a.Entry, ".", "%2E", 1), document...)
	want := []ArtifactPage{
		{Host: d.Key().Host(a.ID), Path: "/a/" + a.ID + "/"},
		{Host: d.Key().Host(HistoryName(a.ID, 1)), Path: "/a/" + a.ID + "/" + a.Entry},
	}
	if !slices.Equal(told, want) {
		t.Errorf("%+v, want %+v", told, want)
	}
}

func TestSchemeBeforeStartup(t *testing.T) {
	w := get(SchemeHandler(&Holder{}, locked), "GET", ArtifactURL("darwin", testKey, "demo"))
	if w.Code != 503 || w.Header().Get(csp) == "" {
		t.Errorf("%d, %q", w.Code, w.Header().Get(csp))
	}
}

// The preview of an old version has a host of its own and never the network
// (00-overview §5).
func TestSchemeServesHistoryOnItsOwnHost(t *testing.T) {
	ctx := context.Background()
	holder, d := testDeps(t)
	a := create(t, d, library.AuthorUser, "page.html", "<p>one</p>")
	a, _, err := d.Library.Revise(ctx, a.ID, library.Revision{Paths: upload(t, "page.html", "<p>two</p>"), Author: library.AuthorUser})
	if err != nil || !a.Network {
		t.Fatalf("%+v: %v", a, err)
	}
	h := SchemeHandler(holder, locked)
	address := func(name, id string) string { return "artifact://" + d.Key().Host(name) + "/a/" + id + "/" }

	current := get(h, http.MethodGet, address(a.ID, a.ID))
	if current.Body.String() != "<p>two</p>" || current.Header().Get(csp) != "" {
		t.Errorf("current: %d %q %q", current.Code, current.Body, current.Header().Get(csp))
	}
	old := get(h, http.MethodGet, address(HistoryName(a.ID, 1), a.ID))
	if old.Body.String() != "<p>one</p>" || old.Header().Get(csp) != offlinePolicyFor("darwin", d.Key().Host(HistoryName(a.ID, 1))) {
		t.Errorf("version 1: %d %q %q", old.Code, old.Body, old.Header().Get(csp))
	}
	for _, url := range []string{
		address(HistoryName(a.ID, 3), a.ID), // no such version
		address(HistoryName("other", 1), a.ID),
		address(HistoryName(a.ID, 1), "other"),
	} {
		if got := get(h, http.MethodGet, url); got.Code != http.StatusNotFound {
			t.Errorf("%s: %d", url, got.Code)
		}
	}
}

// Without the lock of the web views an artifact with the network off is not
// served: on its own host, on that of a history preview and of a capture.
func TestSchemeRefusesOfflineWhenUnlocked(t *testing.T) {
	ctx := context.Background()
	holder, d := testDeps(t)
	var told []ArtifactPage
	h := schemeHandler("darwin", holder, unlocked, func(p ArtifactPage) { told = append(told, p) })
	a := create(t, d, library.AuthorCLI, "page.html", "<p>secret</p>")
	base := ArtifactURL("darwin", d.Key(), a.ID)
	history := historyURL("darwin", d.Key(), a.ID, 1)
	capture := thumbnailURL("darwin", d.Key(), a.ID)
	document := []string{"Accept", "text/html,*/*", "Upgrade-Insecure-Requests", "1"}
	refusal := func(url, method string, headers ...string) {
		t.Helper()
		w := get(h, method, url, headers...)
		body := unlockedText
		if method == http.MethodHead {
			body = ""
		}
		if w.Code != 503 || w.Header().Get(csp) != "default-src 'none'" || w.Body.String() != body ||
			w.Header().Get("Content-Length") != "" || w.Header().Get("Content-Range") != "" {
			t.Errorf("%s %s: %d, %v, %q", method, url, w.Code, w.Header(), w.Body)
		}
	}
	for _, url := range []string{base, history, capture} {
		refusal(url, "GET", document...)
		refusal(url, "HEAD")
		refusal(url, "GET", "Range", "bytes=0-3")
		refusal(url+"missing.js", "GET")
	}
	if told != nil {
		t.Errorf("told of %+v", told)
	}
	// The vendor bundle is of no artifact.
	vendor := ArtifactOrigin("darwin", d.Key(), a.ID) + "/_vendor/" + d.Vendor.Hash + "/manifest.json"
	if w := get(h, "GET", vendor); w.Code != 200 {
		t.Errorf("vendor: %d", w.Code)
	}
	// With the network on the artifact runs all the same; its history preview
	// and its capture, which never have it, do not.
	if _, err := d.Library.SetNetwork(ctx, a.ID, true); err != nil {
		t.Fatal(err)
	}
	if w := get(h, "GET", base); w.Code != 200 || w.Body.String() != "<p>secret</p>" {
		t.Errorf("on: %d, %q", w.Code, w.Body)
	}
	refusal(history, "GET")
	refusal(capture, "GET")
}
