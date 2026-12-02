// Package task holds the to-do data model and the pure rules that act on it:
// ordering, the "checked tasks clear the next day" rule, and the
// last-write-wins merge used by sync. Nothing here touches disk or network,
// so every rule is unit-tested in isolation.
package task

import (
	"crypto/rand"
	"fmt"
	"sort"
	"strings"
	"time"
	"unicode"
)

// TombstoneTTL is how long a deleted task is kept (locally and in DynamoDB)
// before DynamoDB's TTL removes it. It must outlive the longest time a
// machine might stay offline, or a stale copy could come back.
const TombstoneTTL = 30 * 24 * time.Hour

// MaxTextLen caps task text (in runes) so a stray paste can't bloat items.
const MaxTextLen = 500

// Task is one to-do item. The same struct is the local cache entry and the
// DynamoDB item; Dirty is local-only bookkeeping and never leaves the machine.
type Task struct {
	ID        string  `json:"id" dynamodbav:"id"`
	Text      string  `json:"text" dynamodbav:"text"`
	Done      bool    `json:"done" dynamodbav:"done"`
	DoneAt    int64   `json:"doneAt,omitempty" dynamodbav:"doneAt,omitempty"`
	Order     float64 `json:"order" dynamodbav:"order"`
	CreatedAt int64   `json:"createdAt" dynamodbav:"createdAt"`
	UpdatedAt int64   `json:"updatedAt" dynamodbav:"updatedAt"`
	Deleted   bool    `json:"deleted,omitempty" dynamodbav:"deleted"`
	ExpiresAt int64   `json:"expiresAt,omitempty" dynamodbav:"expiresAt,omitempty"` // unix SECONDS (DynamoDB TTL)
	Dirty     bool    `json:"dirty,omitempty" dynamodbav:"-"`                       // changed locally, not yet pushed
}

// Ms returns t as unix milliseconds, the unit of every timestamp except ExpiresAt.
func Ms(t time.Time) int64 { return t.UnixMilli() }

// NewID returns a random UUID v4.
func NewID() string {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		panic(err) // crypto/rand never fails on Linux
	}
	b[6] = (b[6] & 0x0f) | 0x40
	b[8] = (b[8] & 0x3f) | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])
}

// CleanText trims the text, folds every run of whitespace (including
// newlines) into one space, drops control characters, and caps the length.
func CleanText(s string) string {
	s = strings.Map(func(r rune) rune {
		if unicode.IsSpace(r) {
			return ' '
		}
		if unicode.IsControl(r) {
			return -1
		}
		return r
	}, s)
	s = strings.Join(strings.Fields(s), " ")
	if r := []rune(s); len(r) > MaxTextLen {
		s = string(r[:MaxTextLen])
	}
	return s
}

// Touch marks a task as changed now: bumps UpdatedAt (strictly increasing,
// even if the clock hasn't advanced) and flags it for push.
func (t *Task) Touch(now time.Time) {
	ms := Ms(now)
	if ms <= t.UpdatedAt {
		ms = t.UpdatedAt + 1
	}
	t.UpdatedAt = ms
	t.Dirty = true
}

// Tombstone turns the task into a delete marker that DynamoDB TTL will remove.
func (t *Task) Tombstone(now time.Time) {
	t.Deleted = true
	t.ExpiresAt = now.Add(TombstoneTTL).Unix()
	t.Touch(now)
}

// SetDone checks or unchecks the task.
func (t *Task) SetDone(done bool, now time.Time) {
	t.Done = done
	if done {
		t.DoneAt = Ms(now)
	} else {
		t.DoneAt = 0
	}
	t.Touch(now)
}

// StartOfDay is local midnight of the day containing now.
func StartOfDay(now time.Time) time.Time {
	y, m, d := now.Date()
	return time.Date(y, m, d, 0, 0, 0, 0, now.Location())
}

// AutoClear tombstones every task that was checked before today (local time).
// Tasks checked today stay visible (under "done") until tomorrow.
// It returns how many tasks it cleared.
func AutoClear(tasks []*Task, now time.Time) int {
	cutoff := Ms(StartOfDay(now))
	n := 0
	for _, t := range tasks {
		if !t.Deleted && t.Done && t.DoneAt > 0 && t.DoneAt < cutoff {
			t.Tombstone(now)
			n++
		}
	}
	return n
}

// PruneExpired drops tombstones that are already synced and past their TTL.
func PruneExpired(tasks []*Task, now time.Time) []*Task {
	out := tasks[:0]
	for _, t := range tasks {
		if t.Deleted && !t.Dirty && t.ExpiresAt > 0 && t.ExpiresAt < now.Unix() {
			continue
		}
		out = append(out, t)
	}
	return out
}

