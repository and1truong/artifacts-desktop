// Package library holds the artifacts of the Artifacts app, their versions and
// the rules for changing them (docs/artifacts/00-overview.md §4 to §6). The
// metadata is in <dir>/artifacts.sqlite, the files of version n of an artifact
// in <dir>/items/<id>/v<n>/, and those never change once written.
//
// One process writes: the app, which holds the lock of the data directory. The
// CLI reads through OpenReadOnly.
package library

import (
	"context"
	"database/sql"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"devtools/core/artifactfs"
	"devtools/core/artifacts"
	"devtools/core/store"
)

//go:embed migrations/*.sql
var migrations embed.FS

// DatabaseName is the file of the database in the data directory.
const DatabaseName = "artifacts.sqlite"

// Who made a version. It decides whether the artifact may use the network
// (00-overview §6).
const (
	AuthorUser   = "user"
	AuthorCLI    = "cli"
	AuthorAgent  = "agent"
	AuthorImport = "import"
)

// What a Change reports.
const (
	OpCreate    = "create"
	OpVersion   = "version" // a revision or a restored version
	OpUpdate    = "update"  // metadata, folder, network or own window
	OpTrash     = "trash"
	OpUntrash   = "untrash"
	OpDelete    = "delete"
	OpOriginKey = "origin-key"
	// The folders, or the collections and what is in them.
	OpFolders     = "folders"
	OpCollections = "collections"
)

// The errors a page or the CLI shows as they are. Errors of the content and of
// the metadata are those of devtools/core/artifacts.
var (
	ErrBadID          = errors.New("bad id")
	ErrNotFound       = errors.New("artifact not found")
	ErrNoVersion      = errors.New("version not found")
	ErrNoFolder       = errors.New("folder not found")
	ErrNoCollection   = errors.New("collection not found")
	ErrInTrash        = errors.New("artifact is in Trash")
	ErrNotInTrash     = errors.New("artifact is not in Trash")
	ErrNotMarkdown    = errors.New("source is only available for Markdown artifacts")
	ErrBadAuthor      = errors.New("bad author")
	ErrRequestApplied = errors.New("request was already applied")
	ErrReadOnly       = errors.New("the library is open read-only")
	ErrClosed         = errors.New("the library is closing")
)

// StaleError is what Revise reports when the artifact has moved on from the
// version the revision was made from.
type StaleError struct{ Base, Current int }

func (e *StaleError) Error() string {
	return fmt.Sprintf("the artifact is at version %d, not %d", e.Current, e.Base)
}

// Artifact is one artifact. Kind to MDPreview are those of its current version.
type Artifact struct {
	ID          string `json:"id"`
	Title       string `json:"title"`
	Description string `json:"description"`
	// Tags are sorted, never null.
	Tags []string `json:"tags"`
	// FolderID is 0 outside every folder.
	FolderID  int64 `json:"folderId"`
	Version   int   `json:"version"`
	Network   bool  `json:"network"`
	OwnWindow bool  `json:"ownWindow"`
	CreatedAt int64 `json:"createdAt"`
	UpdatedAt int64 `json:"updatedAt"`
	// DeletedAt is when the artifact was moved to Trash, left out otherwise.
	DeletedAt int64 `json:"deletedAt,omitempty"`

	Kind       string               `json:"kind"`
	Entry      string               `json:"entry"`
	Source     string               `json:"source"`
	OriginName string               `json:"originName"`
	Size       int64                `json:"size"`
	Files      int                  `json:"files"`
	MDPreview  *artifacts.MDPreview `json:"mdPreview,omitempty"`
}

// Version is one version of an artifact.
type Version struct {
	N          int                  `json:"n"`
	Kind       string               `json:"kind"`
	Entry      string               `json:"entry"`
	Source     string               `json:"source"`
	OriginName string               `json:"originName"`
	Size       int64                `json:"size"`
	Files      int                  `json:"files"`
	MDPreview  *artifacts.MDPreview `json:"mdPreview,omitempty"`
	Author     string               `json:"author"`
	Note       string               `json:"note"`
	CreatedAt  int64                `json:"createdAt"`
}

// Change tells of a committed change. ID is the artifact's, "" for a change
// that is not about one.
type Change struct {
	ID string `json:"id"`
	Op string `json:"op"`
}

