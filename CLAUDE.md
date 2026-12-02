# CLAUDE.md

Personal to-do list for Omarchy that syncs between two machines through AWS DynamoDB.

- **Read `docs/DESIGN.md` first.** It has every decision made so far, the data model, the
  sync rules, the keybindings and the open questions. Update its "Decisions log" whenever a
  decision changes.
- `docs/aws/` has step-by-step AWS console guides. The user does the AWS setup by hand to
  learn, so don't create AWS resources from code or scripts.
- This system has **no Waybar**. The bar and popups are the Omarchy shell (Quickshell
  plugins in `~/.config/omarchy/plugins/`). Use the `omarchy` skill for shell, Hyprland and
  keybind work. The user's Pomodoro plugin
  (`~/.config/omarchy/plugins/pierooo.pomodoro`) is the style reference.
- Language: Go (AWS SDK for Go v2). Never shell out to the `aws` CLI.
- Never commit credentials, access-key CSVs or account IDs. The repo will be public.
- Do not spawn sub-agents or multi-agent panels for work a single agent can finish in one pass.
- Delegate when a task has independent parts that can clearly finish faster in parallel. Give each agent a bounded task and the context it needs, then review and integrate its results.
- Use sub-agents to conserve the main thread's context when useful. When a separate T3 Code thread would help, suggest a handoff with the current decisions, relevant files, and remaining work. You can create a new thread whenever you need to delegate work.
- Use `us-east-1` for regional AWS resources
- Ask Piero when uncertainty affects scope, ownership, design, or a costly decision. He likes making decisions. Verify uncertain technical facts using documentation or source; make routine, reversible choices and state meaningful assumptions.
