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
for `--detach` and `--task`. Check gateway access with `hbox list --names`.
On failure or missing features, stop and point to
[hbox setup](https://github.com/zewelor/hbox#setup) for v0.2.0 or compatible.

## Start once

For an existing session or uncertain delivery, never spawn or resend.
If the target is unclear, ask which listed sandbox to inspect.
For a detached task, follow **Monitor**. For interactive work, go to
**Collect and review** once edits have stopped. Interactive Codex can stay open.

For a new task, check `command -v herdr-core` before upload. If missing,
stop and point to setup. Record the worktree root and HEAD commit. Inspect
`git --no-optional-locks status --short --branch --untracked-files=all`.
Before launch, explain that all history reachable from HEAD goes to the
gateway, including deleted files and previously committed secrets. Confirm
permission to share it if unclear. Staged, unstaged and untracked changes
stay local by default. If needed, stop and ask the user to commit them first
unless they explicitly request a snapshot and spawn help lists `--dirty`
(v0.4.0). For that option, explain that the entire worktree is included
(tracked changes, deletions and non-ignored new files, disk versions over
staged ones). Check for secrets and get explicit permission for that upload
before adding `--dirty` to the command below.

Give the user the launch HEAD, an unused name and `hbox status NAME`.
Use up to 19 lowercase letters, digits and internal hyphens, starting with
a letter. Recheck HEAD immediately before launch. Stop if it changed.
Run `hbox spawn NAME --detach --task=TEXT` once. Pass one safely quoted,
secret-free argument with the scope, constraints and expected tests.
Record and share the uploaded base SHA (printed snapshot if created,
otherwise launch HEAD).
Ask Codex to report test commands and results and leave intended changes
on disk without pushing. If `hbox collect --help` lacks “uncommitted work”,
ask Codex to commit the changes and leave a clean tree for that older CLI.
Include this instruction:
"If bwrap blocks a required command, request approval for that command
through Codex's automatic reviewer. Respect a denial and report the blocker."

## Monitor

For `--detach` tasks, check `hbox status NAME` first. Poll while running.
On `codex missing`, report that launch is unconfirmed and stop.
On `codex blocked`, read the output and ask the user for the required decision.
Only `codex finished (exit 0)` confirms process success.

Read the output before collecting or attaching. Open `hbox shell NAME` and run
`hc read codex --lines 200` inside. Detach with Ctrl+backslash.
`hbox attach NAME` can start a fresh process.

## Collect and review

For both interactive and detached work, verify test commands and results.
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
