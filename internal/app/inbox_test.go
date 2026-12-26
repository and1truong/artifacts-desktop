package app

import (
	"context"
	"errors"
	"io"
	"log"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo"

	"devtools/artifacts/internal/inbox"
	"devtools/artifacts/internal/library"
)

// fakeWatch ends a Next for each value of events: nil for a change, an error
// for the end of the watch. waits, when there, is told of each Next and whether
// it has a deadline.
type fakeWatch struct {
	events chan error
	waits  chan bool
}

func (w fakeWatch) Next(ctx context.Context) ([]mygo.FileEvent, error) {
	if w.waits != nil {
		_, timed := ctx.Deadline()
		select {
		case w.waits <- timed:
		default:
		}
	}
	select {
	case err := <-w.events:
		return nil, err
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

func (fakeWatch) Close() error { return nil }

func receive[T any](t *testing.T, c <-chan T) T {
	t.Helper()
	select {
	case v := <-c:
		return v
	case <-time.After(5 * time.Second):
		t.Fatal("nothing came")
		panic("unreachable")
	}
}

// inboxTest is a library that the windows follow, with what they are told.
type inboxTest struct {
	ws      *Windows
	d       *Deps
	data    string
	results chan []inbox.Result
	changes chan library.Change
}

func newInboxTest(t *testing.T) *inboxTest {
	t.Helper()
	log.SetOutput(io.Discard)
	t.Cleanup(func() { log.SetOutput(os.Stderr) })
	_, d := testDeps(t)
	x := &inboxTest{
		ws: NewWindows(true), d: d, data: filepath.Dir(d.Library.ItemsDir()),
		results: make(chan []inbox.Result, 20), changes: make(chan library.Change, 100),
	}
	x.ws.applied = func(r []inbox.Result) { x.results <- r }
	x.ws.changed = func(c library.Change) { x.changes <- c }
	x.ws.inboxRetry = time.Millisecond
	d.Follow(x.ws)
	return x
}

// serve runs ServeInbox until the test is over.
func (x *inboxTest) serve(t *testing.T, watch func(context.Context, string) (InboxWatcher, error)) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		x.ws.ServeInbox(ctx, inbox.NewApplier(x.d.Library, x.data), x.data, watch)
	}()
	t.Cleanup(func() {
		cancel()
		receive(t, done)
	})
}

func (x *inboxTest) submit(t *testing.T, req inbox.Request, content string) string {
	t.Helper()
	id, _, err := inbox.Submit(context.Background(), x.data, req, upload(t, "report.md", content)[0])
	if err != nil {
		t.Fatal(err)
	}
	return id
}

// one is the result of the one request the windows are told of next.
func (x *inboxTest) one(t *testing.T, id string) inbox.Result {
	t.Helper()
	results := receive(t, x.results)
	if len(results) != 1 || results[0].RequestID != id {
		t.Fatalf("results = %+v, want that of %s", results, id)
	}
	return results[0]
}

func TestServeInbox(t *testing.T) {
	x := newInboxTest(t)
	watch := fakeWatch{events: make(chan error)}
	// Submitted as the watch starts: only a scan after that can find it.
	first := make(chan string, 1)
	watches := make(chan string, 10)
	x.serve(t, func(_ context.Context, dir string) (InboxWatcher, error) {
		if len(watches) == 0 {
			first <- x.submit(t, inbox.Request{Op: inbox.OpAdd}, "# Report\n")
		}
		watches <- dir
		return watch, nil
	})
	if dir := receive(t, watches); dir != filepath.Join(x.data, "inbox") {
		t.Errorf("watched %s", dir)
	}
	id := receive(t, first)
	if r := x.one(t, id); r.Status != inbox.StatusApplied || r.ArtifactID != "report" {
		t.Fatalf("result = %+v", r)
	}
	if _, found, err := inbox.TakeResult(x.data, id); !found || err != nil {
		t.Errorf("result file: %v, %v", found, err)
	}
	if c := receive(t, x.changes); c != (library.Change{ID: "report", Op: library.OpCreate}) {
		t.Errorf("change = %+v", c)
	}

	// A refused request does not stop the next one.
	bad := x.submit(t, inbox.Request{Op: inbox.OpRevise, Artifact: "absent"}, "# x\n")
	watch.events <- nil
	if r := x.one(t, bad); r.Status != inbox.StatusRefused || r.Error == "" {
		t.Errorf("result = %+v", r)
	}
	revision := x.submit(t, inbox.Request{Op: inbox.OpRevise, Artifact: "report"}, "# Two\n")
	watch.events <- nil
	if r := x.one(t, revision); r.Status != inbox.StatusApplied || r.ArtifactVersion != 2 {
		t.Errorf("result = %+v", r)
	}
	if c := receive(t, x.changes); c != (library.Change{ID: "report", Op: library.OpVersion}) {
		t.Errorf("change = %+v", c)
	}

	// A watch that ends, as when the folder goes away, is started again.
	watch.events <- io.EOF
	receive(t, watches)
}

