package app

// The pictures of the cards (slice T1 of docs/artifacts/02-slices.md). The list
// runs no artifact: a page is captured once per version, in a hidden window
// (thumbwindow.go), and the card shows the PNG kept in
// <data>/thumbnails/<id>/v<n>.png. It is derived data, removed with its
// artifact.

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"image"
	"image/draw"
	"image/png"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"sync"
	"time"

	"github.com/egoist/mygo"

	"devtools/artifacts/internal/library"
	"devtools/core/artifactfs"
	"devtools/core/artifacts"
	"devtools/core/redact"
)

const (
	// thumbnailWidth is what a capture is scaled down to.
	thumbnailWidth = 640
	// thumbnailLimit is how long one capture may take, from load to PNG.
	thumbnailLimit = 8 * time.Second
	// thumbnailSettle is the pause before the capture, for what draws itself
	// after it is ready (Recharts animates for 1.5 s).
	thumbnailSettle = 1600 * time.Millisecond
	// thumbnailAttempts is how often the capture of one version may fail in a
	// run of the app before it is given up.
	thumbnailAttempts = 3
	// maxCaptureSide and maxCapturePixels bound what is decoded. The pixels are
	// those of the window at four device pixels to one, about 65 MB.
	maxCaptureSide   = 8192
	maxCapturePixels = 4 * pageWidth * 4 * pageHeight
)

var errCaptureSize = errors.New("the capture has a size out of bounds")

// ThumbnailInfo names the version of an artifact a picture was made of.
type ThumbnailInfo struct {
	ID      string `json:"id"`
	Version int    `json:"version"`
}

// ThumbnailMade tells the app's pages that there is now a picture to ask for.
var ThumbnailMade = mygo.NewEvent[ThumbnailInfo]("ThumbnailMade")

// ThumbnailName is what the host of the page to capture is made of. It is a
// host of its own, so with a storage of its own, where the network is always
// off. "@" cannot occur in an id, and no version is called "thumb".
func ThumbnailName(id string) string { return id + "@thumb" }

type thumbnailJob struct {
	deps    *Deps
	id      string
	version int
	tsx     bool
}

func (j thumbnailJob) key() string { return j.id + "/" + strconv.Itoa(j.version) }

// thumbnails makes the pictures, one at a time, and keeps them.
type thumbnails struct {
	// capture renders the page at url and returns its PNG. It ends when ctx
	// does.
	capture func(ctx context.Context, url string, tsx bool) ([]byte, error)
	made    func(ThumbnailInfo)
	write   func(path string, data []byte) error
	limit   time.Duration

	// files orders the writing of a picture and remove, so that nothing is
	// written for what is deleted. It is taken before mu.
	files sync.Mutex

	// mu is never held while a window, the library or the disk is waited for:
	// the main thread takes it.
	mu    sync.Mutex
	queue []thumbnailJob
	// waiting are the jobs of queue and the one under way, by key.
	waiting map[string]bool
	// failed counts, by key, the captures that did not work. At
	// thumbnailAttempts the version is not tried again in this run.
	failed  map[string]int
	working bool
	cancel  context.CancelFunc // of the capture under way
	stopped bool
}

func newThumbnails(capture func(context.Context, string, bool) ([]byte, error), made func(ThumbnailInfo)) *thumbnails {
	return &thumbnails{capture: capture, made: made, write: writeThumbnail, limit: thumbnailLimit, waiting: map[string]bool{}, failed: map[string]int{}}
}

func thumbnailFile(lib *library.Library, id string, n int) string {
	return filepath.Join(lib.ThumbnailsDir(), id, "v"+strconv.Itoa(n)+".png")
}

// get returns the picture of the current version of the artifact id as a data:
// URL. Without one it returns "" and, unless it failed too often, sets one to
// be made, which ThumbnailMade then tells of.
func (t *thumbnails) get(ctx context.Context, d *Deps, id string) (string, error) {
	if !artifactfs.ValidID(id) {
		return "", artifacts.ErrBadID
	}
	a, err := d.Library.Get(ctx, id)
	if err != nil {
		return "", err
	}
	// Markdown is drawn by the app's page, from its text.
	if a.Kind == artifacts.KindMarkdown {
		return "", nil
	}
	data, err := os.ReadFile(thumbnailFile(d.Library, id, a.Version))
	if err == nil {
		return "data:image/png;base64," + base64.StdEncoding.EncodeToString(data), nil
	}
	if !errors.Is(err, fs.ErrNotExist) {
		return "", err
	}
	job := thumbnailJob{deps: d, id: id, version: a.Version, tsx: a.Kind == artifacts.KindTSX}
	t.mu.Lock()
	defer t.mu.Unlock()
	if key := job.key(); !t.stopped && !t.waiting[key] && t.failed[key] < thumbnailAttempts {
		t.waiting[key] = true
		t.queue = append(t.queue, job)
		if !t.working {
			t.working = true
			go t.work()
		}
	}
	return "", nil
}

