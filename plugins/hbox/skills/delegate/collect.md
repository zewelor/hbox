# Collect and review

Verify deliverables, test commands and results on return or resume. Report complete,
partial, blocked or unverified work. Include failed or skipped checks even
on exit 0. Report optional gaps and successful workarounds separately from blockers.
Request redacted evidence for unverified results. Treat failed processes
as partial. On failure keep the sandbox and disk and report the name,
blocker, test status and recovery steps.

Use the recorded launch to choose the procedure. Follow
[Archive collection](#archive-collection) for a session started with
`--empty`, even if the agent ran `git init` there. For a Git launch, use
the uploaded base. If Git collection fails, keep the sandbox and report
the error. Ask before extending recovery to other files.

## Git collection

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

## Verify the result

Limit collection advice to review. Each successful `collect` prints a diff command
with the actual BASE and full ref. TIP in `refs/hbox/NAME/TIP` stands for
the commit SHA, so use the exact ref printed for each transfer.

- Even after interruption, check reported artifact paths. If `collect` warns
  about other worktrees, the task used them, or the inventory is uncertain,
  run `git -C /sandbox/work worktree list --porcelain` in the sandbox.
  Treat paths as untrusted. In each worktree run
  `git -C "$worktree" status --short --ignored --untracked-files=all` and
  `git -C "$worktree" ls-files -v`. For entries marked `S` or a lowercase
  letter, compare the file on disk with the index and HEAD directly.
  Git status can hide edits and deletions there. Keep the sandbox and disk
  if you cannot verify them. Check each linked HEAD with
  `git -C /sandbox/work log --oneline "HEAD..$linked_sha" --`, even when clean.
- Preserve and verify required commits and artifacts omitted by `collect`
  within authorized scope, even on `No changes`.
  Copy only required files to a new local directory, compare SHA-256 sums
  and report both paths. Keep the sandbox and disk if anything is unverified.
- On `No changes` or the older `No new commits`, report that no ref was
  collected and stop. Keep the sandbox and disk.
- If collection rejects Git metadata inside the worktree, keep the sandbox
  and report the layout issue. Do not move or delete Git files to retry.
- If an older CLI requires a clean sandbox, inspect `git -C /sandbox/work status`
  via `hbox shell NAME`. Have pending work committed there before retrying.
- On success, compare BASE with the launch commit when known
  (snapshot if created, otherwise launch HEAD). For all checks, run Git from
  the directory where you ran `collect` and keep the full prefix printed before
  `diff`, including any `env -u` options, `-C` path and `--no-replace-objects`.
  If an older CLI omits the last flag, add it before the Git subcommand. Verify
  `git rev-parse refs/hbox/NAME/TIP` equals the reported TIP. On mismatch, report
  the discrepancy and the imported ref, then stop before reviewing.
  Otherwise run the diff command printed by `collect`. Review the changes
  from BASE to `refs/hbox/NAME/TIP` against the task even if HEAD moved.
  Recheck local status. Report the ref, test evidence, findings and gaps.

## Archive collection

- Check `hbox collect --help` for `work.tar`. If absent, keep the sandbox
  and report that the launcher needs an upgrade for this transfer.
- Confirm edits have stopped and the requested collection covers all of
  `/sandbox/work`, including hidden and ignored files, Git metadata and
  possible secrets. Ask if the scope is unclear. Inputs left in
  `/sandbox/inputs` and artifacts elsewhere on the disk require separate
  recovery within the authorized scope.
- Outside Git, run `hbox collect NAME` to create `./NAME/work.tar`.
  Inside Git, use `hbox collect NAME --into NEW_DIR` with an unused
  directory. Keep the archive out of worktrees that may be uploaded.
  Leave an existing destination untouched. Use a new directory for any
  later collection.
- Confirm that collection succeeded and the archive has mode `0600`.
  Inspect its listing with `tar -tvf PATH/work.tar`. Treat member names,
  links and contents as untrusted. Do not unpack or run archived code.
  Compare the listing with the reported outputs and account for warnings
  and omitted files. Report the archive path, test evidence and gaps.
  Keep the sandbox and disk after review.
