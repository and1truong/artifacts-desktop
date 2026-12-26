package library

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"strings"
	"time"

	"devtools/core/artifactfs"
	"devtools/core/artifacts"
)

// New asks for a new artifact of the one file, folder or zip in Paths. Author
// is required; every other field may be left empty.
type New struct {
	Paths []string
	// Slug is the id asked for, used when it has the form of one.
	Slug        string
	Title       string
	Description string
	Tags        []string
	// FolderID and CollectionID must exist, 0 for none.
	FolderID     int64
	CollectionID int64
	Author       string
	Note         string
	// RequestID is that of a CLI request, recorded with the change.
	RequestID string
}

// Revision asks for the next version of an artifact.
type Revision struct {
	Paths  []string
	Author string
	Note   string
	// Base, when not 0, is the version the revision was made from: it is
	// refused with a *StaleError unless that is still the current one.
	Base      int
	RequestID string
}

// Patch changes the metadata of an artifact. A nil field stays as it is.
type Patch struct {
	Title       *string   `json:"title,omitempty"`
	Description *string   `json:"description,omitempty"`
	Tags        *[]string `json:"tags,omitempty"`
}

// Applied is what a request did.
type Applied struct {
	ArtifactID string `json:"artifactId"`
	Version    int    `json:"version"`
}

// networkFor reports whether new content by the author starts with the network
// on: only what the user brought (00-overview §6).
func networkFor(author string) bool { return author == AuthorUser || author == AuthorImport }

func validAuthor(author string) bool {
	switch author {
	case AuthorUser, AuthorCLI, AuthorAgent, AuthorImport:
		return true
	}
	return false
}

// Request returns what the request with the id did, if it was applied.
func (l *Library) Request(ctx context.Context, id string) (Applied, bool, error) {
	var none Applied
	var result string
	err := l.db.QueryRowContext(ctx, "SELECT result FROM requests WHERE id = ?", id).Scan(&result)
	if errors.Is(err, sql.ErrNoRows) {
		return none, false, nil
	}
	if err != nil {
		return none, false, err
	}
	var applied Applied
	if err := json.Unmarshal([]byte(result), &applied); err != nil {
		return none, false, fmt.Errorf("request %s: %w", id, err)
	}
	return applied, true, nil
}

// unused reports ErrRequestApplied for a request id already recorded.
func unused(ctx context.Context, q querier, requestID string) error {
	if requestID == "" {
		return nil
	}
	var used bool
	if err := q.QueryRowContext(ctx, "SELECT EXISTS (SELECT 1 FROM requests WHERE id = ?)", requestID).Scan(&used); err != nil {
		return err
	}
	if used {
		return ErrRequestApplied
	}
	return nil
}

func record(ctx context.Context, tx *sql.Tx, requestID string, applied Applied) error {
	if requestID == "" {
		return nil
	}
	result, err := json.Marshal(applied)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, "INSERT INTO requests (id, result) VALUES (?, ?)", requestID, string(result))
	return err
}

// content is a version staged and not published yet.
type content struct {
	// tmp is the folder in staging/ to remove in the end, dir the files.
	tmp, dir string
	staged   artifacts.Staged
}

func (c content) discard() {
	if err := os.RemoveAll(c.tmp); err != nil {
		log.Printf("library: removing the staged files: %v", err)
	}
}

func (l *Library) newStaging() (content, error) {
	if l.store == nil {
		return content{}, ErrReadOnly
	}
	tmp, err := os.MkdirTemp(l.stagingDir(), "v-")
	if err != nil {
		return content{}, fmt.Errorf("import: %w", err)
	}
	return content{tmp: tmp, dir: filepath.Join(tmp, "content")}, nil
}

// stage copies what was chosen by the import rules of core.
func (l *Library) stage(ctx context.Context, paths []string) (content, error) {
	c, err := l.newStaging()
	if err != nil {
		return content{}, err
	}
	if c.staged, err = artifacts.Stage(ctx, paths, c.dir); err != nil {
		c.discard()
		return content{}, err
	}
	return c, nil
}

