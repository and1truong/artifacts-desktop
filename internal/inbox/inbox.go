// Package inbox is how the artifacts command hands changes to the app, without
// a listener (docs/artifacts/00-overview.md §9). The command writes a request,
// with a copy of the files, into <data dir>/inbox/<id>.tmp and renames it to
// <id>.ready. The app applies it, writes <id>.result.json and removes the
// request. It imports no MyGo: the app watches the folder and calls Scan.
package inbox

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"devtools/core/artifactfs"
	"devtools/core/artifacts"
	"devtools/core/config"
)

// The operations of a request.
const (
	OpAdd    = "add"
	OpRevise = "revise"
)

// The status of a result.
const (
	StatusApplied = "applied"
	StatusRefused = "refused"
)

const (
	formatVersion = 1

	dirName     = "inbox"
	requestFile = "request.json"
	payloadDir  = "payload"

	tmpSuffix    = ".tmp"
	readySuffix  = ".ready"
	resultSuffix = ".result.json"

	maxRequestBytes = 64 << 10
	maxResultBytes  = 1 << 20
	// The limits of an import in core, which does not export them.
	maxPayloadBytes = 200 << 20
	maxPayloadFiles = 2000

	maxNameRunes   = 200
	maxFolderDepth = 16
)

// Request is the content of request.json. Its own id is the name of its
// folder. No field is a path: the files are those in payload/.
type Request struct {
	Version int    `json:"version"`
	Op      string `json:"op"`
	// Artifact is the one to revise, Base the version the revision was made
	// from, 0 for any.
	Artifact string `json:"artifact,omitempty"`
	Base     int    `json:"base,omitempty"`
	// These are for a new artifact only. Folder is a path of names, a/b.
	Title       string   `json:"title,omitempty"`
	Description string   `json:"description,omitempty"`
	Tags        []string `json:"tags,omitempty"`
	Folder      string   `json:"folder,omitempty"`
	Collection  string   `json:"collection,omitempty"`

	Note string `json:"note,omitempty"`
}

// Result is what became of a request.
type Result struct {
	Version   int    `json:"version"`
	RequestID string `json:"requestId"`
	Status    string `json:"status"`
	// ArtifactID and ArtifactVersion are set when applied.
	ArtifactID      string   `json:"artifactId,omitempty"`
	ArtifactVersion int      `json:"artifactVersion,omitempty"`
	Notes           []string `json:"notes,omitempty"`
	// Error says why it was refused.
	Error string `json:"error,omitempty"`
}

// check reports what is wrong with a request.
func (r Request) check() error {
	if r.Version != formatVersion {
		return fmt.Errorf("request version %d is not supported", r.Version)
	}
	switch r.Op {
	case OpAdd:
		if r.Artifact != "" || r.Base != 0 {
			return errors.New("a new artifact takes no artifact id and no base version")
		}
	case OpRevise:
		if !artifactfs.ValidID(r.Artifact) {
			return errors.New("bad id")
		}
		if r.Base < 0 {
			return errors.New("bad base version")
		}
		if r.Title != "" || r.Description != "" || len(r.Tags) != 0 || r.Folder != "" || r.Collection != "" {
			return errors.New("a revision changes the files only")
		}
	default:
		return fmt.Errorf("unknown operation %q", r.Op)
	}
	if title := strings.TrimSpace(r.Title); title != "" {
		if _, err := artifacts.CleanTitle(title); err != nil {
			return err
		}
	}
	for _, text := range []string{r.Description, r.Note} {
		if _, err := artifacts.CleanDescription(text); err != nil {
			return err
		}
	}
	if _, err := artifacts.CleanTags(r.Tags); err != nil {
		return err
	}
	if r.Folder != "" {
		names := strings.Split(r.Folder, "/")
		if len(names) > maxFolderDepth {
			return fmt.Errorf("a folder path has at most %d names", maxFolderDepth)
		}
		for _, name := range names {
			if !validName(name) {
				return fmt.Errorf("bad folder path %q", r.Folder)
			}
		}
	}
	if r.Collection != "" && !validName(r.Collection) {
		return errors.New("bad collection name")
	}
	return nil
}

// validName is the rule of the library for the name of a folder or collection,
// checked early so that a bad one creates nothing.
func validName(name string) bool {
	name = strings.TrimSpace(name)
	return name != "" && utf8.ValidString(name) && utf8.RuneCountInString(name) <= maxNameRunes &&
		!strings.ContainsFunc(name, unicode.IsControl)
}

// requestIDPattern is the form of a UUID.
var requestIDPattern = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)

// newID returns a version 7 UUID. It starts with the time, so the order of the
// names is the order in which the requests were made.
func newID(now time.Time) (string, error) {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	ms := now.UnixMilli()
	for i := range 6 {
		b[i] = byte(ms >> (40 - 8*i))
	}
	b[6] = b[6]&0x0f | 0x70
	b[8] = b[8]&0x3f | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[:4], b[4:6], b[6:8], b[8:10], b[10:]), nil
}

