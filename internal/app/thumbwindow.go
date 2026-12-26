package app

// The hidden window that renders a page for its picture (slice T1,
// docs/plan/04-security.md R1, R5, R11). The page runs unasked, so it gets less
// than any other: a host and a storage of its own, the network off and a
// sandbox in its policy (scheme.go), a locked web view (weblock.go) with a
// dead proxy, no bridge (Untrusted), no navigation,
// popup, download, permission or sound. One window per capture, destroyed with
// it, so nothing of one page runs on into the next or keeps the app running.

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/egoist/mygo"

	"devtools/core/artifactfs"
)

const (
	// thumbnailTitle names the window, which is never shown.
	thumbnailTitle = "Artifacts thumbnail"
	// The size of the page a picture is taken of (Thumbnail.tsx).
	pageWidth  = 1280
	pageHeight = 800
)

// thumbnailPreload runs in every frame before the page. A hidden window gets no
// animation frame (spike K7), so timers stand in.
const thumbnailPreload = `(() => {
	window.requestAnimationFrame = (run) => setTimeout(() => run(performance.now()), 16);
	window.cancelAnimationFrame = (id) => clearTimeout(id);
})();`

// readyScript waits until the page has drawn itself: a TSX page says so, then
// fonts, images, two frames and the settle time. A page can lie here only about
// its own picture.
const readyScript = `(async () => {
	const pause = (ms) => new Promise((done) => setTimeout(done, ms));
	const frame = () => new Promise((done) => requestAnimationFrame(done));
	const root = document.documentElement;
	while (%t && !root.dataset.ready) await pause(50);
	if (%t && root.dataset.ready === "error") return "error";
	await document.fonts.ready;
	await Promise.all(Array.from(document.images, (image) => {
		image.loading = "eager";
		return image.complete ? null : new Promise((done) => {
			image.addEventListener("load", done);
			image.addEventListener("error", done);
		});
	}));
	await frame();
	await frame();
	await pause(%s);
	return "ready";
})()`

// thumbnailURL is the address of the page to capture. The id must be valid.
func thumbnailURL(goos string, key artifactfs.OriginKey, id string) string {
	return ArtifactOrigin(goos, key, ThumbnailName(id)) + "/a/" + id + "/"
}

// thumbnailOptions are those of the window of a capture: a session of its own
// that stays in memory, whatever the app's windows use.
func thumbnailOptions() mygo.WindowOptions {
	return mygo.WindowOptions{
		Title:     thumbnailTitle,
		Width:     pageWidth,
		Height:    pageHeight,
		Hidden:    true,
		Frameless: true,
		Page: mygo.PageOptions{
			Untrusted:            true,
			Session:              mygo.NewEphemeralSession(),
			BackgroundThrottling: mygo.ThrottlingOff,
			PreloadScript:        thumbnailPreload,
			PreloadAllFrames:     true,
		},
	}
}

// captureWindow renders the page at url in a hidden window and returns its PNG.
func (ws *Windows) captureWindow(ctx context.Context, url string, tsx bool) ([]byte, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	w := ws.newWindow(thumbnailOptions())
	ws.holdCapture(w)
	defer func() {
		ws.capturing.Store(nil)
		ws.destroyWindow(w)
	}()
	// The page runs unasked: not at all without the lock, and behind a proxy
	// that leads nowhere.
	if !ws.lock.held() {
		return nil, errors.New("the web views are not locked down")
	}
	if err := ws.blockView(w); err != nil {
		return nil, err
	}
	page := w.Page()
	page.SetAudioMuted(true)
	page.OnPageTitleUpdated(keepTitle)
	page.OnWillNavigate(func(e *mygo.NavigateEvent) {
		observePolicy("navigate-thumbnail", e.URL, false)
		e.PreventDefault()
	})
	page.SetWindowOpenHandler(func(req mygo.WindowOpenRequest) *mygo.WindowOptions {
		observePolicy("open-thumbnail", req.URL, false)
		return nil
	})
	page.OnWillDownload(func(e *mygo.DownloadEvent) {
		observePolicy("download-thumbnail", e.URL, false)
		e.PreventDefault()
	})
	page.SetPermissionHandler(func(mygo.PermissionRequest) bool { return false })
	loaded := make(chan error, 1)
	report := func(err error) {
		select {
		case loaded <- err:
		default:
		}
	}
	page.OnDidFinishLoad(func() { report(nil) })
	page.OnDidFailLoad(func(e *mygo.LoadError) {
		if e.URL == url { // not a navigation refused above
			report(errors.New("the page did not load: " + e.Description))
		}
	})
	// LoadURL passes by OnWillNavigate.
	if err := page.LoadURL(url); err != nil {
		return nil, err
	}
	select {
	case err := <-loaded:
		if err != nil {
			return nil, err
		}
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	settle := thumbnailSettle
	if e2eThumbnailSettle > 0 {
		settle = e2eThumbnailSettle
	}
	state, err := page.EvalContext(ctx, fmt.Sprintf(readyScript, tsx, tsx, strconv.FormatInt(int64(settle/time.Millisecond), 10)))
	if err != nil {
		return nil, err
	}
	if state != "ready" {
		return nil, errors.New("the page reported an error")
	}
	type capture struct {
		png []byte
		err error
	}
	// Apart, so that the limit holds for a page that hangs; destroying the
	// window ends the wait.
	done := make(chan capture, 1)
	go func() {
		data, err := w.CapturePage()
		done <- capture{data, err}
	}()
	select {
	case c := <-done:
		return c.png, c.err
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

// holdCapture records w as the hidden window of the capture under way. The last
// window of the user may have closed while w was made, when windowClosed could
// not yet tell w from one of theirs: so it is asked again.
func (ws *Windows) holdCapture(w *mygo.Window) {
	ws.capturing.Store(w)
	ws.windowClosed()
}

// windowClosed gives up the captures when the window closed was the last one
// of the user, so that the hidden one does not keep the app from quitting.
func (ws *Windows) windowClosed() {
	hidden := ws.capturing.Load()
	for _, w := range ws.all() {
		if w != hidden {
			return
		}
	}
	ws.thumbs.suspend()
}

// StopThumbnails ends the captures, as the app quits. It does not wait.
func (ws *Windows) StopThumbnails() { ws.thumbs.stop() }
