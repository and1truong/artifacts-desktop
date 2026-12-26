package library

// A collection is an ordered list of artifacts; an artifact may be in many. One
// in Trash stays in its collections, at its place, and does not show.

import (
	"context"
	"database/sql"
	"errors"
	"slices"

	"devtools/core/artifactfs"
	"devtools/core/artifacts"
)

// ErrBadOrder is an order that is not one of the artifacts of the collection.
var ErrBadOrder = errors.New("the order must list every artifact of the collection once")

// Collection is one collection.
type Collection struct {
	ID          int64  `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description"`
}

// CollectionPatch changes a collection. A nil field stays as it is.
type CollectionPatch struct {
	Name        *string `json:"name,omitempty"`
	Description *string `json:"description,omitempty"`
}

const selectCollections = "SELECT id, name, description FROM collections"

func scanCollection(row interface{ Scan(...any) error }) (Collection, error) {
	var c Collection
	err := row.Scan(&c.ID, &c.Name, &c.Description)
	if errors.Is(err, sql.ErrNoRows) {
		err = ErrNoCollection
	}
	return c, err
}

func findCollection(ctx context.Context, q querier, id int64) (Collection, error) {
	return scanCollection(q.QueryRowContext(ctx, selectCollections+" WHERE id = ?", id))
}

// Collections returns every collection, by name.
func (l *Library) Collections(ctx context.Context) ([]Collection, error) {
	rows, err := l.db.QueryContext(ctx, selectCollections+" ORDER BY name_key")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	list := []Collection{}
	for rows.Next() {
		c, err := scanCollection(rows)
		if err != nil {
			return nil, err
		}
		list = append(list, c)
	}
	return list, rows.Err()
}

// Collection returns the collection with the id.
func (l *Library) Collection(ctx context.Context, id int64) (Collection, error) {
	return findCollection(ctx, l.db, id)
}

// CollectionByName returns the collection of that name.
func (l *Library) CollectionByName(ctx context.Context, name string) (Collection, error) {
	_, key, err := cleanName(name)
	if err != nil {
		return Collection{}, err
	}
	return scanCollection(l.db.QueryRowContext(ctx, selectCollections+" WHERE name_key = ?", key))
}

// freeCollectionName reports ErrNameTaken if another collection than id has
// the key.
func freeCollectionName(ctx context.Context, q querier, id int64, key string) error {
	taken, err := exists(ctx, q, "SELECT 1 FROM collections WHERE name_key = ? AND id != ?", key, id)
	if err == nil && taken {
		err = ErrNameTaken
	}
	return err
}

// CreateCollection makes an empty collection.
func (l *Library) CreateCollection(ctx context.Context, name, description string) (Collection, error) {
	clean, key, err := cleanName(name)
	if err != nil {
		return Collection{}, err
	}
	if description, err = artifacts.CleanDescription(description); err != nil {
		return Collection{}, err
	}
	c := Collection{Name: clean, Description: description}
	err = l.organize(ctx, OpCollections, func(tx *sql.Tx) error {
		if err := freeCollectionName(ctx, tx, 0, key); err != nil {
			return err
		}
		result, err := tx.ExecContext(ctx, "INSERT INTO collections (name, name_key, description) VALUES (?, ?, ?)",
			clean, key, description)
		if err != nil {
			return err
		}
		c.ID, err = result.LastInsertId()
		return err
	})
	if err != nil {
		return Collection{}, err
	}
	return c, nil
}

// UpdateCollection changes the name and the description of a collection.
func (l *Library) UpdateCollection(ctx context.Context, id int64, patch CollectionPatch) (Collection, error) {
	var name, key, description string
	var err error
	if patch.Name != nil {
		if name, key, err = cleanName(*patch.Name); err != nil {
			return Collection{}, err
		}
	}
	if patch.Description != nil {
		if description, err = artifacts.CleanDescription(*patch.Description); err != nil {
			return Collection{}, err
		}
	}
	var c Collection
	err = l.organize(ctx, OpCollections, func(tx *sql.Tx) error {
		if c, err = findCollection(ctx, tx, id); err != nil {
			return err
		}
		if patch.Name != nil {
			if err := freeCollectionName(ctx, tx, id, key); err != nil {
				return err
			}
			c.Name = name
			if _, err := tx.ExecContext(ctx, "UPDATE collections SET name = ?, name_key = ? WHERE id = ?", name, key, id); err != nil {
				return err
			}
		}
		if patch.Description == nil {
			return nil
		}
		c.Description = description
		_, err := tx.ExecContext(ctx, "UPDATE collections SET description = ? WHERE id = ?", description, id)
		return err
	})
	if err != nil {
		return Collection{}, err
	}
	return c, nil
}