// work makes the pictures of the queue until it is empty.
func (t *thumbnails) work() {
	for {
		t.mu.Lock()
		if len(t.queue) == 0 {
			t.working = false
			t.mu.Unlock()
			return
		}
		job := t.queue[0]
		t.queue = t.queue[1:]
		ctx, cancel := context.WithTimeout(context.Background(), t.limit)
		t.cancel = cancel
		t.mu.Unlock()

		saved, err := t.make(ctx, job)
		// Given up by suspend or stop, which is no fault of the page.
		canceled := errors.Is(ctx.Err(), context.Canceled)
		cancel()

		t.mu.Lock()
		delete(t.waiting, job.key())
		if err != nil && !canceled {
			t.failed[job.key()]++
		}
		t.mu.Unlock()
		if err != nil && !canceled {
			log.Printf("artifact %s: thumbnail: %s", job.id, redact.String(err.Error()))
		}
		if saved {
			t.made(ThumbnailInfo{ID: job.id, Version: job.version})
		}
	}
}

// make captures the page of a job and keeps the picture. It reports false
// without an error when the version is no longer the current one.
func (t *thumbnails) make(ctx context.Context, job thumbnailJob) (bool, error) {
	current := func() bool {
		a, err := job.deps.Library.Get(context.Background(), job.id)
		return err == nil && a.Version == job.version
	}
	if !current() {
		return false, nil
	}
	url := thumbnailURL(runtime.GOOS, job.deps.Key(), job.id)
	raw, err := t.capture(ctx, url, job.tsx)
	if err != nil {
		return false, err
	}
	small, err := downscale(raw, thumbnailWidth)
	if err != nil {
		return false, err
	}
	t.files.Lock()
	defer t.files.Unlock()
	t.mu.Lock()
	stopped := t.stopped
	t.mu.Unlock()
	// The page served was the current one: a new version in between would be
	// kept under the old number.
	if stopped || errors.Is(ctx.Err(), context.Canceled) || !current() {
		return false, nil
	}
	return true, t.write(thumbnailFile(job.deps.Library, job.id, job.version), small)
}

// writeThumbnail puts data at path in one step, and removes the pictures of
// other versions next to it.
func writeThumbnail(path string, data []byte) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, "tmp-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name()) // gone already once renamed
	_, err = f.Write(data)
	if err := errors.Join(err, f.Close()); err != nil {
		return err
	}
	if err := os.Rename(f.Name(), path); err != nil {
		return err
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	for _, e := range entries {
		if e.Name() != filepath.Base(path) {
			if err := os.Remove(filepath.Join(dir, e.Name())); err != nil {
				return err
			}
		}
	}
	return nil
}

// remove deletes the pictures of an artifact.
func (t *thumbnails) remove(lib *library.Library, id string) {
	if !artifactfs.ValidID(id) {
		return
	}
	t.files.Lock()
	defer t.files.Unlock()
	if err := os.RemoveAll(filepath.Join(lib.ThumbnailsDir(), id)); err != nil {
		log.Printf("artifact %s: removing its thumbnail: %s", id, redact.String(err.Error()))
	}
}

// suspend gives up what is queued and under way; a later get starts again. It
// does not wait, so it may be called on the main thread.
func (t *thumbnails) suspend() {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.drop()
}

// stop is suspend for good.
func (t *thumbnails) stop() {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.stopped = true
	t.drop()
}

func (t *thumbnails) drop() {
	for _, job := range t.queue {
		delete(t.waiting, job.key())
	}
	t.queue = nil
	if t.cancel != nil {
		t.cancel()
	}
}

// downscale makes a PNG at most width pixels wide of a PNG, each pixel the
// average of those it stands for.
func downscale(data []byte, width int) ([]byte, error) {
	config, err := png.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	if config.Width < 1 || config.Height < 1 || config.Width > maxCaptureSide || config.Height > maxCaptureSide ||
		config.Width*config.Height > maxCapturePixels {
		return nil, errCaptureSize
	}
	decoded, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	b := decoded.Bounds()
	src := image.NewRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
	draw.Draw(src, src.Bounds(), decoded, b.Min, draw.Src)
	w := min(width, b.Dx())
	h := max(1, b.Dy()*w/b.Dx())
	dst := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		y0, y1 := y*b.Dy()/h, (y+1)*b.Dy()/h
		for x := range w {
			x0, x1 := x*b.Dx()/w, (x+1)*b.Dx()/w
			var sum [4]int
			for sy := y0; sy < y1; sy++ {
				row := src.Pix[src.PixOffset(x0, sy):src.PixOffset(x1, sy)]
				for i, v := range row {
					sum[i%4] += int(v)
				}
			}
			n := (x1 - x0) * (y1 - y0)
			at := dst.PixOffset(x, y)
			for c, v := range sum {
				dst.Pix[at+c] = uint8(v / n)
			}
		}
	}
	var out bytes.Buffer
	if err := png.Encode(&out, dst); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}
