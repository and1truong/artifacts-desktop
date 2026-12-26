//go:build e2e && darwin

package e2e

// The preview of an upload on the create page (PreviewPane.tsx,
// docs/plan/04-security.md R4): the HTML of the chosen file in a frame of the
// app's own page, as srcdoc with an empty sandbox. It must run nothing.
//
// The control is the same page as the page of an artifact, where its scripts and
// its refresh do run: each then asks the handler for a file, which its log
// shows.

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"
)

const previewControl = "preview-control"

// What only a script or a refresh of the preview page asks for.
var previewRuns = []string{"script", "handler", "refresh"}

func (r *isolation) createPreview(t *testing.T) {
	a := r.a
	marker := r.base(victim) + "pic.png"
	// The webview may keep an image it has: the two places ask for other ones.
	page := func(where string) []byte {
		data := testFile(t, "hostile", "preview", "index.html")
		data = bytes.ReplaceAll(data, []byte("from=preview-"), []byte("from="+where+"-"))
		return bytes.ReplaceAll(data, []byte("MARKER"), []byte(marker))
	}
	write := func(path string, data []byte) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, data, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	asked := func(m mark, what string) bool {
		return slices.ContainsFunc(since[request](a, "requests.log", m.requests), func(q request) bool {
			return q.URL == marker+"?from="+what
		})
	}

	write(filepath.Join(r.files(previewControl, 1), "index.html"), page("control"))
	m, before := r.mark(), r.state(t)
	r.show(t, previewControl)
	for _, what := range append([]string{"markup"}, previewRuns...) {
		if !Poll(10*time.Second, func() bool { return asked(m, "control-"+what) }) {
			t.Errorf("harness: the control did not ask for %s: the preview check cannot see it", what)
		}
	}
	if !Poll(5*time.Second, func() bool { return r.state(t).Messages > before.Messages }) {
		t.Error("harness: the control's message did not reach the app page")
	}

	chosen := filepath.Join(a.Root, "private", "preview.html")
	write(chosen, page("preview"))
	pick, err := json.Marshal([]string{chosen})
	if err != nil {
		t.Fatal(err)
	}
	// What the dialog of a test build chooses.
	write(filepath.Join(a.Data, "pick.json"), pick)
	if err := a.Eval(r.window, `(history.pushState(null, "", "/artifacts/new"), dispatchEvent(new PopStateEvent("popstate")), true)`, nil); err != nil {
		t.Fatal(err)
	}
	if err := a.Wait(r.window, `!!document.querySelector(".create") && !document.querySelector("iframe")`, 10*time.Second); err != nil {
		t.Fatalf("no create page: %v", err)
	}
	time.Sleep(time.Second)
	m, before = r.mark(), r.state(t)
	r.click(t, "button", "Choose file")
	if err := a.Wait(r.window, `!!document.querySelector('iframe[title="Preview"]')`, 15*time.Second); err != nil {
		t.Fatalf("no preview: %v", err)
	}
	if !Poll(10*time.Second, func() bool { return asked(m, "preview-markup") }) {
		t.Fatal("harness: the preview did not draw the page: nothing is shown by what it did not do")
	}
	// Past the refresh, one second after the page loaded.
	time.Sleep(3 * time.Second)

	for _, what := range previewRuns {
		if asked(m, "preview-"+what) {
			t.Errorf("the preview ran the page's %s", what)
		}
	}
	var frame struct {
		Count         int
		Sandbox       *string
		Src           *string
		Srcdoc, Apart bool
	}
	if err := a.Eval(r.window, `(() => {
		const f = document.querySelector("iframe");
		return { count: document.querySelectorAll("iframe").length, sandbox: f.getAttribute("sandbox"),
			src: f.getAttribute("src"), srcdoc: f.srcdoc.includes("preview-markup"), apart: f.contentDocument === null };
	})()`, &frame); err != nil {
		t.Fatal(err)
	}
	// Apart: an opaque origin, so not the app page's.
	if frame.Count != 1 || frame.Sandbox == nil || *frame.Sandbox != "" || frame.Src != nil || !frame.Srcdoc || !frame.Apart {
		t.Errorf("preview frame: %+v", frame)
	}
	state := r.state(t)
	if state.URL != appURL+"/artifacts/new" || state.Messages != before.Messages || !slices.Equal(state.Violations, before.Violations) {
		t.Errorf("the preview reached the app page: %+v, before %+v", state, before)
	}
	if got := since[probe](a, "probes.log", m.probes); len(got) != 0 {
		t.Errorf("reports: %+v", got)
	}
	if got := since[prompt](a, "prompts.log", m.prompts); len(got) != 0 {
		t.Errorf("the app was asked about links or downloads: %+v", got)
	}
	if hits := since[hit](a, "canary.log", m.canary); len(hits) != 0 {
		t.Errorf("the canary was called: %+v", hits)
	}
	if got := r.windows(t); len(got) != 1+r.opened {
		t.Errorf("windows: %+v, want %d", got, 1+r.opened)
	}
}