// DeleteCollection removes a collection. Its artifacts stay in the library.
func (l *Library) DeleteCollection(ctx context.Context, id int64) error {
	return l.organize(ctx, OpCollections, func(tx *sql.Tx) error {
		if _, err := findCollection(ctx, tx, id); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, "DELETE FROM collections WHERE id = ?", id)
		return err
	})
}

// CollectionArtifacts returns the artifacts in use of a collection, in its
// order.
func (l *Library) CollectionArtifacts(ctx context.Context, id int64) ([]Artifact, error) {
	if _, err := findCollection(ctx, l.db, id); err != nil {
		return nil, err
	}
	order, _, err := members(ctx, l.db, id)
	if err != nil {
		return nil, err
	}
	list, err := selectArtifacts(ctx, l.db,
		"a.deleted_at = 0 AND a.id IN (SELECT artifact_id FROM collection_items WHERE collection_id = ?)", "a.id", id)
	if err != nil {
		return nil, err
	}
	slices.SortFunc(list, func(a, b Artifact) int { return slices.Index(order, a.ID) - slices.Index(order, b.ID) })
	return list, nil
}

// members returns the ids of a collection in order, and those of them that are
// in Trash.
func members(ctx context.Context, q querier, collection int64) (ids []string, trashed map[string]bool, err error) {
	rows, err := q.QueryContext(ctx, `SELECT c.artifact_id, a.deleted_at != 0 FROM collection_items c
		JOIN artifacts a ON a.id = c.artifact_id
		WHERE c.collection_id = ? ORDER BY c.position, c.artifact_id`, collection)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	trashed = map[string]bool{}
	for rows.Next() {
		var id string
		var deleted bool
		if err := rows.Scan(&id, &deleted); err != nil {
			return nil, nil, err
		}
		ids = append(ids, id)
		if deleted {
			trashed[id] = true
		}
	}
	return ids, trashed, rows.Err()
}

// AddToCollection puts an artifact in use at the end of a collection. One that
// is in it already keeps its place.
func (l *Library) AddToCollection(ctx context.Context, collection int64, id string) error {
	if !artifactfs.ValidID(id) {
		return ErrBadID
	}
	return l.organize(ctx, OpCollections, func(tx *sql.Tx) error {
		a, err := find(ctx, tx, id)
		if err != nil {
			return err
		}
		if a.DeletedAt != 0 {
			return ErrInTrash
		}
		return addToCollection(ctx, tx, collection, id)
	})
}

// RemoveFromCollection takes an artifact out of a collection, if it is in it.
func (l *Library) RemoveFromCollection(ctx context.Context, collection int64, id string) error {
	if !artifactfs.ValidID(id) {
		return ErrBadID
	}
	return l.organize(ctx, OpCollections, func(tx *sql.Tx) error {
		if _, err := findCollection(ctx, tx, collection); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, "DELETE FROM collection_items WHERE collection_id = ? AND artifact_id = ?", collection, id)
		return err
	})
}

// ReorderCollection puts the artifacts in use of a collection in the order of
// ids, which lists each of them once. Those in Trash keep their places.
func (l *Library) ReorderCollection(ctx context.Context, collection int64, ids []string) error {
	return l.organize(ctx, OpCollections, func(tx *sql.Tx) error {
		if _, err := findCollection(ctx, tx, collection); err != nil {
			return err
		}
		all, trashed, err := members(ctx, tx, collection)
		if err != nil {
			return err
		}
		shown := slices.DeleteFunc(slices.Clone(all), func(id string) bool { return trashed[id] })
		asked := slices.Clone(ids)
		slices.Sort(shown)
		slices.Sort(asked)
		if !slices.Equal(shown, asked) {
			return ErrBadOrder
		}
		next := 0
		for position, id := range all {
			if !trashed[id] {
				id = ids[next]
				next++
			}
			if _, err := tx.ExecContext(ctx, "UPDATE collection_items SET position = ? WHERE collection_id = ? AND artifact_id = ?",
				position, collection, id); err != nil {
				return err
			}
		}
		return nil
	})
}
