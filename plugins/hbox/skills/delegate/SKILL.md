---
name: delegate
description: Use when asked to work on the current repository in an OpenShell sandbox, delegate a task through hbox, resume an hbox task or collect its commits for local review. Exclude OpenShell setup and troubleshooting.
---

# Delegate to hbox

Work in the original local Git worktree. Leave the branch, index and files
unchanged. Never merge or push.

Check `hbox --help` for `status`, `shell` and `collect`, then `hbox spawn --help`
for `--detach` and `--task`. Check gateway access with `hbox list --names`.
On failure or missing features, stop and point to
[hbox setup](https://github.com/zewelor/hbox#setup) for v0.2.0 or compatible.

## Start once

On return or uncertain delivery, go straight to **Monitor**. If the target
is unclear, ask which listed sandbox to inspect. Never resend the task.

For a new task, check `command -v herdr-core` before upload. If missing,
stop and point to setup. Record the worktree root and HEAD commit. Inspect
`git --no-optional-locks status --short --branch --untracked-files=all`.
Before launch, explain that all history reachable from HEAD goes to the
gateway, including deleted files and previously committed secrets. Confirm
permission to share it if unclear. Staged, unstaged and untracked changes
stay local. If needed for the task, stop and ask the user to commit them first.

Give the user the base SHA, an unused name and `hbox status NAME`.
Use up to 19 lowercase letters, digits and internal hyphens, starting with
a letter. Recheck HEAD immediately before launch. Stop if it changed.
Run `hbox spawn NAME --detach --task=TEXT` once. Pass one safely quoted,
secret-free argument with the scope, constraints and expected tests.
Ask Codex to report test commands and results, commit the intended changes
in the sandbox and leave a clean tree without pushing. Include this instruction:
"If bwrap blocks a required command, request approval for that command
through Codex's automatic reviewer. Respect a denial and report the blocker."

## Monitor

Check `hbox status NAME` first. Poll while running.
On `codex missing`, report that launch is unconfirmed and stop.
On `codex blocked`, read the output and ask the user for the required decision.
Only `codex finished (exit 0)` confirms process success.

Read the output before collecting or attaching. Open `hbox shell NAME` and run
`hc read codex --lines 200` inside. Detach with Ctrl+backslash.
`hbox attach NAME` can start a fresh process.
Verify test commands and results separately. Report failed or skipped tests
even on exit 0. Mark missing evidence as unverified and request redacted output.

## Collect and review

Once the process has finished, run `hbox collect NAME` locally. Treat work
from a failed process as partial. On any failure, keep the sandbox and disk
and report the name, blocker, test status and recovery steps.

- On `No new commits`, report that no ref was collected and stop.
- For a dirty sandbox, inspect `git -C /sandbox/work status` via
  `hbox shell NAME`. Have pending work committed there before retrying collection.
- On collection success, verify the reported base matches the saved launch SHA
  when known and `refs/hbox/NAME/TIP` resolves to TIP. On mismatch, report
  the discrepancy and the imported ref, then stop before reviewing.
  Otherwise review `git --no-pager diff BASE refs/hbox/NAME/TIP` against the
  task even if HEAD moved. Recheck local status. Report the ref, test evidence,
  findings and gaps.

Only after verified collection, successful task and review, and explicit
approval to delete that sandbox and disk, offer `hbox destroy NAME` for
the user to run and confirm.