// Create makes an artifact, at version 1. The notes tell how the entry was
// chosen and what was left out.
func (l *Library) Create(ctx context.Context, req New) (Artifact, []string, error) {
	var none Artifact
	if !validAuthor(req.Author) {
		return none, nil, ErrBadAuthor
	}
	title := strings.TrimSpace(req.Title)
	var err error
	if title != "" {
		if title, err = artifacts.CleanTitle(title); err != nil {
			return none, nil, err
		}
	}
	description, err := artifacts.CleanDescription(req.Description)
	if err != nil {
		return none, nil, err
	}
	tags, err := artifacts.CleanTags(req.Tags)
	if err != nil {
		return none, nil, err
	}
	note, err := artifacts.CleanDescription(req.Note)
	if err != nil {
		return none, nil, err
	}
	end, err := l.begin()
	if err != nil {
		return none, nil, err
	}
	defer end()
	if err := unused(ctx, l.db, req.RequestID); err != nil {
		return none, nil, err
	}
	c, err := l.stage(ctx, req.Paths)
	if err != nil {
		return none, nil, err
	}
	defer c.discard()
	if title == "" {
		title = c.staged.Title
	}
	now := l.now().UnixMilli()
	a := Artifact{
		Title:       title,
		Description: description,
		Tags:        tags,
		FolderID:    req.FolderID,
		Network:     networkFor(req.Author),
		CreatedAt:   now,
		UpdatedAt:   now,
	}
	slug := artifacts.SlugBase(req.Slug, title, c.staged.OriginName)
	a, err = l.publishNew(ctx, c, slug, a, req.Author, note, func(tx *sql.Tx, a Artifact) error {
		if req.CollectionID != 0 {
			if err := addToCollection(ctx, tx, req.CollectionID, a.ID); err != nil {
				return err
			}
		}
		return record(ctx, tx, req.RequestID, Applied{ArtifactID: a.ID, Version: a.Version})
	})
	if err != nil {
		return none, nil, err
	}
	end()
	l.changed(a.ID, OpCreate)
	return a, c.staged.Notes, nil
}

func addToCollection(ctx context.Context, tx *sql.Tx, collection int64, id string) error {
	if _, err := findCollection(ctx, tx, collection); err != nil {
		return err
	}
	_, err := tx.ExecContext(ctx, `INSERT INTO collection_items (collection_id, artifact_id, position)
		SELECT ?1, ?2, ifnull(max(position) + 1, 0) FROM collection_items WHERE collection_id = ?1
		ON CONFLICT (collection_id, artifact_id) DO NOTHING`, collection, id)
	return err
}

// publishNew gives the staged files an id, made of base, and records the
// artifact with them as version 1. with adds to the same transaction.
func (l *Library) publishNew(ctx context.Context, c content, base string, a Artifact,
	author, note string, with func(*sql.Tx, Artifact) error) (_ Artifact, err error) {
	var none Artifact
	l.mu.Lock()
	defer l.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return none, err
	}
	// Once the files are in items/, a caller that gives up changes nothing.
	ctx = context.WithoutCancel(ctx)
	if a.ID, err = l.nextID(ctx, base); err != nil {
		return none, err
	}
	a.Version = 1
	item := filepath.Join(l.ItemsDir(), a.ID)
	if err := l.place(c, a.ID, a.Version); err != nil {
		os.RemoveAll(item)
		return none, err
	}
	defer func() {
		if err != nil {
			os.RemoveAll(item)
		}
	}()
	tx, err := l.db.BeginTx(ctx, nil)
	if err != nil {
		return none, err
	}
	defer tx.Rollback()
	if err := needFolder(ctx, tx, a.FolderID); err != nil {
		return none, err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO artifacts (id, title, description, folder_id, current_version,
			created_at, updated_at, deleted_at, network) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		a.ID, a.Title, a.Description, parentID(a.FolderID), a.Version, a.CreatedAt, a.UpdatedAt, a.DeletedAt, a.Network); err != nil {
		return none, err
	}
	// The time of the version is that of its content, not of the record, which
	// an import takes from the source.
	if err := insertVersion(ctx, tx, a.ID, a.Version, c.staged, author, note, l.now().UnixMilli()); err != nil {
		return none, err
	}
	if err := replaceTags(ctx, tx, a.ID, a.Tags); err != nil {
		return none, err
	}
	if with != nil {
		if err := with(tx, a); err != nil {
			return none, err
		}
	}
	out, err := find(ctx, tx, a.ID)
	if err != nil {
		return none, err
	}
	if err := tx.Commit(); err != nil {
		return none, err
	}
	return out, nil
}

