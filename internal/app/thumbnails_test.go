package app

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"hash/crc32"
	"image"
	"image/color"
	"image/png"
	"net/http"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/egoist/mygo"

	"devtools/artifacts/internal/library"
)

func pngOf(t *testing.T, w, h int, at func(x, y int) color.RGBA) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			img.SetRGBA(x, y, at(x, y))
		}
	}
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func TestDownscaleAverages(t *testing.T) {
	data := pngOf(t, 1280, 800, func(x, _ int) color.RGBA {
		return color.RGBA{R: uint8(200 * (x % 2)), B: 100, A: 255}
	})
	small, err := downscale(data, 640)
	if err != nil {
		t.Fatal(err)
	}
	img, err := png.Decode(bytes.NewReader(small))
	if err != nil {
		t.Fatal(err)
	}
	if img.Bounds() != image.Rect(0, 0, 640, 400) {
		t.Fatalf("bounds %v", img.Bounds())
	}
	if r, _, b, _ := img.At(100, 100).RGBA(); r>>8 != 100 || b>>8 != 100 {
		t.Errorf("pixel %d %d", r>>8, b>>8)
	}
	if _, err := downscale([]byte("no picture"), 640); err == nil {
		t.Error("not a PNG was accepted")
	}
}

// A capture far over the size of the window is refused from its header, before
// memory is set aside for its pixels.
func TestDownscaleRefusesByArea(t *testing.T) {
	// The signature and IHDR of a PNG of w by h, and no pixels.
	header := func(w, h int) []byte {
		data := pngOf(t, 1, 1, func(int, int) color.RGBA { return color.RGBA{A: 255} })[:33]
		binary.BigEndian.PutUint32(data[16:], uint32(w))
		binary.BigEndian.PutUint32(data[20:], uint32(h))
		binary.BigEndian.PutUint32(data[29:], crc32.ChecksumIEEE(data[12:29]))
		return data
	}
	for _, size := range [][2]int{{8192, 8192}, {4*pageWidth + 1, 4 * pageHeight}} {
		if _, err := downscale(header(size[0], size[1]), 640); !errors.Is(err, errCaptureSize) {
			t.Errorf("%v: %v", size, err)
		}
	}
	// The window at four device pixels to one is within bounds: it gets as far
	// as the pixels, which are not there.
	if _, err := downscale(header(4*pageWidth, 4*pageHeight), 640); err == nil || errors.Is(err, errCaptureSize) {
		t.Errorf("the window at scale 4: %v", err)
	}
}

// fake is a queue whose captures the test answers.
func fakeThumbnails(capture func(context.Context, string, bool) ([]byte, error)) (*thumbnails, chan ThumbnailInfo) {
	made := make(chan ThumbnailInfo, 16)
	return newThumbnails(capture, func(i ThumbnailInfo) { made <- i }), made
}

func idle(t *testing.T, q *thumbnails) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		q.mu.Lock()
		working := q.working
		q.mu.Unlock()
		if !working {
			return
		}
		if time.Now().After(deadline) {
			t.Fatal("the queue does not end")
		}
		time.Sleep(time.Millisecond)
	}
}

func TestThumbnailIsMadeOncePerVersion(t *testing.T) {
	ctx := context.Background()
	_, d := testDeps(t)
	a := create(t, d, library.AuthorUser, "page.html", "<p>one</p>")
	picture := pngOf(t, 1280, 800, func(int, int) color.RGBA { return color.RGBA{A: 255} })
	var calls atomic.Int32
	var asked atomic.Value
	q, made := fakeThumbnails(func(_ context.Context, url string, tsx bool) ([]byte, error) {
		calls.Add(1)
		asked.Store(url)
		if tsx {
			t.Error("an HTML page as TSX")
		}
		return picture, nil
	})
	if got, err := q.get(ctx, d, a.ID); got != "" || err != nil {
		t.Fatalf("%q, %v", got, err)
	}
	if info := <-made; info != (ThumbnailInfo{a.ID, 1}) {
		t.Fatalf("made %+v", info)
	}
	// On a host of its own.
	if url := asked.Load().(string); url != "artifact://"+d.Key().Host(a.ID+"@thumb")+"/a/"+a.ID+"/" &&
		url != thumbnailURL("windows", d.Key(), a.ID) {
		t.Errorf("captured %s", url)
	}
	got, err := q.get(ctx, d, a.ID)
	if err != nil || !strings.HasPrefix(got, "data:image/png;base64,") {
		t.Fatalf("%.40q, %v", got, err)
	}
	idle(t, q)
	if calls.Load() != 1 {
		t.Errorf("captured %d times", calls.Load())
	}

	// A new version has a new picture, and the old one goes.
	if _, _, err := d.Library.Revise(ctx, a.ID, library.Revision{Paths: upload(t, "page.html", "<p>two</p>"), Author: library.AuthorUser}); err != nil {
		t.Fatal(err)
	}
	if got, _ := q.get(ctx, d, a.ID); got != "" {
		t.Error("the picture of the version before")
	}
	<-made
	if _, err := os.Stat(thumbnailFile(d.Library, a.ID, 1)); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("version 1 is left: %v", err)
	}

	// Gone with its artifact.
	q.remove(d.Library, a.ID)
	if _, err := os.Stat(thumbnailFile(d.Library, a.ID, 2)); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("left after remove: %v", err)
	}
}

