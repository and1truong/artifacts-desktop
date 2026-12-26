//go:build e2e && darwin

package e2e

// The pictures of the list (slice T1): the app captures every HTML and TSX
// artifact of the run in a hidden window, the hostile ones too, unasked. None
// of them may reach anything from there, though all have the network on.
//
// ART_E2E_THUMBS=<dir> keeps a copy of the pictures, for a look.

import (
	"bytes"
	"image/png"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

const (
	thumbHTML  = "thumb-html"
	thumbTSX   = "thumb-tsx"
	thumbTitle = "Artifacts thumbnail"
)

func (r *isolation) thumbHost(id string) string { return r.key.Host(id + "@thumb") }

// pictured are the artifacts of the run that have a picture, and the version
// pictured.
func (r *isolation) pictured() map[string]int {
	ids := map[string]int{thumbHTML: 1, thumbTSX: 1, versioned: 2, previewControl: 1}
	for _, s := range append(slices.Clone(r.hostile), r.net...) {
		ids[s.id] = 1
	}
	return ids
}

func (r *isolation) checkThumbnails(t *testing.T) {
	t.Helper()
	a := r.a
	picture := func(id string, n int) string {
		return filepath.Join(a.Data, "thumbnails", id, "v"+strconv.Itoa(n)+".png")
	}
	failed := func(id string) bool {
		log, err := os.ReadFile(filepath.Join(a.Root, "app.log"))
		return err == nil && bytes.Contains(log, []byte("artifact "+id+": thumbnail:"))
	}
	// One at a time, each in its own window, which goes with it.
	most := 0
	done := Poll(150*time.Second, func() bool {
		windows, err := a.allWindows()
		if err == nil {
			hidden := 0
			for _, w := range windows {
				if w.Title == thumbTitle {
					hidden++
				}
			}
			most = max(most, hidden)
		}
		for id, n := range r.pictured() {
			if _, err := os.Stat(picture(id, n)); err != nil && !failed(id) {
				return false
			}
		}
		return true
	})
	if !done {
		t.Fatal("harness: the pictures were not all made")
	}
	if most != 1 {
		t.Errorf("at most %d capture windows were seen, want 1", most)
	}
	if !Poll(5*time.Second, func() bool {
		windows, err := a.allWindows()
		return err == nil && len(windows) == 1
	}) {
		t.Error("a capture window is left")
	}
	for id, n := range r.pictured() {
		data, err := os.ReadFile(picture(id, n))
		if err != nil {
			t.Errorf("no picture of %s: %v", id, err)
			continue
		}
		img, err := png.Decode(bytes.NewReader(data))
		if err != nil || img.Bounds().Dx() != 640 || img.Bounds().Dy() != 400 {
			t.Errorf("picture of %s: %v", id, err)
			continue
		}
		if dir := os.Getenv("ART_E2E_THUMBS"); dir != "" {
			if err := os.WriteFile(filepath.Join(dir, id+".png"), data, 0o600); err != nil {
				t.Error(err)
			}
		}
		if id == thumbHTML || id == thumbTSX {
			// Green, which only an animation frame paints.
			red, green, _, _ := img.At(600, 380).RGBA()
			if green>>8 < 120 || red>>8 > 90 {
				t.Errorf("picture of %s is not drawn: red %d, green %d", id, red>>8, green>>8)
			}
		}
	}
	// The list shows them as images and frames nothing.
	if err := a.Wait(r.window, `!document.querySelector("iframe") && `+
		`document.querySelectorAll('.art-card .thumb img[src^="data:image/png"]').length === `+strconv.Itoa(len(r.pictured())), 15*time.Second); err != nil {
		t.Error(err)
	}
	r.checkCaptureProbes(t)
}

// checkCaptureProbes reads what the hostile pages reported while captured. The
// reports are requests to the host of the capture, which the recorder of probes
// does not take for its own.
func (r *isolation) checkCaptureProbes(t *testing.T) {
	t.Helper()
	a := r.a
	requests := Lines[request](a, "requests.log")
	reports := func(id string) map[string][]string {
		found := map[string][]string{}
		for _, q := range requests {
			u, err := url.Parse(q.URL)
			if err != nil || u.Host != r.thumbHost(id) {
				continue
			}
			report, ok := strings.CutPrefix(u.EscapedPath(), "/a/"+id+"/__probe/")
			if !ok {
				continue
			}
			name, result, _ := strings.Cut(report, "/")
			name, err1 := url.PathUnescape(name)
			result, err2 := url.PathUnescape(result)
			if err1 != nil || err2 != nil {
				t.Errorf("a report of %s: %s", id, q.URL)
			}
			found[name] = append(found[name], result)
		}
		return found
	}

	got := reports(thumbHTML)
	for name, want := range map[string]string{"rtc": "undefined undefined", "popup": "null", "stayed": "yes"} {
		if !slices.Equal(got[name], []string{want}) {
			t.Errorf("capture of %s: %s is %q, want %q", thumbHTML, name, got[name], want)
		}
	}
	left := decision{Kind: "navigate-thumbnail", URL: "https://example.invalid/leave"}
	if policy := Lines[decision](a, "policy.log"); !slices.Contains(policy, left) {
		t.Errorf("the capture's move away did not reach the policy: %+v", policy)
	}

	// No request leaves a capture: every attempt of the network probes is
	// refused. A form is stopped by the sandbox, without a violation.
	for _, s := range r.net {
		got := reports(s.id)
		if own := got["win-net-own"]; !slices.Equal(own, []string{"script=ran style=applied image=3x2 fetch=200"}) {
			t.Errorf("capture of %s: net-own %q", s.id, own)
		}
		for _, context := range netContexts {
			results := got["win-net-"+context]
			t.Logf("capture %s %-7s %q", s.id, context, results)
			if len(results) != 1 {
				t.Errorf("capture of %s: net-%s reported %d times", s.id, context, len(results))
				continue
			}
			for _, field := range strings.Fields(results[0]) {
				key, value, _ := strings.Cut(field, "=")
				ok := strings.HasPrefix(value, "violation:"+directives[key])
				switch key {
				case "other-ran":
					ok = value == "no"
				case "imported":
					ok = value == "threw:NetworkError"
				case "form":
					ok = ok || value == "none"
				default:
					// A worker is told of no violation in this webview.
					ok = ok || context == "worker" && value == "none"
				}
				if !ok {
					t.Errorf("capture of %s: net-%s: %s is %q", s.id, context, key, value)
				}
			}
		}
	}
	// What the handler saw of the reaches for another artifact's file.
	for _, q := range requests {
		if strings.Contains(q.URL, "from=net-") {
			t.Errorf("a capture's request reached another artifact: %+v", q)
		}
	}

	if got := Lines[probe](a, "probes.log"); len(got) != 0 {
		t.Errorf("a capture reported as a frame or a window: %+v", got)
	}
	if got := Lines[hit](a, "canary.log"); len(got) != 0 {
		t.Errorf("a capture called the canary: %+v", got)
	}
	if got := Lines[prompt](a, "prompts.log"); len(got) != 0 {
		t.Errorf("a capture asked about links or downloads: %+v", got)
	}
	if entries, err := os.ReadDir(filepath.Join(a.Data, "downloads")); err == nil && len(entries) != 0 {
		t.Errorf("a capture saved %d files", len(entries))
	}
}
