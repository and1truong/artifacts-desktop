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
