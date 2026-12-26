package library

import (
	"context"
	"errors"
	"log"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"devtools/core/artifactfs"
)

// cleanUp clears what a crash left behind. It removes everything in staging/,
// which only ever holds copies not published yet. The version folders in items/
// without a row, and the folders of artifacts without one, it moves to orphans/:
// a missing row does not prove that they are leftovers, as the database may have
// been lost or replaced by an older one. What has a name this package does not
// give is left alone.
func (l *Library) cleanUp(ctx context.Context) error {
	var errs []error
	staged, err := os.ReadDir(l.stagingDir())
	errs = append(errs, err)
	for _, e := range staged {
		errs = append(errs, os.RemoveAll(filepath.Join(l.stagingDir(), e.Name())))
	}

	rows, err := l.db.QueryContext(ctx, "SELECT artifact_id, n FROM versions")
	if err != nil {
		return errors.Join(append(errs, err)...)
	}
	defer rows.Close()
	known := map[string]map[int]bool{}
	for rows.Next() {
		var id string
		var n int
		if err := rows.Scan(&id, &n); err != nil {
			return errors.Join(append(errs, err)...)
		}
		if known[id] == nil {
			known[id] = map[int]bool{}
		}
		known[id][n] = true
	}
	// A partial list must not decide what to remove.
	if err := rows.Err(); err != nil {
		return errors.Join(append(errs, err)...)
	}

	items, err := os.ReadDir(l.ItemsDir())
	errs = append(errs, err)
	var batch string
	for _, item := range items {
		id := item.Name()
		if !item.IsDir() || !artifactfs.ValidID(id) {
			continue
		}
		if known[id] == nil {
			errs = append(errs, l.setAside(&batch, id))
			continue
		}
		versions, err := os.ReadDir(filepath.Join(l.ItemsDir(), id))
		errs = append(errs, err)
		for _, v := range versions {
			digits, ok := strings.CutPrefix(v.Name(), "v")
			n, err := strconv.Atoi(digits)
			if ok && err == nil && v.Name() == versionName(n) && !known[id][n] {
				errs = append(errs, l.setAside(&batch, filepath.Join(id, v.Name())))
			}
		}
	}
	return errors.Join(errs...)
}

// orphansDir holds what was found in items/ without a row. The app never
// removes anything from it.
func (l *Library) orphansDir() string { return filepath.Join(l.dir, "orphans") }

// setAside moves items/<rel> to the same path under a folder of orphans/, so
// that it can be moved back. That folder is made on first use and kept in
// *batch for the next call.
func (l *Library) setAside(batch *string, rel string) error {
	if *batch == "" {
		if err := os.MkdirAll(l.orphansDir(), 0o700); err != nil {
			return err
		}
		dir, err := os.MkdirTemp(l.orphansDir(), l.now().UTC().Format("20060102T150405Z-"))
		if err != nil {
			return err
		}
		*batch = dir
	}
	from, to := filepath.Join(l.ItemsDir(), rel), filepath.Join(*batch, rel)
	if err := os.MkdirAll(filepath.Dir(to), 0o700); err != nil {
		return err
	}
	if err := os.Rename(from, to); err != nil {
		return err
	}
	log.Printf("library: %s has no record; moved to %s", from, to)
	return nil
}
