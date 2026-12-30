# Monitor the conversation

Use the local Herdr commands below with the saved sandbox name.

- Check `herdr-core get hbox-NAME/codex`. While Codex reports `working`,
  use `herdr-core wait hbox-NAME/codex --timeout 60`. On each return,
  including timeouts and messages, check state and read new output.
  Keep monitoring until the turn ends or the user requests a handoff.
- Read `herdr-core read hbox-NAME/codex --lines 200` for the actual reply
  and test results. Relay blockers when observed, including what can still
  proceed. On a required download failure, follow [Dependencies](dependencies.md)
  promptly, even if other work continues. On `blocked`, ask the user for
  the required decision. Never force input. On `error`, report the cause.
- If Herdr reports only `live`, `wait` may wait for process exit. Check the
  reply directly. Startup idle, a returned wait and exit 0 alone cannot prove
  the task finished. Verify the reply belongs to this task and edits have
  stopped before collecting. If unclear, ask for confirmation.
- For an authorized follow-up, confirm the same live conversation is ready and use
  `herdr-core send --wait hbox-NAME/codex -- "FOLLOW-UP"` once. Pass the
  message as one safely quoted argument and check the result as above.
  On `not_started` or uncertain delivery, read before
  deciding what happened. Do not retry blindly.

If the local machine registration is missing, `hbox shell NAME` can restore it
and open persistent Bash. Run `hc read codex --lines 200` inside and detach
with Ctrl+backslash. Both commands require a working connection.
`hbox attach NAME` shows the live terminal or available output and exit status
in the current terminal. Older output can be missing after Codex exits.
It never starts Codex or resends the task.
