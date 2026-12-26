package library

// Folders form a tree, and an artifact is in at most one of them. The id 0
// stands for the top, outside every folder.

import (
	"context"
	"database/sql"
	"errors"
	"strings"
)

var (
	ErrFolderCycle    = errors.New("a folder cannot be moved into itself")
	ErrFolderNotEmpty = errors.New("folder is not empty")
)

// Folder is one folder.
type Folder struct {
	ID int64 `json:"id"`
	// ParentID is 0 at the top.
	ParentID int64  `json:"parentId"`
	Name     string `json:"name"`
}

const selectFolders = "SELECT id, ifnull(parent_id, 0), name FROM folders"

func scanFolder(row interface{ Scan(...any) error }) (Folder, error) {
	var f Folder
	err := row.Scan(&f.ID, &f.ParentID, &f.Name)
	if errors.Is(err, sql.ErrNoRows) {
		err = ErrNoFolder
	}
	return f, err
}

// Folders returns every folder, by name; the tree is in their ParentID.
func (l *Library) Folders(ctx context.Context) ([]Folder, error) {
	rows, err := l.db.QueryContext(ctx, selectFolders+" ORDER BY name_key, id")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	list := []Folder{}
	for rows.Next() {
		f, err := scanFolder(rows)
		if err != nil {
			return nil, err
		}
		list = append(list, f)
	}
	return list, rows.Err()
}

// FolderByName returns the folder of that name in parent.
func (l *Library) FolderByName(ctx context.Context, parent int64, name string) (Folder, error) {
	_, key, err := cleanName(name)
	if err != nil {
		return Folder{}, err
	}
	return scanFolder(l.db.QueryRowContext(ctx, selectFolders+" WHERE ifnull(parent_id, 0) = ? AND name_key = ?", parent, key))
}

// folderName is cleanName for a folder: "/" separates folders in a path.
func folderName(name string) (string, string, error) {
	clean, key, err := cleanName(name)
	if err == nil && strings.Contains(clean, "/") {
		err = ErrBadName
	}
	return clean, key, err
}

// parentID is the value of the parent_id and folder_id columns.
func parentID(id int64) sql.NullInt64 { return sql.NullInt64{Int64: id, Valid: id != 0} }

// needFolder reports ErrNoFolder unless id is 0 or that of a folder.
func needFolder(ctx context.Context, q querier, id int64) error {
	if id == 0 {
		return nil
	}
	there, err := exists(ctx, q, "SELECT 1 FROM folders WHERE id = ?", id)
	if err == nil && !there {
		err = ErrNoFolder
	}
	return err
}

// freeFolderName reports ErrNameTaken if another folder than id has the key in
// parent.
func freeFolderName(ctx context.Context, q querier, id, parent int64, key string) error {
	taken, err := exists(ctx, q, "SELECT 1 FROM folders WHERE ifnull(parent_id, 0) = ? AND name_key = ? AND id != ?",
		parent, key, id)
	if err == nil && taken {
		err = ErrNameTaken
	}
	return err
}

// CreateFolder makes a folder in parent.
func (l *Library) CreateFolder(ctx context.Context, parent int64, name string) (Folder, error) {
	clean, key, err := folderName(name)
	if err != nil {
		return Folder{}, err
	}
	f := Folder{ParentID: parent, Name: clean}
	err = l.organize(ctx, OpFolders, func(tx *sql.Tx) error {
		if err := needFolder(ctx, tx, parent); err != nil {
			return err
		}
		if err := freeFolderName(ctx, tx, 0, parent, key); err != nil {
			return err
		}
		result, err := tx.ExecContext(ctx, "INSERT INTO folders (parent_id, name, name_key) VALUES (?, ?, ?)",
			parentID(parent), clean, key)
		if err != nil {
			return err
		}
		f.ID, err = result.LastInsertId()
		return err
	})
	if err != nil {
		return Folder{}, err
	}
	return f, nil
}

// RenameFolder gives a folder another name.
func (l *Library) RenameFolder(ctx context.Context, id int64, name string) (Folder, error) {
	clean, key, err := folderName(name)
	if err != nil {
		return Folder{}, err
	}
	var f Folder
	err = l.organize(ctx, OpFolders, func(tx *sql.Tx) error {
		if f, err = scanFolder(tx.QueryRowContext(ctx, selectFolders+" WHERE id = ?", id)); err != nil {
			return err
		}
		if err := freeFolderName(ctx, tx, id, f.ParentID, key); err != nil {
			return err
		}
		f.Name = clean
		_, err = tx.ExecContext(ctx, "UPDATE folders SET name = ?, name_key = ? WHERE id = ?", clean, key, id)
		return err
	})
	if err != nil {
		return Folder{}, err
	}
	return f, nil
}

// MoveFolder puts a folder, with all that is in it, into parent.
func (l *Library) MoveFolder(ctx context.Context, id, parent int64) (Folder, error) {
	var f Folder
	err := l.organize(ctx, OpFolders, func(tx *sql.Tx) (err error) {
		if f, err = scanFolder(tx.QueryRowContext(ctx, selectFolders+" WHERE id = ?", id)); err != nil {
			return err
		}
		if err := needFolder(ctx, tx, parent); err != nil {
			return err
		}
		// Is id the new parent or one of those above it?
		cycle, err := exists(ctx, tx, `WITH RECURSIVE above (id) AS (
				SELECT ?1 UNION SELECT f.parent_id FROM folders f JOIN above ON f.id = above.id)
			SELECT 1 FROM above WHERE id = ?2`, parent, id)
		if err != nil {
			return err
		}
		if cycle {
			return ErrFolderCycle
		}
		var key string
		if err := tx.QueryRowContext(ctx, "SELECT name_key FROM folders WHERE id = ?", id).Scan(&key); err != nil {
			return err
		}
		if err := freeFolderName(ctx, tx, id, parent, key); err != nil {
			return err
		}
		f.ParentID = parent
		_, err = tx.ExecContext(ctx, "UPDATE folders SET parent_id = ? WHERE id = ?", parentID(parent), id)
		return err
	})
	if err != nil {
		return Folder{}, err
	}
	return f, nil
}

// DeleteFolder removes a folder that has no folder and no artifact in use.
// Artifacts in Trash do not show in it and do not keep it: they are outside
// every folder afterwards.
func (l *Library) DeleteFolder(ctx context.Context, id int64) error {
	return l.organize(ctx, OpFolders, func(tx *sql.Tx) error {
		if id == 0 {
			return ErrNoFolder
		}
		if err := needFolder(ctx, tx, id); err != nil {
			return err
		}
		used, err := exists(ctx, tx, `SELECT 1 FROM folders WHERE parent_id = ?1
			UNION ALL SELECT 1 FROM artifacts WHERE folder_id = ?1 AND deleted_at = 0`, id)
		if err != nil {
			return err
		}
		if used {
			return ErrFolderNotEmpty
		}
		// The foreign key takes the artifacts in Trash out of it.
		_, err = tx.ExecContext(ctx, "DELETE FROM folders WHERE id = ?", id)
		return err
	})
}

// MoveArtifact puts an artifact in use into a folder, or with 0 outside every
// one.
func (l *Library) MoveArtifact(ctx context.Context, id string, folder int64) (Artifact, error) {
	return l.change(ctx, id, OpUpdate, func(tx *sql.Tx, a Artifact) error {
		if a.DeletedAt != 0 {
			return ErrInTrash
		}
		if err := needFolder(ctx, tx, folder); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, "UPDATE artifacts SET folder_id = ? WHERE id = ?", parentID(folder), id)
		return err
	})
}
