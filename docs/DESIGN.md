# To-do for Omarchy: design and decisions

A lightweight personal to-do list for Omarchy (Hyprland on Arch). It syncs between two
machines (desktop PC and laptop) through AWS DynamoDB. It is built for my own use first,
and is meant to be published on GitHub and LinkedIn as a portfolio project (AWS + Go +
an Omarchy shell plugin).

Status: **v0.1 working on both machines** (desktop + laptop, sync tested both ways on
2026-12-01). See "Open decisions" at the bottom.

---

## 1. Goals and constraints

- For personal use only. No OAuth, no Cognito and no sign-in flow.
- It syncs automatically, but costs almost nothing while idle. RAM and battery use at idle
  should be close to zero, especially on the laptop.
- It looks and feels native to Omarchy, in the same minimalist style as my Pomodoro plugin
  (`~/.config/omarchy/plugins/pierooo.pomodoro`,
  https://github.com/Pierorivera1/pomodoro-omarchy).
- It should cost $0 a month on AWS.

## 2. Important correction: there is no Waybar

The original plan was for a "Waybar module". This Omarchy install (4.5) **doesn't use
Waybar**. The bar, notifications and popups all run inside one long-running Quickshell
process, `omarchy-shell`, which is extended with **shell plugins** (QML) in
`~/.config/omarchy/plugins/<id>/`. The Pomodoro is one of these plugins.

As a result:
- The bar counter (` 3`) is a **shell plugin bar widget**, not a Waybar module.
- The UI can be a panel inside that same shell, which is option B below.

## 3. Architecture

```
┌──────────── each machine ────────────┐
│                                      │
│  Omarchy shell plugin (QML)          │      ┌──────────── AWS ────────────┐
│   ├─ bar widget:  3                 │      │                             │
│   └─ panel (if UI option B)          │      │  DynamoDB table "todos"     │
│        │ reads / watches             │      │  provisioned 1 RCU / 1 WCU  │
│        ▼                             │      │  TTL on "expiresAt"         │
│  ~/.local/share/todo/todos.json  ◄───┼──────┤                             │
│        ▲ writes                      │ push │  IAM user "todo-sync"       │
│        │                             │ pull │  (access key, least priv.)  │
│  `todo` binary (Go, AWS SDK v2) ─────┼──────►                             │
│   runs on demand, exits right away   │      │  Budget alert at $1         │
└──────────────────────────────────────┘      └─────────────────────────────┘
```

### AWS (I set this up by hand in the console; see `docs/aws/`)
- **DynamoDB** table `todos` with partition key `id` (String). Provisioned capacity is
  1 RCU and 1 WCU with **auto scaling off**, which keeps it inside the always-free tier
  (25 GB, 25 RCU, 25 WCU). Deletion protection is on. **TTL** is on, using the attribute
  `expiresAt`.
- **IAM user** `todo-sync` has no console access. It has one long-lived access key and one
  customer-managed policy that is limited to this single table.
- **Budget**: a monthly cost budget of $1 with email alerts.
- **Credentials** go in `~/.aws/credentials` under the profile `[todo]`, set up once on each
  machine. There's no SSO, because SSO sessions expire.
- S3 was rejected because a single JSON file means the two machines overwrite each other.
  DynamoDB writes each item separately, so that doesn't happen.

### Data model (one DynamoDB item per task)

| Attribute   | Type    | Notes |
|-------------|---------|-------|
| `id`        | String  | UUID v4, partition key |
| `text`      | String  | Task text |
| `done`      | Boolean | Checked or not |
| `doneAt`    | Number  | Unix ms when checked, or absent/0 |
| `order`     | Number  | Fractional index used for manual ordering (see 6) |
| `createdAt` | Number  | Unix ms |
| `updatedAt` | Number  | Unix ms. Last write wins on this field |
| `deleted`   | Boolean | Tombstone, so deletes don't come back from the other machine |
| `expiresAt` | Number  | Unix **seconds**, set only on tombstones. DynamoDB TTL removes the item later |

### Local-first sync (no daemon, no open connection)
- The UI and the bar widget read **only** the local cache, `~/.local/share/todo/todos.json`.
  They never touch the network themselves.
- **Push**: when you add, check, uncheck, reorder, edit or delete a task, that one item is
  written (`todo` runs, does one `PutItem` and exits).
- **Pull** (`todo sync`, a `Scan` of the small table plus a merge):
  - when the to-do panel opens. The cached list shows right away and the sync runs in the
    background;
  - once after resume from sleep, through a small systemd unit tied to `suspend.target`;
  - once when the network comes up, through a NetworkManager dispatcher script (this
    machine runs NetworkManager);
  - optionally every 10 min through a systemd user timer with `ConditionACPower=true`, so
    it **never runs on battery**.
- **Conflicts** are resolved per task: the newer `updatedAt` wins. Deletes are tombstones.
- Accepted trade-off: changes show up on the other machine on its next open, wake or
  reconnect, not instantly.
- Pushes that fail while offline are queued in the cache (marked `dirty`) and retried on the
  next sync.

### Auto-clearing checked tasks
Checked tasks disappear automatically **the day after** they were checked:

1. Checking a task sets `done=true` and `doneAt=now`. Unchecking clears `doneAt`, so you can
   undo it any time that same day.
2. Every time `todo` runs (open, sync, or any command), tasks with `done=true` and `doneAt`
   before **today's local midnight** are turned into tombstones (`deleted=true`, plus
   `expiresAt = now + 30 days`) and pushed. The panel shows them under
   "DONE · CLEARS TOMORROW" until then.
