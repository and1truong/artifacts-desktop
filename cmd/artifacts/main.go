// The artifacts command hands artifacts to the Artifacts app
// (docs/artifacts/00-overview.md §9). add and revise queue a request in the
// inbox of the data directory; list and get only read.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"
	"unicode"

	"devtools/artifacts/internal/datadir"
	"devtools/artifacts/internal/guide"
	"devtools/artifacts/internal/inbox"
	"devtools/artifacts/internal/library"
	"devtools/core/appcore"
)

const usage = `Usage:
  artifacts add <path> [--title T] [--description D] [--tag t]... [--folder a/b] [--collection C] [--note N]
  artifacts revise <id> <path> [--base n] [--note N]
  artifacts list [query] [--json]
  artifacts get <id> --out <dir>
  artifacts guide    print the rules for writing an artifact
  artifacts help     print this text

Common options: --wait 30s, --no-launch
Exit status: 0 applied, 3 queued, 1 refused
`

// The exit statuses.
const (
	exitOK      = 0
	exitRefused = 1
	exitQueued  = 3
)

// The name and the identifier of the app (artifacts/mygo.json).
const (
	appName       = "Artifacts"
	appIdentifier = "local.devtools.artifacts"
)

// cli is what a command needs from the system, so that tests run it on temp
// directories and never launch the app.
type cli struct {
	stdout, stderr io.Writer
	getenv         func(string) string
	// userData is the data directory of the app without ART_DATA_DIR.
	userData func() (string, error)
	// launch starts the app in the background.
	launch func() error
	// grace is how long an app has to answer before it is launched, if it does
	// not run.
	grace time.Duration
}

func main() {
	c := cli{
		stdout: os.Stdout,
		stderr: os.Stderr,
		getenv: os.Getenv,
		// As mygo's PathUserData.
		userData: func() (string, error) {
			dir, err := os.UserConfigDir()
			return filepath.Join(dir, appName), err
		},
		launch: launchApp,
		grace:  time.Second,
	}
	os.Exit(c.run(context.Background(), os.Args[1:]))
}

func launchApp() error {
	if runtime.GOOS != "darwin" {
		return errors.New("open the Artifacts app to apply it")
	}
	return exec.Command("/usr/bin/open", "-g", "-b", appIdentifier).Run()
}

// running reports whether an app serves the data directory dir: it holds the
// lock of it (startup.go).
func running(dir string) bool {
	lock, err := appcore.LockFileReadOnly(filepath.Join(dir, "artifacts.lock"))
	if err == nil {
		// Held for no longer than it takes to see that nobody else does.
		lock.Close()
	}
	return errors.Is(err, appcore.ErrLocked)
}

// run carries out one command and returns the exit status.
func (c cli) run(ctx context.Context, args []string) int {
	if len(args) == 0 {
		fmt.Fprint(c.stderr, usage)
		return exitRefused
	}
	var err error
	code := exitOK
	switch command := args[0]; command {
	case "help", "-h", "--help":
		fmt.Fprint(c.stdout, usage)
		return exitOK
	case "guide":
		if len(args) > 1 {
			fmt.Fprint(c.stderr, "artifacts guide takes no arguments\n")
			return exitRefused
		}
		_, err = io.WriteString(c.stdout, guide.Text)
	case "add", "revise":
		code, err = c.send(ctx, command, args[1:])
	case "list":
		err = c.list(ctx, args[1:])
	case "get":
		err = c.get(ctx, args[1:])
	default:
		fmt.Fprintf(c.stderr, "artifacts: unknown command %q\n\n%s", command, usage)
		return exitRefused
	}
	if errors.Is(err, flag.ErrHelp) {
		fmt.Fprint(c.stdout, usage)
		return exitOK
	}
	if err != nil {
		fmt.Fprintf(c.stderr, "artifacts %s: %v\n", args[0], err)
		return exitRefused
	}
	return code
}

