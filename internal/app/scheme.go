package app

// The artifact scheme, the only custom scheme of the app
// (docs/plan/04-security.md R1). core/artifactfs serves it; this wrapper adds
// the Content-Security-Policy that keeps an artifact with the network off from
// sending anything anywhere (docs/artifacts/00-overview.md §6), and tells the
// app's pages of the pages asked for, for their navigation tree (§10). Without
// the lock of the web views (weblock.go) an artifact with the network off is
// refused, as its policy does not hold all of it back.

import (
	"context"
	"errors"
	"io"
	"log"
	"net/http"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"

	"github.com/egoist/mygo"

	"devtools/artifacts/internal/library"
	"devtools/core/artifactfs"
	"devtools/core/artifacts"
)

// offlinePolicy is the policy of §6; <o> stands for the origin of the response.
const offlinePolicy = "default-src 'none'; script-src <o> 'unsafe-inline' 'unsafe-eval' blob:; style-src <o> 'unsafe-inline'; img-src <o> data: blob:; font-src <o> data:; media-src <o> data: blob:; connect-src <o> data: blob:; worker-src <o> blob:; frame-src blob: data:; form-action 'none'; base-uri 'none'; object-src 'none'"

// thumbnailSandbox is added to the policy of the pages that are captured for
// their pictures: no popup, form, dialog, download or move of the window.
const thumbnailSandbox = "; sandbox allow-scripts allow-same-origin"

// unlockedText is shown in place of an artifact that is refused for want of the
// lock of the web views.
const unlockedText = "This artifact has the network off, and the web view could not be locked down, so it is not shown.\n"

// artifactHost is the form of what OriginKey.Host returns. A host goes into a
// header only in this form: a URL may hold ";", which would add to the policy.
var artifactHost = regexp.MustCompile(`^h[0-9a-f]{16}$`)

// offlinePolicyFor is the policy of a response of host on goos.
func offlinePolicyFor(goos, host string) string {
	if !artifactHost.MatchString(host) {
		return "default-src 'none'"
	}
	origin := artifactfs.Scheme + "://" + host
	if goos == "windows" {
		origin = "http://" + host + "." + artifactfs.Scheme + ".localhost"
	}
	return strings.ReplaceAll(offlinePolicy, "<o>", origin)
}

// networkKey is the context key of the *bool of one request: whether the
// artifact it is answered from has the network on.
type networkKey struct{}

// thumbnailKey is the context key of the *bool of one request: whether it is
// answered from the host of a capture.
type thumbnailKey struct{}

// ArtifactPage is a page of an artifact that was asked for as a document. Host
// is that of the artifact, or of one of its history previews.
type ArtifactPage struct {
	Host string `json:"host"`
	// Path is that of the address, decoded: "/a/<id>/…".
	Path string `json:"path"`
}

// ArtifactPageLoaded tells a page of a page an artifact loaded, so that the
// viewer can move the highlight of its navigation tree. It is a hint only: the
// artifact can cause it, a frame inside its page does too, and going back or
// forward does not (spike K4).
var ArtifactPageLoaded = mygo.NewEvent[ArtifactPage]("ArtifactPageLoaded")

// documentRequest reports whether r is the request for a document, as spike K4
// found them: a link or a script taking a frame or a window somewhere.
func documentRequest(r *http.Request) bool {
	return r.Method == http.MethodGet && r.Header.Get("Upgrade-Insecure-Requests") == "1" &&
		strings.HasPrefix(r.Header.Get("Accept"), "text/html,")
}

// SchemeHandler serves the artifact scheme. It answers 503 until holder has
// its dependencies, and does no I/O before a request.
//
// Every response has the policy of §6 unless the lookup of the record that is
// served said the network is on. What needs no record (the vendor bundle,
// which belongs to no one artifact, and every refusal) therefore has it too.
// While locked says no, what is under /a/ and would have that policy is
// answered 503 instead.
func SchemeHandler(holder *Holder, locked func() bool) http.Handler {
	return schemeHandler(runtime.GOOS, holder, locked, func(page ArtifactPage) {
		if err := ArtifactPageLoaded.Broadcast(page); err != nil {
			log.Printf("telling the windows of a page: %v", err)
		}
	})
}

// loaded is told of every page of an artifact served to a document request.
func schemeHandler(goos string, holder *Holder, locked func() bool, loaded func(ArtifactPage)) http.Handler {
	files := artifactfs.Handler(holder.artifactSource)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		network, thumbnail := new(bool), new(bool)
		ctx := context.WithValue(r.Context(), networkKey{}, network)
		req := r.Clone(context.WithValue(ctx, thumbnailKey{}, thumbnail))
		// No 304: the webview would keep the headers of the copy it has, with
		// or without the policy, whatever the switch says now.
		req.Header.Del("If-Modified-Since")
		req.Header.Del("If-None-Match")
		out := &policyWriter{ResponseWriter: w, policy: offlinePolicyFor(goos, r.URL.Host), network: network, thumbnail: thumbnail,
			locked: locked, artifact: strings.HasPrefix(r.URL.Path, "/a/"), head: r.Method == http.MethodHead}
		files.ServeHTTP(out, req)
		out.finish() // for a response with nothing written
		if out.status == http.StatusOK && !*thumbnail && documentRequest(r) && strings.HasPrefix(r.URL.Path, "/a/") {
			loaded(ArtifactPage{Host: r.URL.Host, Path: r.URL.Path})
		}
	})
}