3. **DynamoDB TTL** deletes the tombstones from the table about 30 days later, for free (TTL
   deletes use no write capacity). This keeps the table small forever, with no cron job and
   no Lambda.

Why not let TTL delete the checked tasks directly? TTL timing isn't exact (it can take up to
a few days), and the local caches wouldn't find out. The client-side rule makes the timing
exact on both machines, and TTL only does the cleanup.

### The `todo` binary (Go) — `cmd/todo`, `internal/`
A single static binary (~10 MB), run on demand. It uses AWS SDK for Go v2 (DynamoDB
only) and never shells out to the `aws` CLI.

```
todo add <text...>        todo toggle|done|undone|rm <id>     todo move <id> up|down
todo undo                 todo list [--json]                  todo count
todo sync                 # pull (Scan) + merge + push dirty + auto-clear
todo push                 # push dirty only
todo doctor               # profile, key, table, capacity, TTL, then a real sync
todo path | version | help
--no-push                 # any edit: save locally only (used by the shell plugin)
```
`<id>` can be any unique prefix of a task id. There's no config file. Settings come from
environment variables: `TODO_AWS_PROFILE` (default `todo`), `TODO_TABLE` (default `todos`),
`TODO_DATA_DIR`, and `TODO_OFFLINE=1`. The region comes from the AWS profile.

Code layout:
- `internal/task`: pure rules (ordering, auto-clear, merge), unit-tested.
- `internal/store`: the cache file, using flock and atomic rename. It also holds the undo
  history (last 20 actions).
- `internal/remote`: DynamoDB. A conditional `PutItem` (`updatedAt < :new`) enforces
  last-write-wins on the server too.
- `internal/app`: the operations. It saves locally first, then talks to the network
  without holding the lock. Tests simulate two machines against a fake table.

### The shell plugin — `plugin/` (id `pierooo.todo`)
- A bar widget showing ` N`, plus a `KeyboardPanel` dropdown. Its content is built on first
  open and then kept, which is Omarchy's convention.
- It reads the cache with `FileView` + `watchChanges`, so it doesn't poll. It never writes
  data and holds no AWS credentials.
- Edits run `todo --no-push …` one at a time. `todo push` runs 1.5 s after the last edit,
  or when the panel closes. Opening the panel runs `todo sync`.
- Panel contents (minimal, per the user): a small "TO-DO" tag, the input (**only while
  inserting**), the OPEN tasks, and "DONE · CLEARS TOMORROW". There's **no** title, no
  stats line and no key hints. A muted "not synced" note appears only when the last
  push/sync failed.
- Install: `make install-plugin` copies `plugin/` to
  `~/.config/omarchy/plugins/pierooo.todo`. Copies are required, because the shell rejects
  symlinked plugins.

### Sync triggers — `contrib/`
- `todo-sync.timer` → `todo-sync.service` (systemd **user** units) every 10 min on the
  wall clock (`OnCalendar=*:0/10`, so skipped runs never stop the schedule), with
  `ConditionACPower=true`, so systemd starts nothing on battery.
- `90-todo-sync`: a NetworkManager dispatcher hook (root, `make install-network-hook`). On
  `up` or full connectivity, it starts the user unit `todo-sync-now.service`.
  NetworkManager re-activates connections after suspend, so one hook covers both "resumed"
  and "network back".

## 4. Keybindings (vim style)

Inside the to-do window or panel:

| Key | Action |
|-----|--------|
| `i` | Insert a new task (focus the input). `Enter` adds it, `Esc` goes back to "normal mode" |
| `j` / `k` | Move the cursor down / up |
| `Shift+J` / `Shift+K` | Move the selected task down / up (reorder) |
| `Space` / `Enter` | Check or uncheck the selected task |
| `d` | Delete the selected task |
| `u` | Undo the last add, check, delete or move (last 20 actions) |
| `Esc` / `q` | Close |
| `g` / `G` | Jump to the top / bottom (extra) |
| `x` / `Delete` | Also delete (Omarchy panel default) |

**Conflict check (done 2026-11-30):**
- Hyprland only gets keys that use `SUPER`. Plain `j/k/d/i` and `Shift+J/K` only reach the
  focused window or panel, so there are no global conflicts. The only nearby global bind is
  `SUPER+SHIFT+K` (T3 Code), and it needs Super.