func newFlags(command string) *flag.FlagSet {
	flags := flag.NewFlagSet(command, flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	return flags
}

// parse reads options before, between and after the other arguments, and
// returns those, of which there must be between least and most.
func parse(flags *flag.FlagSet, args []string, least, most int) ([]string, error) {
	var rest []string
	for {
		if err := flags.Parse(args); err != nil {
			return nil, err
		}
		if flags.NArg() == 0 {
			break
		}
		rest = append(rest, flags.Arg(0))
		args = flags.Args()[1:]
	}
	if len(rest) < least || len(rest) > most {
		return nil, errors.New("wrong number of arguments; see artifacts help")
	}
	return rest, nil
}

// dataDir is the data directory of the app, and whether ART_DATA_DIR names it.
func (c cli) dataDir() (string, bool, error) {
	_, overridden, err := datadir.Override(c.getenv)
	if err != nil {
		return "", overridden, err
	}
	dir, err := datadir.Resolve(c.getenv, c.userData)
	return dir, overridden, err
}

// send queues an add or a revise and waits for the app to apply it.
func (c cli) send(ctx context.Context, command string, args []string) (int, error) {
	req := inbox.Request{Op: command}
	flags := newFlags(command)
	wait := flags.Duration("wait", 30*time.Second, "")
	noLaunch := flags.Bool("no-launch", false, "")
	flags.StringVar(&req.Note, "note", "", "")
	count := 1
	if command == inbox.OpAdd {
		flags.StringVar(&req.Title, "title", "", "")
		flags.StringVar(&req.Description, "description", "", "")
		flags.Func("tag", "", func(tag string) error {
			req.Tags = append(req.Tags, tag)
			return nil
		})
		flags.StringVar(&req.Folder, "folder", "", "")
		flags.StringVar(&req.Collection, "collection", "", "")
	} else {
		count = 2
		flags.IntVar(&req.Base, "base", 0, "")
	}
	rest, err := parse(flags, args, count, count)
	if err != nil {
		return exitRefused, err
	}
	path := rest[0]
	if command == inbox.OpRevise {
		req.Artifact, path = rest[0], rest[1]
	}
	dir, overridden, err := c.dataDir()
	if err != nil {
		return exitRefused, err
	}
	id, notes, err := inbox.Submit(ctx, dir, req, path)
	if err != nil {
		return exitRefused, err
	}
	for _, note := range notes {
		fmt.Fprintf(c.stdout, "note: %s\n", printable(note))
	}

	// Under ART_DATA_DIR the installed app would not see the request.
	launched := *noLaunch || overridden
	start := time.Now()
	for {
		result, there, err := inbox.TakeResult(dir, id)
		if err != nil {
			return exitRefused, err
		}
		if there {
			return c.report(result)
		}
		waited := time.Since(start)
		if !launched && (waited >= c.grace || waited >= *wait) {
			// Opening an app that runs makes it show its library window and
			// take the focus (app.Windows.Reopen). One that holds the lock may
			// be quitting: it is looked for again at every poll.
			if !running(dir) {
				launched = true
				if err := c.launch(); err != nil {
					fmt.Fprintf(c.stderr, "artifacts %s: the app was not started: %v\n", command, err)
				}
			}
		}
		if waited >= *wait {
			fmt.Fprintf(c.stdout, "queued: request %s is applied when the Artifacts app runs\n", id)
			return exitQueued, nil
		}
		select {
		case <-ctx.Done():
			return exitQueued, nil
		case <-time.After(50 * time.Millisecond):
		}
	}
}

func (c cli) report(result inbox.Result) (int, error) {
	if result.Status != inbox.StatusApplied {
		return exitRefused, errors.New(printable(result.Error))
	}
	for _, note := range result.Notes {
		fmt.Fprintf(c.stdout, "note: %s\n", printable(note))
	}
	fmt.Fprintf(c.stdout, "applied: %s version %d\n", result.ArtifactID, result.ArtifactVersion)
	return exitOK, nil
}

// printable keeps a text to one line that cannot drive the terminal.
func printable(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return ' '
		}
		return r
	}, s)
}

