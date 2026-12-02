// Command todo is a tiny local-first to-do list that syncs through DynamoDB.
// It runs on demand and exits immediately; nothing stays resident.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/Pierorivera1/todo-omarchy/internal/app"
	"github.com/Pierorivera1/todo-omarchy/internal/remote"
	"github.com/Pierorivera1/todo-omarchy/internal/store"
	"github.com/Pierorivera1/todo-omarchy/internal/task"
)

var version = "dev"

const usage = `todo: a local-first to-do list synced through DynamoDB

Usage:
  todo add <text...>        add a task at the top
  todo toggle <id>          check / uncheck
  todo done <id>            check
  todo undone <id>          uncheck
  todo rm <id>              delete
  todo move <id> up|down    reorder within its section
  todo undo                 revert the last add/check/delete/move
  todo list [--json]        show tasks (open first, then done today)
  todo count                number of open tasks
  todo sync                 pull from DynamoDB, merge, push local changes
  todo push                 push local changes only
  todo doctor               check credentials, table and TTL
  todo path                 print the cache file path
  todo version

<id> may be any unique prefix of a task id.
--no-push (anywhere) saves locally and skips the network; the shell plugin
uses it so rapid keypresses never wait on AWS, then runs one ` + "`todo push`" + `.
Set TODO_OFFLINE=1 to never touch the network.
Env: TODO_AWS_PROFILE (default "todo"), TODO_TABLE (default "todos"),
     TODO_DATA_DIR (default ~/.local/share/todo).
`

const (
	pushTimeout = 8 * time.Second
	syncTimeout = 15 * time.Second
)

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "todo:", err)
		os.Exit(1)
	}
}

func run(args []string) error {
	noPush := false
	kept := args[:0:0]
	for _, a := range args {
		if a == "--no-push" {
			noPush = true
			continue
		}
		kept = append(kept, a)
	}
	args = kept
	if len(args) == 0 {
		args = []string{"list"}
	}
	dir, err := store.DefaultDir()
	if err != nil {
		return err
	}
	a := &app.App{Store: store.Store{Dir: dir}, Now: time.Now}
	if os.Getenv("TODO_OFFLINE") == "" {
		a.Remote = func(ctx context.Context) (app.Remote, error) { return remote.New(ctx) }
	}

	if noPush {
		pushAfter = func(*app.App) error { return nil }
	}

	cmd, rest := args[0], args[1:]
	switch cmd {
	case "add":
		t, err := a.Add(strings.Join(rest, " "))
		if err != nil {
			return err
		}
		fmt.Println(t.ID)
		return pushAfter(a)
	case "toggle", "done", "undone", "rm", "delete":
		id, err := oneArg(cmd, rest)
		if err != nil {
			return err
		}
		switch cmd {
		case "toggle":
			err = a.Toggle(id)
		case "done":
			err = a.SetDone(id, true)
		case "undone":
			err = a.SetDone(id, false)
		default:
			err = a.Remove(id)
		}
		if err != nil {
			return err
		}
		return pushAfter(a)
	case "move":
		if len(rest) != 2 || (rest[1] != "up" && rest[1] != "down") {
			return errors.New("usage: todo move <id> up|down")
		}
		dir := 1
		if rest[1] == "up" {
			dir = -1
		}
		if err := a.Move(rest[0], dir); err != nil {
			return err
		}
		return pushAfter(a)
	case "undo":
		what, err := a.Undo()
		if errors.Is(err, app.ErrNothingToUndo) {
			fmt.Println(err)
			return nil
		}
		if err != nil {
			return err
		}
		if what != "" {
			fmt.Println(what)
		}
		return pushAfter(a)
	case "list", "ls":
		return list(a, len(rest) > 0 && rest[0] == "--json")
	case "count":
		if err := a.Housekeep(); err != nil {
			return err
		}
		d, err := a.Store.Read()
		if err != nil {
			return err
		}
		n := 0
		for _, t := range task.Visible(d.Tasks) {
			if !t.Done {
				n++
			}
		}
		fmt.Println(n)
		return nil
	case "sync":
		if a.Remote == nil {
			return errors.New("TODO_OFFLINE is set")
		}
		ctx, cancel := context.WithTimeout(context.Background(), syncTimeout)
		defer cancel()
		return a.Sync(ctx)
	case "push":
		if a.Remote == nil {
			return errors.New("TODO_OFFLINE is set")
		}
		ctx, cancel := context.WithTimeout(context.Background(), syncTimeout)
		defer cancel()
		_, err := a.Push(ctx)
		return err
	case "doctor":
		return doctor(a)
	case "path":
		fmt.Println(a.Store.Path())
		return nil
	case "version", "--version", "-v":
		fmt.Println("todo", version)
		return nil
	case "help", "--help", "-h":
		fmt.Print(usage)
		return nil
	}
	return fmt.Errorf("unknown command %q (try: todo help)", cmd)
}