// nextID returns the first id made of base that is not a page of the app, that
// no artifact has or had, and that nothing in items/ has. The caller holds mu.
func (l *Library) nextID(ctx context.Context, base string) (string, error) {
	for n := 1; ; n++ {
		id := artifacts.CandidateID(base, n)
		if artifacts.ReservedID(id) {
			continue
		}
		var taken bool
		if err := l.db.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM artifacts WHERE id = ?1)
			OR EXISTS (SELECT 1 FROM deleted_artifact_ids WHERE id = ?1)`, id).Scan(&taken); err != nil {
			return "", err
		}
		if taken {
			continue
		}
		_, err := os.Lstat(filepath.Join(l.ItemsDir(), id))
		if errors.Is(err, fs.ErrNotExist) {
			return id, nil
		}
		if err != nil {
			return "", err
		}
	}
}

// place moves the staged files to items/<id>/v<n>, with fresh mtimes. No row
// has n yet, so what is there is an orphan and is set aside. The caller holds
// mu.
func (l *Library) place(c content, id string, n int) error {
	var previous time.Time
	if n > 1 {
		info, err := os.Stat(l.VersionDir(id, n-1))
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
		if err == nil {
			previous = info.ModTime()
		}
	}
	if err := touch(c.dir, l.stamp(previous)); err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Join(l.ItemsDir(), id), 0o700); err != nil {
		return err
	}
	target := l.VersionDir(id, n)
	switch _, err := os.Lstat(target); {
	case err == nil:
		var batch string
		if err := l.setAside(&batch, filepath.Join(id, versionName(n))); err != nil {
			return err
		}
	case !errors.Is(err, fs.ErrNotExist):
		return err
	}
	return os.Rename(c.dir, target)
}

// stamp is the mtime of the files of a new version. All versions share one URL,
// and the handler answers 304 unless the mtime, in whole seconds, is later than
// the one the webview has: so later than that of the version before, even for
// two versions within a second or after the clock was set back.
func (l *Library) stamp(previous time.Time) time.Time {
	now := l.now().Truncate(time.Second)
	if previous.IsZero() || now.After(previous.Truncate(time.Second)) {
		return now
	}
	return previous.Truncate(time.Second).Add(time.Second)
}

// touch sets the mtime of dir and everything in it.
func touch(dir string, at time.Time) error {
	return filepath.WalkDir(dir, func(path string, _ fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		return os.Chtimes(path, at, at)
	})
}

func insertVersion(ctx context.Context, tx *sql.Tx, id string, n int, s artifacts.Staged, author, note string, at int64) error {
	var preview sql.NullString
	if s.MDPreview != nil {
		data, err := json.Marshal(s.MDPreview)
		if err != nil {
			return err
		}
		preview = sql.NullString{String: string(data), Valid: true}
	}
	_, err := tx.ExecContext(ctx, `INSERT INTO versions (artifact_id, n, kind, entry, source, origin_name,
			size, files, md_preview_json, author, note, created_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		id, n, s.Kind, s.Entry, s.Source, s.OriginName, s.Size, s.Files, preview, author, note, at)
	return err
}

