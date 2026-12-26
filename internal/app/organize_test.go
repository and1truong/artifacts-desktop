package app

import (
	"context"
	"errors"
	"slices"
	"testing"

	"devtools/artifacts/internal/library"
)

func TestOrganizeBeforeStartup(t *testing.T) {
	ctx := context.Background()
	o := NewOrganize(&Holder{})
	_, overview := o.Overview(ctx)
	_, create := o.CreateFolder(ctx, 0, "a")
	_, rename := o.RenameFolder(ctx, 1, "a")
	_, move := o.MoveFolder(ctx, 1, 0)
	_, artifact := o.MoveArtifact(ctx, "demo", 0)
	_, collection := o.CreateCollection(ctx, "a", "")
	_, update := o.UpdateCollection(ctx, 1, library.CollectionPatch{})
	for i, err := range []error{overview, create, rename, move, o.DeleteFolder(ctx, 1), artifact, collection, update,
		o.DeleteCollection(ctx, 1), o.AddToCollection(ctx, 1, "demo"), o.RemoveFromCollection(ctx, 1, "demo"),
		o.ReorderCollection(ctx, 1, nil)} {
		if !errors.Is(err, ErrStarting) {
			t.Errorf("call %d: %v", i, err)
		}
	}
}

func TestOrganizeService(t *testing.T) {
	ctx := context.Background()
	holder, d := testDeps(t)
	o := NewOrganize(holder)
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}

	empty, err := o.Overview(ctx)
	if err != nil || empty.Folders == nil || empty.Collections == nil {
		t.Fatalf("%+v, %v", empty, err)
	}

	a := create(t, d, library.AuthorUser, "page.html", "a")
	b := create(t, d, library.AuthorUser, "page.html", "b")
	c := create(t, d, library.AuthorUser, "page.html", "c")
	folder, err := o.CreateFolder(ctx, 0, "Work")
	must(err)
	if moved, err := o.MoveArtifact(ctx, a.ID, folder.ID); err != nil || moved.FolderID != folder.ID {
		t.Fatalf("%+v, %v", moved, err)
	}
	if err := o.DeleteFolder(ctx, folder.ID); !errors.Is(err, library.ErrFolderNotEmpty) {
		t.Errorf("delete of a used folder: %v", err)
	}

	series, err := o.CreateCollection(ctx, "Weekly", "News")
	must(err)
	other, err := o.CreateCollection(ctx, "Archive", "")
	must(err)
	for _, id := range []string{a.ID, b.ID, c.ID} {
		must(o.AddToCollection(ctx, series.ID, id))
	}
	// Many collections hold one artifact.
	must(o.AddToCollection(ctx, other.ID, a.ID))
	must(o.ReorderCollection(ctx, series.ID, []string{c.ID, b.ID, a.ID}))

	members := func() []string {
		t.Helper()
		got, err := o.Overview(ctx)
		must(err)
		if len(got.Folders) != 1 || len(got.Collections) != 2 || got.Collections[1].Description != "News" {
			t.Fatalf("%+v", got)
		}
		return got.Collections[1].ArtifactIDs
	}
	// One in Trash does not show, and is back at its place.
	_, err = d.Library.Trash(ctx, b.ID)
	must(err)
	if got := members(); !slices.Equal(got, []string{c.ID, a.ID}) {
		t.Errorf("with one trashed: %v", got)
	}
	_, err = d.Library.Untrash(ctx, b.ID)
	must(err)
	if got := members(); !slices.Equal(got, []string{c.ID, b.ID, a.ID}) {
		t.Errorf("restored: %v", got)
	}
}
