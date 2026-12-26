//go:build e2e

package app

// Test builds only (docs/plan/04-security.md R3, R8, R11). No dialog is shown
// and nothing is handed to the system: this build has no code that could. What
// would have been asked or opened is recorded in $ART_DATA_DIR/prompts.log, and
// every question is answered with Cancel.

import (
	"encoding/json"
	"errors"
	"io/fs"
	"log"
	"os"
	"path/filepath"

	"github.com/egoist/mygo"

	"devtools/artifacts/internal/datadir"
)

type recordingPrompter struct{}

func newPrompter() prompter { return recordingPrompter{} }

// promptLine is a line of prompts.log.
type promptLine struct {
	Kind    string   `json:"kind"`
	URL     string   `json:"url,omitempty"`
	Message string   `json:"message,omitempty"`
	Detail  string   `json:"detail,omitempty"`
	Buttons []string `json:"buttons,omitempty"`
	// Path is where a download would have gone unasked.
	Path string `json:"path,omitempty"`
}

func recordPrompt(line promptLine) {
	if err := e2eRecord("prompts.log", line); err != nil {
		log.Print(err)
	}
}

func (recordingPrompter) confirmLink(_ *mygo.Window, url string, q mygo.MessageOptions) bool {
	recordPrompt(promptLine{Kind: "confirm", URL: url, Message: q.Message, Detail: q.Detail, Buttons: q.Buttons})
	return false
}

func (recordingPrompter) saveAs(_ *mygo.Window, defaultPath string) (string, bool) {
	recordPrompt(promptLine{Kind: "save", Path: defaultPath})
	return "", false
}

func (recordingPrompter) openExternal(url string) error {
	recordPrompt(promptLine{Kind: "external", URL: url})
	return nil
}

// openDialog stands in for the system's file dialog: it chooses the paths the
// test wrote to $ART_DATA_DIR/pick.json, and without that file cancels.
func openDialog(mygo.OpenDialogOptions) ([]string, error) {
	data, err := os.ReadFile(filepath.Join(os.Getenv(datadir.Env), "pick.json"))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var paths []string
	err = json.Unmarshal(data, &paths)
	return paths, err
}

func init() {
	observePrompt = func(kind, detail string) { recordPrompt(promptLine{Kind: kind, URL: detail}) }
	// The Downloads folder of a test build is in its data directory, never the
	// user's, so that a download no handler stops lands where the test looks.
	// SetPath does no I/O.
	dir := os.Getenv(datadir.Env)
	if !filepath.IsAbs(dir) {
		dir = filepath.Join(os.TempDir(), "art-e2e-no-data-dir")
	}
	mygo.App.SetPath(mygo.PathDownloads, filepath.Join(dir, "downloads"))
}