// open opens the library for reading. Without one yet the error is
// fs.ErrNotExist.
func (c cli) open(ctx context.Context) (*library.Library, error) {
	dir, _, err := c.dataDir()
	if err != nil {
		return nil, err
	}
	return library.OpenReadOnly(ctx, dir)
}

// list prints the artifacts in use whose id, title, description or tags have
// every word of the query.
func (c cli) list(ctx context.Context, args []string) error {
	flags := newFlags("list")
	asJSON := flags.Bool("json", false, "")
	rest, err := parse(flags, args, 0, 1)
	if err != nil {
		return err
	}
	list := []library.Artifact{}
	lib, err := c.open(ctx)
	switch {
	case err == nil:
		defer lib.Close()
		if list, err = lib.List(ctx); err != nil {
			return err
		}
	case !errors.Is(err, fs.ErrNotExist):
		return err
	}
	if len(rest) == 1 {
		words := strings.Fields(strings.ToLower(rest[0]))
		list = slices.DeleteFunc(list, func(a library.Artifact) bool {
			text := strings.ToLower(strings.Join(append([]string{a.ID, a.Title, a.Description}, a.Tags...), "\n"))
			return slices.ContainsFunc(words, func(word string) bool { return !strings.Contains(text, word) })
		})
	}
	if *asJSON {
		encoder := json.NewEncoder(c.stdout)
		encoder.SetIndent("", "  ")
		return encoder.Encode(list)
	}
	for _, a := range list {
		fmt.Fprintf(c.stdout, "%s\t%s\tv%d\t%s\n", a.ID, a.Kind, a.Version, printable(a.Title))
	}
	return nil
}

// get copies the files of the current version of an artifact into a new or
// empty directory.
func (c cli) get(ctx context.Context, args []string) error {
	flags := newFlags("get")
	out := flags.String("out", "", "")
	rest, err := parse(flags, args, 1, 1)
	if err != nil {
		return err
	}
	if *out == "" {
		return errors.New("--out <dir> is required")
	}
	lib, err := c.open(ctx)
	if errors.Is(err, fs.ErrNotExist) {
		return library.ErrNotFound
	}
	if err != nil {
		return err
	}
	defer lib.Close()
	a, err := lib.Get(ctx, rest[0])
	if err != nil {
		return err
	}
	entries, err := os.ReadDir(*out)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	if len(entries) != 0 {
		return fmt.Errorf("%s is not empty", *out)
	}
	if err := copyFiles(lib.VersionDir(a.ID, a.Version), *out); err != nil {
		return err
	}
	if a.DeletedAt != 0 {
		fmt.Fprintf(c.stderr, "artifacts get: warning: %s is in the Trash\n", a.ID)
	}
	fmt.Fprintf(c.stdout, "%s version %d written to %s\n", a.ID, a.Version, *out)
	return nil
}

// copyFiles copies the directories and regular files of from into to. It
// overwrites nothing.
func copyFiles(from, to string) error {
	root, err := os.OpenRoot(from)
	if err != nil {
		return err
	}
	defer root.Close()
	if err := os.MkdirAll(to, 0o755); err != nil {
		return err
	}
	return fs.WalkDir(root.FS(), ".", func(path string, d fs.DirEntry, err error) error {
		if err != nil || path == "." {
			return err
		}
		target := filepath.Join(to, filepath.FromSlash(path))
		if d.IsDir() {
			return os.Mkdir(target, 0o755)
		}
		if !d.Type().IsRegular() {
			return nil
		}
		in, err := root.Open(path)
		if err != nil {
			return err
		}
		defer in.Close()
		out, err := os.OpenFile(target, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
		if err != nil {
			return err
		}
		_, err = io.Copy(out, in)
		return errors.Join(err, out.Close())
	})
}