func replaceTags(ctx context.Context, tx *sql.Tx, id string, tags []string) error {
	if _, err := tx.ExecContext(ctx, "DELETE FROM artifact_tags WHERE artifact_id = ?", id); err != nil {
		return err
	}
	for _, tag := range tags {
		if _, err := tx.ExecContext(ctx, "INSERT INTO artifact_tags (artifact_id, tag) VALUES (?, ?)", id, tag); err != nil {
			return err
		}
	}
	return nil
}

// Revise publishes the files as the next version of an artifact in use. A
// revision by the CLI or the agent switches the network off.
func (l *Library) Revise(ctx context.Context, id string, rev Revision) (Artifact, []string, error) {
	var none Artifact
	if !artifactfs.ValidID(id) {
		return none, nil, ErrBadID
	}
	if !validAuthor(rev.Author) {
		return none, nil, ErrBadAuthor
	}
	note, err := artifacts.CleanDescription(rev.Note)
	if err != nil {
		return none, nil, err
	}
	end, err := l.begin()
	if err != nil {
		return none, nil, err
	}
	defer end()
	// Both checked again under the lock; here to refuse before the copy.
	if err := unused(ctx, l.db, rev.RequestID); err != nil {
		return none, nil, err
	}
	a, err := find(ctx, l.db, id)
	if err != nil {
		return none, nil, err
	}
	if err := revisable(a, rev.Base); err != nil {
		return none, nil, err
	}
	c, err := l.stage(ctx, rev.Paths)
	if err != nil {
		return none, nil, err
	}
	defer c.discard()
	a, err = l.publishNext(ctx, c, id, rev.Base, rev.Author, note, !networkFor(rev.Author), rev.RequestID)
	if err != nil {
		return none, nil, err
	}
	end()
	l.changed(id, OpVersion)
	return a, c.staged.Notes, nil
}

func revisable(a Artifact, base int) error {
	if a.DeletedAt != 0 {
		return ErrInTrash
	}
	if base != 0 && base != a.Version {
		return &StaleError{Base: base, Current: a.Version}
	}
	return nil
}

// RestoreVersion publishes a copy of version n as a new version, by the user,
// with the network off.
func (l *Library) RestoreVersion(ctx context.Context, id string, n int, note string) (Artifact, error) {
	var none Artifact
	if n < 1 {
		return none, ErrNoVersion
	}
	note, err := artifacts.CleanDescription(note)
	if err != nil {
		return none, err
	}
	end, err := l.begin()
	if err != nil {
		return none, err
	}
	defer end()
	v, err := l.Version(ctx, id, n)
	if err != nil {
		return none, err
	}
	c, err := l.newStaging()
	if err != nil {
		return none, err
	}
	defer c.discard()
	// Not under mu: the files of a version never change. A Delete meanwhile
	// makes the copy or the publication fail.
	if err := copyTree(ctx, l.VersionDir(id, n), c.dir); err != nil {
		return none, fmt.Errorf("artifact %s: %w", id, err)
	}
	c.staged = artifacts.Staged{Kind: v.Kind, Entry: v.Entry, Source: v.Source, OriginName: v.OriginName,
		Size: v.Size, Files: v.Files, MDPreview: v.MDPreview}
	a, err := l.publishNext(ctx, c, id, 0, AuthorUser, note, true, "")
	if err != nil {
		return none, err
	}
	end()
	l.changed(id, OpVersion)
	return a, nil
}

// copyTree copies the directories and regular files of from into to, which does
// not exist yet. Anything else, a symlink included, is left out.
func copyTree(ctx context.Context, from, to string) error {
	root, err := os.OpenRoot(from)
	if err != nil {
		return err
	}
	defer root.Close()
	return fs.WalkDir(root.FS(), ".", func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		target := filepath.Join(to, filepath.FromSlash(path))
		if d.IsDir() {
			return os.Mkdir(target, 0o700)
		}
		if !d.Type().IsRegular() {
			return nil
		}
		in, err := root.Open(path)
		if err != nil {
			return err
		}
		defer in.Close()
		out, err := os.OpenFile(target, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
		if err != nil {
			return err
		}
		_, err = io.Copy(out, in)
		return errors.Join(err, out.Close())
	})
}

