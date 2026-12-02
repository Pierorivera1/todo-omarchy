# AWS setup: overview (read this first)

You'll create everything by hand in the AWS web console. Follow the guides **in order**:

| # | Guide | What you create | About |
|---|-------|-----------------|-------|
| 1 | [01-budget-alert.md](01-budget-alert.md) | A $1/month budget with email alerts | 5 min |
| 2 | [02-dynamodb-table.md](02-dynamodb-table.md) | The `todos` table (free tier) + TTL | 10 min |
| 3 | [03-iam-policy.md](03-iam-policy.md) | A permission policy limited to that one table | 10 min |
| 4 | [04-iam-user-and-access-key.md](04-iam-user-and-access-key.md) | The `todo-sync` user and its access key | 10 min |
| 5 | [05-configure-each-machine.md](05-configure-each-machine.md) | The `[todo]` profile on the desktop **and** the laptop | 5 min per machine |
| 6 | [06-verify-and-troubleshoot.md](06-verify-and-troubleshoot.md) | Checks, plus what to do when something fails | 5 min |

Why this order? The budget goes first, so you're protected before anything exists. The table
comes before the policy, because the policy points at the table's ARN. The policy comes
before the user, so you can attach it while you create the user.

---

## What you'll end up with

```
AWS account
├── Budget        "todo-monthly"   $1/month, email alerts
├── DynamoDB      table "todos"    1 RCU / 1 WCU, TTL on "expiresAt"
└── IAM
    ├── Policy    "TodoSyncDynamoDB"   → only allows 8 actions on table "todos"
    └── User      "todo-sync"          → no console password, 1 access key
                                          policy attached directly
```

Expected cost: **$0/month.** DynamoDB's always-free tier covers 25 GB of storage and
25 read + 25 write capacity units in each region, forever (it doesn't expire after 12 months).
IAM and Budgets are free.

---

## Before you start

### 1. You need an AWS account
If you don't have one, sign up at https://aws.amazon.com/ (it asks for a card, but this
project won't charge it).

### 2. Who does what: root for the console, `todo-sync` for the app
The email you signed up with is the **root user**. It can do anything, including close
the account. In this project:

- **You** sign in to the console **as root** to click through guides 1–4. That's all root
  is used for.
- **The app** uses the access key of the `todo-sync` IAM user you create in guide 4. That
  user can only touch the `todos` table and can't sign in to the console.

> ⛔ **Never create access keys for the root user.** The root user's
> **Security credentials** page has a **Create access key** button too. Don't use it. A
> root key can't be limited by any policy, so if it leaks (a stray commit, a stolen
> laptop), someone controls your whole account and your bill. The only access key in this
> project belongs to `todo-sync`.

### 2b. MFA on the root user (optional)
MFA protects the root sign-in. Nothing in this project depends on it, so you can skip it.
AWS may still require it the next time you sign in as root. If it does, or if you
want it anyway:
1. Sign in at https://console.aws.amazon.com/ as the root user.
2. Click your **account name** in the **top-right corner** → **Security credentials**.
3. In the **Multi-factor authentication (MFA)** section, click **Assign MFA device**.
4. Give it a name (for example `root-phone-to-do`) and pick a type:
   - **Authenticator app** (recommended, works on any computer): scan the QR code with
     Google Authenticator (or Aegis, 2FAS, 1Password…), type two consecutive codes, and
     click **Add MFA**. In Google Authenticator, stay signed in to your Google account so
     the codes are backed up and a lost phone doesn't lock you out.
   - **Passkey or security key**: choose **Use a phone or tablet**, scan the QR code with
     your phone, and unlock it with its normal PIN or pattern (that's what AWS means by
     "screen lock"). ⚠️ This needs Bluetooth on the computer, because the browser checks
     that the phone is nearby.

### 3. Pick ONE region and stay in it
DynamoDB tables live in a single region. Every guide assumes you're in the same one.

- The region selector is in the **top bar, to the right**, next to your account name. It
  shows something like **N. Virginia** or **Ohio**.
- Suggestion: **US East (N. Virginia) `us-east-1`**. Latency doesn't matter for this app,
  and the free tier is the same in every region.
- **Write down the region code** (for example `us-east-1`). You'll need it in guides 3 and 5.
- On **IAM** and **Budgets** pages the selector says **Global** and you can't pick a region.
  That's expected: those services are global. The region only matters for DynamoDB
  (guide 2), where the selector becomes active again.

> ⚠️ The most common mistake: creating the table in one region, then later looking for it
> with the console set to another region. If "the table disappeared", check the region
> selector first.

### 4. Keep these values somewhere (a private note, **not** this repo)
| Value | Where you get it | Example |
|-------|------------------|---------|
| Region code | Region selector | `us-east-1` |
| Account ID (12 digits) | Top-right menu → copy icon next to "Account ID" | `123456789012` |
| Table ARN | Guide 2 | `arn:aws:dynamodb:us-east-1:123456789012:table/todos` |
| Access key ID | Guide 4 | `AKIA…` |
| Secret access key | Guide 4 (**shown only once**) | `wJalr…` |

> 🔒 Never put the access key, the secret or the account ID in the GitHub repo or in
> screenshots for LinkedIn. Blur them.

---

## A note on the console
The AWS console changes its look from time to time. If a button name in these guides is
slightly different, look for the closest match **in the same place** (left sidebar, top
right, and so on). The concepts don't change. The **search bar at the top of every console
page** (shortcut `Alt+S`) is the fastest way to jump to a service: type "DynamoDB", "IAM"
or "Budgets".