// Library is the open library.
type Library struct {
	db    *sql.DB
	store *store.Store // nil when read-only
	dir   string
	now   func() time.Time
	// mu serializes what gives out ids and version numbers, and moves or
	// removes the folders of items/.
	mu       sync.Mutex
	hookMu   sync.Mutex
	onChange func(Change)
	// closing, under closeMu, stops further writes; writes counts those under
	// way, which Close waits for.
	closeMu sync.Mutex
	closing bool
	writes  sync.WaitGroup
}

// Open opens or creates the library of the data directory dir, an absolute
// path, and clears what a crash left behind. The caller holds the lock of dir.
// A newer schema is a *store.NewerSchemaError.
func Open(ctx context.Context, dir string) (*Library, error) {
	if !filepath.IsAbs(dir) {
		return nil, fmt.Errorf("library: %q is not an absolute path", dir)
	}
	s, err := store.OpenWith(ctx, filepath.Join(dir, DatabaseName), migrations)
	if err != nil {
		return nil, err
	}
	l := &Library{db: s.DB(), store: s, dir: dir, now: time.Now}
	for _, d := range []string{l.ItemsDir(), l.stagingDir()} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			s.Close()
			return nil, fmt.Errorf("library: %w", err)
		}
	}
	// What cannot be cleared now does no harm and is tried again next time.
	if err := l.cleanUp(ctx); err != nil {
		log.Printf("library: cleanup: %v", err)
	}
	return l, nil
}

// OpenReadOnly opens the library of dir for reading, beside a running app or
// without one. It writes nothing to the database. A library not made yet is
// fs.ErrNotExist.
func OpenReadOnly(ctx context.Context, dir string) (*Library, error) {
	path := filepath.Join(dir, DatabaseName)
	if !filepath.IsAbs(path) {
		return nil, fmt.Errorf("library: %q is not an absolute path", dir)
	}
	if _, err := os.Stat(path); err != nil {
		return nil, fmt.Errorf("library: %w", err)
	}
	p := filepath.ToSlash(path)
	if !strings.HasPrefix(p, "/") { // C:/… on Windows
		p = "/" + p
	}
	query := url.Values{"mode": {"ro"}, "_pragma": {"busy_timeout(5000)"}}
	db, err := sql.Open("sqlite", (&url.URL{Scheme: "file", Path: p, RawQuery: query.Encode()}).String())
	if err != nil {
		return nil, fmt.Errorf("library: %w", err)
	}
	if err := checkSchema(ctx, db); err != nil {
		db.Close()
		return nil, err
	}
	return &Library{db: db, dir: dir, now: time.Now}, nil
}

// checkSchema refuses a database whose schema is not the one of this program:
// a reader cannot bring it up to date.
func checkSchema(ctx context.Context, db *sql.DB) error {
	names, err := fs.Glob(migrations, "migrations/*.sql")
	if err != nil {
		return err
	}
	var version int
	if err := db.QueryRowContext(ctx, "PRAGMA user_version").Scan(&version); err != nil {
		return fmt.Errorf("library: %w", err)
	}
	if version > len(names) {
		return &store.NewerSchemaError{Database: version, App: len(names)}
	}
	if version < len(names) {
		return errors.New("library: the database is from an older version; open the Artifacts app once")
	}
	return nil
}

// Close closes the database, after the writes under way that move files: an
// app that quits must not cut one in two. No such write starts afterwards.
func (l *Library) Close() error {
	l.closeMu.Lock()
	l.closing = true
	l.closeMu.Unlock()
	l.writes.Wait()
	return l.db.Close()
}

// begin counts a write that moves files, for Close. end is called once what it
// wrote is committed, and before the change hook, which may wait for the thread
// that is in Close. It may be called again.
func (l *Library) begin() (end func(), err error) {
	l.closeMu.Lock()
	defer l.closeMu.Unlock()
	if l.closing {
		return nil, ErrClosed
	}
	l.writes.Add(1)
	return sync.OnceFunc(l.writes.Done), nil
}

// DB is the connection pool, for the packages with tables of their own. Keep
// write transactions short.
func (l *Library) DB() *sql.DB { return l.db }

// ItemsDir holds one folder per artifact.
func (l *Library) ItemsDir() string { return filepath.Join(l.dir, "items") }

// ThumbnailsDir holds one folder per artifact with the pictures the app made
// of its pages. It is derived data, which the library neither writes nor reads.
func (l *Library) ThumbnailsDir() string { return filepath.Join(l.dir, "thumbnails") }

func (l *Library) stagingDir() string { return filepath.Join(l.dir, "staging") }

// VersionDir is the folder of the files of version n. The id must be valid.
func (l *Library) VersionDir(id string, n int) string {
	return filepath.Join(l.ItemsDir(), id, versionName(n))
}

