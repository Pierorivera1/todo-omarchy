# todo-omarchy

A minimalist, keyboard-driven to-do list for [Omarchy](https://omarchy.org/). It lives in
the bar and syncs between my desktop and my laptop through **AWS DynamoDB**, for **$0/month**
and with **near-zero idle cost**: no daemon, no open connection, no server.

> Status: work in progress. Screenshots coming.

## How it works

```
 Omarchy shell plugin (QML)          todo (Go, AWS SDK v2)              AWS
 ───────────────────────────         ─────────────────────         ───────────────────
  bar:  N  ── click / Super+Shift+L                                  DynamoDB "todos"
  panel reads  ~/.local/share/todo/todos.json  ◄── writes ──┐         1 RCU / 1 WCU
  (file watch, no polling)                                   │         TTL on expiresAt
  key press ──► todo --no-push toggle <id>  ─────────────────┤
  1.5 s idle ─► todo push   ── conditional PutItem ──────────┼──────►  IAM user todo-sync
  panel open ─► todo sync   ── Scan + merge ◄────────────────┘         (1 table, 8 actions)
                                                                      Budget alert $1
```

- **Local-first.** The UI only reads a local JSON cache, so it opens instantly and works
  offline. Edits that fail to push are queued and retried.
- **Per-item last-write-wins.** Every task is its own DynamoDB item. A conditional write
  (`updatedAt < :new`) means an older copy can never overwrite a newer one, even when both
  machines push at once. Deletes are tombstones, so a task doesn't come back from the other
  machine.
- **Self-cleaning.** Checked tasks disappear the next day. DynamoDB **TTL** then removes the
  tombstones 30 days later, for free and with no cron job or Lambda.
- **Battery-aware.** It syncs on panel open, after resume or reconnect (a NetworkManager
  hook), and every 10 min **only on AC power** (`ConditionACPower=true`).
- **Least privilege.** The app's IAM user can read and write items in one table and do
  nothing else.

## Keys

`i` new task · `j`/`k` move · `Shift+J`/`Shift+K` reorder · `Space` check · `d` delete ·
`u` undo · `Esc` close

## Setup

1. AWS (console, step by step): [`docs/aws/`](docs/aws/00-overview.md)
2. Build and install: `make install` (binary, shell plugin enabled in the bar, systemd timer)
3. Keybind: add the line from [`contrib/hypr/bindings.lua`](contrib/hypr/bindings.lua) to
   `~/.config/hypr/bindings.lua` (`SUPER+SHIFT+L` toggles the panel)
4. Optional, with root: `make install-network-hook` (sync after resume)
5. Check: `todo doctor`

Design notes and decisions: [`docs/DESIGN.md`](docs/DESIGN.md).

## License

MIT
