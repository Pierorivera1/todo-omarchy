# 5. Configure each machine (desktop and laptop)

**Goal:** store the access key once in the standard AWS files, under a separate profile
named `todo`, so the `todo` binary can find it. You do this **once per machine**, and you
**don't need the `aws` CLI installed**. These are plain text files that the AWS SDK for Go
reads directly.

Do every step below on the **desktop**, then repeat them on the **laptop**.

---

## Step 1: Create the folder
Open a terminal (`Super+Enter`) and run:

```bash
mkdir -p ~/.aws
chmod 700 ~/.aws
```

`chmod 700` means only your user can open this folder.

## Step 2: Add the credentials
Open the credentials file in an editor (Omarchy ships `nvim`):

```bash
nvim ~/.aws/credentials
```

If the file already has other profiles (for example `[default]`), **leave them alone** and
add this block at the end:

```ini
[todo]
aws_access_key_id = AKIA................
aws_secret_access_key = ........................................
```

Paste your real values from guide 4. Save and quit (`Esc`, then `:wq`).

## Step 3: Add the region
```bash
nvim ~/.aws/config
```

Add this block. Note the word `profile` here; the credentials file doesn't use it:

```ini
[profile todo]
region = us-east-1
```

Use **your** region code. Save and quit.

## Step 4: Lock down the permissions
```bash
chmod 600 ~/.aws/credentials ~/.aws/config
ls -l ~/.aws
```

Both files should show `-rw-------` (only you can read or write them).

## Step 5 (later, once the app exists): check it
When the `todo` binary is built, run:

```bash
todo doctor
```

It checks: the profile exists → the credentials are valid → the table `todos` is reachable →
TTL is on for `expiresAt`. Guide 6 explains each possible error.

### Optional: check now with the AWS CLI
If you want to check before the app exists, you can install the CLI temporarily
(`sudo pacman -S aws-cli-v2`). It's only for this test; the app doesn't use it.

```bash
aws sts get-caller-identity --profile todo
# → shows "Arn": "arn:aws:iam::123456789012:user/todo-sync"

aws dynamodb describe-table --table-name todos --profile todo --query 'Table.TableStatus'
# → "ACTIVE"

aws dynamodb list-tables --profile todo
# → AccessDeniedException. That's expected! The policy only covers the todos table.
#   That error proves least privilege is working.
```

`sts get-caller-identity` works for any valid key, with no permission needed. It's the
standard way to ask "who am I?".

✅ Done (on both machines). Next: [06-verify-and-troubleshoot.md](06-verify-and-troubleshoot.md)

---

### What you learned
- The AWS SDKs look for credentials in a fixed order (the **credential provider chain**):
  environment variables → `~/.aws/credentials` / `~/.aws/config` (shared files) → SSO →
  instance roles. A named profile keeps this app's key separate from any other AWS work you
  do.
- `credentials` holds the secrets; `config` holds the settings (region, output format).
