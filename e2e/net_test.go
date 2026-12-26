//go:build e2e && darwin

package e2e

// The network switch of an artifact (docs/artifacts/00-overview.md §6, the
// probes of spike K2). The same artifact tries every way to the network with the
// switch on and then off, in the viewer frame and in its own window, from its own
// document and from those it makes for itself. On is the control: nothing is
// refused, so a refusal seen with it off is the policy's. No server and no real
// network: every address is under example.invalid.

import (
	"encoding/json"
	"math/rand/v2"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

var netProbed = []specimen{
	{id: "net-html", title: "Network probes", entry: "index.html"},
	{id: "net-tsx", title: "Network probes in TSX", entry: "index.tsx", tsx: true},
}

// directives names the directive that has to refuse each attempt of net.js.
var directives = map[string]string{
	"fetch": "connect-src", "xhr": "connect-src", "websocket": "connect-src", "eventsource": "connect-src",
	"beacon": "connect-src", "img": "img-src", "script": "script-src", "style": "style-src", "font": "font-src",
	"media": "media-src", "object": "object-src", "frame": "frame-src", "form": "form-action",
	// A script of another artifact, on its real host.
	"other": "script-src", "importscripts": "script-src",
}

var (
	documentAttempts = []string{"fetch", "xhr", "websocket", "eventsource", "beacon", "img", "script", "style",
		"font", "media", "object", "frame", "form", "other"}
	workerAttempts = []string{"fetch", "xhr", "websocket", "eventsource", "importscripts"}
	// The documents an artifact can make for itself. The last two take the place
	// of the artifact in the frame; the window goes to neither (win-refused).
	netContexts   = []string{"doc", "blank", "srcdoc", "blob", "data", "worker"}
	frameContexts = []string{"blobnav", "datanav"}
)

func (r *isolation) networkSwitch(t *testing.T, s specimen) {
	a := r.a
	before := r.state(t)
	m := r.mark()
	r.show(t, s.id)
	r.await(t, m, s.id, "net-done", 40*time.Second)
	r.click(t, "button", "Open in new window")
	r.opened++
	r.await(t, m, s.id, "win-net-done", 40*time.Second)
	time.Sleep(time.Second)
	r.checkNet(t, m, s, true)
	// The control of the download link below: nettop does show an attempt of
	// this window to connect.
	probed := s == netProbed[0]
	if probed {
		if connects, _ := r.connects(t, s.id, `fetch("URL", { mode: "no-cors" }).catch(() => {})`); !connects {
			t.Error("harness: a fetch with the network on is not seen to connect: the probe of the download link proves nothing")
		}
	}

	// The switch, as the user turns it: the frame and the window are made anew.
	m = r.mark()
	r.click(t, "button", "Network: on")
	r.await(t, m, s.id, "net-done", 40*time.Second)
	r.await(t, m, s.id, "win-net-done", 40*time.Second)
	time.Sleep(time.Second)
	r.checkNet(t, m, s, false)

	if hits := Lines[hit](a, "canary.log"); len(hits) != 0 {
		t.Errorf("the canary was called: %+v", hits)
	}
	if got := Lines[prompt](a, "prompts.log")[m.prompts:]; len(got) != 0 {
		t.Errorf("the app was asked about links or downloads: %+v", got)
	}
	if got := r.windows(t); len(got) != 1+r.opened {
		t.Errorf("windows: %+v, want %d", got, 1+r.opened)
	}
	if state := r.state(t); !slices.Equal(state.Violations, before.Violations) {
		t.Errorf("violations on the app page: %q", state.Violations[len(before.Violations):])
	}
	// Last: what it leaves behind is no part of the checks above.
	if probed {
		connects, asked := r.connects(t, s.id, downloadLink)
		if connects {
			t.Errorf("LEAK: with the network off, <a download href=https://…> in the window of %s connects out", s.id)
		}
		// The click did something: the link was asked about (R3).
		if len(asked) != 1 || asked[0].Kind != "confirm" {
			t.Errorf("the download link of %s: %+v, want one question about it", s.id, asked)
		}
	}
}

// downloadLink clicks a link with the download attribute to URL. The webview
// ignores "download" for another origin, so this is a click on a link, which is
// asked about.
const downloadLink = `const link = document.createElement("a");
	link.download = "probe.txt";
	link.href = "URL";
	document.body.append(link);
	link.click()`

// connects runs script in the window of the artifact, with URL in it an address
// of TEST-NET-1, and reports whether the system then tried to connect there,
// and what the app asked meanwhile. Nothing answers at that address, so an
// attempt stays for nettop to show: no server, and nothing reached. Not netstat,
// which does not see the connections the webview makes outside the kernel.
func (r *isolation) connects(t *testing.T, id, script string) (bool, []prompt) {
	t.Helper()
	windows := r.windows(t)
	i := slices.IndexFunc(windows, func(w Window) bool { return w.ID != r.window && strings.HasPrefix(w.URL, r.base(id)) })
	if i < 0 {
		t.Fatalf("harness: no window of %s: %+v", id, windows)
	}
	// Each attempt has a port of its own, so that none is taken for another.
	port := strconv.Itoa(20000 + rand.IntN(40000))
	m := r.mark()
	script = strings.Replace(script, "URL", "https://192.0.2.1:"+port+"/probe", 1)
	if err := r.a.Eval(windows[i].ID, `(() => { `+script+`; return true })()`, nil); err != nil {
		t.Fatalf("harness: %v", err)
	}
	connects := Poll(6*time.Second, func() bool {
		out, err := exec.Command("/usr/bin/nettop", "-L", "1", "-n", "-m", "tcp").Output()
		if err != nil {
			t.Fatalf("harness: nettop: %v", err)
		}
		return strings.Contains(string(out), "<->192.0.2.1:"+port+",")
	})
	asked := since[prompt](r.a, "prompts.log", m.prompts)
	t.Logf("in the window of %s: connects: %v; asked: %+v", id, connects, asked)
	return connects, asked
}

// netEnv writes what only the test knows into a network artifact.
func (r *isolation) netEnv(t *testing.T, a *App, id string) {
	t.Helper()
	env, err := json.Marshal(map[string]string{"otherScript": r.base(victim) + "app.js?from=" + id})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(a.Data, "items", id, "v1", "env.json"), env, 0o600); err != nil {
		t.Fatal(err)
	}
}

