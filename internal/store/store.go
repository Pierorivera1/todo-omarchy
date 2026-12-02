// Package store owns the local cache, ~/.local/share/todo/todos.json.
//
// The cache is the single source the UI reads. Every read-modify-write holds
// an exclusive flock on a sibling lock file, and writes go through a temp
// file + rename so a reader (the shell plugin) never sees a half-written file.
// The lock is never held across network calls.
package store

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"syscall"

	"github.com/Pierorivera1/todo-omarchy/internal/task"
)

const (
	cacheName   = "todos.json"
	lockName    = ".todos.lock"
	maxUndo     = 20
	fileVersion = 1
)

// UndoEntry records a task as it was before one user action. Before == nil
// means the action created the task, so undoing it deletes the task again.
type UndoEntry struct {
	ID     string     `json:"id"`
	Before *task.Task `json:"before,omitempty"`
}

// Data is the whole cache file.
type Data struct {
	Version  int          `json:"version"`
	LastSync int64        `json:"lastSync,omitempty"` // unix ms of the last successful pull
	Tasks    []*task.Task `json:"tasks"`
	Undo     []UndoEntry  `json:"undo,omitempty"`
}

// PushUndo records the pre-action state of a task (nil for "created").
func (d *Data) PushUndo(id string, before *task.Task) {
	e := UndoEntry{ID: id}
	if before != nil {
		c := *before
		c.Dirty = false
		e.Before = &c
	}
	d.Undo = append(d.Undo, e)
	if len(d.Undo) > maxUndo {
		d.Undo = d.Undo[len(d.Undo)-maxUndo:]
	}
}

// Store is a handle on the cache directory.
type Store struct{ Dir string }

// DefaultDir is $TODO_DATA_DIR, else $XDG_DATA_HOME/todo, else ~/.local/share/todo.
func DefaultDir() (string, error) {
	if d := os.Getenv("TODO_DATA_DIR"); d != "" {
		return d, nil
	}
	if x := os.Getenv("XDG_DATA_HOME"); x != "" {
		return filepath.Join(x, "todo"), nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".local", "share", "todo"), nil
}

// Path is the cache file path.
func (s Store) Path() string { return filepath.Join(s.Dir, cacheName) }

// Update runs fn on the cache under an exclusive lock and saves the result
// if fn returns nil.
func (s Store) Update(fn func(*Data) error) error {
	unlock, err := s.lock()
	if err != nil {
		return err
	}
	defer unlock()
	d, err := s.read()
	if err != nil {
		return err
	}
	if err := fn(d); err != nil {
		return err
	}
	return s.write(d)
}

// Read returns a snapshot of the cache without writing it.
func (s Store) Read() (*Data, error) {
	unlock, err := s.lock()
	if err != nil {
		return nil, err
	}
	defer unlock()
	return s.read()
}

func (s Store) lock() (func(), error) {
	if err := os.MkdirAll(s.Dir, 0o700); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(filepath.Join(s.Dir, lockName), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX); err != nil {
		f.Close()
		return nil, fmt.Errorf("lock cache: %w", err)
	}
	return func() {
		syscall.Flock(int(f.Fd()), syscall.LOCK_UN)
		f.Close()
	}, nil
}

func (s Store) read() (*Data, error) {
	b, err := os.ReadFile(s.Path())
	if errors.Is(err, os.ErrNotExist) {
		return &Data{Version: fileVersion, Tasks: []*task.Task{}}, nil
	}
	if err != nil {
		return nil, err
	}
	var d Data
	if err := json.Unmarshal(b, &d); err != nil {
		return nil, fmt.Errorf("cache %s is corrupt: %w", s.Path(), err)
	}
	if d.Tasks == nil {
		d.Tasks = []*task.Task{}
	}
	return &d, nil
}

func (s Store) write(d *Data) error {
	d.Version = fileVersion
	b, err := json.MarshalIndent(d, "", " ")
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(s.Dir, ".todos-*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name()) // no-op after a successful rename
	if _, err := tmp.Write(append(b, '\n')); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Chmod(tmp.Name(), 0o600); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), s.Path())
}