// A page that hangs is not captured again for ever.
func TestThumbnailFailureIsTriedOnlySoOften(t *testing.T) {
	ctx := context.Background()
	_, d := testDeps(t)
	a := create(t, d, library.AuthorUser, "page.html", "<p>one</p>")
	var calls atomic.Int32
	q, made := fakeThumbnails(func(ctx context.Context, _ string, _ bool) ([]byte, error) {
		calls.Add(1)
		<-ctx.Done() // a page that hangs
		return nil, ctx.Err()
	})
	q.limit = 20 * time.Millisecond
	for range thumbnailAttempts + 2 {
		if got, err := q.get(ctx, d, a.ID); got != "" || err != nil {
			t.Fatalf("%q, %v", got, err)
		}
		idle(t, q)
	}
	if calls.Load() != thumbnailAttempts || len(made) != 0 {
		t.Errorf("captured %d times, made %d", calls.Load(), len(made))
	}
}

// One failure, say on a busy machine, does not cost the picture until the app
// starts again.
func TestThumbnailFailureIsTriedAgain(t *testing.T) {
	ctx := context.Background()
	_, d := testDeps(t)
	a := create(t, d, library.AuthorUser, "page.html", "<p>one</p>")
	picture := pngOf(t, 4, 4, func(int, int) color.RGBA { return color.RGBA{A: 255} })
	var calls atomic.Int32
	q, made := fakeThumbnails(func(context.Context, string, bool) ([]byte, error) {
		if calls.Add(1) == 1 {
			return nil, context.DeadlineExceeded
		}
		return picture, nil
	})
	q.get(ctx, d, a.ID)
	idle(t, q)
	// Not on its own: only when asked again.
	if calls.Load() != 1 || len(made) != 0 {
		t.Fatalf("captured %d times, made %d", calls.Load(), len(made))
	}
	q.get(ctx, d, a.ID)
	idle(t, q)
	if calls.Load() != 2 || len(made) != 1 {
		t.Errorf("captured %d times, made %d", calls.Load(), len(made))
	}
}

func TestThumbnailsGiveUp(t *testing.T) {
	ctx := context.Background()
	_, d := testDeps(t)
	a := create(t, d, library.AuthorUser, "page.html", "<p>one</p>")
	b := create(t, d, library.AuthorUser, "other.html", "<p>two</p>")
	started := make(chan struct{}, 16)
	var calls atomic.Int32
	q, _ := fakeThumbnails(func(ctx context.Context, _ string, _ bool) ([]byte, error) {
		calls.Add(1)
		started <- struct{}{}
		<-ctx.Done()
		return nil, ctx.Err()
	})
	q.get(ctx, d, a.ID)
	q.get(ctx, d, b.ID)
	<-started
	q.suspend()
	idle(t, q)
	if calls.Load() != 1 {
		t.Errorf("the queue went on: %d", calls.Load())
	}
	// Given up is not failed: it is tried again, until stopped for good.
	q.get(ctx, d, a.ID)
	<-started
	q.stop()
	idle(t, q)
	q.get(ctx, d, b.ID)
	idle(t, q)
	if calls.Load() != 2 {
		t.Errorf("captured %d times", calls.Load())
	}
}

