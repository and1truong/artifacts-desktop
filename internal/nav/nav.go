// Package nav reads nav.json, the optional navigation tree of an artifact
// (docs/artifacts/00-overview.md §10). The file is artifact content and so
// untrusted: a tree is returned whole and checked, or not at all.
package nav

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"devtools/core/appcore"
)

// FileName is the tree, at the root of a version's files.
const FileName = "nav.json"

// The limits of nav.json. A top-level item is at depth 1.
const (
	MaxBytes = 256 << 10
	MaxItems = 500
	MaxDepth = 5
)

// ErrInvalid is wrapped by every error about the content of nav.json. Its text
// is the one note the viewer shows.
var ErrInvalid = errors.New("invalid nav.json")

// Item is one entry of the tree.
type Item struct {
	Title string `json:"title"`
	// Path is a file of the artifact: cleaned, relative, with "/", ending in "/"
	// for a folder, which stands for its index.html.
	Path string `json:"path"`
	// Fragment is as written, not escaped for a URL.
	Fragment string `json:"fragment,omitempty"`
	Children []Item `json:"children,omitempty"`
}

// Load reads the tree of the version stored in dir (library.VersionDir).
// Without a nav.json it returns nil and no error.
func Load(dir string) ([]Item, error) {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, err
	}
	defer root.Close()

	info, err := root.Stat(FileName)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	// Checked before opening: opening a pipe would block.
	if err != nil || !info.Mode().IsRegular() {
		return nil, invalid("not a regular file of the artifact")
	}
	f, err := root.Open(FileName)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, MaxBytes+1))
	if err != nil {
		return nil, err
	}
	if len(data) > MaxBytes {
		return nil, invalid("larger than %d KiB", MaxBytes>>10)
	}
	return parse(data, dir)
}

func parse(data []byte, dir string) ([]Item, error) {
	var doc struct {
		Version int    `json:"version"`
		Items   []Item `json:"items"`
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&doc); err != nil {
		return nil, invalid("%v", err)
	}
	if _, err := dec.Token(); err != io.EOF {
		return nil, invalid("text after the JSON value")
	}
	if doc.Version != 1 {
		return nil, invalid("version must be 1")
	}
	count := 0
	if err := check(doc.Items, dir, 1, &count); err != nil {
		return nil, err
	}
	return doc.Items, nil
}

// check validates items, all at depth, and cleans their paths in place.
func check(items []Item, dir string, depth int, count *int) error {
	if len(items) > 0 && depth > MaxDepth {
		return invalid("deeper than %d levels", MaxDepth)
	}
	for i := range items {
		item := &items[i]
		if *count++; *count > MaxItems {
			return invalid("more than %d items", MaxItems)
		}
		if strings.TrimSpace(item.Title) == "" {
			return invalid("item %d has no title", *count)
		}
		// ArtifactFile takes "" for the artifact's own page; a tree names its files.
		file, err := appcore.ArtifactFile(filepath.Dir(dir), filepath.Base(dir), item.Path)
		if err != nil || file == "" {
			return invalid("item %d: path %q is not a file of the artifact", *count, item.Path)
		}
		item.Path = file
		if err := check(item.Children, dir, depth+1, count); err != nil {
			return err
		}
	}
	return nil
}

func invalid(format string, args ...any) error {
	return fmt.Errorf("%w: "+format, append([]any{ErrInvalid}, args...)...)
}