// Prepare makes the data directory private and the inbox in it, and returns the
// inbox, which is what the app watches.
func Prepare(dataDir string) (string, error) {
	if !filepath.IsAbs(dataDir) {
		return "", fmt.Errorf("inbox: %q is not an absolute path", dataDir)
	}
	dir := filepath.Join(dataDir, dirName)
	err := config.PrivateDir(dataDir)
	if err == nil {
		err = config.PrivateDir(dir)
	}
	if err != nil {
		return "", fmt.Errorf("inbox: %w", err)
	}
	return dir, nil
}

// Submit queues a request with a copy, by the import rules of the app, of the
// file, folder or zip at path. It returns the request id and what the copy left
// out. Version of req is set here. A path CheckSource refuses is refused.
func Submit(ctx context.Context, dataDir string, req Request, path string) (id string, notes []string, err error) {
	req.Version = formatVersion
	if err := req.check(); err != nil {
		return "", nil, err
	}
	if path, err = filepath.Abs(path); err != nil {
		return "", nil, err
	}
	data, err := json.Marshal(req)
	if err != nil {
		return "", nil, err
	}
	if len(data) > maxRequestBytes {
		return "", nil, errors.New("the request is too large")
	}
	dir, err := Prepare(dataDir)
	if err != nil {
		return "", nil, err
	}
	if err := CheckSource(dataDir, path); err != nil {
		return "", nil, err
	}
	if id, err = newID(time.Now()); err != nil {
		return "", nil, err
	}
	tmp := filepath.Join(dir, id+tmpSuffix)
	if err := os.Mkdir(tmp, 0o700); err != nil {
		return "", nil, err
	}
	// Nothing is left of it after the rename.
	defer os.RemoveAll(tmp)

	staged := filepath.Join(tmp, "stage")
	content, err := artifacts.Stage(ctx, []string{path}, staged)
	if err != nil {
		return "", nil, err
	}
	// The files keep the name they had, which the app reads the title and the
	// id from.
	name := filepath.Base(path)
	if name == string(filepath.Separator) {
		name = "artifact"
	}
	payload := filepath.Join(tmp, payloadDir)
	if err := os.Mkdir(payload, 0o700); err != nil {
		return "", nil, err
	}
	from := staged
	if content.Source == artifacts.SourceFile {
		from = filepath.Join(staged, content.Entry)
	}
	if err := os.Rename(from, filepath.Join(payload, name)); err != nil {
		return "", nil, err
	}
	// Empty after a single file, and then not part of the request.
	if from != staged {
		if err := os.Remove(staged); err != nil {
			return "", nil, err
		}
	}
	if err := os.WriteFile(filepath.Join(tmp, requestFile), data, 0o600); err != nil {
		return "", nil, err
	}
	if err := os.Rename(tmp, filepath.Join(dir, id+readySuffix)); err != nil {
		return "", nil, err
	}
	return id, content.Notes, nil
}

// CheckSource refuses to import path when it is in the data directory or holds
// it, which would copy the database into an artifact. The command and the app
// ask it of what the user names; what the app applies from the inbox is in the
// data directory and is not asked about.
func CheckSource(dataDir, path string) error {
	if within(path, dataDir) || within(dataDir, path) {
		return fmt.Errorf("%s is or holds the data of Artifacts and cannot be imported", path)
	}
	return nil
}

// within reports that path is dir or below it. Symlinks are resolved and files
// compared by identity, so another spelling of a name does not get past. It is
// false for what cannot be read, which the copy then reports.
func within(path, dir string) bool {
	want, err := os.Stat(dir)
	if err != nil {
		return false
	}
	if path, err = filepath.EvalSymlinks(path); err != nil {
		return false
	}
	for {
		if info, err := os.Stat(path); err == nil && os.SameFile(info, want) {
			return true
		}
		parent := filepath.Dir(path)
		if parent == path {
			return false
		}
		path = parent
	}
}

// TakeResult returns the result of a request, if there is one yet, and removes
// it.
func TakeResult(dataDir, id string) (Result, bool, error) {
	var none Result
	if !requestIDPattern.MatchString(id) {
		return none, false, errors.New("bad request id")
	}
	path := filepath.Join(dataDir, dirName, id+resultSuffix)
	f, err := os.Open(path)
	if errors.Is(err, fs.ErrNotExist) {
		return none, false, nil
	}
	if err != nil {
		return none, false, err
	}
	defer f.Close()
	var result Result
	if err := json.NewDecoder(io.LimitReader(f, maxResultBytes)).Decode(&result); err != nil {
		return none, false, fmt.Errorf("result of request %s: %w", id, err)
	}
	// Left behind, it is cleared by a later Scan.
	os.Remove(path)
	return result, true, nil
}