// suspend and stop run on the main thread, so they must not wait for the disk;
// remove must, so that nothing is written for what is deleted.
func TestThumbnailWriteDoesNotHoldUpSuspend(t *testing.T) {
	ctx := context.Background()
	_, d := testDeps(t)
	a := create(t, d, library.AuthorUser, "page.html", "<p>one</p>")
	picture := pngOf(t, 4, 4, func(int, int) color.RGBA { return color.RGBA{A: 255} })
	q, made := fakeThumbnails(func(context.Context, string, bool) ([]byte, error) { return picture, nil })
	writing, release := make(chan struct{}), make(chan struct{})
	q.write = func(path string, data []byte) error {
		close(writing)
		<-release
		return writeThumbnail(path, data)
	}
	q.get(ctx, d, a.ID)
	<-writing
	done := make(chan struct{})
	go func() {
		q.suspend()
		q.stop()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		close(release)
		t.Fatal("suspend and stop wait for the write")
	}
	removed := make(chan struct{})
	go func() {
		q.remove(d.Library, a.ID)
		close(removed)
	}()
	select {
	case <-removed:
		t.Error("remove did not wait for the write")
	case <-time.After(50 * time.Millisecond):
	}
	close(release)
	<-removed
	<-made
	idle(t, q)
	if _, err := os.Stat(thumbnailFile(d.Library, a.ID, 1)); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("written for what was removed: %v", err)
	}
}

func TestThumbnailOfMarkdownIsNotCaptured(t *testing.T) {
	_, d := testDeps(t)
	a := create(t, d, library.AuthorUser, "page.md", "# x")
	q, _ := fakeThumbnails(func(context.Context, string, bool) ([]byte, error) {
		t.Error("captured")
		return nil, nil
	})
	if got, err := q.get(context.Background(), d, a.ID); got != "" || err != nil {
		t.Errorf("%q, %v", got, err)
	}
	idle(t, q)
}

// The page of a capture has the current version on a host of its own, with the
// network off whatever the switch says, sandboxed, and moves no highlight.
func TestSchemeServesCapturesSandboxed(t *testing.T) {
	_, d := testDeps(t)
	holder := &Holder{}
	holder.Publish(d)
	var told []ArtifactPage
	h := schemeHandler("darwin", holder, locked, func(p ArtifactPage) { told = append(told, p) })
	a := create(t, d, library.AuthorUser, "page.html", "<p>one</p>")
	if !a.Network {
		t.Fatal("the control needs the network on")
	}
	host := d.Key().Host(ThumbnailName(a.ID))
	url := thumbnailURL("darwin", d.Key(), a.ID)
	w := get(h, http.MethodGet, url, "Accept", "text/html,x", "Upgrade-Insecure-Requests", "1")
	want := offlinePolicyFor("darwin", host) + "; sandbox allow-scripts allow-same-origin"
	if w.Code != 200 || w.Body.String() != "<p>one</p>" || w.Header().Get(csp) != want {
		t.Errorf("%d %q %q", w.Code, w.Body, w.Header().Get(csp))
	}
	if missing := get(h, http.MethodGet, url+"missing.js"); missing.Code != 404 || missing.Header().Get(csp) != want {
		t.Errorf("missing: %d %q", missing.Code, missing.Header().Get(csp))
	}
	if len(told) != 0 {
		t.Errorf("told of %+v", told)
	}
	// The host is that of one artifact only.
	if got := get(h, http.MethodGet, "artifact://"+host+"/a/other/"); got.Code != 404 {
		t.Errorf("another artifact: %d", got.Code)
	}
}

// The last window of the user closing while the hidden one is made still gives
// up the captures, so that the app quits.
func TestCaptureWindowMadeAsTheLastOneCloses(t *testing.T) {
	user, hidden := &mygo.Window{}, &mygo.Window{}
	for name, c := range map[string]struct {
		open     []*mygo.Window
		canceled bool
	}{
		"the user's is still there": {[]*mygo.Window{user, hidden}, false},
		"closed meanwhile":          {[]*mygo.Window{hidden}, true},
	} {
		ws := NewWindows(true)
		canceled := false
		ws.thumbs.cancel = func() { canceled = true }
		ws.all = func() []*mygo.Window { return c.open }
		ws.holdCapture(hidden)
		if canceled != c.canceled || ws.capturing.Load() != hidden {
			t.Errorf("%s: canceled %v", name, canceled)
		}
	}
}
