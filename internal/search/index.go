package search

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"unicode/utf8"

	"devtools/artifacts/internal/library"
)

// Version is that of what is extracted and folded. Raise it when either
// changes: Sync then indexes everything again.
const Version = 1

const versionSetting = "index_version"

// How much of the files of a version is read.
const (
	maxFileBytes     = 1 << 20
	maxArtifactBytes = 4 << 20
)

// Index keeps the search tables of a library and queries them.
type Index struct {
	lib *library.Library
	// mu makes an update read and write as one, so that an older state never
	// lands on a newer one.
	mu sync.Mutex
}

// New returns the index of lib. Update and Sync need a library opened for
// writing; Search also works on a read-only one.
func New(lib *library.Library) *Index { return &Index{lib: lib} }

// Sync brings the index up to date with the library: it indexes what is missing
// or has another version or metadata, and everything when the index was made by
// another Version. It may run beside Update and Search. What cannot be indexed
// is reported and does not stop the rest.
func (x *Index) Sync(ctx context.Context) error {
	if err := x.checkVersion(ctx); err != nil {
		return err
	}
	list, err := x.lib.List(ctx)
	if err != nil {
		return fmt.Errorf("search: %w", err)
	}
	trash, err := x.lib.ListTrash(ctx)
	if err != nil {
		return fmt.Errorf("search: %w", err)
	}
	var errs []error
	for _, a := range append(list, trash...) {
		if err := ctx.Err(); err != nil {
			return err
		}
		errs = append(errs, x.Update(ctx, a.ID))
	}
	return errors.Join(errs...)
}

// checkVersion empties an index made by another Version.
func (x *Index) checkVersion(ctx context.Context) error {
	x.mu.Lock()
	defer x.mu.Unlock()
	tx, err := x.lib.DB().BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("search: %w", err)
	}
	defer tx.Rollback()
	var stored string
	err = tx.QueryRowContext(ctx, "SELECT value FROM app_settings WHERE name = ?", versionSetting).Scan(&stored)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return fmt.Errorf("search: %w", err)
	}
	current := strconv.Itoa(Version)
	if stored == current {
		return nil
	}
	// The trigger empties search_fts.
	if _, err := tx.ExecContext(ctx, "DELETE FROM search_docs"); err != nil {
		return fmt.Errorf("search: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO app_settings (name, value) VALUES (?, ?)
		ON CONFLICT (name) DO UPDATE SET value = excluded.value`, versionSetting, current); err != nil {
		return fmt.Errorf("search: %w", err)
	}
	return tx.Commit()
}

type document struct {
	version                 int
	title, meta, body, code string
}

// Update indexes one artifact as it now is; it is what a change of the library
// calls for. It reads files only when the current version is not the one
// indexed. An artifact that is gone leaves the index with its row. When the
// files cannot be read, the title and metadata are indexed all the same, the
// error is returned and the next Update tries again.
func (x *Index) Update(ctx context.Context, id string) error {
	x.mu.Lock()
	defer x.mu.Unlock()
	a, err := x.lib.Get(ctx, id)
	if errors.Is(err, library.ErrNotFound) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("search: %w", err)
	}
	doc := document{
		version: a.Version,
		title:   clean(a.Title),
		meta:    clean(strings.TrimSpace(a.Description + " " + strings.Join(a.Tags, " "))),
	}
	var old document
	err = x.lib.DB().QueryRowContext(ctx, "SELECT version, title, meta, body, code FROM search_docs WHERE artifact_id = ?", id).
		Scan(&old.version, &old.title, &old.meta, &old.body, &old.code)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return fmt.Errorf("search: %w", err)
	}
	found := err == nil
	var unread error
	switch {
	case found && old.version == doc.version:
		if old.title == doc.title && old.meta == doc.meta {
			return nil
		}
		// The files of a version never change.
		doc.body, doc.code = old.body, old.code
	default:
		body, code, err := readVersion(ctx, x.lib.VersionDir(id, a.Version), a.Entry)
		if err != nil {
			unread = fmt.Errorf("search: artifact %s: %w", id, err)
			doc.version = 0
		}
		doc.body, doc.code = clean(body), clean(code)
	}
	if err := x.store(ctx, id, doc); err != nil {
		return errors.Join(unread, fmt.Errorf("search: artifact %s: %w", id, err))
	}
	return unread
}

func (x *Index) store(ctx context.Context, id string, d document) error {
	tx, err := x.lib.DB().BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, "DELETE FROM search_docs WHERE artifact_id = ?", id); err != nil {
		return err
	}
	// No row for an artifact deleted meanwhile.
	result, err := tx.ExecContext(ctx, `INSERT INTO search_docs (artifact_id, version, title, meta, body, code)
		SELECT id, ?, ?, ?, ?, ? FROM artifacts WHERE id = ?`, d.version, d.title, d.meta, d.body, d.code, id)
	if err != nil {
		return err
	}
	if n, err := result.RowsAffected(); err != nil || n == 0 {
		return err
	}
	row, err := result.LastInsertId()
	if err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, "INSERT INTO search_fts (rowid, title, meta, body, code) VALUES (?, ?, ?, ?, ?)",
		row, Fold(d.title), Fold(d.meta), Fold(d.body), Fold(d.code)); err != nil {
		return err
	}
	return tx.Commit()
}

// readVersion returns the text of the files of a version, the entry first, up
// to the caps.
func readVersion(ctx context.Context, dir, entry string) (body, code string, err error) {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return "", "", err
	}
	defer root.Close()
	var names []string
	err = fs.WalkDir(root.FS(), ".", func(name string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		// Regular files only: opening a named pipe would wait for a writer.
		if d.Type().IsRegular() && indexed(name) {
			names = append(names, name)
		}
		return ctx.Err()
	})
	if err != nil {
		return "", "", err
	}
	if i := slices.Index(names, entry); i > 0 {
		names = slices.Insert(slices.Delete(names, i, i+1), 0, entry)
	}
	var bodies, codes strings.Builder
	left := maxArtifactBytes
	for _, name := range names {
		if left <= 0 {
			break
		}
		if err := ctx.Err(); err != nil {
			return "", "", err
		}
		f, err := root.Open(name)
		if err != nil {
			return "", "", err
		}
		data, err := io.ReadAll(io.LimitReader(f, int64(min(left, maxFileBytes))))
		f.Close()
		if err != nil {
			return "", "", err
		}
		left -= len(data)
		extract(name, trimRune(string(data)), &bodies, &codes)
	}
	return bodies.String(), codes.String(), nil
}

// trimRune drops a character that a cap has cut in two.
func trimRune(s string) string {
	for i := len(s) - 1; i >= 0 && i >= len(s)-utf8.UTFMax; i-- {
		if utf8.RuneStart(s[i]) {
			if !utf8.FullRuneInString(s[i:]) {
				return s[:i]
			}
			break
		}
	}
	return s
}
