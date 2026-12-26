package app

// The app's side of the command line: the folder it leaves requests in is
// watched, and they are applied (docs/artifacts/00-overview.md §9). What is in
// a request is checked by package inbox. The pages see what it changed through
// the change hook of the library, and what became of it through InboxApplied.

import (
	"context"
	"errors"
	"log"
	"time"

	"github.com/egoist/mygo"

	"devtools/artifacts/internal/inbox"
	"devtools/core/redact"
)

// InboxApplied tells a page what became of requests of the command line, the
// refused ones too.
var InboxApplied = mygo.NewEvent[[]inbox.Result]("InboxApplied")

// inboxRetry is the pause before the inbox is watched again after its watch
// failed or ended. A folder that cannot be watched is so read every inboxRetry.
// It is also the first pause before requests left by a scan are tried again,
// which doubles up to inboxRetryMax each time it has passed with them left.
const (
	inboxRetry    = 2 * time.Second
	inboxRetryMax = 5 * time.Minute
)

// InboxWatcher is the watch of the inbox, a *mygo.FileWatcher in the app.
type InboxWatcher interface {
	Next(context.Context) ([]mygo.FileEvent, error)
	Close() error
}

// WatchInbox watches the inbox folder, not what is in the requests.
func WatchInbox(ctx context.Context, dir string) (InboxWatcher, error) {
	w, err := mygo.WatchFiles(ctx, dir, mygo.FileWatchOptions{})
	if err != nil {
		return nil, err
	}
	return w, nil
}

// nextWithin waits for the next events, for no longer than limit when it is not
// 0. passed reports that the limit ended the wait, which is no error.
func nextWithin(ctx context.Context, watcher InboxWatcher, limit time.Duration) (passed bool, err error) {
	wait := ctx
	if limit > 0 {
		var cancel context.CancelFunc
		wait, cancel = context.WithTimeout(ctx, limit)
		defer cancel()
	}
	_, err = watcher.Next(wait)
	if errors.Is(err, context.DeadlineExceeded) && ctx.Err() == nil {
		return true, nil
	}
	return false, err
}

// ServeInbox applies the requests in the inbox of dataDir, those that wait and
// those that arrive, until ctx is done. Nothing in the inbox stops it.
func (ws *Windows) ServeInbox(ctx context.Context, applier *inbox.Applier, dataDir string,
	watch func(context.Context, string) (InboxWatcher, error)) {
	// A lasting failure is logged once, not at every event.
	var logged string
	report := func(err error) {
		if msg := redact.String(err.Error()); msg != logged && ctx.Err() == nil {
			log.Printf("inbox: %s", msg)
			logged = msg
		}
	}
	// scan reports whether something is left that may work if tried again.
	scan := func() bool {
		// The results are good even with an error, which leaves the other
		// requests for the next scan.
		results, err := applier.Scan(ctx)
		if len(results) > 0 {
			ws.applied(results)
		}
		if err != nil {
			report(err)
		}
		return err != nil
	}
	for ctx.Err() == nil {
		var watcher InboxWatcher
		dir, err := inbox.Prepare(dataDir)
		if err == nil {
			watcher, err = watch(ctx, dir)
		}
		if err != nil {
			report(err)
			scan()
		} else {
			// Watched first, then scanned: what arrives in between is an event.
			// The watch ends when the folder goes away.
			// What a scan leaves makes no event, so it is also tried again after
			// a pause.
			var pause time.Duration
			var passed bool
			for {
				switch {
				case !scan():
					pause = 0
				case pause == 0:
					pause = ws.inboxRetry
				case passed:
					pause = min(2*pause, inboxRetryMax)
				}
				if passed, err = nextWithin(ctx, watcher, pause); err != nil {
					break
				}
			}
			watcher.Close()
		}
		select {
		case <-ctx.Done():
		case <-time.After(ws.inboxRetry):
		}
	}
}
