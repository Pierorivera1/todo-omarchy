# 4. IAM user `todo-sync` and its access key

**Goal:** a "robot" identity for the app. It **can't sign in to the console**. It only has an
**access key** (an ID + secret pair) that the `todo` binary uses to sign its DynamoDB
requests. You'll use the same key on both machines.

---

## Step 1: Create the user
1. Open **IAM** (search bar at the top → `IAM`).
2. In the **left sidebar**, under **Access management**, click **Users**.
3. Click the orange **Create user** button (top right).
4. **User name**: `todo-sync`
5. **Provide user access to the AWS Management Console**: leave it **UNCHECKED**.
   This user is for the app only. It needs no password.
6. Click **Next**.

## Step 2: Attach the policy
1. Under **Permissions options**, select **Attach policies directly**.
2. In the **Permissions policies** search box, type `TodoSync`.
3. Tick the checkbox next to **TodoSyncDynamoDB** (Type: Customer managed).
   ⚠️ Make sure it's **only** that one. Don't tick anything like `AdministratorAccess`.
4. Leave **Set permissions boundary** collapsed or unused.
5. Click **Next**.

> 💡 For a single-person project, attaching directly is fine. In a team, you'd create a
> **group** (for example `todo-apps`), attach the policy to the group and add users to it.

## Step 3: Review and create
1. Check the summary: user name `todo-sync`, console access **None**, permissions
   **TodoSyncDynamoDB**.
2. **Tags** (optional): Key `project`, Value `todo-omarchy`.
3. Click **Create user**.

## Step 4: Create the access key
> ⚠️ Create this key **on the `todo-sync` user, not on your own account.** The
> **Security credentials** link in the top-right account menu opens the **root** user's
> page, which has its own **Create access key** button. Never use that one. Check the page
> heading: it must say **todo-sync**, and the breadcrumb at the top must read
> **IAM › Users › todo-sync**.

1. On the **Users** list, click **`todo-sync`**.
2. Click the **Security credentials** tab (the tabs are under the Summary box:
   Permissions, Groups, Tags, **Security credentials**, Last Accessed).
   Before you continue, confirm that the heading and breadcrumb say **todo-sync**.
3. Scroll to the **Access keys** section and click **Create access key**.
4. **Use case**: select **Application running outside AWS**.
   (AWS may show a box suggesting "alternatives" such as IAM Identity Center. We chose a
   long-lived key on purpose so you never have to log in again. If a confirmation checkbox
   appears, tick it.)
5. Click **Next**.
6. **Description tag value** (optional but useful): `todo-omarchy desktop+laptop`.
7. Click **Create access key**.

## Step 5: Save the key (⚠️ only chance)
The **Retrieve access keys** page shows:
- **Access key**: starts with `AKIA…` (this part is not secret)
- **Secret access key**: click **Show** to see it. **This is the only time AWS shows it.**

Do one of these:
- Click **Download .csv file** and keep it somewhere private (a password manager is best),
  **or**
- copy both values straight into your password manager.

Then click **Done**.

> 🔒 Rules for this key:
> - Never paste it into the repo, a screenshot, a chat or a LinkedIn post.
> - Don't save the `.csv` inside the project folder. (The repo's `.gitignore` blocks `*.csv`
>   anyway, but don't count on that.)
> - If you think it leaked: go back to **Security credentials** → **Access keys** →
>   **Actions** → **Deactivate**, then **Delete**, create a new one, and update both
>   machines. The policy limits the damage to your to-do table.

## Step 6: Check it
- The user's **Permissions** tab lists **TodoSyncDynamoDB**.
- The **Security credentials** tab shows one access key with **Status: Active**. "Last used"
  says *N/A* until the app uses it for the first time.

✅ Done. Next: [05-configure-each-machine.md](05-configure-each-machine.md)

---

### What you learned
- **IAM users** have long-term credentials (a password and/or access keys). **Roles** have
  temporary ones. AWS prefers roles and SSO, but they need either something running on AWS or
  a regular login. For a personal desktop app where you never want to log in again, a
  least-privilege user with one key is the pragmatic choice. Mention this trade-off on
  LinkedIn; it shows you know the difference.
- An access key never expires on its own. Rotating it (creating a new one and deleting the
  old one) every so often is good practice. A user can hold 2 keys at once, so you can
  rotate without downtime.