// A folder that cannot be watched is read again and again.
func TestServeInboxWithoutWatch(t *testing.T) {
	x := newInboxTest(t)
	x.serve(t, func(context.Context, string) (InboxWatcher, error) { return nil, errors.New("no watching") })
	for range 2 {
		id := x.submit(t, inbox.Request{Op: inbox.OpAdd}, "# One\n")
		if r := x.one(t, id); r.Status != inbox.StatusApplied {
			t.Errorf("result = %+v", r)
		}
	}
}

// A request that failed for a reason that may pass is applied without any other
// event of the inbox.
func TestServeInboxRetries(t *testing.T) {
	x := newInboxTest(t)
	staging := filepath.Join(x.data, "staging")
	if err := os.Chmod(staging, 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(staging, 0o700) })
	id := x.submit(t, inbox.Request{Op: inbox.OpAdd}, "# One\n")
	watch := fakeWatch{events: make(chan error), waits: make(chan bool, 100)}
	x.serve(t, func(context.Context, string) (InboxWatcher, error) { return watch, nil })
	// The first scan has failed once the watch is waited on, for a time only.
	if timed := receive(t, watch.waits); !timed {
		t.Fatal("waits for an event only")
	}
	if err := os.Chmod(staging, 0o700); err != nil {
		t.Fatal(err)
	}
	if r := x.one(t, id); r.Status != inbox.StatusApplied {
		t.Errorf("result = %+v", r)
	}
	// With nothing left to try again, only an event ends the wait.
	for receive(t, watch.waits) {
	}
}

// A request this build can never apply is not tried again and again.
func TestServeInboxLaterFormat(t *testing.T) {
	x := newInboxTest(t)
	id := x.submit(t, inbox.Request{Op: inbox.OpAdd}, "# One\n")
	request := filepath.Join(x.data, "inbox", id+".ready", "request.json")
	if err := os.WriteFile(request, []byte(`{"version":2}`), 0o600); err != nil {
		t.Fatal(err)
	}
	watch := fakeWatch{events: make(chan error), waits: make(chan bool, 100)}
	x.serve(t, func(context.Context, string) (InboxWatcher, error) { return watch, nil })
	if receive(t, watch.waits) {
		t.Error("the inbox is scanned again without an event")
	}
}

// Every change reaches the windows: one that keeps a frame of an artifact whose
// network was switched off would keep its network.
func TestWindowsHearOfChanges(t *testing.T) {
	ctx := context.Background()
	x := newInboxTest(t)
	a, _, err := x.d.Library.Create(ctx, library.New{Paths: upload(t, "page.html", "<p>x</p>"), Author: library.AuthorUser})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := x.d.Library.SetNetwork(ctx, a.ID, false); err != nil {
		t.Fatal(err)
	}
	holder := &Holder{}
	holder.Publish(x.d)
	on := true
	if _, err := NewAppSettings(holder, x.ws).Update(ctx, library.SettingsPatch{ViewWidthControl: &on}); err != nil {
		t.Fatal(err)
	}
	got := []library.Change{receive(t, x.changes), receive(t, x.changes), receive(t, x.changes)}
	want := []library.Change{{ID: a.ID, Op: library.OpCreate}, {ID: a.ID, Op: library.OpUpdate}, {Op: "settings"}}
	if !slices.Equal(got, want) {
		t.Errorf("changes = %+v, want %+v", got, want)
	}
}

// pauseWatch is an InboxWatcher that tells for how long each wait may last.
type pauseWatch struct {
	fakeWatch
	pauses chan time.Duration
}

func (w pauseWatch) Next(ctx context.Context) ([]mygo.FileEvent, error) {
	deadline, _ := ctx.Deadline()
	select {
	case w.pauses <- time.Until(deadline):
	case <-ctx.Done():
	}
	return w.fakeWatch.Next(ctx)
}

// The pause before requests left by a scan are tried again doubles when it has
// passed, not with each event of the inbox.
func TestServeInboxRetryPause(t *testing.T) {
	for _, tc := range []struct {
		name   string
		first  time.Duration
		events bool
		want   []time.Duration
	}{
		{"events", time.Minute, true, []time.Duration{time.Minute, time.Minute, time.Minute, time.Minute}},
		{"timeouts", 100 * time.Millisecond, false, []time.Duration{100 * time.Millisecond, 200 * time.Millisecond, 400 * time.Millisecond}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			x := newInboxTest(t)
			x.ws.inboxRetry = tc.first
			staging := filepath.Join(x.data, "staging")
			if err := os.Chmod(staging, 0o500); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { os.Chmod(staging, 0o700) })
			x.submit(t, inbox.Request{Op: inbox.OpAdd}, "# One\n")
			watch := pauseWatch{fakeWatch{events: make(chan error)}, make(chan time.Duration, 100)}
			x.serve(t, func(context.Context, string) (InboxWatcher, error) { return watch, nil })
			for i, want := range tc.want {
				if got := receive(t, watch.pauses); got > want || got <= want*3/4 {
					t.Fatalf("pause %d = %v, want %v", i, got, want)
				}
				if tc.events {
					watch.events <- nil
				}
			}
		})
	}
}
