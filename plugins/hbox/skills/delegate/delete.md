# Confirm deletion and verify cleanup

Continue only after the approval and rechecks in
[Delete after approval](SKILL.md#delete-after-approval).

3. If Sheprd is running, use `sheprd window list --json` to record the
   unique host ID for `hbox-NAME`. From `sheprd tab list --json`, record
   only that host's `core_terminal` tabs (ID, workspace and location).
4. Run `hbox destroy NAME` interactively in the original worktree when
   available. Check the prompt names the approved gateway and sandbox.
   While it waits, recheck the sandbox ID against the recorded ID. Only
   then type the exact name to confirm. Cancel on any mismatch or doubt.
5. Repeat the sandbox lookup on the same gateway. Require an explicit
   not-found result. A connection error leaves deletion unverified.
   Verify the local review ref still resolves to TIP. On error, inspect
   the actual state. Local cleanup can fail even after deletion. Never
   blindly retry, delete a replacement or fall back to OpenShell deletion.
6. After confirmed deletion, check Sheprd again. If the device is gone
   but terminal tabs remain, recheck each against the saved host ID,
   tab ID, kind, workspace and location immediately before running
   `sheprd tab close ID` without `--window`. Skip any uncertain match.
   List tabs again and report incomplete or unverified cleanup.
