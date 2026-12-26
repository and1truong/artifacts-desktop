package library

import (
	"slices"
	"testing"
)

func folder(t *testing.T, l *Library, parent int64, name string) Folder {
	t.Helper()
	f, err := l.CreateFolder(ctx, parent, name)
	if err != nil {
		t.Fatal(err)
	}
	return f
}

func TestFolders(t *testing.T) {
	l := newLibrary(t)
	var changes []Change
	l.SetChangeHook(func(c Change) { changes = append(changes, c) })

	// NFC, and the same name typed decomposed and in other case.
	work := folder(t, l, 0, " Công việc ")
	if work.Name != "Công việc" || work.ParentID != 0 {
		t.Errorf("folder = %+v", work)
	}
	_, err := l.CreateFolder(ctx, 0, "CO\u0302NG VIỆC")
	wantErr(t, err, ErrNameTaken)
	if got, err := l.FolderByName(ctx, 0, "co\u0302ng việc"); err != nil || got != work {
		t.Errorf("by name = %+v, %v", got, err)
	}
	for _, bad := range []string{"", "  ", "a/b", "a\nb"} {
		_, err := l.CreateFolder(ctx, 0, bad)
		wantErr(t, err, ErrBadName)
	}
	_, err = l.CreateFolder(ctx, 99, "x")
	wantErr(t, err, ErrNoFolder)

	// Names are unique per parent only.
	sub := folder(t, l, work.ID, "Sub")
	deep := folder(t, l, sub.ID, "Deep")
	top := folder(t, l, 0, "sub")

	_, err = l.RenameFolder(ctx, top.ID, "công việc")
	wantErr(t, err, ErrNameTaken)
	if got, err := l.RenameFolder(ctx, top.ID, "SUB"); err != nil || got.Name != "SUB" {
		t.Errorf("rename to other case = %+v, %v", got, err)
	}
	_, err = l.RenameFolder(ctx, 99, "x")
	wantErr(t, err, ErrNoFolder)

	for _, target := range []int64{work.ID, sub.ID, deep.ID} {
		_, err = l.MoveFolder(ctx, work.ID, target)
		wantErr(t, err, ErrFolderCycle)
	}
	_, err = l.MoveFolder(ctx, sub.ID, 0)
	wantErr(t, err, ErrNameTaken)
	_, err = l.MoveFolder(ctx, sub.ID, 99)
	wantErr(t, err, ErrNoFolder)
	_, err = l.MoveFolder(ctx, 99, 0)
	wantErr(t, err, ErrNoFolder)
	if got, err := l.MoveFolder(ctx, deep.ID, 0); err != nil || got.ParentID != 0 {
		t.Errorf("move up = %+v, %v", got, err)
	}
	if got, err := l.MoveFolder(ctx, deep.ID, top.ID); err != nil || got.ParentID != top.ID {
		t.Errorf("move = %+v, %v", got, err)
	}
	list, err := l.Folders(ctx)
	names := []string{}
	for _, f := range list {
		names = append(names, f.Name)
	}
	if err != nil || !slices.Equal(names, []string{"Công việc", "Deep", "Sub", "SUB"}) {
		t.Errorf("folders = %v, %v", names, err)
	}

	changes = nil
	a := create(t, l, New{FolderID: sub.ID})
	if b, err := l.MoveArtifact(ctx, a.ID, work.ID); err != nil || b.FolderID != work.ID {
		t.Errorf("move artifact = %+v, %v", b, err)
	}
	_, err = l.MoveArtifact(ctx, a.ID, 99)
	wantErr(t, err, ErrNoFolder)
	wantErr(t, l.DeleteFolder(ctx, work.ID), ErrFolderNotEmpty) // a folder and an artifact
	if err := l.DeleteFolder(ctx, sub.ID); err != nil {
		t.Fatal(err)
	}
	wantErr(t, l.DeleteFolder(ctx, work.ID), ErrFolderNotEmpty) // an artifact
	if b, err := l.MoveArtifact(ctx, a.ID, 0); err != nil || b.FolderID != 0 {
		t.Errorf("move out = %+v, %v", b, err)
	}
	if _, err := l.MoveArtifact(ctx, a.ID, work.ID); err != nil {
		t.Fatal(err)
	}
	// One in Trash does not keep the folder.
	if _, err := l.Trash(ctx, a.ID); err != nil {
		t.Fatal(err)
	}
	_, err = l.MoveArtifact(ctx, a.ID, 0)
	wantErr(t, err, ErrInTrash)
	if err := l.DeleteFolder(ctx, work.ID); err != nil {
		t.Fatal(err)
	}
	if b, err := l.Untrash(ctx, a.ID); err != nil || b.FolderID != 0 {
		t.Errorf("untrash = %+v, %v", b, err)
	}
	wantErr(t, l.DeleteFolder(ctx, work.ID), ErrNoFolder)
	wantErr(t, l.DeleteFolder(ctx, 0), ErrNoFolder)
	want := []Change{{a.ID, OpCreate}, {a.ID, OpUpdate}, {"", OpFolders}, {a.ID, OpUpdate}, {a.ID, OpUpdate},
		{a.ID, OpTrash}, {"", OpFolders}, {a.ID, OpUntrash}}
	if !slices.Equal(changes, want) {
		t.Errorf("changes = %v", changes)
	}
}

