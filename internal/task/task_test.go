package task

import (
	"fmt"
	"strings"
	"testing"
	"time"
)

var day = time.Date(2026, 11, 30, 15, 0, 0, 0, time.Local)

func mk(id string, order float64) *Task {
	return &Task{ID: id, Text: id, Order: order, CreatedAt: 1, UpdatedAt: 1}
}

func ids(ts []*Task) string {
	var s []string
	for _, t := range ts {
		s = append(s, t.ID)
	}
	return strings.Join(s, ",")
}

func TestCleanText(t *testing.T) {
	cases := map[string]string{
		"  buy   milk \n":        "buy milk",
		"a\tb\r\nc":              "a b c",
		"bell\x07":               "bell",
		"<b>not markup</b>":      "<b>not markup</b>", // kept as text; the UI renders plain text
		strings.Repeat("x", 600): strings.Repeat("x", MaxTextLen),
	}
	for in, want := range cases {
		if got := CleanText(in); got != want {
			t.Errorf("CleanText(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestTouchIsStrictlyIncreasing(t *testing.T) {
	tk := &Task{UpdatedAt: Ms(day) + 5000} // clock behind the stored value
	tk.Touch(day)
	if tk.UpdatedAt != Ms(day)+5001 || !tk.Dirty {
		t.Fatalf("UpdatedAt=%d dirty=%v", tk.UpdatedAt, tk.Dirty)
	}
}

func TestAutoClearOnlyBeforeToday(t *testing.T) {
	yesterday := &Task{ID: "y", Done: true, DoneAt: Ms(day.Add(-24 * time.Hour))}
	lastNight := &Task{ID: "n", Done: true, DoneAt: Ms(StartOfDay(day).Add(-time.Minute))}
	thisMorning := &Task{ID: "m", Done: true, DoneAt: Ms(StartOfDay(day).Add(time.Minute))}
	open := &Task{ID: "o"}
	n := AutoClear([]*Task{yesterday, lastNight, thisMorning, open}, day)
	if n != 2 || !yesterday.Deleted || !lastNight.Deleted || thisMorning.Deleted || open.Deleted {
		t.Fatalf("cleared %d: y=%v n=%v m=%v o=%v", n, yesterday.Deleted, lastNight.Deleted, thisMorning.Deleted, open.Deleted)
	}
	if want := day.Add(TombstoneTTL).Unix(); yesterday.ExpiresAt != want {
		t.Fatalf("ExpiresAt = %d, want %d (seconds)", yesterday.ExpiresAt, want)
	}
}

func TestPruneExpiredKeepsDirtyAndLive(t *testing.T) {
	gone := &Task{ID: "gone", Deleted: true, ExpiresAt: day.Unix() - 1}
	unpushed := &Task{ID: "unpushed", Deleted: true, ExpiresAt: day.Unix() - 1, Dirty: true}
	fresh := &Task{ID: "fresh", Deleted: true, ExpiresAt: day.Unix() + 100}
	live := &Task{ID: "live"}
	got := ids(PruneExpired([]*Task{gone, unpushed, fresh, live}, day))
	if got != "unpushed,fresh,live" {
		t.Fatalf("got %s", got)
	}
}

func TestVisibleOrdersOpenThenDone(t *testing.T) {
	a, b, c, d := mk("a", 2), mk("b", 1), mk("c", 0), mk("d", 3)
	c.Done = true
	d.Deleted = true
	if got := ids(Visible([]*Task{a, b, c, d})); got != "b,a,c" {
		t.Fatalf("got %s", got)
	}
}

func TestTopOrder(t *testing.T) {
	done := mk("done", -10)
	done.Done = true
	if got := TopOrder([]*Task{mk("a", 3), mk("b", 1), done}); got != 0 {
		t.Fatalf("got %v", got)
	}
	if got := TopOrder(nil); got != 0 {
		t.Fatalf("empty: got %v", got)
	}
}

func TestMoveDownUpAndEdges(t *testing.T) {
	a, b, c := mk("a", 0), mk("b", 1), mk("c", 2)
	all := []*Task{a, b, c}
	if !Move(all, "a", 1, day) || ids(Visible(all)) != "b,a,c" {
		t.Fatalf("down: %s", ids(Visible(all)))
	}
	if a.Order != 1.5 || !a.Dirty || b.Dirty || c.Dirty {
		t.Fatalf("only a should change: a=%v dirty a/b/c=%v/%v/%v", a.Order, a.Dirty, b.Dirty, c.Dirty)
	}
	if !Move(all, "c", -1, day) || ids(Visible(all)) != "b,c,a" {
		t.Fatalf("up: %s", ids(Visible(all)))
	}
	if Move(all, "b", -1, day) {
		t.Fatal("moving the top task up should be a no-op")
	}
	if Move(all, "a", 1, day) {
		t.Fatal("moving the bottom task down should be a no-op")
	}
}

func TestMoveStaysInSection(t *testing.T) {
	a, b := mk("a", 0), mk("b", 1)
	b.Done = true
	if Move([]*Task{a, b}, "a", 1, day) {
		t.Fatal("an open task must not move into the done section")
	}
}

func TestMoveRenumbersOnTies(t *testing.T) {
	a, b, c := mk("a", 0), mk("b", 0), mk("c", 0)
	a.CreatedAt, b.CreatedAt, c.CreatedAt = 1, 2, 3
	all := []*Task{a, b, c}
	if !Move(all, "c", -1, day) {
		t.Fatal("move failed")
	}
	if got := ids(Visible(all)); got != "a,c,b" {
		t.Fatalf("got %s", got)
	}
}

func TestMoveManyTimesKeepsOrderConsistent(t *testing.T) {
	// Insert 100 tasks, one after another, directly below "a". Each lands in
	// half the previous gap, which exhausts float precision after ~50 and
	// must fall back to renumbering without breaking the order.
	all := []*Task{mk("a", 0), mk("b", 1)}
	want := []string{"a"}
	for i := 0; i < 100; i++ {
		x := mk(fmt.Sprintf("x%03d", i), float64(10+i))
		all = append(all, x)
		for Move(all, x.ID, -1, day) {
			if Visible(all)[1] == x {
				break
			}
		}
		want = append([]string{"a", x.ID}, want[1:]...)
	}
	want = append(want, "b")
	if got := ids(Visible(all)); got != strings.Join(want, ",") {
		t.Fatalf("order broke:\n got %s\nwant %s", got, strings.Join(want, ","))
	}
}

func TestMerge(t *testing.T) {
	localNewer := &Task{ID: "ln", Text: "local", UpdatedAt: 20}
	remoteNewerL := &Task{ID: "rn", Text: "old", UpdatedAt: 10, Dirty: true}
	same := &Task{ID: "same", UpdatedAt: 5, Dirty: true}
	unpushed := &Task{ID: "new", UpdatedAt: 7, Dirty: true}
	goneRemotely := &Task{ID: "gone", UpdatedAt: 3}

	remote := []*Task{
		{ID: "ln", Text: "remote", UpdatedAt: 10},
		{ID: "rn", Text: "new", UpdatedAt: 30},
		{ID: "same", UpdatedAt: 5},
		{ID: "other", Text: "from laptop", UpdatedAt: 1},
	}
	out := Merge([]*Task{localNewer, remoteNewerL, same, unpushed, goneRemotely}, remote)
	got := map[string]*Task{}
	for _, t := range out {
		got[t.ID] = t
	}
	if len(out) != 5 {
		t.Fatalf("want 5 tasks, got %s", ids(out))
	}
	if got["ln"].Text != "local" || !got["ln"].Dirty {
		t.Error("local newer should win and be pushed")
	}
	if got["rn"].Text != "new" || got["rn"].Dirty {
		t.Error("remote newer should win and be clean")
	}
	if got["same"].Dirty {
		t.Error("equal versions are in sync")
	}
	if !got["new"].Dirty {
		t.Error("unpushed local task must be kept")
	}
	if got["other"] == nil || got["other"].Dirty {
		t.Error("remote-only task should be added clean")
	}
	if got["gone"] != nil {
		t.Error("clean local task missing remotely should be dropped")
	}
}

func TestFind(t *testing.T) {
	all := []*Task{{ID: "abc1"}, {ID: "abc2"}, {ID: "xyz", Deleted: true}}
	if _, err := Find(all, "abc"); err == nil {
		t.Error("ambiguous prefix should fail")
	}
	if f, err := Find(all, "abc2"); err != nil || f.ID != "abc2" {
		t.Error("exact id")
	}
	if _, err := Find(all, "xyz"); err == nil {
		t.Error("deleted tasks are not findable")
	}
}

func TestNewIDIsUUIDv4(t *testing.T) {
	id := NewID()
	if len(id) != 36 || id[14] != '4' || !strings.ContainsRune("89ab", rune(id[19])) {
		t.Fatalf("bad uuid %s", id)
	}
}
