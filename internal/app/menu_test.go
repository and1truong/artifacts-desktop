package app

import "testing"

func TestHistoryMenu(t *testing.T) {
	ws := NewWindows(false)
	items := ws.Menu().Items()
	if len(items) != 7 || items[4].Label != "History" {
		t.Fatalf("menu bar: %d items", len(items))
	}
	var got []string
	for _, item := range items[4].Submenu {
		got = append(got, item.Label+" "+item.Accelerator)
		// No window is focused, or one that is not ours: nothing happens.
		item.Click(item, nil)
	}
	if len(got) != 2 || got[0] != "Back Cmd+[" || got[1] != "Forward Cmd+]" {
		t.Fatalf("History: %q", got)
	}
	if items[5].Label != "Go" || len(items[5].Submenu) != 1 || items[5].Submenu[0].Accelerator != "Cmd+K" {
		t.Fatalf("Go: %+v", items[5])
	}
	items[5].Submenu[0].Click(items[5].Submenu[0], nil)
}
