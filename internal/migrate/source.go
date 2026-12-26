package migrate

// Reading the database of a source: a copy of it, brought up to the newest
// schema of core/store, then plain SQL. Not the artifact service of core, which
// goes away with the artifacts of the old apps.

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"syscall"

	"devtools/artifacts/internal/library"
	"devtools/core/store"
)

const databaseName = "ccviewer.sqlite"

var errNoDatabase = errors.New("no database")

// contents is what a source has to hand over.
type contents struct {
	// artifacts are those in use and in Trash, the oldest first. Source and
	// Dir are left to the caller.
	artifacts []library.Old
	deleted   []string
	// originKey is nil when the source has none. It is a secret.
	originKey []byte
}

// read copies the database of dir into a folder of staging and reads the copy.
// The caller holds the lock of dir. A newer schema is a
// *store.NewerSchemaError.
func read(ctx context.Context, dir, staging string) (contents, error) {
	var none contents
	tmp, err := os.MkdirTemp(staging, "migrate-")
	if err != nil {
		return none, err
	}
	defer func() {
		if err := os.RemoveAll(tmp); err != nil {
			log.Printf("migrate: removing the copy of the database: %v", err)
		}
	}()
	copied := filepath.Join(tmp, databaseName)
	// The log holds what is not yet in the database file.
	for _, suffix := range []string{"", "-wal"} {
		err := copyFile(filepath.Join(dir, databaseName+suffix), copied+suffix)
		if errors.Is(err, fs.ErrNotExist) {
			if suffix == "" {
				return none, errNoDatabase
			}
			continue
		}
		if err != nil {
			return none, fmt.Errorf("copying the database: %w", err)
		}
	}
	// Refuses a newer schema, and gives an older one the tables read below.
	s, err := store.Open(ctx, copied)
	if err != nil {
		return none, err
	}
	defer s.Close()
	return query(ctx, s.DB())
}

// copyFile copies a regular file to a file that does not exist yet.
func copyFile(from, to string) (err error) {
	// Without waiting, as opening a named pipe would.
	in, err := os.OpenFile(from, os.O_RDONLY|syscall.O_NONBLOCK, 0)
	if err != nil {
		return err
	}
	defer in.Close()
	info, err := in.Stat()
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return fmt.Errorf("%s is not a regular file", from)
	}
	out, err := os.OpenFile(to, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	_, err = io.Copy(out, in)
	return errors.Join(err, out.Close())
}

func query(ctx context.Context, db *sql.DB) (contents, error) {
	var c contents
	tags := map[string][]string{}
	err := each(ctx, db, "SELECT artifact_id, tag FROM artifact_tags ORDER BY artifact_id, tag", func(rows *sql.Rows) error {
		var id, tag string
		err := rows.Scan(&id, &tag)
		tags[id] = append(tags[id], tag)
		return err
	})
	if err != nil {
		return contents{}, err
	}
	err = each(ctx, db, `SELECT id, title, description, source, origin_name, created_at, updated_at, deleted_at
		FROM artifacts ORDER BY created_at, id`, func(rows *sql.Rows) error {
		var a library.Old
		err := rows.Scan(&a.ID, &a.Title, &a.Description, &a.Supplied, &a.OriginName,
			&a.CreatedAt, &a.UpdatedAt, &a.DeletedAt)
		a.Tags = tags[a.ID]
		c.artifacts = append(c.artifacts, a)
		return err
	})
	if err != nil {
		return contents{}, err
	}
	err = each(ctx, db, "SELECT id FROM deleted_artifact_ids", func(rows *sql.Rows) error {
		var id string
		err := rows.Scan(&id)
		c.deleted = append(c.deleted, id)
		return err
	})
	if err != nil {
		return contents{}, err
	}
	var key []byte
	err = db.QueryRowContext(ctx, "SELECT value FROM app_settings WHERE name = 'artifact_origin_key'").Scan(&key)
	switch {
	case errors.Is(err, sql.ErrNoRows):
	case err != nil:
		return contents{}, errors.New("the origin key could not be read")
	case len(key) == originKeySize:
		// A damaged one is left behind: the library then makes its own.
		c.originKey = key
	}
	return c, nil
}

// originKeySize is that of core/store.
const originKeySize = 32

func each(ctx context.Context, db *sql.DB, query string, scan func(*sql.Rows) error) error {
	rows, err := db.QueryContext(ctx, query)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		if err := scan(rows); err != nil {
			return err
		}
	}
	return rows.Err()
}
