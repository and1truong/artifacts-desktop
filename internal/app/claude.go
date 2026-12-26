package app

// The in-app agent (docs/artifacts/00-overview.md §11): claude, with no tools,
// writes the files of an artifact, and the library publishes them as any other
// content. A run that fails or is cancelled publishes nothing.

import (
	"context"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/egoist/mygo"

	"devtools/artifacts/internal/agent"
	"devtools/artifacts/internal/library"
)

// The stages of a run, as its channel tells them.
const (
	stageAsking = "asking"
	stageSaving = "saving"
)

// noteRunes is how much of what was asked is kept as the note of a version.
const noteRunes = 200

var errQuitting = errors.New("the app is quitting")

// Claude makes and revises artifacts with the in-app agent. A call is cancelled
// by its page, with a signal, by leaving the page, and by quitting.
type Claude struct {
	deps *Holder

	mu     sync.Mutex
	runs   sync.WaitGroup
	quit   context.Context
	cancel context.CancelFunc
}

// NewClaude returns the service. It does no I/O.
func NewClaude(deps *Holder) *Claude {
	quit, cancel := context.WithCancel(context.Background())
	return &Claude{deps: deps, quit: quit, cancel: cancel}
}

// StopClaude cancels the runs and waits for them, so that no claude outlives
// the app; none starts afterwards. Not a method: those are what pages call.
func StopClaude(c *Claude) {
	c.mu.Lock()
	c.cancel()
	c.mu.Unlock()
	c.runs.Wait()
}

// ClaudeCreate asks for a new artifact, in the folder of the library, 0 for
// none.
type ClaudeCreate struct {
	Brief  string `json:"brief"`
	Folder int64  `json:"folder"`
}

// Create has claude write a new artifact of the brief and returns it, with what
// the import left out. It starts with the network off.
func (c *Claude) Create(ctx context.Context, req ClaudeCreate, progress *mygo.Channel[string]) (ArtifactCreated, error) {
	return c.create(ctx, req, sendStage(progress))
}

// Revise has claude write the next version of an artifact and returns it. The
// network of the artifact is switched off.
func (c *Claude) Revise(ctx context.Context, id, instruction string, progress *mygo.Channel[string]) (ArtifactCreated, error) {
	return c.revise(ctx, id, instruction, sendStage(progress))
}

// A page that stopped listening does not stop the run.
func sendStage(progress *mygo.Channel[string]) func(string) {
	return func(stage string) { _ = progress.Send(stage) }
}

// begin returns the dependencies and a context for one run, which ends with ctx
// or with the app. end must be called.
func (c *Claude) begin(ctx context.Context) (_ context.Context, d *Deps, end func(), err error) {
	d, err = c.deps.Get()
	if err != nil {
		return nil, nil, nil, err
	}
	// Under mu: StopClaude must not start to wait between the two.
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.quit.Err() != nil {
		return nil, nil, nil, errQuitting
	}
	c.runs.Add(1)
	ctx, cancel := context.WithCancel(ctx)
	stop := context.AfterFunc(c.quit, cancel)
	return ctx, d, func() {
		stop()
		cancel()
		c.runs.Done()
	}, nil
}

func (c *Claude) create(ctx context.Context, req ClaudeCreate, report func(string)) (ArtifactCreated, error) {
	var none ArtifactCreated
	ctx, d, end, err := c.begin(ctx)
	if err != nil {
		return none, err
	}
	defer end()
	report(stageAsking)
	result, err := d.Agent.Create(ctx, agent.Request{Text: req.Brief})
	if err != nil {
		return none, err
	}
	report(stageSaving)
	var artifact library.Artifact
	var notes []string
	err = written(result, func(dir string) (err error) {
		artifact, notes, err = d.Library.Create(ctx, library.New{
			Paths:    []string{dir},
			Author:   library.AuthorAgent,
			Note:     noteOf(req.Brief),
			FolderID: req.Folder,
		})
		return err
	})
	if err != nil {
		return none, err
	}
	return ArtifactCreated{Artifact: artifact, Notes: append([]string{}, notes...)}, nil
}

func (c *Claude) revise(ctx context.Context, id, instruction string, report func(string)) (ArtifactCreated, error) {
	var none ArtifactCreated
	ctx, d, end, err := c.begin(ctx)
	if err != nil {
		return none, err
	}
	defer end()
	current, err := d.Library.Get(ctx, id)
	if err != nil {
		return none, err
	}
	// Before claude is asked, which takes long.
	if current.DeletedAt != 0 {
		return none, library.ErrInTrash
	}
	report(stageAsking)
	result, err := d.Agent.Revise(ctx, d.Library.VersionDir(id, current.Version), agent.Request{Text: instruction})
	if err != nil {
		return none, err
	}
	report(stageSaving)
	var artifact library.Artifact
	var notes []string
	err = written(result, func(dir string) (err error) {
		rev := library.Revision{
			Paths:  []string{dir},
			Author: library.AuthorAgent,
			Note:   noteOf(instruction),
			Base:   current.Version,
		}
		artifact, notes, err = d.Library.Revise(ctx, id, rev)
		var stale *library.StaleError
		if !errors.As(err, &stale) {
			return err
		}
		// The artifact moved on while claude was writing. All versions are
		// kept, so what it wrote is the next one, and says what it was made of.
		// One moved to Trash meanwhile is still refused.
		from := fmt.Sprintf("made from version %d", current.Version)
		rev.Base = 0
		rev.Note = strings.TrimSpace(rev.Note + " (" + from + ")")
		artifact, notes, err = d.Library.Revise(ctx, id, rev)
		notes = append(notes, "This revision was "+from+"; the versions since then are in History.")
		return err
	})
	if err != nil {
		return none, err
	}
	return ArtifactCreated{Artifact: artifact, Notes: append([]string{}, notes...)}, nil
}

// written gives publish a folder with the files of result, and removes it.
func written(result agent.Result, publish func(dir string) error) error {
	tmp, err := os.MkdirTemp("", "art-agent-*")
	if err != nil {
		return err
	}
	defer func() {
		if err := os.RemoveAll(tmp); err != nil {
			log.Printf("removing the files of claude: %v", err)
		}
	}()
	// The name of the folder is the title of an answer that has none.
	dir := filepath.Join(tmp, "artifact")
	if err := result.Write(dir); err != nil {
		return err
	}
	return publish(dir)
}

// noteOf is what was asked, on one line and cut.
func noteOf(text string) string {
	note := []rune(strings.Join(strings.Fields(text), " "))
	if len(note) > noteRunes {
		return string(note[:noteRunes]) + "…"
	}
	return string(note)
}
