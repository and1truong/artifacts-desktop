package app

import (
	"errors"
	"testing"
)

func TestWebLockHeldOnlyWithoutFailure(t *testing.T) {
	var lock webLock
	if lock.held() {
		t.Error("held before any window was locked")
	}
	lock.record(nil)
	if !lock.held() {
		t.Error("not held after a window was locked")
	}
	lock.record(errors.New("no"))
	if lock.held() {
		t.Error("held after a failure")
	}
	lock.record(nil)
	if lock.held() {
		t.Error("a later success undid the failure")
	}

	var failed webLock
	failed.record(errors.New("no"))
	failed.record(nil)
	if failed.held() {
		t.Error("held after a first failure")
	}
}
