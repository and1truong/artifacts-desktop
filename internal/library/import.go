package library

// What the migration from ccviewer and ccweb writes (00-overview §8). It reads
// the sources; the rules of this library stay here.

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"devtools/core/artifactfs"
	"devtools/core/artifacts"
)

// Old is an artifact of another app, to take over as it is.
type Old struct {
	// Source names the app it comes from; with ID it is what makes a second
	// import skip it.
	Source string
	ID     string
	// Dir holds its files, copied by the import rules of core.
	Dir         string
	Title       string
	Description string
	Tags        []string
	// How it was supplied, and the name of what was.
	Supplied   string
	OriginName string
	CreatedAt  int64
	UpdatedAt  int64
	DeletedAt  int64
}

// Import takes over an artifact as version 1, with the network on. It keeps the
// id unless that is taken, then suffixes it. For one imported before, even if
// since deleted, it returns the id it then got and skipped.
func (l *Library) Import(ctx context.Context, old Old) (id string, skipped bool, err error) {
	if !artifactfs.ValidID(old.ID) {
		return "", false, ErrBadID
	}
	end, err := l.begin()
	if err != nil {
		return "", false, err
	}
	defer end()
	imported := func() (string, bool, error) {
		var id string
		err := l.db.QueryRowContext(ctx, "SELECT artifact_id FROM imports WHERE source = ? AND source_id = ?",
			old.Source, old.ID).Scan(&id)
		if errors.Is(err, sql.ErrNoRows) {
			return "", false, nil
		}
		return id, err == nil, err
	}
	if id, ok, err := imported(); err != nil || ok {
		return id, ok, err
	}
	title, err := artifacts.CleanTitle(old.Title)
	if err != nil {
		return "", false, err
	}
	description, err := artifacts.CleanDescription(old.Description)
	if err != nil {
		return "", false, err
	}
	tags, err := artifacts.CleanTags(old.Tags)
	if err != nil {
		return "", false, err
	}
	c, err := l.stage(ctx, []string{old.Dir})
	if err != nil {
		return "", false, err
	}
	defer c.discard()
	// Not those of the folder just read.
	c.staged.Source, c.staged.OriginName = old.Supplied, old.OriginName
	a := Artifact{Title: title, Description: description, Tags: tags, Network: true,
		CreatedAt: old.CreatedAt, UpdatedAt: old.UpdatedAt, DeletedAt: old.DeletedAt}
	a, err = l.publishNew(ctx, c, old.ID, a, AuthorImport, "", func(tx *sql.Tx, a Artifact) error {
		// The key refuses a second import running beside this one.
		_, err := tx.ExecContext(ctx, "INSERT INTO imports (source, source_id, artifact_id) VALUES (?, ?, ?)",
			old.Source, old.ID, a.ID)
		return err
	})
	if err != nil {
		return "", false, err
	}
	end()
	l.changed(a.ID, OpCreate)
	return a.ID, false, nil
}

// AddDeletedIDs takes over the ids another app deleted for good, so that none
// is given to a new artifact. Call it after the imports of every source: an id
// deleted in one may be that of an artifact of another.
func (l *Library) AddDeletedIDs(ctx context.Context, ids []string) error {
	if l.store == nil {
		return ErrReadOnly
	}
	tx, err := l.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, id := range ids {
		if !artifactfs.ValidID(id) {
			continue
		}
		if _, err := tx.ExecContext(ctx, "INSERT OR IGNORE INTO deleted_artifact_ids (id) VALUES (?)", id); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// originKeyName and originKeySize are those of core/store.
const (
	originKeyName = "artifact_origin_key"
	originKeySize = 32
)

// AdoptOriginKey takes the origin key of another app, only while the library
// has no artifact, and reports whether it did. After it the hosts differ: what
// holds the old key must read OriginKey again.
func (l *Library) AdoptOriginKey(ctx context.Context, key []byte) (bool, error) {
	if l.store == nil {
		return false, ErrReadOnly
	}
	if len(key) != originKeySize {
		return false, fmt.Errorf("origin key: %d bytes, want %d", len(key), originKeySize)
	}
	taken, err := func() (bool, error) {
		l.mu.Lock()
		defer l.mu.Unlock()
		result, err := l.db.ExecContext(ctx, `INSERT INTO app_settings (name, value)
			SELECT ?1, ?2 WHERE NOT EXISTS (SELECT 1 FROM artifacts)
			ON CONFLICT (name) DO UPDATE SET value = excluded.value`, originKeyName, key)
		if err != nil {
			// Not wrapped with the arguments: the key is a secret.
			return false, fmt.Errorf("origin key: %w", err)
		}
		n, err := result.RowsAffected()
		return n > 0, err
	}()
	if taken {
		l.changed("", OpOriginKey)
	}
	return taken, err
}