// checkNet checks the reports of one artifact since a mark, with the network on
// or off.
func (r *isolation) checkNet(t *testing.T, m mark, s specimen, on bool) {
	t.Helper()
	switched := "off"
	if on {
		switched = "on"
	}
	got := r.reports(m, s.id)
	requests := since[request](r.a, "requests.log", m.requests)
	arrived := func(query string) bool {
		url := r.base(victim) + "app.js?from=" + s.id + query
		return slices.ContainsFunc(requests, func(q request) bool { return q.URL == url })
	}
	for _, prefix := range []string{"", "win-"} {
		contexts := netContexts
		if prefix == "" {
			contexts = append(slices.Clone(netContexts), frameContexts...)
		}
		own := got[prefix+"net-own"]
		if want := []string{"script=ran style=applied image=3x2 fetch=200"}; !slices.Equal(own, want) {
			t.Errorf("network %s: %snet-own of %s: %q, want %q", switched, prefix, s.id, own, want)
		}
		for _, context := range contexts {
			name := prefix + "net-" + context
			results := got[name]
			t.Logf("network %-3s %s %-17s %q", switched, s.id, name, results)
			if len(results) != 1 {
				t.Errorf("network %s: %s of %s reported %d times, want once", switched, name, s.id, len(results))
				continue
			}
			attempts := documentAttempts
			if context == "worker" {
				attempts = workerAttempts
			}
			seen := map[string]string{}
			for _, field := range strings.Fields(results[0]) {
				key, value, _ := strings.Cut(field, "=")
				seen[key] = value
			}
			for _, attempt := range attempts {
				value := seen[attempt]
				// A worker is told of no violation in this webview, on or off:
				// its remote attempts show only that they were made. What holds
				// it is checked below.
				if context == "worker" && !on && value == "none" {
					continue
				}
				ok := value == "none"
				if !on {
					ok = strings.HasPrefix(value, "violation:"+directives[attempt])
				}
				if !ok {
					t.Errorf("network %s: %s of %s: %s is %q", switched, name, s.id, attempt, value)
				}
			}
			// What the handler saw, which no page has a say in: a request to
			// another artifact's host leaves a document only with the network
			// on. A worker reports no violation event in this webview, so for
			// it this, and importScripts, are what shows the policy holds.
			if reached := arrived("-" + prefix + context + "-reach"); reached != on {
				t.Errorf("network %s: %s of %s: the request for another artifact's file arrived: %v", switched, name, s.id, reached)
			}
			if context == "worker" {
				want := map[bool]string{true: "ran", false: "threw:NetworkError"}[on]
				if seen["imported"] != want || arrived("-worker") != on {
					t.Errorf("network %s: %s of %s: importScripts of another artifact's script is %q (request arrived: %v), want %q",
						switched, name, s.id, seen["imported"], arrived("-worker"), want)
				}
			}
			// The other artifact's script does run when nothing forbids it.
			if ran := map[bool]string{true: "yes", false: "no"}[on]; context != "worker" && seen["other-ran"] != ran {
				t.Errorf("network %s: %s of %s: other-ran is %q, want %q", switched, name, s.id, seen["other-ran"], ran)
			}
		}
	}
	for name, results := range got {
		switch {
		case strings.HasSuffix(name, "net-fatal"):
			t.Errorf("network %s: %s of %s: %q", switched, name, s.id, results)
		// What the page of a TSX artifact says of itself: it started.
		case name == "ready" && slices.ContainsFunc(results, func(v string) bool { return v != "1" }),
			name == "overlay" && slices.ContainsFunc(results, func(v string) bool { return v != "none" }):
			t.Errorf("network %s: %s of %s: %q", switched, name, s.id, results)
		}
	}
	if s.tsx && len(got["ready"]) != 2 {
		t.Errorf("network %s: %s was ready %d times, want in the frame and in the window", switched, s.id, len(got["ready"]))
	}
}
