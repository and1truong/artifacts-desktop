package main

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

// `mygo generate` and `mygo build` execute main() with MYGO_GENERATE set. This
// runs the real binary that way and checks that it writes the client and does
// nothing else: no file under any data location, no startup (it would create the
// data directory), no dialog and no event loop (either would
// outlast the timeout). It covers init() functions and package-level variables
// too.
func TestGenerateModeHasNoSideEffects(t *testing.T) {
	tmp := t.TempDir()
	bin := filepath.Join(tmp, "artifacts.exe")
	// Built with the normal environment, so the Go caches work.
	build := exec.Command("go", "build", "-o", bin, ".")
	build.Env = append(os.Environ(), "CGO_ENABLED=0")
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("go build: %v\n%s", err, out)
	}

	home := filepath.Join(tmp, "home")
	guard := filepath.Join(tmp, "guard")
	for _, dir := range []string{home, guard} {
		if err := os.Mkdir(dir, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	client := filepath.Join(tmp, "client.ts")

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, bin)
	cmd.Dir = tmp
	cmd.WaitDelay = time.Second
	// Later entries win over those of os.Environ.
	cmd.Env = append(os.Environ(),
		"MYGO_GENERATE="+client,
		"HOME="+home,
		"USERPROFILE="+home,
		"XDG_CONFIG_HOME="+filepath.Join(home, "config"),
		"XDG_DATA_HOME="+filepath.Join(home, "share"),
		"APPDATA="+filepath.Join(home, "appdata"),
		"LOCALAPPDATA="+filepath.Join(home, "localappdata"),
		"ART_DATA_DIR="+filepath.Join(guard, "data"),
		"ART_IMPORT_CCVIEWER_DIR="+filepath.Join(guard, "ccviewer"),
		"ART_IMPORT_CCWEB_DIR="+filepath.Join(guard, "ccweb"),
	)
	out, err := cmd.CombinedOutput()
	if ctx.Err() != nil {
		t.Fatalf("generate mode did not exit within 30 s\n%s", out)
	}
	if err != nil {
		t.Fatalf("generate mode: %v\n%s", err, out)
	}

	if info, err := os.Stat(client); err != nil {
		t.Errorf("no client was written: %v", err)
	} else if info.Size() == 0 {
		t.Error("the client is empty")
	}
	for _, dir := range []string{home, guard} {
		entries, err := os.ReadDir(dir)
		if err != nil {
			t.Fatal(err)
		}
		for _, e := range entries {
			t.Errorf("generate mode created %s", filepath.Join(dir, e.Name()))
		}
	}
}
