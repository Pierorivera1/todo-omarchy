# 6. Verify and troubleshoot

## Final checklist
Go through this in the console:

- [ ] **Budgets** → `todo-monthly` exists, $1.00, with your email.
- [ ] **DynamoDB** (correct region!) → **Tables** → `todos` is **Active**.
  - [ ] **Overview** tab → Capacity mode **Provisioned**, read 1 / write 1.
  - [ ] **Additional settings** tab → **Read/write capacity**: auto scaling **Off** for both.
  - [ ] **Additional settings** tab → **Time to Live**: **On**, attribute `expiresAt`.
  - [ ] **Additional settings** tab → **Deletion protection**: **On**.
- [ ] **IAM** → **Policies** → `TodoSyncDynamoDB` → Resource is your exact table ARN.
- [ ] **IAM** → **Users** → `todo-sync`:
  - [ ] Permissions tab: only `TodoSyncDynamoDB`.
  - [ ] Security credentials tab: no console password, 1 **Active** access key.
- [ ] Both machines: `~/.aws/credentials` has `[todo]`, `~/.aws/config` has `[profile todo]`
      with the region, and both files are `-rw-------`.

## Common errors

| Error message | Meaning | Fix |
|---------------|---------|-----|
| `ResourceNotFoundException: Requested resource not found` | The table doesn't exist **in the region the app uses** | Make sure `region` in `~/.aws/config` matches the region of the table (look at the console's region selector) |
| `UnrecognizedClientException: The security token included in the request is invalid` | The access key ID is wrong, or the key was deleted | Re-copy `aws_access_key_id`, check for extra spaces, and check the key is **Active** |
| `InvalidSignatureException` / `SignatureDoesNotMatch` | The **secret** is wrong (often a missing character) | Re-copy `aws_secret_access_key` |
| `AccessDeniedException ... is not authorized to perform: dynamodb:XYZ` | The policy doesn't allow that action or that resource | Check the action is in the policy's list and the `Resource` ARN has the right region, account ID and table name |
| `failed to get shared config profile, todo` | No `[profile todo]` in `~/.aws/config`, or no `[todo]` in `~/.aws/credentials` | Check the headers. `config` uses `[profile todo]`, `credentials` uses `[todo]` |
| `ProvisionedThroughputExceededException` | More than 1 RCU/WCU used for longer than the burst lasts | Shouldn't happen for a personal list. If it does, raise capacity to 5/5 (still free) on the table's **Additional settings** tab → **Read/write capacity** → **Edit** |
| Requests time out right after waking up | The network isn't up yet | The resume sync retries. A manual `todo sync` works too |
| A budget email arrives | Something costs money | Check **Billing and Cost Management** → **Bills** (left sidebar) to see which service. Usually it's auto scaling or point-in-time recovery left on |

## Where to see activity (good for screenshots, after blurring IDs)
- **DynamoDB** → `todos` → **Monitor** tab: graphs of consumed read/write capacity. You
  should see small spikes when you open the panel or change a task, and **nothing at all**
  while idle. That's the "near-zero battery" design, visible.
- **IAM** → **Users** → `todo-sync` → **Security credentials**: "Last used" shows the time
  and the service (DynamoDB) the key was last used with.
- **Billing and Cost Management** → **Free Tier** (left sidebar): DynamoDB usage compared
  with the free limits.

## Rotating the key (every few months, optional)
1. IAM → Users → `todo-sync` → **Security credentials** → **Create access key**. A user can
   have 2 keys.
2. Update `~/.aws/credentials` on **both** machines with the new key.
3. Run `todo doctor` on both machines.
4. Back in the console, on the **old** key, choose **Actions** → **Deactivate**. A few days
   later, if nothing broke, **Delete** it.