func versionName(n int) string { return "v" + strconv.Itoa(n) }

// OriginKey is the secret the hosts of artifacts are made from.
func (l *Library) OriginKey(ctx context.Context) ([]byte, error) {
	if l.store == nil {
		return nil, ErrReadOnly
	}
	return l.store.OriginKey(ctx)
}

// SetChangeHook sets the one function told of every change. It runs on the
// goroutine that made the change, after the commit, and may call the library.
func (l *Library) SetChangeHook(hook func(Change)) {
	l.hookMu.Lock()
	defer l.hookMu.Unlock()
	l.onChange = hook
}

// changed calls the hook. The caller does not hold mu.
func (l *Library) changed(id, op string) {
	l.hookMu.Lock()
	hook := l.onChange
	l.hookMu.Unlock()
	if hook != nil {
		hook(Change{ID: id, Op: op})
	}
}

// querier is a database or a transaction.
type querier interface {
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

// selectArtifacts returns the artifacts that match where, with their tags. The
// order must keep the rows of one artifact together; where and order are
// constants of this package.
func selectArtifacts(ctx context.Context, q querier, where, order string, args ...any) ([]Artifact, error) {
	rows, err := q.QueryContext(ctx, `SELECT a.id, a.title, a.description, ifnull(a.folder_id, 0),
			a.current_version, a.network, a.own_window, a.created_at, a.updated_at, a.deleted_at,
			v.kind, v.entry, v.source, v.origin_name, v.size, v.files, v.md_preview_json, t.tag
		FROM artifacts a
		JOIN versions v ON v.artifact_id = a.id AND v.n = a.current_version
		LEFT JOIN artifact_tags t ON t.artifact_id = a.id
		WHERE `+where+` ORDER BY `+order+`, t.tag`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	list := []Artifact{}
	for rows.Next() {
		var a Artifact
		var preview, tag sql.NullString
		if err := rows.Scan(&a.ID, &a.Title, &a.Description, &a.FolderID,
			&a.Version, &a.Network, &a.OwnWindow, &a.CreatedAt, &a.UpdatedAt, &a.DeletedAt,
			&a.Kind, &a.Entry, &a.Source, &a.OriginName, &a.Size, &a.Files, &preview, &tag); err != nil {
			return nil, err
		}
		if len(list) == 0 || list[len(list)-1].ID != a.ID {
			a.Tags = []string{}
			a.MDPreview = readPreview(a.ID, preview)
			list = append(list, a)
		}
		if tag.Valid {
			last := &list[len(list)-1]
			last.Tags = append(last.Tags, tag.String)
		}
	}
	return list, rows.Err()
}

func readPreview(id string, stored sql.NullString) *artifacts.MDPreview {
	if !stored.Valid {
		return nil
	}
	p := &artifacts.MDPreview{}
	// A preview that cannot be read must not hide the artifact.
	if err := json.Unmarshal([]byte(stored.String), p); err != nil {
		log.Printf("preview of artifact %s: %v", id, err)
		return nil
	}
	if p.Heads == nil {
		p.Heads = []string{}
	}
	return p
}

func find(ctx context.Context, q querier, id string) (Artifact, error) {
	list, err := selectArtifacts(ctx, q, "a.id = ?", "a.id", id)
	if err != nil {
		return Artifact{}, err
	}
	if len(list) == 0 {
		return Artifact{}, ErrNotFound
	}
	return list[0], nil
}

// List returns the artifacts in use, the newest first.
func (l *Library) List(ctx context.Context) ([]Artifact, error) {
	return selectArtifacts(ctx, l.db, "a.deleted_at = 0", "a.created_at DESC, a.id")
}

// ListTrash returns the artifacts in Trash, the last moved there first.
func (l *Library) ListTrash(ctx context.Context) ([]Artifact, error) {
	return selectArtifacts(ctx, l.db, "a.deleted_at != 0", "a.deleted_at DESC, a.id")
}

// Get returns the artifact with the id, in use or in Trash.
func (l *Library) Get(ctx context.Context, id string) (Artifact, error) {
	if !artifactfs.ValidID(id) {
		return Artifact{}, ErrBadID
	}
	return find(ctx, l.db, id)
}

const versionColumns = `n, kind, entry, source, origin_name, size, files, md_preview_json, author, note, created_at`

func scanVersion(id string, row interface{ Scan(...any) error }) (Version, error) {
	var v Version
	var preview sql.NullString
	err := row.Scan(&v.N, &v.Kind, &v.Entry, &v.Source, &v.OriginName, &v.Size, &v.Files,
		&preview, &v.Author, &v.Note, &v.CreatedAt)
	v.MDPreview = readPreview(id, preview)
	return v, err
}

// Versions returns the versions of an artifact, the newest first.
func (l *Library) Versions(ctx context.Context, id string) ([]Version, error) {
	if !artifactfs.ValidID(id) {
		return nil, ErrBadID
	}
	rows, err := l.db.QueryContext(ctx, "SELECT "+versionColumns+" FROM versions WHERE artifact_id = ? ORDER BY n DESC", id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	list := []Version{}
	for rows.Next() {
		v, err := scanVersion(id, rows)
		if err != nil {
			return nil, err
		}
		list = append(list, v)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	// Every artifact has a version.
	if len(list) == 0 {
		return nil, ErrNotFound
	}
	return list, nil
}

// Version returns version n of an artifact, the current one for n = 0.
func (l *Library) Version(ctx context.Context, id string, n int) (Version, error) {
	if !artifactfs.ValidID(id) {
		return Version{}, ErrBadID
	}
	v, err := scanVersion(id, l.db.QueryRowContext(ctx, "SELECT "+versionColumns+` FROM versions
		WHERE artifact_id = ?1 AND n = CASE ?2 WHEN 0
			THEN (SELECT current_version FROM artifacts WHERE id = ?1) ELSE ?2 END`, id, n))
	if errors.Is(err, sql.ErrNoRows) {
		return Version{}, ErrNoVersion
	}
	return v, err
}

// Find is artifactfs.Source.Find: the record of the current version.
func (l *Library) Find(ctx context.Context, id string) (artifactfs.Record, bool, error) {
	return l.FindVersion(ctx, id, 0)
}

// FindVersion is the record of version n, the current one for n = 0, for
// artifactfs.Source.Alt.
func (l *Library) FindVersion(ctx context.Context, id string, n int) (artifactfs.Record, bool, error) {
	var none artifactfs.Record
	var title, entry, kind string
	var version int
	err := l.db.QueryRowContext(ctx, `SELECT a.title, v.entry, v.kind, v.n FROM artifacts a
		JOIN versions v ON v.artifact_id = a.id
			AND v.n = CASE ?2 WHEN 0 THEN a.current_version ELSE ?2 END
		WHERE a.id = ?1`, id, n).Scan(&title, &entry, &kind, &version)
	if errors.Is(err, sql.ErrNoRows) {
		return none, false, nil
	}
	if err != nil {
		return none, false, err
	}
	return artifactfs.Record{Title: title, Entry: entry, TSX: kind == artifacts.KindTSX, Dir: versionName(version)}, true, nil
}

// maxSourceBytes is where Source cuts the text of a Markdown artifact.
const maxSourceBytes = 4 << 20

// Source returns the text of version n (0: current) of a Markdown artifact, and
// whether it was cut.
func (l *Library) Source(ctx context.Context, id string, n int) (text string, truncated bool, err error) {
	v, err := l.Version(ctx, id, n)
	if err != nil {
		return "", false, err
	}
	if v.Kind != artifacts.KindMarkdown {
		return "", false, ErrNotMarkdown
	}
	// Refuses what leads outside the folder of the version, symlinks included.
	root, err := os.OpenRoot(l.VersionDir(id, v.N))
	if err != nil {
		return "", false, fmt.Errorf("artifact %s: %w", id, err)
	}
	defer root.Close()
	// Before opening: opening a named pipe would wait for a writer.
	info, err := root.Stat(v.Entry)
	if err == nil && !info.Mode().IsRegular() {
		err = fs.ErrNotExist
	}
	if err != nil {
		return "", false, fmt.Errorf("artifact %s: %w", id, err)
	}
	f, err := root.Open(v.Entry)
	if err != nil {
		return "", false, fmt.Errorf("artifact %s: %w", id, err)
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, maxSourceBytes+1))
	if err != nil {
		return "", false, fmt.Errorf("artifact %s: %w", id, err)
	}
	if truncated = len(data) > maxSourceBytes; truncated {
		// Not in the middle of a character.
		end := maxSourceBytes
		for end > maxSourceBytes-utf8.UTFMax && !utf8.RuneStart(data[end]) {
			end--
		}
		data = data[:end]
	}
	// Bindings cannot carry what is not UTF-8.
	return strings.ToValidUTF8(string(data), "\uFFFD"), truncated, nil
}
