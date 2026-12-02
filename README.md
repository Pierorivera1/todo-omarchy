# todo-omarchy

A minimalist, keyboard-driven to-do list for [Omarchy](https://omarchy.org/). It lives in
the bar and syncs between my desktop and my laptop through **AWS DynamoDB**, for **$0/month**
and with **near-zero idle cost**: no daemon, no open connection, no server.

<p align="center">
  <img src="docs/images/demo.gif" alt="The to-do panel: moving with j/k, reordering with Shift+K, checking a task, adding one with i and undoing it with u" width="560">
</p>

Built with **Go** (AWS SDK for Go v2), **DynamoDB**, **IAM**, **AWS Budgets**, an
**Omarchy shell plugin** (QML / Quickshell) and **systemd**.

## Architecture

![Architecture: on each machine an Omarchy shell plugin reads a local JSON cache written by the todo Go binary; the binary syncs with a DynamoDB table in us-east-1 through a least-privilege IAM user](docs/images/architecture.png)

Each machine runs the same three pieces. Nothing on either machine stays connected to AWS:

| Piece | What it does |
|-------|--------------|
| **Shell plugin** (`plugin/`) | Bar counter (` N`) and a keyboard panel. It only reads `~/.local/share/todo/todos.json` through a file watch, never touches the network and holds no credentials. |
| **`todo` binary** (`cmd/`, `internal/`) | A static Go binary that runs on demand and exits right away. It saves locally first, then pushes one item or pulls the whole table. |
| **Sync triggers** (`contrib/`) | Panel open, a NetworkManager hook (network up, which also covers waking up), and a systemd timer every 10 min **only on AC power**. |

## The AWS side

| Resource | Configuration | Why |
|----------|---------------|-----|
| **DynamoDB** table `todos` | Partition key `id`, **provisioned 1 RCU / 1 WCU**, auto scaling off, deletion protection on | Always-free tier (25 RCU / 25 WCU / 25 GB). On-demand would also be pennies, but provisioned makes the bill exactly $0. |
| **TTL** on `expiresAt` | Set only on tombstones, 30 days out | DynamoDB deletes old tombstones for free (TTL deletes use no write capacity). No cron job, no Lambda. |
| **IAM user** `todo-sync` | No console access, one access key, one customer-managed policy | The key lives in `~/.aws/credentials` under a `[todo]` profile on each machine. |
| **AWS Budgets** | $1/month with email alerts | A safety net, in case anything ever starts costing money. |

**Cost: $0/month.** One person's to-do list is a few hundred reads and writes a day, far
inside the free tier.

### Least privilege

The app's key can read and write items in **one table** and do nothing else. It can't even
list the account's other tables:

```json
{
  "Effect": "Allow",
  "Action": [
    "dynamodb:GetItem", "dynamodb:PutItem", "dynamodb:UpdateItem", "dynamodb:DeleteItem",
    "dynamodb:Query", "dynamodb:Scan", "dynamodb:DescribeTable", "dynamodb:DescribeTimeToLive"
  ],
  "Resource": "arn:aws:dynamodb:REGION:ACCOUNT_ID:table/todos"
}
```

### Why DynamoDB and not one JSON file on S3

With a single file, two machines that edit offline and then upload overwrite each other's
changes. In DynamoDB **every task is its own item**, so edits on different tasks never
collide. For edits to the same task, a **conditional write** settles it:

```
PutItem ... ConditionExpression: attribute_not_exists(id) OR updatedAt < :u
```

An older copy can never overwrite a newer one, even when both machines push at the same
moment.

## Sync design

- **Local-first.** The panel opens instantly from the cache and works offline. Edits that
  fail to push are marked `dirty` and retried on the next sync.
- **Per-task last-write-wins** on `updatedAt`, enforced on the client during the merge and
  on the server by the conditional write.
- **Tombstones, not deletes.** A deleted task becomes `deleted=true` with an `expiresAt`,
  so the other machine can't bring it back. TTL cleans it up 30 days later.
- **Self-cleaning list.** Checked tasks stay visible under "DONE · CLEARS TOMORROW" and
  turn into tombstones after local midnight. You can uncheck one until then.
- **Battery-aware.** The 10-minute timer has `ConditionACPower=true`, so on battery systemd
  doesn't start anything at all. The DynamoDB **Monitor** tab shows small spikes on use and
  nothing while idle.
- **Fractional ordering.** Moving a task sets its `order` to the midpoint between its new
  neighbours, so a reorder writes one item, not the whole list.

## Keys

`Super+Shift+L` opens the panel.

| Key | Action |
|-----|--------|
| `i` | New task (`Enter` adds it, `Esc` leaves insert mode) |
| `j` / `k` | Move down / up |
| `Shift+J` / `Shift+K` | Move the task down / up |
| `Space` | Check / uncheck |
| `d` | Delete |
| `u` | Undo (last 20 actions) |
| `g` / `G` | Top / bottom |
| `Esc` / `q` | Close |

<p align="center">
  <img src="docs/images/panel.png" alt="The panel open below the bar, showing open tasks and a 'Done · clears tomorrow' section" width="420">
</p>

## Setup

1. **AWS**, step by step in the console: [`docs/aws/`](docs/aws/00-overview.md). It takes
   about 20 minutes and needs no AWS CLI.
2. **Build and install** (Go 1.25+): `make install`. This installs the binary to
   `~/.local/bin/todo`, the shell plugin (enabled in the bar) and the systemd timer.
3. **Keybind:** add the line from [`contrib/hypr/bindings.lua`](contrib/hypr/bindings.lua)
   to `~/.config/hypr/bindings.lua`.
4. **Sync after wake or reconnect** (needs root): `make install-network-hook`.
5. **Check:** `todo doctor` tests the profile, the key, the table, the capacity, TTL, and
   then a real sync.

Repeat steps 2–5 on the second machine with the same access key.

## CLI

```
todo add <text...>     todo toggle|done|undone|rm <id>     todo move <id> up|down
todo list [--json]     todo count     todo undo     todo sync     todo push     todo doctor
```

`<id>` can be any unique prefix. Settings come from environment variables:
`TODO_AWS_PROFILE` (default `todo`), `TODO_TABLE` (default `todos`), `TODO_DATA_DIR`, and
`TODO_OFFLINE=1`.

## Repository layout

```
cmd/todo/          CLI entry point
internal/task/     pure rules: ordering, auto-clear, merge (unit-tested)
internal/store/    JSON cache with flock + atomic rename, undo history
internal/remote/   DynamoDB: Scan, conditional PutItem
internal/app/      operations; tests simulate two machines against a fake table
plugin/            Omarchy shell plugin (QML)
contrib/           systemd units, NetworkManager hook, Hyprland keybind
docs/aws/          console guides: budget, table, IAM policy, IAM user, machine setup
docs/DESIGN.md     every design decision, with dates
```

## License

MIT
