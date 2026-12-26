package agent

// The answer of claude: blocks of "=== file: <path> ===" closed by
// "=== end ===". It is untrusted, and the parser refuses whatever it does not
// understand whole, so that a bad answer publishes nothing.

import (
	"errors"
	"fmt"
	"io/fs"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"unicode"

	"golang.org/x/text/unicode/norm"

	"devtools/core/redact"
)

// ErrBadAnswer starts the error that says what is wrong with an answer.
var ErrBadAnswer = errors.New("Claude's answer cannot be used")

const (
	headerStart = "=== file: "
	headerEnd   = " ==="
	endMarker   = "=== end ==="

	// The limits of the import rules of core/artifacts.
	maxPathBytes    = 240
	maxPathSegments = 16
)

var entryNames = []string{"index.html", "index.md", "index.tsx", "index.jsx"}

// File is one file of an answer. Path is relative, with "/".
type File struct {
	Path string
	Data []byte
}

// marker reports what a line is: the header of a file, the end, or content.
func marker(line string) (file string, header, end bool) {
	line = strings.TrimRight(line, " \t\r\n")
	if line == endMarker {
		return "", false, true
	}
	if rest, ok := strings.CutPrefix(line, headerStart); ok {
		if file, ok = strings.CutSuffix(rest, headerEnd); ok {
			return file, true, false
		}
	}
	return "", false, false
}

func badAnswer(format string, args ...any) error {
	return fmt.Errorf("%w: "+format, append([]any{ErrBadAnswer}, args...)...)
}

// shown is a path of the answer as an error shows it.
func shown(p string) string {
	p = redact.String(p)
	if r := []rune(p); len(r) > 120 {
		p = string(r[:120])
	}
	return fmt.Sprintf("%q", p)
}

// safePath reports a path that may become a file of an artifact and fit in a
// header line. Hidden names and what the import drops are refused too: the
// answer would otherwise lose files without a word.
func safePath(p string) bool {
	if p == "." || len(p) > maxPathBytes || !fs.ValidPath(p) || !filepath.IsLocal(filepath.FromSlash(p)) ||
		strings.Contains(p, `\`) || strings.TrimSpace(p) != p || strings.ContainsFunc(p, unicode.IsControl) ||
		len(p) >= 2 && p[1] == ':' {
		return false
	}
	segments := strings.Split(p, "/")
	if len(segments) > maxPathSegments {
		return false
	}
	return !slices.ContainsFunc(segments, func(s string) bool {
		s = strings.ToLower(s)
		return strings.HasPrefix(s, ".") && s != ".well-known" || s == "node_modules" || s == "__macosx"
	})
}

// taken are the paths in use. Two that differ only in case or in how their
// accents are written can be one file, and no file may also be a folder.
type taken struct{ files, dirs map[string]bool }

func newTaken() taken { return taken{map[string]bool{}, map[string]bool{}} }

// add reports whether p was still free.
func (t taken) add(p string) bool {
	key := norm.NFC.String(strings.ToLower(norm.NFC.String(p)))
	if t.files[key] || t.dirs[key] {
		return false
	}
	for dir := path.Dir(key); dir != "."; dir = path.Dir(dir) {
		if t.files[dir] {
			return false
		}
		t.dirs[dir] = true
	}
	t.files[key] = true
	return true
}

// parse reads an answer. kept are the files that stay from the version before,
// which the answer must not name.
func parse(text string, kept []string) ([]File, error) {
	used := newTaken()
	for _, p := range kept {
		used.add(p)
	}
	var files []File
	var body strings.Builder
	open, ended := false, false
	flush := func() {
		if open {
			files[len(files)-1].Data = []byte(body.String())
			body.Reset()
		}
	}
	for line := range strings.Lines(text) {
		name, header, end := marker(line)
		switch {
		case ended || !open && !header:
			if strings.TrimSpace(line) != "" {
				return nil, badAnswer("there is text outside the file blocks")
			}
		case header:
			flush()
			if !safePath(name) {
				return nil, badAnswer("unsafe path %s", shown(name))
			}
			if !used.add(name) {
				return nil, badAnswer("duplicate path %s", shown(name))
			}
			files, open = append(files, File{Path: name}), true
		case end:
			flush()
			open, ended = false, true
		default:
			body.WriteString(line)
		}
	}
	switch {
	case len(files) == 0:
		return nil, badAnswer("it has no file")
	case !ended:
		return nil, badAnswer("the end marker is missing, so it may be cut off")
	case !slices.ContainsFunc(files, func(f File) bool { return slices.Contains(entryNames, strings.ToLower(f.Path)) }):
		return nil, badAnswer("it has no %s at the root", strings.Join(entryNames, ", "))
	}
	return files, nil
}
