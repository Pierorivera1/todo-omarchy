# 1. Budget alert ($1 safety net)

**Goal:** get an email if this AWS account ever spends money. That should never happen with
this project, but if you misconfigure something (for example, leave auto scaling on), you'll
find out within a day instead of at the end of the month.

**Cost of the budget itself:** free (the first budgets are free).

---

## Step 1: Open Budgets
1. Sign in to https://console.aws.amazon.com/.
2. Click the **search bar at the top** and type `Budgets`. Click **Budgets**, which is under
   "Billing and Cost Management". (Or click your account name in the **top-right** →
   **Billing and Cost Management**, then **Budgets** in the **left sidebar** under
   "Budgets and Planning".)
3. Click the orange **Create budget** button (top right of the Budgets page).

> If you're signed in as an IAM user (not root) and you see "access denied" here, the root
> user must first turn on **IAM user and role access to Billing information**. In the
> top-right menu, go to **Account**, find that section, click **Edit**, check **Activate IAM
> Access** and click **Update**. As root you can skip this.

## Step 2: Choose the template
1. Under **Budget setup**, select **Use a template (simplified)**.
2. Under **Templates**, choose **Monthly cost budget**.

> Alternative: the **Zero spend budget** template alerts you as soon as spending goes over
> $0.01. Either works. We agreed on $1 so a stray cent of tax doesn't spam you, but
> zero-spend is stricter.

## Step 3: Fill in the details
1. **Budget name**: `todo-monthly`
2. **Enter your budgeted amount ($)**: `1.00`
3. **Email recipients**: your email address. (You can add several, separated by commas.)
4. Read the box that explains the alerts. With this template, you get an email when:
   - actual spend reaches **85%** of $1,
   - actual spend reaches **100%** of $1,
   - **forecasted** spend is expected to reach **100%**.
5. Click **Create budget** (bottom right).

## Step 4: Check it
- You're taken back to the **Budgets** list. `todo-monthly` should be there with
  **Budgeted: $1.00** and **Current: $0.00** (or close to it).
- Billing data updates a few times a day, so the numbers aren't real-time.

✅ Done. Next: [02-dynamodb-table.md](02-dynamodb-table.md)

---

### What you learned
- **AWS Budgets** watches cost after it happens (with up to ~24 h of delay). It **doesn't
  stop** resources; it only alerts you. That's why we also design to stay inside the free
  tier.
- "Forecasted" alerts project your spend to the end of the month, so they can warn you
  earlier than "actual" alerts.