func oneArg(cmd string, rest []string) (string, error) {
	if len(rest) != 1 {
		return "", fmt.Errorf("usage: todo %s <id>", cmd)
	}
	return rest[0], nil
}

// pushAfter sends local changes right after a local edit. The edit is
// already saved, so a network failure is only a warning: the change stays
// marked dirty and goes out with the next push or sync.
var pushAfter = func(a *app.App) error {
	if a.Remote == nil {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), pushTimeout)
	defer cancel()
	if _, err := a.Push(ctx); err != nil {
		fmt.Fprintln(os.Stderr, "todo: saved locally; will sync later:", err)
	}
	return nil
}

func list(a *app.App, asJSON bool) error {
	if err := a.Housekeep(); err != nil {
		return err
	}
	d, err := a.Store.Read()
	if err != nil {
		return err
	}
	vis := task.Visible(d.Tasks)
	if asJSON {
		if vis == nil {
			vis = []*task.Task{}
		}
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		return enc.Encode(vis)
	}
	if len(vis) == 0 {
		fmt.Println("Nothing to do.")
		return nil
	}
	for _, t := range vis {
		box := "[ ]"
		if t.Done {
			box = "[x]"
		}
		mark := ""
		if t.Dirty {
			mark = " *"
		}
		fmt.Printf("%s %s  %s%s\n", box, t.ID[:8], t.Text, mark)
	}
	return nil
}

func doctor(a *app.App) error {
	fmt.Println("cache     ", a.Store.Path())
	if a.Remote == nil {
		fmt.Println("network    disabled (TODO_OFFLINE)")
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), syncTimeout)
	defer cancel()
	ok := true
	check := func(label string, err error, detail string) {
		if err != nil {
			ok = false
			fmt.Printf("✗ %-9s %v\n", label, err)
			return
		}
		fmt.Printf("✓ %-9s %s\n", label, detail)
	}

	c, err := remote.New(ctx)
	if err != nil {
		check("profile", err, "")
		return errors.New("doctor found problems")
	}
	check("profile", nil, fmt.Sprintf("%s (region %s)", remote.Profile(), c.Region()))
	key, err := c.CheckCredentials(ctx)
	if len(key) > 8 {
		key = key[:4] + "…" + key[len(key)-4:]
	}
	check("key", err, key)
	if err != nil {
		return errors.New("doctor found problems")
	}
	info, err := c.Describe(ctx)
	if info != nil {
		mode := fmt.Sprintf("provisioned %d RCU / %d WCU", info.ReadCapacity, info.WriteCapacity)
		if info.OnDemand {
			mode = "on-demand (not free-tier; see docs/aws/02-dynamodb-table.md)"
		}
		check("table", nil, fmt.Sprintf("%s %s, %s, ~%d items", remote.Table(), info.Status, mode, info.ItemCount))
		if err == nil {
			if info.TTLStatus == "ENABLED" && info.TTLAttribute == "expiresAt" {
				check("ttl", nil, "on (expiresAt)")
			} else {
				check("ttl", fmt.Errorf("status %q attribute %q; want ENABLED on expiresAt", info.TTLStatus, info.TTLAttribute), "")
			}
		} else {
			check("ttl", err, "")
		}
	} else {
		check("table", err, "")
	}
	if ok {
		err := a.Sync(ctx)
		check("sync", err, "pull + push OK")
	}
	if !ok {
		return errors.New("doctor found problems")
	}
	return nil
}
