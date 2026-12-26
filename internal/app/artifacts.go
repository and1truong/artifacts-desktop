package app

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"path/filepath"
	"slices"
	"sync"
	"sync/atomic"

	"github.com/egoist/mygo"

	"devtools/artifacts/internal/agent"
	"devtools/artifacts/internal/inbox"
	"devtools/artifacts/internal/library"
	"devtools/artifacts/internal/nav"
	"devtools/artifacts/internal/search"
	"devtools/core/appcore"
	"devtools/core/artifactfs"
	"devtools/core/artifacts"
	"devtools/core/redact"
	"devtools/core/tsxvendor"
)

// ArtifactsChanged tells the pages of the app's windows that something they may
// show has changed, so that none keeps an artifact as it was: a frame keeps the
// content and the network policy it was loaded with.
var ArtifactsChanged = mygo.NewEvent[library.Change]("ArtifactsChanged")

// opSettings is the Change of the settings, which the library does not report.
const opSettings = "settings"

// ErrStarting is what the services return until startup is done.
var ErrStarting = errors.New("the app is still starting")

// Deps is what the services and the artifact scheme serve from, once startup
// has opened it.
type Deps struct {
	Library *library.Library
	Vendor  *tsxvendor.Bundle
	// Search is the index of the library, which Follow keeps up to date.
	Search *search.Index
	// Agent runs claude for the pages.
	Agent *agent.Agent
	// key changes when a migration takes over that of another app.
	key atomic.Pointer[artifactfs.OriginKey]
}

// NewDeps loads the TSX vendor bundle in vendor and the origin key of lib,
// which is made on the first run. The caller keeps owning lib.
func NewDeps(ctx context.Context, lib *library.Library, vendor fs.FS) (*Deps, error) {
	bundle, err := tsxvendor.Load(vendor)
	if err != nil {
		return nil, fmt.Errorf("TSX vendor bundle: %w", err)
	}
	d := &Deps{Library: lib, Vendor: bundle, Search: search.New(lib), Agent: agent.New(agent.Options{})}
	if err := d.loadKey(ctx); err != nil {
		return nil, err
	}
	return d, nil
}

func (d *Deps) loadKey(ctx context.Context) error {
	secret, err := d.Library.OriginKey(ctx)
	if err != nil {
		return err
	}
	key, err := artifactfs.NewOriginKey(secret)
	if err != nil {
		return err
	}
	d.key.Store(&key)
	return nil
}

// Key makes the host each artifact is served on.
func (d *Deps) Key() artifactfs.OriginKey { return *d.key.Load() }

// Follow keeps what is open in step with the library, the windows of the app
// and those of artifacts. It sets the one change hook of the library.
func (d *Deps) Follow(windows *Windows) {
	d.Library.SetChangeHook(func(c library.Change) {
		switch {
		case c.Op == library.OpOriginKey:
			// Before the change is over, so that nothing is served on the hosts
			// of the old key after it.
			if err := d.loadKey(context.Background()); err != nil {
				log.Printf("reading the origin key: %s", redact.String(err.Error()))
			}
		case c.ID != "":
			if c.Op == library.OpDelete {
				windows.thumbs.remove(d.Library, c.ID)
			}
			// Before the pages hear of the change, so that a search they make
			// then finds what it made.
			if err := d.Search.Update(context.Background(), c.ID); err != nil {
				log.Printf("indexing for search: %s", redact.String(err.Error()))
			}
			// Not on the goroutine of the change, which may be the main thread:
			// windows wait for it.
			go windows.artifactChanged(context.Background(), d, c.ID)
		}
		// After the key: the pages ask for addresses when they hear of this.
		windows.changed(c)
	})
}

// SyncSearch indexes what the index is missing: what changed while nothing
// followed the library. It is run beside the app.
func (d *Deps) SyncSearch(ctx context.Context) {
	if err := d.Search.Sync(ctx); err != nil && ctx.Err() == nil {
		log.Printf("indexing for search: %s", redact.String(err.Error()))
	}
}

