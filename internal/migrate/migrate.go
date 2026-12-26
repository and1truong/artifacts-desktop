// Package migrate takes over the artifacts of ccviewer and ccweb into the
// library of the Artifacts app (docs/artifacts/00-overview.md §8).
//
// It never writes, moves or deletes anything in a source. It holds the lock of
// the data directory of each while it reads, and reads a copy of the database.
package migrate

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"devtools/artifacts/internal/datadir"
	"devtools/artifacts/internal/library"
	"devtools/core/appcore"
	"devtools/core/artifactfs"
	"devtools/core/redact"
)

// The names of the sources. The library records them with what it imported, so
// they never change.
const (
	CCViewer = "ccviewer"
	CCWeb    = "ccweb"
)

// The variables that override where the sources are.
const (
	EnvCCViewerDir = "ART_IMPORT_CCVIEWER_DIR"
	EnvCCWebDir    = "ART_IMPORT_CCWEB_DIR"
)

// Source is the data directory of another app.
type Source struct {
	Name string `json:"name"`
	Dir  string `json:"dir"`
}

// DefaultSources returns the sources to import from, ccviewer first: what the
// variables name, else the apps' own directories under what configDir returns
// (os.UserConfigDir). With ART_DATA_DIR set there are no defaults, so a test or
// a trial run cannot reach the real data.
func DefaultSources(getenv func(string) string, configDir func() (string, error)) ([]Source, error) {
	_, overridden, err := datadir.Override(getenv)
	if err != nil {
		return nil, err
	}
	sources := []Source{}
	for _, s := range []struct{ name, env, folder string }{
		{CCViewer, EnvCCViewerDir, "CC Viewer"},
		{CCWeb, EnvCCWebDir, "ccweb"},
	} {
		dir := getenv(s.env)
		switch {
		case strings.TrimSpace(dir) != "":
			if !filepath.IsAbs(dir) {
				return nil, fmt.Errorf("%s must be an absolute path, not %q", s.env, dir)
			}
		case overridden:
			continue
		default:
			base, err := configDir()
			if err != nil {
				return nil, fmt.Errorf("data directory of %s: %w", s.name, err)
			}
			dir = filepath.Join(base, s.folder)
		}
		sources = append(sources, Source{Name: s.name, Dir: filepath.Clean(dir)})
	}
	return sources, nil
}

// What became of an artifact of a source.
const (
	Imported = "imported"
	Skipped  = "skipped" // imported before, even if since deleted
	Failed   = "failed"
)

// Item is the outcome for one artifact.
type Item struct {
	Source string `json:"source"`
	ID     string `json:"id"`
	Title  string `json:"title"`
	Status string `json:"status"`
	// NewID is the id in the library, "" when it failed.
	NewID string `json:"newId,omitempty"`
	Error string `json:"error,omitempty"`
}

// SourceReport is the outcome for one source as a whole.
type SourceReport struct {
	Source
	// Found is false when there is no database there, which is no error.
	Found bool `json:"found"`
	// Error says why nothing of the source was imported.
	Error string `json:"error,omitempty"`
}

// Report is what a run did. Its slices are never null.
type Report struct {
	Sources []SourceReport `json:"sources"`
	Items   []Item         `json:"items"`
}

// InUseError refuses a run while the app of a source is running. It wraps
// appcore.ErrLocked.
type InUseError struct{ Source Source }

func (e *InUseError) Error() string {
	app := "CC Viewer"
	if e.Source.Name == CCWeb {
		app = "ccweb"
	}
	return fmt.Sprintf("%s is running; quit it first", app)
}

func (e *InUseError) Unwrap() error { return appcore.ErrLocked }

// Run imports the artifacts of the sources, in their order. The first one gives
// the origin key, taken only while the library is empty.
//
// While any source is in use nothing is imported and the error is an
// *InUseError: a later source imported alone would take the ids of the earlier
// one. A source that cannot be read, or has a newer schema, is reported and the
// others are imported. Another error comes with the report of what was done.
func Run(ctx context.Context, lib *library.Library, sources []Source) (Report, error) {
	report := Report{Sources: []SourceReport{}, Items: []Item{}}

	// Every lock before anything is imported, held until the end.
	var locks []*appcore.FileLock
	defer func() {
		for _, l := range locks {
			l.Close()
		}
	}()
	problems := make([]error, len(sources))
	for i, s := range sources {
		lock, err := appcore.LockFileReadOnly(filepath.Join(s.Dir, "ccviewer.lock"))
		switch {
		case errors.Is(err, appcore.ErrLocked):
			return report, &InUseError{Source: s}
		case errors.Is(err, fs.ErrNotExist):
			// No app ever ran there, so none does now.
		case err != nil:
			problems[i] = err
		default:
			locks = append(locks, lock)
		}
	}

	// The staging folder of the library, which Open empties after a crash.
	staging := filepath.Join(filepath.Dir(lib.ItemsDir()), "staging")
	var deleted []string
	var failure error
	for i, s := range sources {
		if failure = ctx.Err(); failure != nil {
			break
		}
		var data contents
		err := problems[i]
		if err == nil {
			data, err = read(ctx, s.Dir, staging)
		}
		found := !errors.Is(err, errNoDatabase)
		sr := SourceReport{Source: s, Found: found}
		if err != nil && found {
			sr.Error = redact.String(err.Error())
		}
		report.Sources = append(report.Sources, sr)
		if err != nil {
			continue
		}
		// Before the first import: the key is taken by an empty library only.
		if i == 0 && data.originKey != nil {
			if _, failure = lib.AdoptOriginKey(ctx, data.originKey); failure != nil {
				break
			}
		}
		deleted = append(deleted, data.deleted...)
		for _, old := range data.artifacts {
			if failure = ctx.Err(); failure != nil {
				break
			}
			report.Items = append(report.Items, importOne(ctx, lib, s, old))
		}
		if failure != nil {
			break
		}
	}
	// After the imports of every source: an id deleted in one may be that of
	// an artifact of another. Also for a run that stopped early.
	if err := lib.AddDeletedIDs(context.WithoutCancel(ctx), deleted); err != nil {
		failure = errors.Join(failure, err)
	}
	return report, failure
}

func importOne(ctx context.Context, lib *library.Library, s Source, old library.Old) Item {
	item := Item{Source: s.Name, ID: old.ID, Title: old.Title, Status: Failed}
	old.Source = s.Name
	err := func() error {
		if !artifactfs.ValidID(old.ID) {
			return library.ErrBadID
		}
		old.Dir = filepath.Join(s.Dir, "artifacts", "items", old.ID)
		// A link in place of the folder could lead anywhere. A missing folder
		// is left to Import, which skips what was imported before.
		info, err := os.Lstat(old.Dir)
		if err == nil && !info.IsDir() {
			return errors.New("the files of the artifact are not a folder")
		}
		id, skipped, err := lib.Import(ctx, old)
		if err != nil {
			return err
		}
		item.NewID, item.Status = id, Imported
		if skipped {
			item.Status = Skipped
		}
		return nil
	}()
	if err != nil {
		item.Error = redact.String(err.Error())
	}
	return item
}
