### North Star

> I want to start an isolated Codex session on my project with one command, leave it running independently of my laptop, reconnect through Herdr, and bring the work back for local review.

### Project skills

Keep the CLI standard-library only. Use `golang-code-style` for readability,
`golang-error-handling` for subprocess failures, and `golang-testing` for
offline regression tests. Use `golang-cli` for arguments, signals and exit
codes, `golang-context` for deadlines and cancellation, and `golang-security`
for Git transfers, SSH configuration and credentials.

The project copies in `.agents/skills` come from `samber/cc-skills-golang`.
Keep them out of formatting and linting. Check for local edits before running
`npx skills update <skill-name> -p -y` for one skill. Review the installed
files and `skills-lock.json` together and verify with `npx skills list --json`.

### Verification

Follow [Development](README.md#development) for offline checks and live
verification. Reassess property-based testing, stateful/model-based testing
and formal methods before substantial changes to public contracts, state
transitions or concurrency. Record the decision, expected benefit and cost.
