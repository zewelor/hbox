---
name: delegate
description: Use when asked to work on the current repository in an OpenShell sandbox, delegate a task through hbox, resume an hbox task, collect its work for local review, or help with detaching or cleaning up an existing hbox session (hbox or OpenShell?). For how-to questions, read this skill and advise without running any checks or commands. Exclude OpenShell setup, troubleshooting and sessions created outside hbox.
---

# Delegate to hbox

For procedural questions, give advice only. Do not run commands, even
help or gateway checks. For cleanup questions, explain the steps below and stop.

## Finish an existing hbox session

- Use hbox for its sessions so it can also clean up the local device.
  To disconnect only, switch devices in Sheprd or press Ctrl+backslash
  in `hbox shell`. The sandbox and disk remain.
- Identify the session with `hbox list` and check `hbox status NAME`.
  If ambiguous, stop and ask which name.
  Never guess or run bare `hbox` (it can create a session).
- Wait for work to finish. In `hbox shell NAME`, check
  `git -C /sandbox/work status`. Collection uses files on disk. Save any
  needed staged-only versions and ignored files separately before deletion.
  Deletion permanently loses unsaved work.
- Explain **Collect and review** below, including the local commands,
  failure stops and deletion conditions. Explicit consent must name the
  sandbox and cover its entire disk.

## Before taking action

Use the original local Git worktree when available. Leave existing branches,
indexes and files unchanged. Never merge or push.

