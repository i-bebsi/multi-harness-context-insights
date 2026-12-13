package watcher

import (
	"errors"
	"fmt"
	"io/fs"
	"testing"

	"github.com/fsnotify/fsnotify"
)

func TestIsBenignWatchError(t *testing.T) {
	// A file next to a watched source (e.g. another app's SQLite -wal) can
	// vanish between the change event and fsnotify's own lstat — ENOENT noise.
	if !isBenignWatchError(fmt.Errorf("lstat /Users/x/.hermes/kanban.db-wal: %w", fs.ErrNotExist)) {
		t.Error("ENOENT-wrapped fsnotify error should be benign")
	}
	if !isBenignWatchError(fs.ErrNotExist) {
		t.Error("bare fs.ErrNotExist should be benign")
	}
	// Real watcher problems must still be logged.
	if isBenignWatchError(fsnotify.ErrNonExistentWatch) {
		t.Error("ErrNonExistentWatch must NOT be benign")
	}
	if isBenignWatchError(errors.New("fsnotify: queue buffer overflow")) {
		t.Error("unknown errors must NOT be benign")
	}
}