// Visible returns non-deleted tasks: open ones first (by Order), then done
// ones (by Order). This is the order the UI shows them in.
func Visible(tasks []*Task) []*Task {
	var open, done []*Task
	for _, t := range tasks {
		if t.Deleted {
			continue
		}
		if t.Done {
			done = append(done, t)
		} else {
			open = append(open, t)
		}
	}
	byOrder(open)
	byOrder(done)
	return append(open, done...)
}

func byOrder(ts []*Task) {
	sort.SliceStable(ts, func(i, j int) bool {
		if ts[i].Order != ts[j].Order {
			return ts[i].Order < ts[j].Order
		}
		return ts[i].CreatedAt < ts[j].CreatedAt
	})
}

// TopOrder is the Order value that puts a new task above every open task.
func TopOrder(tasks []*Task) float64 {
	min, any := 0.0, false
	for _, t := range tasks {
		if t.Deleted || t.Done {
			continue
		}
		if !any || t.Order < min {
			min, any = t.Order, true
		}
	}
	if !any {
		return 0
	}
	return min - 1
}

// Move shifts a task one step up (dir < 0) or down (dir > 0) among the
// visible tasks in its own section (open or done). Only the moved task's
// Order changes: it becomes the midpoint between its new neighbours, so a
// reorder is a single DynamoDB write. It returns false if the task is
// already at that edge.
func Move(tasks []*Task, id string, dir int, now time.Time) bool {
	var section []*Task
	var target *Task
	for _, t := range tasks {
		if t.ID == id && !t.Deleted {
			target = t
		}
	}
	if target == nil || dir == 0 {
		return false
	}
	for _, t := range tasks {
		if !t.Deleted && t.Done == target.Done {
			section = append(section, t)
		}
	}
	byOrder(section)
	i := indexOf(section, target)
	j := i + sign(dir)
	if j < 0 || j >= len(section) {
		return false
	}
	// After the move the task sits between section[j] and the one past it.
	s := sign(dir)
	a := section[j].Order
	newOrder := a + float64(s)
	ok := true
	if k := j + s; k >= 0 && k < len(section) {
		b := section[k].Order
		newOrder = (a + b) / 2
		ok = newOrder != a && newOrder != b // false on ties or an exhausted float gap
	}
	if !ok {
		// Rare: renumber the whole section, which writes several items.
		renumber(section, target, j, now)
		return true
	}
	target.Order = newOrder
	target.Touch(now)
	return true
}

// renumber assigns 0,1,2… to the section with target placed at position j.
func renumber(section []*Task, target *Task, j int, now time.Time) {
	rest := make([]*Task, 0, len(section))
	for _, t := range section {
		if t != target {
			rest = append(rest, t)
		}
	}
	ordered := append(rest[:j:j], append([]*Task{target}, rest[j:]...)...)
	for i, t := range ordered {
		if t.Order != float64(i) {
			t.Order = float64(i)
			t.Touch(now)
		}
	}
}

func indexOf(ts []*Task, t *Task) int {
	for i, x := range ts {
		if x == t {
			return i
		}
	}
	return -1
}

func sign(n int) int {
	if n < 0 {
		return -1
	}
	return 1
}

// Merge folds the full remote table into the local list (last write wins on
// UpdatedAt, per task) and returns the new local list.
//
//   - remote newer (or unknown locally) → take remote, clean.
//   - same UpdatedAt                    → already in sync, clean.
//   - local newer                       → keep local, dirty (push it).
//   - local only, dirty                 → keep, will be pushed.
//   - local only, clean                 → it was in sync once and is gone
//     remotely (TTL removed its tombstone), so drop it.
func Merge(local, remote []*Task) []*Task {
	byID := make(map[string]*Task, len(local))
	for _, t := range local {
		byID[t.ID] = t
	}
	seen := make(map[string]bool, len(remote))
	out := make([]*Task, 0, len(remote)+len(local))
	for _, r := range remote {
		seen[r.ID] = true
		l, ok := byID[r.ID]
		switch {
		case !ok || r.UpdatedAt > l.UpdatedAt:
			c := *r
			c.Dirty = false
			out = append(out, &c)
		case r.UpdatedAt == l.UpdatedAt:
			l.Dirty = false
			out = append(out, l)
		default:
			l.Dirty = true
			out = append(out, l)
		}
	}
	for _, l := range local {
		if !seen[l.ID] && l.Dirty {
			out = append(out, l)
		}
	}
	return out
}

// Find returns the non-deleted task whose ID equals id or uniquely starts with it.
func Find(tasks []*Task, id string) (*Task, error) {
	var match *Task
	for _, t := range tasks {
		if t.Deleted {
			continue
		}
		if t.ID == id {
			return t, nil
		}
		if id != "" && strings.HasPrefix(t.ID, id) {
			if match != nil {
				return nil, fmt.Errorf("id prefix %q is ambiguous", id)
			}
			match = t
		}
	}
	if match == nil {
		return nil, fmt.Errorf("no task with id %q", id)
	}
	return match, nil
}