Check `hbox --help` for `status`, `shell` and `collect`, then `hbox spawn --help`
for `[name [PROMPT]]`. Check gateway access with `hbox list --names`.
On failure or missing features, stop and point to
[hbox setup](https://github.com/zewelor/hbox#setup).

## Start once

For an existing session or uncertain delivery, go directly to **Monitor**.
Never spawn again or resend the initial prompt. If the target is unclear,
ask which listed sandbox to inspect.

For a new task, check `command -v herdr-core` before upload. If missing,
stop and point to setup. Record the worktree root and HEAD commit. Inspect
`git --no-optional-locks status --short --branch --untracked-files=all`.
Before launch, explain that all history reachable from HEAD goes to the
gateway, including deleted files and previously committed secrets. Use only
trusted projects. Explain that hbox marks only `/sandbox/work` as trusted
in the new sandbox so Codex can load project configuration and run hooks.
Laptop trust settings stay unchanged. Confirm permission to share the
history if unclear.

Staged, unstaged and untracked changes stay local by default.
If needed, stop and ask the user to commit them first
unless they explicitly request a snapshot and spawn help lists `--dirty`.
For that option, explain that the entire worktree is included
(tracked changes, deletions and non-ignored new files, disk versions over
staged ones). Check for secrets and get explicit permission for that upload
before adding `--dirty` to the command below.

Prepare one secret-free prompt with the scope, constraints and expected tests.
Ask Codex to report test commands and results and leave intended changes
on disk without pushing. If `hbox collect --help` lacks “uncommitted work”,
ask Codex to commit the changes and leave a clean tree for that older CLI.
Include the following instruction in the prompt.

"If bwrap blocks a required command, request approval for that command
through Codex's automatic reviewer. Respect a denial and report the blocker."

Give the user the launch HEAD, an unused name and `hbox status NAME`.
Use up to 19 lowercase letters, digits and internal hyphens, starting with
a letter. Recheck HEAD immediately before launch. Stop if it changed.
Run `hbox spawn NAME -- "PROMPT"` once, passing the prompt as one safely
quoted argument. Put any approved `--dirty` before NAME. Launch named sessions
sequentially because hbox locks local updates. Remote tasks can run in parallel.

Record and share the uploaded base SHA (printed snapshot if created,
otherwise launch HEAD). Every start tries to open Herdr in Sheprd. If the
remote launch succeeds but the GUI fails, hbox warns and exits 0. Report
the warning and the printed status and attach commands. Monitor the same
session. Never relaunch because the window failed to open.

## Monitor

Check `hbox status NAME` first. Interactive Codex stays open between turns.
On `codex missing`, report that launch is unconfirmed and stop.
On `codex ambiguous`, inspect `hc ls --all` in `hbox shell NAME`. Ask the
user to identify the task before reading output by address or collecting.

Use the local Herdr commands below with the saved sandbox name.

- Check `herdr-core get hbox-NAME/codex`. While Codex reports `working`, use
  `herdr-core wait hbox-NAME/codex`. A timeout or message can interrupt the
  wait. Check the state again before continuing.
- Read `herdr-core read hbox-NAME/codex --lines 200` for the actual reply
  and test results. On `blocked`, ask the user for the required decision.
  Never force input. On `error`, report the cause.
- If Herdr reports only `live`, `wait` may wait for process exit. Check the
  reply directly. Startup idle, a returned wait and exit 0 alone cannot prove
  the task finished. Verify the reply belongs to this task and edits have
  stopped before collecting. If unclear, ask for confirmation.
- For an authorized follow-up, confirm the same live conversation is ready and use
  `herdr-core send --wait hbox-NAME/codex -- "FOLLOW-UP"` once. Pass the
  message as one safely quoted argument and check the result as above.
  On `not_started` or uncertain delivery, read before
  deciding what happened. Do not retry blindly.

If the local connection is unavailable, open `hbox shell NAME` and run
`hc read codex --lines 200` inside. Detach with Ctrl+backslash.
`hbox attach NAME` shows the live terminal or saved output and exit status
in Sheprd. It never starts Codex or resends the task.

## Collect and review

Verify test commands and results.
Report failed or skipped tests even on exit 0. Mark missing evidence as
unverified and request redacted output. Treat work from a failed process
as partial. On any failure, keep the sandbox and disk and report the name,
blocker, test status and recovery steps.

- A session started with `--empty` has no base. Stop and keep the sandbox
  and disk. Even `collect --into` cannot recover its commits.
- Collection preserves commits and snapshots pending edits, deletions and
  non-ignored new files. Disk versions win over staged ones. If the CLI
  warns about staged changes, report the warning and keep the sandbox
  until the user has accounted for any omitted versions.
- In the original worktree, run `hbox collect NAME`. A named collect in
  another clone with the launch commit imports into that clone.
- Outside Git, check `hbox collect --help`. If it says that collecting
  `demo` creates `./demo`, run `hbox collect NAME` to create `./NAME`.
  Otherwise, or if the repository lacks the launch commit, ask the user
  for a new directory. For any user-selected new directory, run
  `hbox collect NAME --into NEW_DIR`.
- If the destination already exists, leave it untouched. Enter it only
  if you know it is the intended earlier copy. Otherwise ask the user
  for a new directory for `--into`.
- Report the copy's path and explain that `hbox destroy` keeps it. The user
  should remove it manually only after saving needed work elsewhere.
  For later transfers, run `hbox collect NAME` inside the copy, including
  one created by v0.6.0.

### Verify the result

Limit collection advice to review. Each successful `collect` prints a diff command
with the actual BASE and full ref. TIP in `refs/hbox/NAME/TIP` stands for
the commit SHA, so use the exact ref printed for each transfer.

- On `No changes` or the older `No new commits`, report that no ref was
  collected and stop. Keep the sandbox and disk.
- If collection rejects Git metadata inside the worktree, keep the sandbox
  and report the layout issue. Do not move or delete Git files to retry.
- If an older CLI requires a clean sandbox, inspect `git -C /sandbox/work status`
  via `hbox shell NAME`. Have pending work committed there before retrying.
- On success, compare BASE with the launch commit when known
  (snapshot if created, otherwise launch HEAD). Use the
  printed Git prefix (including `-C` and its path when present) for all checks
  from the directory where you ran `collect`. Verify
  `git rev-parse refs/hbox/NAME/TIP` equals the reported TIP. On mismatch, report
  the discrepancy and the imported ref, then stop before reviewing.
  Otherwise run the diff command printed by `collect`. Review the changes
  from BASE to `refs/hbox/NAME/TIP` against the task even if HEAD moved.
  Recheck local status. Report the ref, test evidence, findings and gaps.

Only after verified collection, successful task and review, and explicit
approval to delete that sandbox and disk, offer `hbox destroy NAME` for
the user to run locally (in the original repository when available)
and confirm by typing NAME.
It permanently removes the sandbox, disk and device. Never run it yourself.
