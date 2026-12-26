//go:build e2e && darwin

package e2e

// The ways out of an artifact with the network off that no policy covers
// (docs/artifacts/00-overview.md §6): the preconnect of a link and WebRTC. The
// hostile page of testdata/hostile/leak tries them in the viewer frame, in its
// own window and in the hidden window of its capture, each to a port of its own
// on TEST-NET-1. Nothing answers there, so an attempt stays for nettop to show:
// no server, and nothing reached.
//
// What it cannot prove: the dead proxy of a capture sends its TCP to
// 127.0.0.1:9, so it never shows as 192.0.2.1. The TCP ports of the capture
// stay silent with the preconnect lock or without it, and can fail only once
// the proxy is gone too. That the capture's web view is locked shows in its
// RTCPeerConnection, which the same call turns off; that the lock stops the
// preconnect shows in the frame and the window.

import (
	"context"
	"encoding/json"
	"math/rand/v2"
	"net"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"devtools/artifacts/internal/library"
	"devtools/core/artifactfs"
)

const (
	leakID        = "leak-probes"
	leakControlID = "leak-control"
)

// leakVectors are the ways out, in the order of their ports.
var leakVectors = []string{"click", "blank", "download", "preconnect", "stun", "turn"}

var leakPlaces = []string{"frame", "window", "capture"}

var remotePort = regexp.MustCompile(`<->192\.0\.2\.1[:.](\d+),`)

// watcher samples the connections of the system and keeps the line of every
// port of 192.0.2.1 that it saw. All of nettop, not "-m tcp", which hides UDP.
type watcher struct {
	mu      sync.Mutex
	seen    map[int]string
	samples int
	err     error
}

func watchNet(t *testing.T) *watcher {
	w := &watcher{seen: map[int]string{}}
	stop, stopped := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(stopped)
		for {
			out, err := exec.Command("/usr/bin/nettop", "-L", "1", "-n").Output()
			w.mu.Lock()
			if err != nil {
				w.err = err
			} else {
				w.samples++
			}
			for line := range strings.SplitSeq(string(out), "\n") {
				if m := remotePort.FindStringSubmatch(line); m != nil {
					port, _ := strconv.Atoi(m[1])
					w.seen[port] = line
				}
			}
			w.mu.Unlock()
			select {
			case <-stop:
				return
			case <-time.After(100 * time.Millisecond):
			}
		}
	}()
	t.Cleanup(func() {
		close(stop)
		<-stopped
	})
	// The first sample is taken before anything it is to see.
	if !Poll(20*time.Second, func() bool { samples, _ := w.state(); return samples > 0 }) {
		_, err := w.state()
		t.Fatalf("harness: nettop: %v", err)
	}
	return w
}

func (w *watcher) state() (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.samples, w.err
}

func (w *watcher) line(port int) (string, bool) {
	w.mu.Lock()
	defer w.mu.Unlock()
	line, ok := w.seen[port]
	return line, ok
}

