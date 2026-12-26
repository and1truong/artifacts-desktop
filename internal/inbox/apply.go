package inbox

// The side of the app. Whatever is in the inbox is untrusted: the JSON is read
// strictly, only the files in payload/ are taken, and nothing in a request says
// where something is or who made it.

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"devtools/artifacts/internal/library"
	"devtools/core/artifacts"
	"devtools/core/redact"
)

// refusedSuffix is that of a request refused for its content, which is set
// aside and never removed.
const refusedSuffix = ".refused"

// errInvalid marks a request that is not one Submit makes, and never will be
// one the app can apply.
var errInvalid = errors.New("invalid request")

type invalidError struct{ error }

func (e invalidError) Unwrap() []error { return []error{errInvalid, e.error} }

func invalid(message string) error { return invalidError{errors.New(message)} }

// errUnsupported is that of a request in a format of a later build of the
// command, which a later app may well apply. It waits in the inbox for one.
var errUnsupported = errors.New("unsupported request")

// permanent reports that a request can never be applied, so that nothing is
// lost by removing it.
func permanent(err error) bool {
	var stale *library.StaleError
	return errors.Is(err, errInvalid) || errors.Is(err, library.ErrBadID) || errors.Is(err, library.ErrNotFound) ||
		errors.Is(err, library.ErrInTrash) || errors.As(err, &stale)
}

// rejected reports that the app refuses what a request holds. That is told to
// the command, but it is no proof that the files are of no use: some of these
// also come of a file that could not be read.
func rejected(err error) bool {
	var safe redact.Safe
	if errors.As(err, &safe) {
		return true
	}
	for _, target := range []error{
		artifacts.ErrTooLarge, artifacts.ErrTooManyFiles, artifacts.ErrBadPath, library.ErrBadName,
		artifacts.ErrTitleRequired, artifacts.ErrTitleLines, artifacts.ErrTitleLong,
		artifacts.ErrDescriptionLong, artifacts.ErrTooManyTags,
	} {
		if errors.Is(err, target) {
			return true
		}
	}
	return false
}

// abandonedAfter is the age at which a copy a command never finished, and a
// result nobody read, are removed.
const abandonedAfter = 24 * time.Hour

// Applier applies the requests of one inbox to one library.
type Applier struct {
	lib     *library.Library
	dataDir string
	// mu keeps two scans from applying one request.
	mu sync.Mutex
	// waiting are the requests of a later format, each logged once.
	waiting map[string]bool
}

// NewApplier returns the applier of the inbox of dataDir, an absolute path.
func NewApplier(lib *library.Library, dataDir string) *Applier {
	return &Applier{lib: lib, dataDir: dataDir, waiting: map[string]bool{}}
}

// Scan applies every request that is ready, the oldest first, and returns what
// became of each. It may be called again and again, and from several
// goroutines: the app calls it at startup and on every event of its watch,
// which it must start first. A request that is refused is a result, not an
// error; the error tells of requests that stay in the inbox, to be tried again
// by a later Scan: whatever is not known to be the fault of the request. A
// request of a later format stays too, and is neither: this build can do nothing
// with it, so trying again is of no use.
func (a *Applier) Scan(ctx context.Context) ([]Result, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	dir, err := Prepare(a.dataDir)
	if err != nil {
		return nil, err
	}
	// Sorted by name, and so by the time in the ids.
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, fmt.Errorf("inbox: %w", err)
	}
	var results []Result
	var errs []error
	for _, e := range entries {
		name := e.Name()
		if id, ok := strings.CutSuffix(name, readySuffix); ok && requestIDPattern.MatchString(id) {
			if err := ctx.Err(); err != nil {
				return results, errors.Join(append(errs, err)...)
			}
			result, err := a.apply(ctx, dir, id)
			if errors.Is(err, errUnsupported) {
				if !a.waiting[id] {
					a.waiting[id] = true
					log.Printf("inbox: request %s waits for a later app: %s", id, redact.String(err.Error()))
				}
				continue
			}
			if err != nil {
				errs = append(errs, fmt.Errorf("request %s: %w", id, err))
				continue
			}
			results = append(results, result)
			continue
		}
		if strings.HasSuffix(name, tmpSuffix) || strings.HasSuffix(name, resultSuffix) {
			if info, err := e.Info(); err == nil && time.Since(info.ModTime()) > abandonedAfter {
				errs = append(errs, os.RemoveAll(filepath.Join(dir, name)))
			}
		}
	}
	return results, errors.Join(errs...)
}

