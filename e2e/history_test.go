//go:build e2e && darwin

package e2e

// The history host (docs/artifacts/00-overview.md §5): the preview of an old
// version has a storage of its own, so it cannot read or damage that of the
// current one, and it never has the network. The current version is the
// control: there the same script finds what it stored, reads the files and the
// frame, and nothing is refused.

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"
)

const versioned = "versioned"

// historyReport is what history.js says of the page it ran in.
type historyReport struct {
	Origin, Version, Before, Fetched, Framed, Network string
}

func (r *isolation) historyHost(t *testing.T) {
	a := r.a
	env, err := json.Marshal(map[string]string{"current": r.base(versioned)})
	if err != nil {
		t.Fatal(err)
	}
	for n := 1; n <= 2; n++ {
		if err := os.WriteFile(filepath.Join(r.files(versioned, n), "env.json"), env, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	past := "artifact://" + r.key.Host(versioned+"@1")
	if past == r.origin(versioned) {
		t.Fatal("harness: the history host is that of the artifact")
	}
	reports := func() []historyReport {
		var got []historyReport
		if err := a.Eval(r.window, `window.__ccvRun.history`, &got); err != nil {
			t.Fatal(err)
		}
		return got
	}
	// next waits for the report of the page that open puts into the frame.
	next := func(what string, open func()) historyReport {
		t.Helper()
		before := len(reports())
		open()
		var got []historyReport
		if !Poll(15*time.Second, func() bool { got = reports(); return len(got) > before }) {
			t.Fatalf("%s: no report", what)
		}
		t.Logf("history, %s: %+v", what, got[before])
		return got[before]
	}
	current := func(before string) historyReport {
		return historyReport{Origin: r.origin(versioned), Version: "2", Before: before, Fetched: "200", Framed: "v2", Network: "none"}
	}

	if got, want := next("current", func() { r.show(t, versioned) }), current("null"); got != want {
		t.Errorf("current: %+v, want %+v", got, want)
	}
	// The control of "before": what was stored is found again.
	if got, want := next("current again", func() { r.load(t, versioned, "?v=2&again") }), current("v2"); got != want {
		t.Errorf("current again: %+v, want %+v", got, want)
	}
	old := next("version 1", func() {
		src, err := json.Marshal(past + "/a/" + versioned + "/?v=1")
		if err != nil {
			t.Fatal(err)
		}
		if err := a.Eval(r.window, `(document.querySelector("iframe").src = `+string(src)+`, true)`, nil); err != nil {
			t.Fatal(err)
		}
	})
	// A frame the policy refused stays blank, with the page's own storage.
	if old.Origin != past || old.Version != "1" || old.Before != "null" || old.Fetched != "rejected:TypeError" ||
		old.Network != "violation:connect-src" || !slices.Contains([]string{"v1", "null", "threw:SecurityError"}, old.Framed) {
		t.Errorf("version 1 on its history host: %+v", old)
	}
	// And it left the current storage as it was.
	if got, want := next("current after version 1", func() { r.load(t, versioned, "?v=2&back") }), current("v2"); got != want {
		t.Errorf("current after version 1: %+v, want %+v", got, want)
	}
}
