package app

import (
	"context"
	"errors"

	"devtools/artifacts/internal/library"
)

// Organize gives the pages the folders and the collections, and changes them.
// The rules are those of the library.
type Organize struct {
	deps *Holder
}

// NewOrganize returns the service.
func NewOrganize(deps *Holder) *Organize { return &Organize{deps: deps} }

// CollectionView is a collection and the artifacts in use in it, in its order.
type CollectionView struct {
	ID          int64    `json:"id"`
	Name        string   `json:"name"`
	Description string   `json:"description"`
	ArtifactIDs []string `json:"artifactIds"`
}

// Overview is every folder and every collection, each by name.
type Overview struct {
	Folders     []library.Folder `json:"folders"`
	Collections []CollectionView `json:"collections"`
}

// Overview returns the folders and the collections. Which folder an artifact is
// in is in the artifact.
func (o *Organize) Overview(ctx context.Context) (Overview, error) {
	var none Overview
	d, err := o.deps.Get()
	if err != nil {
		return none, err
	}
	folders, err := d.Library.Folders(ctx)
	if err != nil {
		return none, err
	}
	collections, err := d.Library.Collections(ctx)
	if err != nil {
		return none, err
	}
	result := Overview{Folders: folders, Collections: []CollectionView{}}
	for _, c := range collections {
		members, err := d.Library.CollectionArtifacts(ctx, c.ID)
		if errors.Is(err, library.ErrNoCollection) {
			continue // deleted just now
		}
		if err != nil {
			return none, err
		}
		view := CollectionView{ID: c.ID, Name: c.Name, Description: c.Description, ArtifactIDs: []string{}}
		for _, a := range members {
			view.ArtifactIDs = append(view.ArtifactIDs, a.ID)
		}
		result.Collections = append(result.Collections, view)
	}
	return result, nil
}

// CreateFolder makes a folder in parent, 0 for the top.
func (o *Organize) CreateFolder(ctx context.Context, parent int64, name string) (library.Folder, error) {
	d, err := o.deps.Get()
	if err != nil {
		return library.Folder{}, err
	}
	return d.Library.CreateFolder(ctx, parent, name)
}

// RenameFolder gives a folder another name.
func (o *Organize) RenameFolder(ctx context.Context, id int64, name string) (library.Folder, error) {
	d, err := o.deps.Get()
	if err != nil {
		return library.Folder{}, err
	}
	return d.Library.RenameFolder(ctx, id, name)
}

// MoveFolder puts a folder into parent, 0 for the top.
func (o *Organize) MoveFolder(ctx context.Context, id, parent int64) (library.Folder, error) {
	d, err := o.deps.Get()
	if err != nil {
		return library.Folder{}, err
	}
	return d.Library.MoveFolder(ctx, id, parent)
}

// DeleteFolder removes an empty folder.
func (o *Organize) DeleteFolder(ctx context.Context, id int64) error {
	d, err := o.deps.Get()
	if err != nil {
		return err
	}
	return d.Library.DeleteFolder(ctx, id)
}

// MoveArtifact puts an artifact into a folder, 0 for none, and returns it.
func (o *Organize) MoveArtifact(ctx context.Context, id string, folder int64) (library.Artifact, error) {
	d, err := o.deps.Get()
	if err != nil {
		return library.Artifact{}, err
	}
	return d.Library.MoveArtifact(ctx, id, folder)
}

// CreateCollection makes an empty collection.
func (o *Organize) CreateCollection(ctx context.Context, name, description string) (library.Collection, error) {
	d, err := o.deps.Get()
	if err != nil {
		return library.Collection{}, err
	}
	return d.Library.CreateCollection(ctx, name, description)
}

// UpdateCollection changes the name and the description of a collection.
func (o *Organize) UpdateCollection(ctx context.Context, id int64, patch library.CollectionPatch) (library.Collection, error) {
	d, err := o.deps.Get()
	if err != nil {
		return library.Collection{}, err
	}
	return d.Library.UpdateCollection(ctx, id, patch)
}

// DeleteCollection removes a collection. Its artifacts stay.
func (o *Organize) DeleteCollection(ctx context.Context, id int64) error {
	d, err := o.deps.Get()
	if err != nil {
		return err
	}
	return d.Library.DeleteCollection(ctx, id)
}

// AddToCollection puts an artifact at the end of a collection.
func (o *Organize) AddToCollection(ctx context.Context, collection int64, id string) error {
	d, err := o.deps.Get()
	if err != nil {
		return err
	}
	return d.Library.AddToCollection(ctx, collection, id)
}

// RemoveFromCollection takes an artifact out of a collection.
func (o *Organize) RemoveFromCollection(ctx context.Context, collection int64, id string) error {
	d, err := o.deps.Get()
	if err != nil {
		return err
	}
	return d.Library.RemoveFromCollection(ctx, collection, id)
}

// ReorderCollection puts the artifacts in use of a collection in the order of
// ids, which lists each of them once.
func (o *Organize) ReorderCollection(ctx context.Context, collection int64, ids []string) error {
	d, err := o.deps.Get()
	if err != nil {
		return err
	}
	return d.Library.ReorderCollection(ctx, collection, ids)
}