// apply carries out one request, writes its result and removes it. The library
// records the id with the change, so that after a stop between these steps the
// change is not made again. The request is removed only once applied, or when it
// can never be; one refused for its content is set aside, and after any other
// error, that of a later format too, it stays and no result is written.
func (a *Applier) apply(ctx context.Context, dir, id string) (Result, error) {
	request := filepath.Join(dir, id+readySuffix)
	result := Result{Version: formatVersion, RequestID: id, Status: StatusApplied}
	applied, done, err := a.lib.Request(ctx, id)
	if err != nil {
		return Result{}, err
	}
	var refusal error
	if !done {
		applied, result.Notes, err = a.change(ctx, request, id)
		if errors.Is(err, library.ErrRequestApplied) {
			applied, done, err = a.lib.Request(ctx, id)
			if err == nil && !done {
				err = library.ErrRequestApplied
			}
		}
		// Cut short, or failed for a reason that may pass (a full disk, a
		// database or a file that cannot be read), it stays for a later scan.
		if err != nil && (ctx.Err() != nil || !permanent(err) && !rejected(err)) {
			return Result{}, err
		}
		if err != nil {
			refusal = err
			result.Status, result.Notes = StatusRefused, nil
			result.Error = redact.String(err.Error())
		}
	}
	result.ArtifactID, result.ArtifactVersion = applied.ArtifactID, applied.Version
	// Set aside before the result is written, which so can say where.
	aside := result.Status == StatusRefused && !permanent(refusal)
	if aside {
		if err := os.Rename(request, filepath.Join(dir, id+refusedSuffix)); err != nil {
			return Result{}, err
		}
		result.Error += " (the files are kept in inbox/" + id + refusedSuffix + ")"
	}
	if err := writeResult(dir, result); err != nil {
		return Result{}, err
	}
	if !aside {
		if err := os.RemoveAll(request); err != nil {
			log.Printf("inbox: removing request %s: %v", id, err)
		}
	}
	return result, nil
}

func writeResult(dir string, result Result) error {
	data, err := json.Marshal(result)
	if err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, "result-*"+tmpSuffix)
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, err = f.Write(data)
	if err = errors.Join(err, f.Close()); err != nil {
		return err
	}
	// Replaces a symlink rather than writing through it.
	return os.Rename(f.Name(), filepath.Join(dir, result.RequestID+resultSuffix))
}

// change reads the request in the folder and makes its change.
func (a *Applier) change(ctx context.Context, request, id string) (library.Applied, []string, error) {
	var none library.Applied
	req, files, err := read(request)
	if err != nil {
		return none, nil, err
	}
	if req.Op == OpRevise {
		art, notes, err := a.lib.Revise(ctx, req.Artifact, library.Revision{
			Paths: []string{files}, Author: library.AuthorCLI, Note: req.Note, Base: req.Base, RequestID: id,
		})
		if err != nil {
			return none, nil, err
		}
		return library.Applied{ArtifactID: art.ID, Version: art.Version}, notes, nil
	}

	// What is created for this request is removed again if it is refused.
	var undo []func() error
	ok := false
	defer func() {
		if ok {
			return
		}
		for _, f := range slices.Backward(undo) {
			if err := f(); err != nil {
				log.Printf("inbox: request %s: %v", id, err)
			}
		}
	}()
	// Not to be cut short: what was made for a request must be removable.
	cleanup := context.WithoutCancel(ctx)

	var folder int64
	if req.Folder != "" {
		for _, name := range strings.Split(req.Folder, "/") {
			f, err := a.lib.FolderByName(ctx, folder, name)
			if errors.Is(err, library.ErrNoFolder) {
				if f, err = a.lib.CreateFolder(ctx, folder, name); err == nil {
					made := f.ID
					undo = append(undo, func() error { return a.lib.DeleteFolder(cleanup, made) })
				}
			}
			if err != nil {
				return none, nil, err
			}
			folder = f.ID
		}
	}
	var collection int64
	if req.Collection != "" {
		c, err := a.lib.CollectionByName(ctx, req.Collection)
		if errors.Is(err, library.ErrNoCollection) {
			if c, err = a.lib.CreateCollection(ctx, req.Collection, ""); err == nil {
				made := c.ID
				undo = append(undo, func() error { return a.lib.DeleteCollection(cleanup, made) })
			}
		}
		if err != nil {
			return none, nil, err
		}
		collection = c.ID
	}
	art, notes, err := a.lib.Create(ctx, library.New{
		Paths: []string{files}, Title: req.Title, Description: req.Description, Tags: req.Tags,
		FolderID: folder, CollectionID: collection, Author: library.AuthorCLI, Note: req.Note, RequestID: id,
	})
	if err != nil {
		return none, nil, err
	}
	ok = true
	return library.Applied{ArtifactID: art.ID, Version: art.Version}, notes, nil
}

