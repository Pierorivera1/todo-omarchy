package app

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/Pierorivera1/todo-omarchy/internal/store"
	"github.com/Pierorivera1/todo-omarchy/internal/task"
)

// fakeTable mimics DynamoDB's conditional PutItem.
type fakeTable struct {
	mu    sync.Mutex
	items map[string]task.Task
	down  bool
}

func newTable() *fakeTable { return &fakeTable{items: map[string]task.Task{}} }

func (f *fakeTable) Put(_ context.Context, t *task.Task) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.down {
		return false, errors.New("network down")
	}
	if cur, ok := f.items[t.ID]; ok && cur.UpdatedAt >= t.UpdatedAt {
		return true, nil
	}
	c := *t
	c.Dirty = false
	f.items[t.ID] = c
	return false, nil
}

func (f *fakeTable) Get(_ context.Context, id string) (*task.Task, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if t, ok := f.items[id]; ok {
		return &t, nil
	}
	return nil, nil
}

func (f *fakeTable) ScanAll(context.Context) ([]*task.Task, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.down {
		return nil, errors.New("network down")
	}
	var out []*task.Task
	for _, t := range f.items {
		c := t
		out = append(out, &c)
	}
	return out, nil
}

type clock struct{ t time.Time }

func (c *clock) now() time.Time          { return c.t }
func (c *clock) advance(d time.Duration) { c.t = c.t.Add(d) }

// machine is one computer: its own cache dir, sharing the table and clock.
func machine(t *testing.T, tbl *fakeTable, c *clock) *App {
	return &App{
		Store:  store.Store{Dir: t.TempDir()},
		Now:    c.now,
		Remote: func(context.Context) (Remote, error) { return tbl, nil },
	}
}

func visible(t *testing.T, a *App) []*task.Task {
	t.Helper()
	d, err := a.Store.Read()
	if err != nil {
		t.Fatal(err)
	}
	return task.Visible(d.Tasks)
}

var ctx = context.Background()

func TestTwoMachinesSync(t *testing.T) {
	tbl, c := newTable(), &clock{time.Date(2026, 11, 30, 10, 0, 0, 0, time.Local)}
	desk, laptop := machine(t, tbl, c), machine(t, tbl, c)

	a, _ := desk.Add("buy milk")
	desk.Push(ctx)
	c.advance(time.Second)
	laptop.Add("write docs")
	laptop.Push(ctx)

	for _, m := range []*App{desk, laptop} {
		if err := m.Sync(ctx); err != nil {
			t.Fatal(err)
		}
		if n := len(visible(t, m)); n != 2 {
			t.Fatalf("want 2 tasks on each machine, got %d", n)
		}
	}

	// Laptop checks the task, desktop deletes another later: both survive.
	c.advance(time.Second)
	if err := laptop.SetDone(a.ID[:6], true); err != nil {
		t.Fatal(err)
	}
	laptop.Push(ctx)
	desk.Sync(ctx)
	for _, tk := range visible(t, desk) {
		if tk.ID == a.ID && !tk.Done {
			t.Fatal("check from laptop did not reach desktop")
		}
	}
}

func TestDeleteDoesNotComeBack(t *testing.T) {
	tbl, c := newTable(), &clock{time.Date(2026, 11, 30, 10, 0, 0, 0, time.Local)}
	desk, laptop := machine(t, tbl, c), machine(t, tbl, c)
	a, _ := desk.Add("temp")
	desk.Push(ctx)
	laptop.Sync(ctx)

	c.advance(time.Second)
	desk.Remove(a.ID)
	desk.Push(ctx)

	laptop.Sync(ctx) // laptop still had the live copy
	if n := len(visible(t, laptop)); n != 0 {
		t.Fatalf("deleted task came back on laptop (%d visible)", n)
	}
}