// Holder hands out Deps once startup has published them. The zero value holds
// none.
type Holder struct{ deps atomic.Pointer[Deps] }

// Publish makes the services and the scheme live.
func (h *Holder) Publish(d *Deps) { h.deps.Store(d) }

// Get returns the dependencies, or ErrStarting.
func (h *Holder) Get() (*Deps, error) {
	if d := h.deps.Load(); d != nil {
		return d, nil
	}
	return nil, ErrStarting
}

// Artifacts gives the pages the artifacts and their metadata. Their files are
// served on the artifact scheme, never through here, except the text of a
// Markdown artifact.
type Artifacts struct {
	deps    *Holder
	windows *Windows
	// open shows the system's dialog to choose files.
	open func(mygo.OpenDialogOptions) ([]string, error)
	// grants are the paths that may be imported: those of PickFiles and of
	// drops on the app's windows.
	grants *appcore.PathGrants
	// creating is what ends the Create under way of a page: a
	// *context.CancelFunc by its *mygo.Page.
	creating sync.Map
}

// NewArtifacts returns the service.
func NewArtifacts(deps *Holder, windows *Windows) *Artifacts {
	return &Artifacts{deps: deps, windows: windows, open: openDialog, grants: windows.grants}
}

// The states of an ArtifactView.
const (
	stateOK       = "ok"
	stateTrashed  = "trashed"
	stateNotFound = "not_found"
)

// ArtifactList is the artifacts in use.
type ArtifactList struct {
	Artifacts []library.Artifact `json:"artifacts"`
	// Tags are those of the artifacts listed, the most used first.
	Tags       []artifacts.ArtifactTag `json:"tags"`
	TrashCount int                     `json:"trashCount"`
	// ItemsDir is the folder holding one subfolder per artifact.
	ItemsDir string `json:"itemsDir"`
}

// ArtifactView is one artifact and its state: "ok", "trashed" or "not_found".
type ArtifactView struct {
	State    string            `json:"state"`
	Artifact *library.Artifact `json:"artifact,omitempty"`
	ItemsDir string            `json:"itemsDir"`
}

// List returns the artifacts in use, their tags and how many are in Trash.
func (a *Artifacts) List(ctx context.Context) (ArtifactList, error) {
	var none ArtifactList
	d, err := a.deps.Get()
	if err != nil {
		return none, err
	}
	list, err := d.Library.List(ctx)
	if err != nil {
		return none, err
	}
	trash, err := d.Library.ListTrash(ctx)
	if err != nil {
		return none, err
	}
	result := ArtifactList{Artifacts: list, Tags: []artifacts.ArtifactTag{}, TrashCount: len(trash), ItemsDir: d.Library.ItemsDir()}
	counts := map[string]int{}
	for _, artifact := range list {
		for _, tag := range artifact.Tags {
			counts[tag]++
		}
	}
	for name, count := range counts {
		result.Tags = append(result.Tags, artifacts.ArtifactTag{Name: name, Count: count})
	}
	slices.SortFunc(result.Tags, func(x, y artifacts.ArtifactTag) int {
		return cmp.Or(cmp.Compare(y.Count, x.Count), cmp.Compare(x.Name, y.Name))
	})
	return result, nil
}

// maxSnippets is how many snippets one call makes at most.
const maxSnippets = 500

// Search returns the ids of the artifacts in use that have the words of query,
// the best first: those of folder and of the folders under it, all for 0. None
// is left out: the page filters them by tag, and List gives it every artifact.
func (a *Artifacts) Search(ctx context.Context, query string, folder int64) ([]string, error) {
	d, err := a.deps.Get()
	if err != nil {
		return nil, err
	}
	return d.Search.Search(ctx, query, folder, 0)
}

// Snippets returns a piece of the text of each of the artifacts, around a match
// of query, to show as text only. It is asked for what a page shows.
func (a *Artifacts) Snippets(ctx context.Context, query string, ids []string) ([]search.Hit, error) {
	d, err := a.deps.Get()
	if err != nil {
		return nil, err
	}
	if len(ids) > maxSnippets {
		ids = ids[:maxSnippets]
	}
	return d.Search.Snippets(ctx, query, ids)
}

