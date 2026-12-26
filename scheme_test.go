package main

import (
	"context"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/egoist/mygo"

	"devtools/artifacts/internal/app"
	"devtools/artifacts/internal/library"
	"devtools/core/tsxvendor/tsxvendortest"
)

// The app handles one custom scheme, artifact (docs/plan/04-security.md R1):
// MyGo trusts a top-level page of any handled scheme.

// schemeRegistrations returns the calls in a Go source that register a scheme,
// as "method(first argument)".
func schemeRegistrations(t *testing.T, filename string, src any) []string {
	t.Helper()
	f, err := parser.ParseFile(token.NewFileSet(), filename, src, parser.SkipObjectResolution)
	if err != nil {
		t.Fatal(err)
	}
	var found []string
	ast.Inspect(f, func(n ast.Node) bool {
		sel, ok := n.(*ast.SelectorExpr)
		if !ok {
			return true
		}
		// mygo.Protocol.Handle and HandleFunc, however mygo is imported.
		protocol, ok := sel.X.(*ast.SelectorExpr)
		if ok && protocol.Sel.Name == "Protocol" && strings.HasPrefix(sel.Sel.Name, "Handle") {
			found = append(found, filename+": "+sel.Sel.Name)
		}
		return true
	})
	return found
}

func TestSchemeRegisteredOnce(t *testing.T) {
	var found []string
	err := filepath.WalkDir(".", func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if path != "." && (strings.HasPrefix(d.Name(), ".") || path == "build" || path == "frontend") {
				return filepath.SkipDir
			}
			return nil
		}
		if strings.HasSuffix(path, ".go") && !strings.HasSuffix(path, "_test.go") {
			found = append(found, schemeRegistrations(t, path, nil)...)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"main.go: Handle"}; !slices.Equal(found, want) {
		t.Errorf("scheme registrations = %v, want %v", found, want)
	}
}

// The check above must be able to fail.
func TestSchemeRegistrationDetected(t *testing.T) {
	src := `package p; import m "github.com/egoist/mygo"; func f() { m.Protocol.HandleFunc("x", nil) }`
	if got := schemeRegistrations(t, "x.go", src); len(got) != 1 {
		t.Errorf("found %v", got)
	}
}

func TestSchemeIsArtifact(t *testing.T) {
	if err := registerArtifactScheme(mygo.Protocol.Handle, &app.Holder{}, app.NewWindows(true)); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { mygo.Protocol.Unhandle("artifact") })
	if !mygo.Protocol.IsHandled("artifact") {
		t.Error("artifact is not handled")
	}
	for _, other := range []string{"app", "files", "thumbs", "artifacts"} {
		if mygo.Protocol.IsHandled(other) {
			t.Errorf("%s is handled", other)
		}
	}
}

// The registered scheme asks the windows whether they are locked: with none
// yet, an artifact with the network off is not served.
func TestSchemeAsksTheWindowsForTheLock(t *testing.T) {
	ctx := context.Background()
	lib, err := library.Open(ctx, filepath.Join(t.TempDir(), "data"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { lib.Close() })
	d, err := app.NewDeps(ctx, lib, tsxvendortest.Bundle())
	if err != nil {
		t.Fatal(err)
	}
	source := filepath.Join(t.TempDir(), "page.html")
	if err := os.WriteFile(source, []byte("<p>secret</p>"), 0o600); err != nil {
		t.Fatal(err)
	}
	a, _, err := lib.Create(ctx, library.New{Paths: []string{source}, Title: "Demo", Author: library.AuthorCLI})
	if err != nil {
		t.Fatal(err)
	}
	holder := &app.Holder{}
	holder.Publish(d)
	var handler http.Handler
	capture := func(_ string, h http.Handler) error { handler = h; return nil }
	if err := registerArtifactScheme(capture, holder, app.NewWindows(true)); err != nil {
		t.Fatal(err)
	}
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, httptest.NewRequest(http.MethodGet, app.ArtifactURL(runtime.GOOS, d.Key(), a.ID), nil))
	if w.Code != http.StatusServiceUnavailable || strings.Contains(w.Body.String(), "secret") {
		t.Errorf("unlocked: %d %q", w.Code, w.Body)
	}
}