func TestOfflineEditsQueueAndWinIfNewer(t *testing.T) {
	tbl, c := newTable(), &clock{time.Date(2026, 11, 30, 10, 0, 0, 0, time.Local)}
	desk, laptop := machine(t, tbl, c), machine(t, tbl, c)
	a, _ := desk.Add("task")
	desk.Push(ctx)
	laptop.Sync(ctx)

	tbl.down = true
	c.advance(time.Second)
	laptop.SetDone(a.ID, true) // offline
	if _, err := laptop.Push(ctx); err == nil {
		t.Fatal("expected push error while offline")
	}
	tbl.down = false
	c.advance(time.Second)
	desk.Remove(a.ID) // newer than the laptop's offline check
	desk.Push(ctx)

	laptop.Sync(ctx)
	if n := len(visible(t, laptop)); n != 0 {
		t.Fatal("newer delete should beat older offline check")
	}
	if tbl.items[a.ID].Deleted != true {
		t.Fatal("table should keep the newer delete")
	}
}

func TestStalePushAdoptsRemote(t *testing.T) {
	tbl, c := newTable(), &clock{time.Date(2026, 11, 30, 10, 0, 0, 0, time.Local)}
	desk := machine(t, tbl, c)
	a, _ := desk.Add("mine")
	// Someone else wrote a newer version straight to the table.
	newer := task.Task{ID: a.ID, Text: "theirs", UpdatedAt: task.Ms(c.t) + 1000}
	tbl.items[a.ID] = newer

	desk.Push(ctx)
	v := visible(t, desk)
	if len(v) != 1 || v[0].Text != "theirs" || v[0].Dirty {
		t.Fatalf("push should adopt the newer remote copy, got %+v", v[0])
	}
}

func TestCheckedClearsNextDayEverywhere(t *testing.T) {
	tbl, c := newTable(), &clock{time.Date(2026, 11, 30, 22, 0, 0, 0, time.Local)}
	desk, laptop := machine(t, tbl, c), machine(t, tbl, c)
	a, _ := desk.Add("done tonight")
	desk.SetDone(a.ID, true)
	desk.Push(ctx)
	laptop.Sync(ctx)
	if len(visible(t, laptop)) != 1 {
		t.Fatal("checked task should stay visible the same day")
	}

	c.advance(3 * time.Hour) // past midnight
	laptop.Sync(ctx)
	if len(visible(t, laptop)) != 0 {
		t.Fatal("checked task should clear the next day")
	}
	if it := tbl.items[a.ID]; !it.Deleted || it.ExpiresAt == 0 {
		t.Fatalf("table should hold a tombstone with TTL, got %+v", it)
	}
}

func TestUndo(t *testing.T) {
	tbl, c := newTable(), &clock{time.Date(2026, 11, 30, 10, 0, 0, 0, time.Local)}
	m := machine(t, tbl, c)
	a, _ := m.Add("keep me")
	c.advance(time.Second)
	m.Remove(a.ID)
	if len(visible(t, m)) != 0 {
		t.Fatal("remove failed")
	}
	c.advance(time.Second)
	if _, err := m.Undo(); err != nil {
		t.Fatal(err)
	}
	v := visible(t, m)
	if len(v) != 1 || v[0].Text != "keep me" || v[0].Deleted {
		t.Fatal("undo should restore the deleted task")
	}
	m.Push(ctx)
	if tbl.items[a.ID].Deleted {
		t.Fatal("restored task should sync as live")
	}

	// Undo the add itself.
	if _, err := m.Undo(); err != nil {
		t.Fatal(err)
	}
	if len(visible(t, m)) != 0 {
		t.Fatal("undoing the add should remove the task")
	}
	if _, err := m.Undo(); !errors.Is(err, ErrNothingToUndo) {
		t.Fatalf("want ErrNothingToUndo, got %v", err)
	}
}

func TestConcurrentEditsDontLoseWrites(t *testing.T) {
	c := &clock{time.Date(2026, 11, 30, 10, 0, 0, 0, time.Local)}
	m := &App{Store: store.Store{Dir: t.TempDir()}, Now: c.now} // offline
	var wg sync.WaitGroup
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func() { defer wg.Done(); m.Add("x") }()
	}
	wg.Wait()
	if n := len(visible(t, m)); n != 20 {
		t.Fatalf("want 20 tasks, got %d", n)
	}
}