// Get returns an artifact and its state. An id that cannot name an artifact is
// not found either.
func (a *Artifacts) Get(ctx context.Context, id string) (ArtifactView, error) {
	d, err := a.deps.Get()
	if err != nil {
		return ArtifactView{}, err
	}
	view := ArtifactView{State: stateNotFound, ItemsDir: d.Library.ItemsDir()}
	if !artifactfs.ValidID(id) {
		return view, nil
	}
	artifact, err := d.Library.Get(ctx, id)
	if errors.Is(err, library.ErrNotFound) {
		return view, nil
	}
	if err != nil {
		return ArtifactView{}, err
	}
	view.State, view.Artifact = stateOK, &artifact
	if artifact.DeletedAt != 0 {
		view.State = stateTrashed
	}
	return view, nil
}

// Source returns the text of a Markdown artifact, cut when very long.
func (a *Artifacts) Source(ctx context.Context, id string) (artifacts.ArtifactSource, error) {
	var none artifacts.ArtifactSource
	d, err := a.deps.Get()
	if err != nil {
		return none, err
	}
	text, truncated, err := d.Library.Source(ctx, id, 0)
	// The current version is missing only with the artifact.
	if errors.Is(err, library.ErrNoVersion) {
		err = library.ErrNotFound
	}
	if err != nil {
		return none, err
	}
	return artifacts.ArtifactSource{Text: text, Truncated: truncated}, nil
}

// Thumbnail returns the picture of the current version of an HTML or TSX
// artifact as a data: URL, or "" while there is none: one is then made, and
// ThumbnailMade tells of it, unless it failed too often.
func (a *Artifacts) Thumbnail(ctx context.Context, id string) (string, error) {
	d, err := a.deps.Get()
	if err != nil {
		return "", err
	}
	return a.windows.thumbs.get(ctx, d, id)
}

// Versions returns the versions of an artifact, the newest first.
func (a *Artifacts) Versions(ctx context.Context, id string) ([]library.Version, error) {
	d, err := a.deps.Get()
	if err != nil {
		return nil, err
	}
	return d.Library.Versions(ctx, id)
}

// VersionSource returns the text of version n of a Markdown artifact, cut when
// very long.
func (a *Artifacts) VersionSource(ctx context.Context, id string, n int) (artifacts.ArtifactSource, error) {
	var none artifacts.ArtifactSource
	d, err := a.deps.Get()
	if err != nil {
		return none, err
	}
	// The library takes 0 for the current version.
	if n < 1 {
		return none, library.ErrNoVersion
	}
	text, truncated, err := d.Library.Source(ctx, id, n)
	if err != nil {
		return none, err
	}
	return artifacts.ArtifactSource{Text: text, Truncated: truncated}, nil
}

// NavTree is the navigation tree of a version: empty without a nav.json, and
// then Note says what is wrong with one that is there.
type NavTree struct {
	Items []nav.Item `json:"items"`
	Note  string     `json:"note"`
}

// Nav returns the navigation tree of version n of an artifact.
func (a *Artifacts) Nav(ctx context.Context, id string, n int) (NavTree, error) {
	none := NavTree{Items: []nav.Item{}}
	d, err := a.deps.Get()
	if err != nil {
		return none, err
	}
	// The library takes 0 for the current version.
	if n < 1 {
		return none, library.ErrNoVersion
	}
	if _, err := d.Library.Version(ctx, id, n); err != nil {
		return none, err
	}
	items, err := nav.Load(d.Library.VersionDir(id, n))
	switch {
	case errors.Is(err, nav.ErrInvalid):
		return NavTree{Items: none.Items, Note: err.Error()}, nil
	case err != nil:
		return none, err
	case items == nil:
		return none, nil
	}
	return NavTree{Items: items}, nil
}

