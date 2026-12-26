package app

import (
	"slices"
	"testing"

	"github.com/egoist/mygo"
)

func TestClosedAppWindowIsForgotten(t *testing.T) {
	ws := NewWindows(true)
	first, second := &mygo.Window{}, &mygo.Window{}
	ws.open = []*mygo.Window{first, second}
	ws.all = func() []*mygo.Window { return []*mygo.Window{second} }
	ws.appWindowClosed()
	if !slices.Equal(ws.open, []*mygo.Window{second}) {
		t.Fatalf("%d windows listed", len(ws.open))
	}
}

// A window of an artifact keeps the app running after the last app window
// closed: a second launch or a Dock click brings the main window back.
func TestMainWindowIsOpenedAgain(t *testing.T) {
	for name, reach := range map[string]func(*Windows){"second launch": (*Windows).Focus, "reopen": (*Windows).Reopen} {
		ws := NewWindows(true)
		opened := 0
		ws.openMain = func() { opened++ }
		reach(ws)
		if opened != 0 {
			t.Errorf("%s while starting: opened %d", name, opened)
		}
		ws.started = true
		reach(ws)
		if opened != 1 {
			t.Errorf("%s with no app window: opened %d", name, opened)
		}
	}
}

func TestReopenLeavesAppWindowsAlone(t *testing.T) {
	ws := NewWindows(true)
	ws.openMain = func() { t.Error("opened another window") }
	ws.started, ws.open = true, []*mygo.Window{{}}
	ws.Reopen()
}
