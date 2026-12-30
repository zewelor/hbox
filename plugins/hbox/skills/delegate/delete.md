# Confirm deletion and verify cleanup

Continue only after the approval and rechecks in
[Delete after approval](SKILL.md#delete-after-approval).

3. Run `hbox destroy NAME` interactively in the original worktree when
   available. Check the prompt names the approved gateway and sandbox.
   While it waits, recheck the sandbox ID against the recorded ID. Only
   then type the exact name to confirm. Cancel on any mismatch or doubt.
4. Repeat the sandbox lookup on the same gateway. Require an explicit
   not-found result. A connection error leaves deletion unverified.
   Verify the local review ref still resolves to TIP. On error, inspect
   the actual state. Local cleanup can fail even after deletion. Never
   blindly retry, delete a replacement or fall back to OpenShell deletion.