- In the Omarchy shell, the standard `PanelKeyCatcher` already maps `j/k` to cursor
  movement. It maps `Ctrl+J/K` to reorder (Omarchy's own convention) and `x`/`Delete` to
  delete. `Shift+J/K` arrive as the text "J"/"K" and nothing else uses them, so we handle
  them ourselves. We'll support **both** `Shift+J/K` and `Ctrl+J/K` for reordering.
  `d` is handled as a text key.
- While typing in the input (insert mode), the key catcher is blocked, so typing "j", "k"
  or "d" in a task's text works normally.
- In a terminal UI (option A), `Shift+J` simply arrives as `J`. No conflict there either.

**Global shortcut to open it: `SUPER+SHIFT+L`.** Checked against the live Hyprland binds
(`hyprctl binds`) on 2026-11-30, and it's free. `SUPER+SHIFT+T` is taken by Omarchy's
"Activity" (btop). Other nearby binds on L: `SUPER+L` cycles the layout, `SUPER+ALT+L` cycles
it back, and `SUPER+CTRL+L` locks the screen.

### Ordering
`order` is a fractional index. Moving a task with `Shift+J/K` sets its `order` to the
midpoint between its new neighbours, so **only that one item is written**, not the whole
list. New tasks go to the top.

## 5. Omarchy integration
- **Bar widget** (shell plugin): shows ` N` for open tasks. Clicking it opens the list.
  It reads the cache with Quickshell's `FileView` and its `watchChanges`, so it doesn't poll.
- **Keybind**: `SUPER+SHIFT+L` toggles the panel with `omarchy-shell shell toggle <plugin-id>`.
- **Theme**: follows the current Omarchy theme live (`Color.*` and `Style.*` in QML; a TUI
  uses the terminal's colours).
- **Install**, like the Pomodoro: `omarchy plugin add https://github.com/Pierorivera1/<repo>.git --enable`.

## 6. Publishing (GitHub + LinkedIn)
- A public repo with a README that has screenshots, an architecture diagram, the cost
  ($0/month) and the "why DynamoDB over S3" reasoning.
- This should be focused on the aws part 
- `docs/aws/` doubles as the setup guide for anyone else.
- **Never commit credentials.** The `.gitignore` covers `.env`, `*.csv` (the access key
  download) and `config.toml`. Keep account IDs out of screenshots.
- Highlight: AWS (DynamoDB, IAM least privilege, TTL, Budgets), Go, an Omarchy shell plugin
  (QML), systemd, and the local-first sync design.

## 7. Decisions log
| Date | Decision |
|------|----------|
| 2026-11-30 | DynamoDB (single table, provisioned 1/1, free tier) + IAM user with access key + $1 budget |
| 2026-11-30 | Local-first JSON cache, push on change, pull on open/wake/network-up, AC-only timer |
| 2026-11-30 | **Go** for the `todo` binary (AWS SDK for Go v2) |
| 2026-11-30 | Minimalist style matching the Pomodoro plugin |
| 2026-11-30 | Checked tasks auto-clear the day after (client-side rule + DynamoDB TTL on tombstones) |
| 2026-11-30 | Vim keys: `i`, `j/k`, `Shift+J/K`, `d` (+ `Space` to check, `u` to undo) |
| 2026-11-30 | AWS resources are created **by hand in the console** following `docs/aws/` (no setup script) |
| 2026-11-30 | No Waybar on this system → bar counter is an Omarchy shell plugin widget |
| 2026-11-30 | `u` undo included |
| 2026-11-30 | Global keybind `SUPER+SHIFT+L` (free; `SUPER+SHIFT+T` is btop) |
| 2026-11-30 | Region `us-east-1` |
| 2026-11-30 | Panel shows no title, no stats line, no key hints. The input appears only after `i` |
| 2026-11-30 | Plugin placed in bar `centerEnd`, next to the Pomodoro. Keybind uses `{ panel = "pierooo.todo" }` |
| 2026-11-30 | Go toolchain installed with `mise` (no sudo). The binary goes in `~/.local/bin/todo` |
| 2026-11-30 | Policy adds `dynamodb:DescribeTimeToLive` (read-only) so `todo doctor` can check TTL |
| 2026-11-30 | UI: **option B, Omarchy shell plugin panel** (user's preference, pending the RAM answer). Confirmed. |
| 2026-11-30 | Root is used only for console setup and never gets access keys. Root MFA is optional (skip unless AWS requires it); if used, Google Authenticator. The app uses only the `todo-sync` key |
| 2026-12-01 | NetworkManager hook installed on **both** machines (closes open decision 2) |
| 2026-12-01 | Timer uses `OnCalendar=*:0/10` instead of `OnUnitActiveSec`, so runs skipped on battery can't stall it |
| 2026-12-01 | Repo made **public**. Commits use the GitHub noreply email (history rewritten before going public). Secret scanning + push protection on |
| 2026-12-01 | README: demo GIF + panel shot recorded from demo tasks with an offline wrapper; architecture diagram made with caru-ini/stack-diagram (light), source in `docs/images/architecture.html` |
| 2026-12-01 | Plugin layout (open decision 1) left as `plugin/` for now; Piero handles Omarchy plugin publishing later |

## 8. Open decisions
1. Publishing layout. `omarchy plugin add <repo>` needs `manifest.json` at the repo root.
   Options: (a) a separate repo for the plugin, or (b) move `plugin/` to the root of this
   repo.
