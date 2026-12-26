package app

import (
	"log"
	"slices"

	"github.com/egoist/mygo"
)

// HistoryStep asks a page to go back (-1) or forward (1) in its history. The
// page decides: it stays where it is while the user types or an overlay is open.
var HistoryStep = mygo.NewEvent[int]("HistoryStep")

// PaletteRequested asks a page to open its command palette, or to close it.
var PaletteRequested = mygo.NewEvent[bool]("PaletteRequested")

// Menu is the menu bar on macOS: that of MyGo plus History and Go. Its keys are menu
// items, not page shortcuts, so that they work while an artifact frame, whose
// key presses the page never sees, has the focus.
func (ws *Windows) Menu() *mygo.Menu {
	step := func(delta int) func(*mygo.MenuItem, *mygo.Window) {
		return func(_ *mygo.MenuItem, w *mygo.Window) { ws.historyStep(w, delta) }
	}
	return mygo.NewMenu([]*mygo.MenuItem{
		{Role: mygo.RoleAppMenu},
		{Role: mygo.RoleFileMenu},
		{Role: mygo.RoleEditMenu},
		{Role: mygo.RoleViewMenu},
		{Label: "History", Submenu: []*mygo.MenuItem{
			{Label: "Back", Accelerator: "Cmd+[", Click: step(-1)},
			{Label: "Forward", Accelerator: "Cmd+]", Click: step(1)},
		}},
		{Label: "Go", Submenu: []*mygo.MenuItem{
			{Label: "Command Palette…", Accelerator: "Cmd+K", Click: func(_ *mygo.MenuItem, w *mygo.Window) { ws.openPalette(w) }},
		}},
		{Role: mygo.RoleWindowMenu},
	})
}

// ours reports whether w is an app window.
func (ws *Windows) ours(w *mygo.Window) bool {
	ws.mu.Lock()
	defer ws.mu.Unlock()
	return w != nil && slices.Contains(ws.open, w)
}

// historyStep tells the focused window, if it is an app window: an artifact
// window has no history of the app's.
func (ws *Windows) historyStep(w *mygo.Window, delta int) {
	if !ws.ours(w) {
		return
	}
	if err := HistoryStep.Emit(w, delta); err != nil {
		log.Printf("stepping through the history: %v", err)
	}
}

// openPalette tells the focused window, if it is an app window: the page of an
// artifact window has no palette.
func (ws *Windows) openPalette(w *mygo.Window) {
	if !ws.ours(w) {
		return
	}
	if err := PaletteRequested.Emit(w, true); err != nil {
		log.Printf("opening the command palette: %v", err)
	}
}