// policyWriter sets the policy as the header is written, when the lookup of the
// record is over.
type policyWriter struct {
	http.ResponseWriter
	policy  string
	network *bool
	// thumbnail is whether the sandbox of a capture is added.
	thumbnail *bool
	// locked, artifact (the path is under /a/) and head decide and shape the
	// refusal of refuse.
	locked         func() bool
	artifact, head bool
	applied        bool
	// refused swallows what the handler goes on to write.
	refused bool
	status  int
}

func (w *policyWriter) apply() {
	if w.applied {
		return
	}
	w.applied = true
	switch {
	case *w.thumbnail:
		w.Header().Set("Content-Security-Policy", w.policy+thumbnailSandbox)
	case !*w.network:
		w.Header().Set("Content-Security-Policy", w.policy)
	}
}

// finish settles, once, as the first of the header and the body is written,
// whether the response goes out with its policy or is refused.
func (w *policyWriter) finish() {
	if !w.applied && w.artifact && !*w.network && !w.locked() {
		w.refuse()
	}
	w.apply()
}

func (w *policyWriter) refuse() {
	w.applied, w.refused = true, true
	h := w.Header()
	for _, name := range []string{"Content-Length", "Content-Range", "Accept-Ranges", "Last-Modified"} {
		h.Del(name)
	}
	h.Set("Content-Type", "text/plain; charset=utf-8")
	h.Set("Content-Security-Policy", "default-src 'none'")
	h.Set("Cache-Control", "no-store")
	w.status = http.StatusServiceUnavailable
	w.ResponseWriter.WriteHeader(w.status)
	if !w.head {
		if _, err := io.WriteString(w.ResponseWriter, unlockedText); err != nil {
			log.Printf("refusing an artifact: %v", err)
		}
	}
}

func (w *policyWriter) WriteHeader(status int) {
	w.finish()
	if w.refused {
		return
	}
	w.status = status
	w.ResponseWriter.WriteHeader(status)
}

func (w *policyWriter) Write(data []byte) (int, error) {
	w.finish()
	if w.refused {
		return len(data), nil
	}
	return w.ResponseWriter.Write(data)
}

// artifactSource is what core/artifactfs serves from.
func (h *Holder) artifactSource() (artifactfs.Source, bool) {
	d, err := h.Get()
	if err != nil {
		return artifactfs.Source{}, false
	}
	return artifactfs.Source{
		Items:  d.Library.ItemsDir(),
		Vendor: d.Vendor,
		Key:    d.Key(),
		// An artifact in Trash is found too.
		Find: func(ctx context.Context, id string) (artifactfs.Record, bool, error) {
			// One query: the version served and the switch are of the same
			// moment, so new content is never served with the permission of the
			// old.
			a, err := d.Library.Get(ctx, id)
			if errors.Is(err, library.ErrNotFound) {
				return artifactfs.Record{}, false, nil
			}
			if err != nil {
				return artifactfs.Record{}, false, err
			}
			if network, ok := ctx.Value(networkKey{}).(*bool); ok {
				*network = a.Network
			}
			return currentRecord(d.Library, a), true, nil
		},
		// Two further kinds of host, each with a storage of its own, where the
		// network switch is not looked at, so it is always off: that of a
		// capture, with the current version, and that of the history preview of
		// version n (00-overview §5).
		Alt: func(ctx context.Context, id, host string) (artifactfs.Record, bool, error) {
			var none artifactfs.Record
			key := d.Key()
			if host == key.Host(ThumbnailName(id)) {
				a, err := d.Library.Get(ctx, id)
				if errors.Is(err, library.ErrNotFound) {
					return none, false, nil
				}
				if err != nil {
					return none, false, err
				}
				if thumbnail, ok := ctx.Value(thumbnailKey{}).(*bool); ok {
					*thumbnail = true
				}
				return currentRecord(d.Library, a), true, nil
			}
			versions, err := d.Library.Versions(ctx, id)
			if errors.Is(err, library.ErrNotFound) {
				return none, false, nil
			}
			if err != nil {
				return none, false, err
			}
			for _, v := range versions {
				if host == key.Host(HistoryName(id, v.N)) {
					return d.Library.FindVersion(ctx, id, v.N)
				}
			}
			return none, false, nil
		},
	}, true
}

// currentRecord is what is served of the current version of an artifact.
func currentRecord(lib *library.Library, a library.Artifact) artifactfs.Record {
	return artifactfs.Record{
		Title: a.Title,
		Entry: a.Entry,
		TSX:   a.Kind == artifacts.KindTSX,
		Dir:   filepath.Base(lib.VersionDir(a.ID, a.Version)),
	}
}

// HistoryName is what the host of the preview of version n of an artifact is
// made of. "@" cannot occur in an id, so it is the host of no artifact.
func HistoryName(id string, n int) string { return id + "@" + strconv.Itoa(n) }

// historyURL is the address of the preview of version n of an artifact on goos.
// The id must be valid.
func historyURL(goos string, key artifactfs.OriginKey, id string, n int) string {
	return ArtifactOrigin(goos, key, HistoryName(id, n)) + "/a/" + id + "/"
}
