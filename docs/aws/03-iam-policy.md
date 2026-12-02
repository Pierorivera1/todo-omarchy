# 3. IAM policy `TodoSyncDynamoDB` (least privilege)

**Goal:** a permission document that only lets its holder read and write items in the
`todos` table. It can't touch any other table, can't delete the table, and can't use any
other AWS service. If the access key on your laptop ever leaks, the worst case is someone
messing with your to-do list.

You need: your **region code**, your **12-digit account ID**, and the **table ARN** from
guide 2.

---

## Step 1: Open IAM
1. Click the **search bar at the top**, type `IAM`, and click **IAM**.
   (IAM is **global**: the region selector shows "Global" and doesn't matter here.)
2. In the **left sidebar**, under **Access management**, click **Policies**.
3. Click the orange **Create policy** button (top right).

## Step 2: Write the policy in JSON
1. The **Policy editor** opens in **Visual** mode. Click the **JSON** toggle (top right of
   the editor).
2. Select all the text in the editor and delete it.
3. Paste this, **replacing `REGION` and `ACCOUNT_ID`** with your values (or just paste your
   table ARN as the `Resource`):

```json
{
  "Version": "2012-10-17",
  "Statement": [
    {
      "Sid": "TodoTableItemAccess",
      "Effect": "Allow",
      "Action": [
        "dynamodb:GetItem",
        "dynamodb:PutItem",
        "dynamodb:UpdateItem",
        "dynamodb:DeleteItem",
        "dynamodb:Query",
        "dynamodb:Scan",
        "dynamodb:DescribeTable",
        "dynamodb:DescribeTimeToLive"
      ],
      "Resource": "arn:aws:dynamodb:REGION:ACCOUNT_ID:table/todos"
    }
  ]
}
```

   Example after replacing: `"Resource": "arn:aws:dynamodb:us-east-1:123456789012:table/todos"`

4. Look below the editor. It should show **no errors** (red) and **no security warnings**.
   Yellow "suggestions" are fine. If you see an error, it's usually a missing comma or quote.
5. Click **Next**.

> 💡 **Line by line:**
> - `Effect: Allow` + a list of `Action`s: IAM denies everything by default, so you only
>   list what's allowed.
> - `GetItem/PutItem/UpdateItem/DeleteItem`: read, create/overwrite, change and delete
>   **one item**. The app uses `PutItem` for every change.
> - `Scan`: read the whole table. That's how `todo sync` pulls (fine for a tiny table).
>   `Query` is included for future use.
> - `DescribeTable` + `DescribeTimeToLive`: let `todo doctor` check that the table exists,
>   its capacity, and that TTL is on. Both only read metadata.
> - `Resource`: the **exact** table ARN. Compared to the original draft
>   (`arn:aws:dynamodb:*:*:table/todos`), we pin the region and account. That's stricter:
>   a table called `todos` in any other region or account isn't covered.
> - Deliberately **not** allowed: `DeleteTable`, `CreateTable`, `UpdateTable`,
>   `UpdateTimeToLive`, `BatchWriteItem`… The app doesn't need them, so the key can't do them.

## Step 3: Name and create it
1. **Policy name**: `TodoSyncDynamoDB`
2. **Description**: `Read/write items in the todos DynamoDB table only (todo-omarchy sync).`
3. Under **Permissions defined in this policy**, you should see **DynamoDB** with
   **Limited: Read, Write** and the resource **table/todos**.
4. **Tags** (optional): Key `project`, Value `todo-omarchy`.
5. Click **Create policy**.

## Step 4: Check it
- You're back on the **Policies** list with a green banner. Type `Todo` in the search box
  to filter. The policy is there, with **Type: Customer managed**.

✅ Done. Next: [04-iam-user-and-access-key.md](04-iam-user-and-access-key.md)

---

### What you learned
- **AWS managed** policies (like `AmazonDynamoDBFullAccess`) are convenient but far too
  broad: they cover every table and even deleting tables. **Customer managed** policies let
  you apply **least privilege**.
- An **ARN** (Amazon Resource Name) uniquely identifies any AWS resource:
  `arn:partition:service:region:account-id:resource`.