func wantMembers(t *testing.T, l *Library, collection int64, want ...string) {
	t.Helper()
	list, err := l.CollectionArtifacts(ctx, collection)
	got := []string{}
	for _, a := range list {
		got = append(got, a.ID)
	}
	if err != nil || !slices.Equal(got, want) {
		t.Errorf("collection = %v, %v, want %v", got, err, want)
	}
}

func TestCollections(t *testing.T) {
	l := newLibrary(t)
	c, err := l.CreateCollection(ctx, " Lộ trình/2027 ", " d ")
	if err != nil || c.Name != "Lộ trình/2027" || c.Description != "d" {
		t.Fatalf("create = %+v, %v", c, err)
	}
	_, err = l.CreateCollection(ctx, "LỘ TRÌNH/2027", "")
	wantErr(t, err, ErrNameTaken)
	_, err = l.CreateCollection(ctx, " ", "")
	wantErr(t, err, ErrBadName)
	if got, err := l.CollectionByName(ctx, "lộ trình/2027"); err != nil || got != c {
		t.Errorf("by name = %+v, %v", got, err)
	}
	other, err := l.CreateCollection(ctx, "Another", "")
	if err != nil {
		t.Fatal(err)
	}
	name, description := "another", "new"
	_, err = l.UpdateCollection(ctx, c.ID, CollectionPatch{Name: &name})
	wantErr(t, err, ErrNameTaken)
	name = "Roadmap"
	if c, err = l.UpdateCollection(ctx, c.ID, CollectionPatch{Name: &name, Description: &description}); err != nil || c.Name != name || c.Description != description {
		t.Errorf("update = %+v, %v", c, err)
	}
	// The key follows the name.
	_, err = l.CollectionByName(ctx, "lộ trình/2027")
	wantErr(t, err, ErrNoCollection)
	if got, err := l.CollectionByName(ctx, "ROADMAP"); err != nil || got != c {
		t.Errorf("by name = %+v, %v", got, err)
	}
	if list, err := l.Collections(ctx); err != nil || !slices.Equal(list, []Collection{other, c}) {
		t.Errorf("collections = %+v, %v", list, err)
	}

	a := create(t, l, New{Title: "a"}).ID
	b := create(t, l, New{Title: "b"}).ID
	d := create(t, l, New{Title: "d"}).ID
	for _, id := range []string{d, a, b, d} { // d again keeps its place
		if err := l.AddToCollection(ctx, c.ID, id); err != nil {
			t.Fatal(err)
		}
	}
	if err := l.AddToCollection(ctx, other.ID, a); err != nil {
		t.Fatal(err)
	}
	wantMembers(t, l, c.ID, d, a, b)
	wantErr(t, l.AddToCollection(ctx, 99, a), ErrNoCollection)
	wantErr(t, l.AddToCollection(ctx, c.ID, "nothing"), ErrNotFound)

	if err := l.ReorderCollection(ctx, c.ID, []string{a, b, d}); err != nil {
		t.Fatal(err)
	}
	wantMembers(t, l, c.ID, a, b, d)
	for _, bad := range [][]string{{a, b}, {a, b, d, d}, {a, b, b}, {a, b, "nothing"}} {
		wantErr(t, l.ReorderCollection(ctx, c.ID, bad), ErrBadOrder)
	}
	wantErr(t, l.ReorderCollection(ctx, 99, nil), ErrNoCollection)

	// One in Trash does not show, and comes back at its place.
	if _, err := l.Trash(ctx, b); err != nil {
		t.Fatal(err)
	}
	wantMembers(t, l, c.ID, a, d)
	wantErr(t, l.AddToCollection(ctx, other.ID, b), ErrInTrash)
	wantErr(t, l.ReorderCollection(ctx, c.ID, []string{d, b, a}), ErrBadOrder)
	if err := l.ReorderCollection(ctx, c.ID, []string{d, a}); err != nil {
		t.Fatal(err)
	}
	if _, err := l.Untrash(ctx, b); err != nil {
		t.Fatal(err)
	}
	wantMembers(t, l, c.ID, d, b, a)

	if err := l.RemoveFromCollection(ctx, c.ID, b); err != nil {
		t.Fatal(err)
	}
	wantMembers(t, l, c.ID, d, a)
	if err := l.RemoveFromCollection(ctx, c.ID, b); err != nil {
		t.Errorf("removing again: %v", err)
	}
	wantErr(t, l.RemoveFromCollection(ctx, 99, a), ErrNoCollection)
	// Added after a gap, it still goes to the end.
	if err := l.AddToCollection(ctx, c.ID, b); err != nil {
		t.Fatal(err)
	}
	wantMembers(t, l, c.ID, d, a, b)

	if err := l.DeleteCollection(ctx, c.ID); err != nil {
		t.Fatal(err)
	}
	wantErr(t, l.DeleteCollection(ctx, c.ID), ErrNoCollection)
	_, err = l.CollectionArtifacts(ctx, c.ID)
	wantErr(t, err, ErrNoCollection)
	wantMembers(t, l, other.ID, a)
	if count(t, l, "artifacts") != 3 || count(t, l, "collection_items") != 1 {
		t.Error("deleting a collection changed more than it")
	}
}