// RestoreVersion publishes a copy of version n as a new version, with the
// network off, and returns the artifact.
func (a *Artifacts) RestoreVersion(ctx context.Context, id string, n int, note string) (library.Artifact, error) {
	d, err := a.deps.Get()
	if err != nil {
		return library.Artifact{}, err
	}
	// An accepted write outlives its page, as in Create.
	return d.Library.RestoreVersion(context.WithoutCancel(ctx), id, n, note)
}

// Update changes the title, description or tags of an artifact and returns it.
func (a *Artifacts) Update(ctx context.Context, id string, patch library.Patch) (library.Artifact, error) {
	d, err := a.deps.Get()
	if err != nil {
		return library.Artifact{}, err
	}
	return d.Library.Update(ctx, id, patch)
}

// SetNetwork switches the network of an artifact and returns it.
func (a *Artifacts) SetNetwork(ctx context.Context, id string, on bool) (library.Artifact, error) {
	d, err := a.deps.Get()
	if err != nil {
		return library.Artifact{}, err
	}
	return d.Library.SetNetwork(ctx, id, on)
}

// SetOwnWindow sets whether an artifact is only opened in a window of its own,
// and returns it.
func (a *Artifacts) SetOwnWindow(ctx context.Context, id string, on bool) (library.Artifact, error) {
	d, err := a.deps.Get()
	if err != nil {
		return library.Artifact{}, err
	}
	return d.Library.SetOwnWindow(ctx, id, on)
}

// OpenWindow shows an artifact, in use or in Trash, in a window of its own that
// calls nothing of the app. One relPath opens that file of the artifact instead
// of its page; what is not a file of it is "bad path".
func (a *Artifacts) OpenWindow(ctx context.Context, id string, relPath ...string) error {
	d, err := a.deps.Get()
	if err != nil {
		return err
	}
	return a.windows.OpenArtifact(ctx, d, id, relPath...)
}

// pickOptions are the dialog of a mode: "file" or "folder".
func pickOptions(mode string) (mygo.OpenDialogOptions, error) {
	switch mode {
	case "file":
		return mygo.OpenDialogOptions{Filters: []mygo.FileFilter{{
			Name:       "Artifacts",
			Extensions: []string{"html", "htm", "md", "tsx", "jsx", "zip"},
		}}}, nil
	case "folder":
		return mygo.OpenDialogOptions{Directory: true}, nil
	}
	return mygo.OpenDialogOptions{}, errors.New("bad mode")
}

// PickFiles asks the user for a file or a folder, by mode, and returns its path,
// or nothing when the user cancels.
func (a *Artifacts) PickFiles(ctx context.Context, mode string) ([]string, error) {
	options, err := pickOptions(mode)
	if err != nil {
		return nil, err
	}
	options.Parent = mygo.CallerWindow(ctx)
	paths, err := a.open(options)
	if err != nil {
		return nil, err
	}
	a.grants.Add(paths)
	return append([]string{}, paths...), nil
}

// granted returns paths, cleaned, when they may be imported: ones PickFiles
// returned or ones dropped on a window of the app, else "bad path", and neither
// in the data of the app nor around it.
func (a *Artifacts) granted(d *Deps, paths []string) ([]string, error) {
	paths, err := a.grants.Check(paths)
	if err != nil {
		return nil, err
	}
	// The data directory of a library is the parent of its items.
	data := filepath.Dir(d.Library.ItemsDir())
	for _, path := range paths {
		if err := inbox.CheckSource(data, path); err != nil {
			return nil, err
		}
	}
	return paths, nil
}

// Inspect says what artifact the file, folder or zip at the one path would make.
// The path must be one PickFiles returned or one dropped on a window of the app,
// else "bad path", and neither in the data of the app nor around it.
func (a *Artifacts) Inspect(ctx context.Context, paths []string) (artifacts.ArtifactInspection, error) {
	var none artifacts.ArtifactInspection
	d, err := a.deps.Get()
	if err != nil {
		return none, err
	}
	paths, err = a.granted(d, paths)
	if err != nil {
		return none, err
	}
	return artifacts.Inspect(ctx, paths)
}

