// Package app wires the pure task rules, the local store and DynamoDB into
// the operations the CLI exposes. Every operation first saves locally (so
// the UI updates instantly) and only then talks to the network, without
// holding the cache lock.
package app

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/Pierorivera1/todo-omarchy/internal/store"
	"github.com/Pierorivera1/todo-omarchy/internal/task"
)

// Remote is the subset of DynamoDB the app needs (faked in tests).
type Remote interface {
	Put(ctx context.Context, t *task.Task) (stale bool, err error)
	Get(ctx context.Context, id string) (*task.Task, error)
	ScanAll(ctx context.Context) ([]*task.Task, error)
}

// App holds the dependencies of every operation.
type App struct {
	Store  store.Store
	Now    func() time.Time
	Remote func(ctx context.Context) (Remote, error) // nil = offline
}

// ErrNothingToUndo is returned by Undo when the history is empty.
var ErrNothingToUndo = errors.New("nothing to undo")

// mutate applies the housekeeping rules and fn under one lock and save.
func (a *App) mutate(fn func(d *store.Data, now time.Time) error) error {
	now := a.Now()
	return a.Store.Update(func(d *store.Data) error {
		task.AutoClear(d.Tasks, now)
		d.Tasks = task.PruneExpired(d.Tasks, now)
		if fn == nil {
			return nil
		}
		return fn(d, now)
	})
}

// Add creates a task at the top of the open list.
func (a *App) Add(text string) (*task.Task, error) {
	text = task.CleanText(text)
	if text == "" {
		return nil, errors.New("task text is empty")
	}
	var created task.Task
	err := a.mutate(func(d *store.Data, now time.Time) error {
		t := &task.Task{
			ID:        task.NewID(),
			Text:      text,
			Order:     task.TopOrder(d.Tasks),
			CreatedAt: task.Ms(now),
		}
		t.Touch(now)
		d.Tasks = append(d.Tasks, t)
		d.PushUndo(t.ID, nil)
		created = *t
		return nil
	})
	return &created, err
}

// edit finds a visible task, records it for undo, and lets fn change it.
func (a *App) edit(id string, fn func(t *task.Task, d *store.Data, now time.Time) error) error {
	return a.mutate(func(d *store.Data, now time.Time) error {
		t, err := task.Find(d.Tasks, id)
		if err != nil {
			return err
		}
		before := *t
		if err := fn(t, d, now); err != nil {
			return err
		}
		if t.UpdatedAt != before.UpdatedAt {
			d.PushUndo(t.ID, &before)
		}
		return nil
	})
}

// SetDone checks (done=true) or unchecks a task.
func (a *App) SetDone(id string, done bool) error {
	return a.edit(id, func(t *task.Task, _ *store.Data, now time.Time) error {
		if t.Done != done {
			t.SetDone(done, now)
		}
		return nil
	})
}

// Toggle flips a task between open and done.
func (a *App) Toggle(id string) error {
	return a.edit(id, func(t *task.Task, _ *store.Data, now time.Time) error {
		t.SetDone(!t.Done, now)
		return nil
	})
}

// Remove deletes a task (as a tombstone, so it syncs).
func (a *App) Remove(id string) error {
	return a.edit(id, func(t *task.Task, _ *store.Data, now time.Time) error {
		t.Tombstone(now)
		return nil
	})
}

// Move shifts a task one step up (dir<0) or down (dir>0) within its section.
func (a *App) Move(id string, dir int) error {
	return a.edit(id, func(t *task.Task, d *store.Data, now time.Time) error {
		task.Move(d.Tasks, t.ID, dir, now)
		return nil
	})
}

// Undo reverts the most recent add, check/uncheck, delete or move.
func (a *App) Undo() (string, error) {
	var what string
	err := a.mutate(func(d *store.Data, now time.Time) error {
		if len(d.Undo) == 0 {
			return ErrNothingToUndo
		}
		e := d.Undo[len(d.Undo)-1]
		d.Undo = d.Undo[:len(d.Undo)-1]

		var cur *task.Task
		for _, t := range d.Tasks {
			if t.ID == e.ID {
				cur = t
			}
		}
		if e.Before == nil { // undo an add
			if cur != nil && !cur.Deleted {
				cur.Tombstone(now)
				what = "removed " + quote(cur.Text)
			}
			return nil
		}
		restored := *e.Before
		if cur != nil {
			restored.UpdatedAt = cur.UpdatedAt
		}
		restored.Touch(now) // newer than anything either machine has seen
		if cur != nil {
			*cur = restored
		} else {
			d.Tasks = append(d.Tasks, &restored)
		}
		what = "restored " + quote(restored.Text)
		return nil
	})
	return what, err
}

func quote(s string) string { return fmt.Sprintf("%q", s) }

// Housekeep applies auto-clear and pruning without any other change.
func (a *App) Housekeep() error { return a.mutate(nil) }

// Push sends every dirty task to DynamoDB. A task the table already holds
// a newer copy of is replaced locally by that copy instead.
func (a *App) Push(ctx context.Context) (int, error) {
	if a.Remote == nil {
		return 0, nil
	}
	snap, err := a.Store.Read()
	if err != nil {
		return 0, err
	}
	var dirty []task.Task
	for _, t := range snap.Tasks {
		if t.Dirty {
			dirty = append(dirty, *t)
		}
	}
	if len(dirty) == 0 {
		return 0, nil
	}
	r, err := a.Remote(ctx)
	if err != nil {
		return 0, err
	}
	pushed := map[string]int64{}     // id -> UpdatedAt that is now in DynamoDB
	newer := map[string]*task.Task{} // id -> remote copy that beat ours
	var firstErr error
	for i := range dirty {
		t := &dirty[i]
		stale, err := r.Put(ctx, t)
		if err != nil {
			if firstErr == nil {
				firstErr = err
			}
			continue
		}
		if !stale {
			pushed[t.ID] = t.UpdatedAt
			continue
		}
		rt, err := r.Get(ctx, t.ID)
		if err != nil {
			if firstErr == nil {
				firstErr = err
			}
			continue
		}
		if rt != nil {
			newer[t.ID] = rt
		}
	}
	if len(pushed) > 0 || len(newer) > 0 {
		err := a.Store.Update(func(d *store.Data) error {
			for i, t := range d.Tasks {
				if at, ok := pushed[t.ID]; ok && t.UpdatedAt == at {
					t.Dirty = false
				}
				if rt, ok := newer[t.ID]; ok && rt.UpdatedAt >= t.UpdatedAt {
					c := *rt
					c.Dirty = false
					d.Tasks[i] = &c
				}
			}
			return nil
		})
		if err != nil && firstErr == nil {
			firstErr = err
		}
	}
	return len(pushed), firstErr
}

// Sync pulls the whole table, merges it into the cache, and pushes local changes.
func (a *App) Sync(ctx context.Context) error {
	if a.Remote == nil {
		return errors.New("offline: no remote configured")
	}
	if err := a.Housekeep(); err != nil {
		return err
	}
	r, err := a.Remote(ctx)
	if err != nil {
		return err
	}
	remote, err := r.ScanAll(ctx)
	if err != nil {
		return err
	}
	now := a.Now()
	err = a.Store.Update(func(d *store.Data) error {
		d.Tasks = task.Merge(d.Tasks, remote)
		// Housekeeping again: a task the other machine checked yesterday
		// may have just arrived.
		task.AutoClear(d.Tasks, now)
		d.Tasks = task.PruneExpired(d.Tasks, now)
		d.LastSync = task.Ms(now)
		return nil
	})
	if err != nil {
		return err
	}
	_, err = a.Push(ctx)
	return err
}
