package main

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// Every window is made by Windows.newWindow, which locks its web view
// (docs/artifacts/00-overview.md §6). The check is static, as that of
// nolisten_test.go.

// newWindowUses returns where a Go source names mygo.NewWindow, as
// "file: function".
func newWindowUses(t *testing.T, filename string, src any) []string {
	t.Helper()
	f, err := parser.ParseFile(token.NewFileSet(), filename, src, parser.SkipObjectResolution)
	if err != nil {
		t.Fatal(err)
	}
	var uses []string
	mygoName := ""
	for _, spec := range f.Imports {
		if path, err := strconv.Unquote(spec.Path.Value); err != nil || path != "github.com/egoist/mygo" {
			continue
		}
		mygoName = "mygo"
		if spec.Name != nil {
			mygoName = spec.Name.Name
		}
		if mygoName == "." {
			uses = append(uses, filename+": dot import of mygo")
		}
	}
	for _, decl := range f.Decls {
		in := "a declaration"
		if fn, ok := decl.(*ast.FuncDecl); ok {
			in = fn.Name.Name
		}
		ast.Inspect(decl, func(n ast.Node) bool {
			sel, ok := n.(*ast.SelectorExpr)
			if !ok {
				return true
			}
			if x, ok := sel.X.(*ast.Ident); ok && mygoName != "" && x.Name == mygoName && sel.Sel.Name == "NewWindow" {
				uses = append(uses, filename+": "+in)
			}
			return true
		})
	}
	return uses
}

func TestNewWindowOnlyWhereItIsLocked(t *testing.T) {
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
			found = append(found, newWindowUses(t, filepath.ToSlash(path), nil)...)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"internal/app/weblock.go: newWindow"}; !slices.Equal(found, want) {
		t.Errorf("mygo.NewWindow is used in %v, want %v", found, want)
	}
}

// The check above must be able to fail.
func TestNewWindowDetected(t *testing.T) {
	for _, src := range []string{
		`package p; import "github.com/egoist/mygo"; func f() { mygo.NewWindow(mygo.WindowOptions{}) }`,
		`package p; import m "github.com/egoist/mygo"; var make = m.NewWindow`,
		`package p; import . "github.com/egoist/mygo"`,
	} {
		if len(newWindowUses(t, "x.go", src)) != 1 {
			t.Errorf("not detected: %s", src)
		}
	}
}