// ArtifactCreated is a new artifact and what its creator should know: how its
// entry was chosen and what was left out.
type ArtifactCreated struct {
	Artifact library.Artifact `json:"artifact"`
	Notes    []string         `json:"notes"`
}

// Create makes an artifact of a file, folder or zip, by the user, in the folder
// of the library, 0 for none, and returns it. Its path must be one Inspect would
// take. Only CancelCreate gives it up: not the page going away.
func (a *Artifacts) Create(ctx context.Context, req artifacts.ArtifactCreate, folder int64) (ArtifactCreated, error) {
	var none ArtifactCreated
	// An accepted write outlives its page: a quit closes the windows, which
	// ends the contexts of their calls, before the library waits for the writes.
	ctx, cancel := context.WithCancel(context.WithoutCancel(ctx))
	defer cancel()
	page := mygo.CallerPage(ctx)
	a.creating.Store(page, &cancel)
	defer a.creating.CompareAndDelete(page, &cancel)
	d, err := a.deps.Get()
	if err != nil {
		return none, err
	}
	paths, err := a.granted(d, req.Paths)
	if err != nil {
		return none, err
	}
	artifact, notes, err := d.Library.Create(ctx, library.New{
		Paths:       paths,
		Slug:        req.Slug,
		Title:       req.Title,
		Description: req.Description,
		Tags:        req.Tags,
		Author:      library.AuthorUser,
		FolderID:    folder,
	})
	if err != nil {
		return none, err
	}
	return ArtifactCreated{Artifact: artifact, Notes: append([]string{}, notes...)}, nil
}

// CancelCreate gives up the Create under way of the calling page, if there is
// one. An artifact it has published by then stays.
func (a *Artifacts) CancelCreate(ctx context.Context) {
	if cancel, ok := a.creating.Load(mygo.CallerPage(ctx)); ok {
		(*cancel.(*context.CancelFunc))()
	}
}

// Revise publishes the file, folder or zip at the one path as the next version
// of an artifact, by the user: the network of the artifact stays as it is. Its
// path must be one Inspect would take.
func (a *Artifacts) Revise(ctx context.Context, id string, paths []string) (ArtifactCreated, error) {
	var none ArtifactCreated
	d, err := a.deps.Get()
	if err != nil {
		return none, err
	}
	paths, err = a.granted(d, paths)
	if err != nil {
		return none, err
	}
	// An accepted write outlives its page, as in Create.
	artifact, notes, err := d.Library.Revise(context.WithoutCancel(ctx), id, library.Revision{Paths: paths, Author: library.AuthorUser})
	if err != nil {
		return none, err
	}
	return ArtifactCreated{Artifact: artifact, Notes: append([]string{}, notes...)}, nil
}

// ListTrash returns the artifacts in Trash, the last moved there first.
func (a *Artifacts) ListTrash(ctx context.Context) ([]library.Artifact, error) {
	d, err := a.deps.Get()
	if err != nil {
		return nil, err
	}
	return d.Library.ListTrash(ctx)
}

// Trash moves an artifact to Trash and returns it.
func (a *Artifacts) Trash(ctx context.Context, id string) (library.Artifact, error) {
	d, err := a.deps.Get()
	if err != nil {
		return library.Artifact{}, err
	}
	return d.Library.Trash(ctx, id)
}

// Restore brings an artifact back from Trash and returns it.
func (a *Artifacts) Restore(ctx context.Context, id string) (library.Artifact, error) {
	d, err := a.deps.Get()
	if err != nil {
		return library.Artifact{}, err
	}
	return d.Library.Untrash(ctx, id)
}

// Delete removes an artifact in Trash and its files for good.
func (a *Artifacts) Delete(ctx context.Context, id string) error {
	d, err := a.deps.Get()
	if err != nil {
		return err
	}
	return d.Library.Delete(ctx, id)
}