// publishNext records the staged files as the next version of an artifact.
func (l *Library) publishNext(ctx context.Context, c content, id string, base int,
	author, note string, networkOff bool, requestID string) (_ Artifact, err error) {
	var none Artifact
	l.mu.Lock()
	defer l.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return none, err
	}
	ctx = context.WithoutCancel(ctx)
	if err := unused(ctx, l.db, requestID); err != nil {
		return none, err
	}
	a, err := find(ctx, l.db, id)
	if err != nil {
		return none, err
	}
	if err := revisable(a, base); err != nil {
		return none, err
	}
	var n int
	if err := l.db.QueryRowContext(ctx, "SELECT max(n) + 1 FROM versions WHERE artifact_id = ?", id).Scan(&n); err != nil {
		return none, err
	}
	if err := l.place(c, id, n); err != nil {
		return none, err
	}
	defer func() {
		if err != nil {
			os.RemoveAll(l.VersionDir(id, n))
		}
	}()
	tx, err := l.db.BeginTx(ctx, nil)
	if err != nil {
		return none, err
	}
	defer tx.Rollback()
	// Again, in the transaction: Trash does not take mu. From here on it
	// waits, as the transaction holds the write lock of the database.
	if a, err = find(ctx, tx, id); err != nil {
		return none, err
	}
	if err := revisable(a, base); err != nil {
		return none, err
	}
	now := l.now().UnixMilli()
	if err := insertVersion(ctx, tx, id, n, c.staged, author, note, now); err != nil {
		return none, err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE artifacts SET current_version = ?, updated_at = ?,
			network = CASE WHEN ? THEN 0 ELSE network END WHERE id = ?`, n, now, networkOff, id); err != nil {
		return none, err
	}
	if err := record(ctx, tx, requestID, Applied{ArtifactID: id, Version: n}); err != nil {
		return none, err
	}
	out, err := find(ctx, tx, id)
	if err != nil {
		return none, err
	}
	if err := tx.Commit(); err != nil {
		return none, err
	}
	return out, nil
}

// change lets edit alter an artifact in one transaction and returns it as it
// then is.
func (l *Library) change(ctx context.Context, id, op string, edit func(*sql.Tx, Artifact) error) (Artifact, error) {
	var none Artifact
	if !artifactfs.ValidID(id) {
		return none, ErrBadID
	}
	if l.store == nil {
		return none, ErrReadOnly
	}
	out, err := func() (Artifact, error) {
		tx, err := l.db.BeginTx(ctx, nil)
		if err != nil {
			return none, err
		}
		defer tx.Rollback()
		a, err := find(ctx, tx, id)
		if err != nil {
			return none, err
		}
		if err := edit(tx, a); err != nil {
			return none, err
		}
		if a, err = find(ctx, tx, id); err != nil {
			return none, err
		}
		return a, tx.Commit()
	}()
	if err != nil {
		return none, err
	}
	l.changed(id, op)
	return out, nil
}

// Update changes the metadata of an artifact in use.
func (l *Library) Update(ctx context.Context, id string, patch Patch) (Artifact, error) {
	var none Artifact
	var title, description string
	var tags []string
	var err error
	if patch.Title != nil {
		if title, err = artifacts.CleanTitle(*patch.Title); err != nil {
			return none, err
		}
	}
	if patch.Description != nil {
		if description, err = artifacts.CleanDescription(*patch.Description); err != nil {
			return none, err
		}
	}
	if patch.Tags != nil {
		if tags, err = artifacts.CleanTags(*patch.Tags); err != nil {
			return none, err
		}
	}
	return l.change(ctx, id, OpUpdate, func(tx *sql.Tx, a Artifact) error {
		if a.DeletedAt != 0 {
			return ErrInTrash
		}
		if patch == (Patch{}) {
			return nil
		}
		if patch.Title != nil {
			a.Title = title
		}
		if patch.Description != nil {
			a.Description = description
		}
		if _, err := tx.ExecContext(ctx, "UPDATE artifacts SET title = ?, description = ?, updated_at = ? WHERE id = ?",
			a.Title, a.Description, l.now().UnixMilli(), id); err != nil {
			return err
		}
		if patch.Tags == nil {
			return nil
		}
		return replaceTags(ctx, tx, id, tags)
	})
}

// SetNetwork switches the network of an artifact in use.
func (l *Library) SetNetwork(ctx context.Context, id string, on bool) (Artifact, error) {
	return l.setFlag(ctx, id, "UPDATE artifacts SET network = ? WHERE id = ?", on)
}

// SetOwnWindow sets whether the artifact is only opened in a window of its own.
func (l *Library) SetOwnWindow(ctx context.Context, id string, on bool) (Artifact, error) {
	return l.setFlag(ctx, id, "UPDATE artifacts SET own_window = ? WHERE id = ?", on)
}

func (l *Library) setFlag(ctx context.Context, id, query string, on bool) (Artifact, error) {
	return l.change(ctx, id, OpUpdate, func(tx *sql.Tx, a Artifact) error {
		if a.DeletedAt != 0 {
			return ErrInTrash
		}
		_, err := tx.ExecContext(ctx, query, on, id)
		return err
	})
}

// Trash moves an artifact to Trash. Its files stay where they are.
func (l *Library) Trash(ctx context.Context, id string) (Artifact, error) {
	return l.change(ctx, id, OpTrash, func(tx *sql.Tx, a Artifact) error {
		if a.DeletedAt != 0 {
			return ErrInTrash
		}
		_, err := tx.ExecContext(ctx, "UPDATE artifacts SET deleted_at = ? WHERE id = ?", l.now().UnixMilli(), id)
		return err
	})
}

// Untrash brings an artifact back from Trash as it was.
func (l *Library) Untrash(ctx context.Context, id string) (Artifact, error) {
	return l.change(ctx, id, OpUntrash, func(tx *sql.Tx, a Artifact) error {
		if a.DeletedAt == 0 {
			return ErrNotInTrash
		}
		_, err := tx.ExecContext(ctx, "UPDATE artifacts SET deleted_at = 0 WHERE id = ?", id)
		return err
	})
}

// Delete removes an artifact in Trash for good, with all its versions. The
// record goes first, in the statement that notes the id as taken; files that
// a stop or an error leaves behind are moved to orphans/ by the next Open.
func (l *Library) Delete(ctx context.Context, id string) error {
	if !artifactfs.ValidID(id) {
		return ErrBadID
	}
	if l.store == nil {
		return ErrReadOnly
	}
	end, err := l.begin()
	if err != nil {
		return err
	}
	defer end()
	err = func() error {
		l.mu.Lock()
		defer l.mu.Unlock()
		a, err := find(ctx, l.db, id)
		if err != nil {
			return err
		}
		if a.DeletedAt == 0 {
			return ErrNotInTrash
		}
		result, err := l.db.ExecContext(ctx, "DELETE FROM artifacts WHERE id = ? AND deleted_at != 0", id)
		if err != nil {
			return err
		}
		// Untrash does not take mu.
		if n, err := result.RowsAffected(); err != nil || n == 0 {
			return errors.Join(ErrNotInTrash, err)
		}
		// Removes a symlink, not what it leads to.
		if err := os.RemoveAll(filepath.Join(l.ItemsDir(), id)); err != nil {
			log.Printf("library: removing the files of %s: %v", id, err)
		}
		return nil
	}()
	if err != nil {
		return err
	}
	end()
	l.changed(id, OpDelete)
	return nil
}