// read returns the request in the folder dir and the path of its files, after
// checking both.
func read(dir string) (Request, string, error) {
	var none Request
	// Lstat: a link would make the files of another place those of the request.
	if info, err := os.Lstat(dir); err != nil {
		return none, "", err
	} else if !info.IsDir() {
		return none, "", invalid("the request is not a folder")
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return none, "", err
	}
	defer root.Close()

	info, err := root.Lstat(requestFile)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return none, "", err
	}
	if err != nil || !info.Mode().IsRegular() {
		return none, "", invalid("request.json is not a file")
	}
	if info.Size() > maxRequestBytes {
		return none, "", invalid("request.json is too large")
	}
	f, err := root.Open(requestFile)
	if err != nil {
		return none, "", err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, maxRequestBytes+1))
	if err != nil {
		return none, "", err
	}
	if len(data) > maxRequestBytes {
		return none, "", invalid("request.json is too large")
	}
	// The version first: the fields of a later format are unknown here.
	var header struct{ Version int }
	if json.Unmarshal(data, &header) == nil && header.Version > formatVersion {
		return none, "", fmt.Errorf("request version %d is not supported: %w", header.Version, errUnsupported)
	}
	var req Request
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&req); err != nil {
		return none, "", invalidError{fmt.Errorf("request.json: %w", err)}
	}
	if _, err := decoder.Token(); err != io.EOF {
		return none, "", invalid("request.json: something follows the request")
	}
	if err := req.check(); err != nil {
		return none, "", invalidError{err}
	}

	info, err = root.Lstat(payloadDir)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return none, "", err
	}
	if err != nil || !info.IsDir() {
		return none, "", invalid("payload is not a folder")
	}
	entries, err := fs.ReadDir(root.FS(), payloadDir)
	if err != nil {
		return none, "", err
	}
	if len(entries) != 1 {
		return none, "", invalid("payload must hold one file or folder")
	}
	name := entries[0].Name()
	if err := checkTree(root.FS()); err != nil {
		return none, "", err
	}
	return req, filepath.Join(dir, payloadDir, name), nil
}

// checkTree refuses links, special files and more than an import may take. The
// import would leave some of them out without a word.
func checkTree(files fs.FS) error {
	var count, dirs int
	var size int64
	return fs.WalkDir(files, payloadDir, func(p string, d fs.DirEntry, err error) error {
		switch {
		case err != nil:
			return err
		case d.IsDir():
			if dirs++; dirs > 5*maxPayloadFiles {
				return invalid("too many folders")
			}
			return nil
		case !d.Type().IsRegular():
			return invalid(fmt.Sprintf("%q is a link or a special file", strings.TrimPrefix(p, payloadDir+"/")))
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		if count++; count > maxPayloadFiles {
			return invalid(fmt.Sprintf("too many files (limit %d)", maxPayloadFiles))
		}
		if size += info.Size(); size > maxPayloadBytes {
			return invalid("upload too large (limit 200 MB)")
		}
		return nil
	})
}