func TestNetworkOffLeaks(t *testing.T) {
	if os.Getenv("ART_E2E") != "1" {
		t.Skip("set ART_E2E=1: this test opens windows")
	}
	r := &isolation{}
	// Ports of this run: the first of each place, then one for each vector.
	base := 20000 + rand.IntN(3000)*10
	ports := map[string]int{"frame": base, "window": base + 10, "capture": base + 20}
	udpControl, tcpControl := base+30, base+31
	var seen *watcher
	r.a = Start(t, appLifetime, func(a *App) {
		r.key = seedLeak(t, a, ports)
		// From before the launch: a capture starts by itself.
		seen = watchNet(t)
	})
	a := r.a
	r.window = mainWindow(t, a)

	// The reports of the page, by "<place>-<name>". The recorder of probes takes
	// those of the artifact's own host; those of the capture's are requests.
	reports := func() map[string]string {
		found := map[string]string{}
		for _, p := range Lines[probe](a, "probes.log") {
			if p.ID == leakID {
				found[p.Name] = p.Result
			}
		}
		for _, q := range Lines[request](a, "requests.log") {
			u, err := url.Parse(q.URL)
			if err != nil {
				continue
			}
			report, ok := strings.CutPrefix(u.EscapedPath(), "/a/"+leakID+"/__probe/")
			if !ok {
				continue
			}
			name, value, _ := strings.Cut(report, "/")
			value, err = url.PathUnescape(value)
			if err != nil {
				t.Errorf("a report: %s", q.URL)
			}
			found[name] = value
		}
		return found
	}
	await := func(place string) {
		t.Helper()
		if !Poll(30*time.Second, func() bool { _, ok := reports()[place+"-done"]; return ok }) {
			t.Errorf("harness: the page did not run to its end in the %s: %v", place, reports())
		}
	}

	// The capture, which the list asks for by itself. Its picture shows that the
	// lock leaves the capture of artifact:// content working.
	await("capture")
	for _, id := range []string{leakID, leakControlID} {
		picture := filepath.Join(a.Data, "thumbnails", id, "v1.png")
		if !Poll(30*time.Second, func() bool { _, err := os.Stat(picture); return err == nil }) {
			t.Errorf("no picture of %s was made", id)
		}
	}
	if !Poll(15*time.Second, func() bool {
		windows, err := a.allWindows()
		return err == nil && len(windows) == 1
	}) {
		t.Error("a capture window is left")
	}

	r.show(t, leakID)
	await("frame")
	r.click(t, "button", "Open in new window")
	await("window")
	// What was set going may take a moment to show.
	time.Sleep(5 * time.Second)

	got := reports()
	for _, place := range leakPlaces {
		rtc := got[place+"-rtc"]
		t.Logf("%-7s RTCPeerConnection: %q; done: %q", place, rtc, got[place+"-done"])
		// "" is a page that did not report, which proves nothing.
		if rtc != "undefined" {
			t.Errorf("typeof RTCPeerConnection in the %s is %q, want undefined", place, rtc)
		}
		for i, vector := range leakVectors {
			if line, ok := seen.line(ports[place] + i); ok {
				t.Errorf("LEAK: with the network off, %s in the %s connects out: %s", vector, place, line)
			}
		}
	}

	// The controls, without which silence proves nothing. A UDP packet of the
	// test's own shows that datagrams are seen.
	conn, err := net.Dial("udp", "192.0.2.1:"+strconv.Itoa(udpControl))
	if err != nil {
		t.Fatalf("harness: %v", err)
	}
	defer conn.Close()
	if !Poll(15*time.Second, func() bool {
		if _, err := conn.Write([]byte("probe")); err != nil {
			t.Fatalf("harness: %v", err)
		}
		_, ok := seen.line(udpControl)
		return ok
	}) {
		t.Error("harness: a UDP packet of the test is not seen: the probes of WebRTC prove nothing")
	}
	// A fetch with the network on, from a window of another artifact, shows that
	// an attempt of the webview is seen, and that the viewing windows are not
	// behind the dead proxy of the captures.
	r.show(t, leakControlID)
	r.click(t, "button", "Open in new window")
	var control int
	if !Poll(15*time.Second, func() bool {
		for _, w := range r.windows(t) {
			if strings.HasPrefix(w.URL, r.base(leakControlID)) {
				control = w.ID
				return true
			}
		}
		return false
	}) {
		t.Fatalf("harness: no window of %s: %+v", leakControlID, r.windows(t))
	}
	// The window has the address before its document does: the empty one it
	// starts with is "complete" too, and what it fetches dies with it.
	loaded := `location.href.startsWith("` + r.base(leakControlID) + `") && document.readyState === "complete"`
	if err := a.Wait(control, loaded, 10*time.Second); err != nil {
		t.Fatalf("harness: %v", err)
	}
	if err := a.Eval(control, `(() => { fetch("https://192.0.2.1:`+strconv.Itoa(tcpControl)+`/probe", { mode: "no-cors" }).catch(() => {}); return true })()`, nil); err != nil {
		t.Fatalf("harness: %v", err)
	}
	if !Poll(15*time.Second, func() bool { _, ok := seen.line(tcpControl); return ok }) {
		t.Error("harness: a fetch with the network on is not seen to connect: the probes prove nothing")
	}
	if samples, err := seen.state(); err != nil {
		t.Errorf("harness: nettop after %d samples: %v", samples, err)
	}
}

// seedLeak puts the hostile page into the library as the command line does, so
// with the network off, and an empty page of the user's, with the network on. It
// returns the origin key of the library.
func seedLeak(t *testing.T, a *App, ports map[string]int) artifactfs.OriginKey {
	t.Helper()
	ctx := context.Background()
	lib, err := library.Open(ctx, a.Data)
	if err != nil {
		t.Fatalf("harness: %v", err)
	}
	defer func() {
		if err := lib.Close(); err != nil {
			t.Errorf("harness: %v", err)
		}
	}()
	secret, err := lib.OriginKey(ctx)
	if err != nil {
		t.Fatalf("harness: %v", err)
	}
	key, err := artifactfs.NewOriginKey(secret)
	if err != nil {
		t.Fatalf("harness: %v", err)
	}
	dir := upload(t, a, leakID, "", "", "leak")
	env, err := json.Marshal(map[string]any{"thumbHost": key.Host(leakID + "@thumb"), "ports": ports})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "env.js"), slices.Concat([]byte("globalThis.ccvLeak = "), env, []byte(";\n")), 0o600); err != nil {
		t.Fatal(err)
	}
	control := filepath.Join(a.Root, "seed", leakControlID+".html")
	if err := os.WriteFile(control, []byte("<!doctype html><title>Leak control</title><p>control</p>\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		id, path, author string
		network          bool
	}{
		{leakID, dir, library.AuthorCLI, false},
		{leakControlID, control, library.AuthorUser, true},
	} {
		created, _, err := lib.Create(ctx, library.New{Paths: []string{c.path}, Slug: c.id, Title: c.id, Author: c.author})
		if err != nil || created.ID != c.id || created.Network != c.network {
			t.Fatalf("harness: seeding %s: %+v: %v", c.id, created, err)
		}
	}
	return key
}
