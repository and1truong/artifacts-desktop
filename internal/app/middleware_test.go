package app

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log"
	"os"
	"strings"
	"testing"

	"github.com/egoist/mygo"

	"devtools/core/projects"
)

var fakeKey = "sk-ant-" + "api03-notARealKey"

func TestRedactErrors(t *testing.T) {
	call := mygo.CallInfo{Method: "Service.Method"}

	t.Run("result passes through", func(t *testing.T) {
		got, err := RedactErrors(context.Background(), call, func(context.Context) (any, error) { return "ok", nil })
		if got != "ok" || err != nil {
			t.Errorf("%v, %v", got, err)
		}
	})

	t.Run("error is redacted", func(t *testing.T) {
		_, err := RedactErrors(context.Background(), call, func(context.Context) (any, error) {
			return nil, errors.New("claude failed: " + fakeKey)
		})
		if err == nil || err.Error() != "claude failed: ***" {
			t.Errorf("error = %v", err)
		}
	})

	// The validation errors of the app name what the user typed; anything else
	// is masked, also around such an error.
	t.Run("a refused tag is named", func(t *testing.T) {
		tag := strings.Repeat("a", 41)
		_, err := RedactErrors(context.Background(), call, func(context.Context) (any, error) {
			_, err := projects.NormalizeTags([]string{tag})
			return nil, err
		})
		if want := `tag "` + tag + `" longer than 40 chars`; err == nil || err.Error() != want {
			t.Errorf("error = %v, want %s", err, want)
		}
	})

	t.Run("a wrapped system error is masked", func(t *testing.T) {
		_, err := RedactErrors(context.Background(), call, func(context.Context) (any, error) {
			cause := &os.PathError{Op: "open", Path: "/tmp/" + fakeKey, Err: os.ErrPermission}
			return nil, fmt.Errorf("saving: %w", cause)
		})
		if err == nil || err.Error() != "saving: open /tmp/***: permission denied" {
			t.Errorf("error = %v", err)
		}
	})

	t.Run("panic is recovered and redacted, also in the log", func(t *testing.T) {
		var logged bytes.Buffer
		log.SetOutput(&logged)
		defer log.SetOutput(os.Stderr)

		got, err := RedactErrors(context.Background(), call, func(context.Context) (any, error) {
			panic("boom " + fakeKey)
		})
		if got != nil || err == nil || err.Error() != "panic: boom ***" {
			t.Errorf("%v, %v", got, err)
		}
		if strings.Contains(logged.String(), "notARealKey") || !strings.Contains(logged.String(), "Service.Method") {
			t.Errorf("log = %q", logged.String())
		}
	})
}
