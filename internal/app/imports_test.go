package app

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"testing"

	"devtools/artifacts/internal/library"
	"devtools/artifacts/internal/migrate"
	"devtools/core/appcore"
	"devtools/core/store"
)

// oldApp is a data directory of ccviewer with one artifact and an origin key.
func oldApp(t *testing.T, key []byte) string {
	t.Helper()
	ctx := context.Background()
	dir := t.TempDir()
	db, err := store.Open(ctx, filepath.Join(dir, "ccviewer.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	for query, args := range map[string][]any{
		`INSERT INTO artifacts (id, title, description, kind, entry, source, origin_name, created_at, updated_at, deleted_at)
			VALUES ('old', 'Old page', '', 'html', 'index.html', 'file', 'old.html', 1000, 2000, 0)`: nil,
		"INSERT OR REPLACE INTO app_settings (name, value) VALUES ('artifact_origin_key', ?)": {key},
	} {
		if _, err := db.DB().ExecContext(ctx, query, args...); err != nil {
			t.Fatal(err)
		}
	}
	item := filepath.Join(dir, "artifacts", "items", "old")
	if err := os.MkdirAll(item, 0o700); err != nil {
		t.Fatal(err)
	}
	for _, file := range []string{filepath.Join(item, "index.html"), filepath.Join(dir, "ccviewer.lock")} {
		if err := os.WriteFile(file, []byte("<p>old</p>"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

// noConfigDir fails a test that looks for the real data of the old apps.
func noConfigDir(t *testing.T) func() (string, error) {
	return func() (string, error) {
		t.Error("asked for the system's data directory")
		return "", errors.New("not in tests")
	}
}

func env(vars map[string]string) func(string) string {
	return func(name string) string { return vars[name] }
}

func TestImportsBeforeStartup(t *testing.T) {
	ctx := context.Background()
	service := NewImports(&Holder{}, env(nil), noConfigDir(t))
	_, sources := service.Sources(ctx)
	_, run := service.Run(ctx)
	for i, err := range []error{sources, run} {
		if !errors.Is(err, ErrStarting) {
			t.Errorf("call %d: %v", i, err)
		}
	}
}

func TestImportsWithOwnDataDir(t *testing.T) {
	ctx := context.Background()
	holder, _ := testDeps(t)
	service := NewImports(holder, env(map[string]string{"ART_DATA_DIR": t.TempDir()}), noConfigDir(t))
	if sources, err := service.Sources(ctx); err != nil || sources == nil || len(sources) != 0 {
		t.Errorf("sources = %+v, %v", sources, err)
	}
	result, err := service.Run(ctx)
	if err != nil || result.Error != "" || result.Report.Sources == nil || result.Report.Items == nil ||
		len(result.Report.Sources)+len(result.Report.Items) != 0 {
		t.Errorf("run = %+v, %v", result, err)
	}
}

func TestImportsRun(t *testing.T) {
	ctx := context.Background()
	holder, d := testDeps(t)
	ws, _ := fakeWindows()
	// The hook runs on the goroutine of a run, and runs overlap.
	var mu sync.Mutex
	var ops []string
	ws.changed = func(c library.Change) {
		mu.Lock()
		defer mu.Unlock()
		ops = append(ops, c.Op)
	}
	d.Follow(ws)
	before := d.Key().Host("old")

	source := oldApp(t, bytes.Repeat([]byte{7}, 32))
	service := NewImports(holder, env(map[string]string{
		"ART_DATA_DIR":            t.TempDir(),
		"ART_IMPORT_CCVIEWER_DIR": source,
	}), noConfigDir(t))
	if sources, err := service.Sources(ctx); err != nil || len(sources) != 1 || sources[0] != (migrate.Source{Name: migrate.CCViewer, Dir: source}) {
		t.Fatalf("sources = %+v, %v", sources, err)
	}

	// While the old app runs, its name is in the error and nothing is imported.
	lock, err := appcore.LockFile(filepath.Join(source, "ccviewer.lock"))
	if err != nil {
		t.Fatal(err)
	}
	var inUse *migrate.InUseError
	if _, err := service.Run(ctx); !errors.As(err, &inUse) || err.Error() != "CC Viewer is running; quit it first" {
		t.Fatalf("while in use: %v", err)
	}
	if err := lock.Close(); err != nil {
		t.Fatal(err)
	}

	// Two runs at once: one imports, the other skips.
	statuses := make(chan string, 2)
	var wg sync.WaitGroup
	for range 2 {
		wg.Go(func() {
			result, err := service.Run(ctx)
			if err != nil || result.Error != "" || len(result.Report.Items) != 1 {
				t.Errorf("run = %+v, %v", result, err)
				statuses <- ""
				return
			}
			statuses <- result.Report.Items[0].Status
		})
	}
	wg.Wait()
	got := map[string]int{<-statuses: 1}
	got[<-statuses]++
	if got[migrate.Imported] != 1 || got[migrate.Skipped] != 1 {
		t.Errorf("statuses = %v", got)
	}
	if after := d.Key().Host("old"); after == before {
		t.Error("the origin key of the old app was not read")
	}
	mu.Lock()
	defer mu.Unlock()
	if len(ops) < 2 {
		t.Errorf("the windows were told of %v", ops)
	}
}
