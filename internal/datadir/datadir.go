// Package datadir says where the data of the Artifacts app is
// (docs/artifacts/00-overview.md §4). The app and its CLI both ask it, so it
// imports no MyGo, and it does no I/O of its own.
package datadir

import (
	"fmt"
	"path/filepath"
	"strings"
)

// Env is the variable that overrides the data directory.
const Env = "ART_DATA_DIR"

// Override returns the directory ART_DATA_DIR names, cleaned, and whether the
// variable is set (a blank value is not). It must be absolute: a relative one
// would depend on where the program was started from, and is an error.
func Override(getenv func(string) string) (dir string, set bool, err error) {
	dir = getenv(Env)
	if strings.TrimSpace(dir) == "" {
		return "", false, nil
	}
	if !filepath.IsAbs(dir) {
		return "", true, fmt.Errorf("data directory: %s must be an absolute path, not %q", Env, dir)
	}
	return filepath.Clean(dir), true, nil
}

// Resolve returns the override, or else what userData returns. userData is only
// called without the override, as asking the system for the directory may
// create it.
func Resolve(getenv func(string) string, userData func() (string, error)) (string, error) {
	if dir, set, err := Override(getenv); set {
		return dir, err
	}
	dir, err := userData()
	if err != nil {
		return "", fmt.Errorf("data directory: %w", err)
	}
	return filepath.Abs(dir)
}
