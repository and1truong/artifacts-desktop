//go:build !darwin

package app

import (
	"errors"

	"github.com/egoist/mygo"
)

var errNoWebLock = errors.New("the web view cannot be locked down on this system")

// lockWebView always fails: the lock of weblock.go is made for macOS alone.
func lockWebView(*mygo.Window) error { return errNoWebLock }

func proxyNowhere(*mygo.Window) error { return errNoWebLock }
