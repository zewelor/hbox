### North Star

> I want to start an isolated Codex session on my project with one command, leave it running independently of my laptop, reconnect through Herdr, and bring the work back for local review.

Prefer existing OpenShell and Git functionality. Keep the implementation simple
and add complexity only for demonstrated use cases. When in doubt, simplify.

### Project skills

When adding or changing user-facing hbox behavior, use
`$planning-and-writing:writing-for-agents` to check the
[`$hbox:delegate` skill](plugins/hbox/skills/delegate/SKILL.md) against the
CLI and README. If its scope or instructions are outdated, update and
verify the source skill in the same change.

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

Use Rapid when realistic inputs or operation sequences are too numerous to
enumerate and you can check a property independently of the implementation.
For stateful tests, check observable results after each step, as
`TestDeviceLifecycle` does in [device_test.go](cmd/hbox/device_test.go).
Prefer explicit cases for known regressions and exhaustive checks for small
sets such as Zsh completion prefixes.

### Release a new version

After verifying a task that changes production code or release contents
(including the embedded policy or login helper), review the changes since
the latest release. Suggest the next `vX.Y.Z`, briefly explain what it would
include and ask whether to publish it. Skip the prompt for tasks limited to
tests, documentation or development tooling that does not affect the release.

Publish only when the user requests or approves it. If already authorized,
proceed without asking again.

1. Confirm the chosen tag is unused. Run the
   [offline checks](README.md#development) on the clean
   commit intended for release and confirm it is on `origin/main`.
2. Set `tag` to that version and `sha` to the verified commit. Run
   `git tag "$tag" "$sha" && git push origin "refs/tags/$tag"`.
   Only a version tag triggers publication in [Verify](.github/workflows/verify.yaml).
3. Check that both `verify` and `release` succeeded for that tag and SHA.
   If publication fails, inspect the run before retrying. Never move a published tag.
4. Download the assets with `gh release download "$tag" --dir "$dir"` into
   a fresh temporary directory. On Linux x86-64, follow the
   [checksum and smoke checks](README.md#2-install-the-launcher) there.
   Report the release URL, commit and verification results.
