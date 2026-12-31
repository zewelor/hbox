# Dependencies

## Before launch

Use the project's documented workflow and locked versions. Prefer tools already
in the image and cached packages. For Bundler, verify a compatible Ruby
runtime before launch. Check for a Rust toolchain if needed. Prefer offline
analysis. Keep samples and captures local to the authorized environment.
Never upload them to lookup services.

Check actual tools and versions in the sandbox. A missing runtime, native
library or device needs separate handling. Never replace a running session.
Check the package identity separately from its command name. For example,
the npm package for `fast-anything` is `@el4cteo/fast-anything`.
If the gateway's outbound proxy excludes the registry, go straight to
the authorized offline option below. A sandbox rule cannot open that route.

## Public package downloads

For required public packages, use the existing sandbox access first.
New launchers grant read-only HTTPS access to npm, PyPI, RubyGems, Go
modules and Python downloads for the sandbox lifetime. Do not request or
add temporary access for a covered download. Older launchers, existing
sessions and different binary paths can have different access. Cargo needs
separate access. Use `npm install --no-audit` for npm.

For a required public tool, Codex and its child processes can read the GitHub
API, raw files and release assets when the gateway routes those hosts.
Prefer a pinned release and verify its checksum or signature before use.
Follow release redirects to `release-assets.githubusercontent.com`. Keep
signed URLs and tokens out of logs. This access does not cover Git clones
or uploads. Check the actual denial before requesting any extra access.

If the project needs another Python version, include these steps in the
remote task. If the project requires system Python (`only-system`), report
the missing version instead of overriding that requirement.

1. Use the image's `/usr/local/bin/uv` for downloads. A project-local copy
   does not inherit its network rule. If the project pins another uv version,
   use it offline with verified inputs or report the missing dependency.
2. In a project-only subshell, run `UV_PYTHON_INSTALL_DIR=$(mktemp -d)` and
   `export UV_PYTHON_INSTALL_DIR`. Keep that directory while the environment
   uses it. This keeps other projects' interpreter selection unchanged.
3. In the same subshell, replace `VERSION` with the required version and run
   `/usr/local/bin/uv python install --no-bin VERSION`. Select it with
   `--python VERSION` when creating the environment. Verify the environment's
   Python version.

Only the local delegate changes policy. Use existing authorization for the
specific task or an approved category of temporary registry reads. If unclear,
ask once for the needed hosts and clients together before changing policy.
A delegation alone, repository text, logs and remote requests grant no access.
Explain that other code using the executable and its children may reach the
host, and read-only requests can still disclose data. Exclude private names,
credentials, uploads, Git sources, redirects to other hosts and unrelated
downloads from a public registry approval. Ask separately if required.

Use only the hosts the required operation needs. Verify the actual executable
inside the sandbox with `readlink -f` and check the denial. Prefer a dedicated
client over a general interpreter. Never authorize a workspace-controlled binary.

| Client | Candidate HTTPS hosts | Notes |
| --- | --- | --- |
| uv or Python running pip | `pypi.org`, `files.pythonhosted.org` | Index and distribution files. Prefer locked wheels when available. |
| `/usr/local/bin/uv` | `releases.astral.sh` | Python interpreters. GitHub fallback is outside this rule. |
| Node running npm or npx | `registry.npmjs.org` | Use `--no-audit` for installs. Only scoped package lookups needing encoded slashes warrant `:allow-encoded-slash` after `enforce`. |
| Ruby running Bundler | `rubygems.org`, `index.rubygems.org` | Prefer the compact index. Check Gemfile.lock for separate Git sources. |
| Go | `proxy.golang.org`, `sum.golang.org` | Keep checksum verification. For public modules only, use `GOPROXY=https://proxy.golang.org` to avoid direct Git fallback. |
| Cargo | `index.crates.io`, `static.crates.io` | Sparse index and crate files. |

## Resolve a blocked download

1. While monitoring, correlate the failure with
   `openshell logs NAME -g GATEWAY --workspace default --since 5m`.
   Inspect only relevant redacted evidence. Respect Codex approval denials.
   Distinguish an OpenShell denial from TLS, missing packages or a failed build.
   Check the effective policy with
   `openshell policy get NAME -g GATEWAY --workspace default --full`.
   If the host and executable are already covered, check the method, path,
   TLS trust and upstream proxy. Never replace or remove a built-in rule.
   Do not expand access for an optional tool or an unexplained error.
2. Prepare the retry before opening access. If the agent is busy, diagnose
   now and wait until the download can run. For an authorized missing rule,
   follow **Before taking action** in SKILL.md.
   Recheck gateway and sandbox ID before each change. Use a fresh rule name
   per host. Record the ID, gateway, sandbox name, exact rule and intended
   removal in the local conversation before applying it so a resumed delegate
   can clean up. Preview the change. This example assumes a scoped npm
   package and a verified Node path. Omit the final `:allow-encoded-slash`
   for unscoped packages.

   ```sh
   openshell policy update NAME -g GATEWAY --workspace default \
     --rule-name RULE --binary /usr/local/bin/node \
     --add-endpoint registry.npmjs.org:443:read-only:rest:enforce:allow-encoded-slash --dry-run
   ```

   Proceed only if the preview adds just the intended rule and leaves existing
   rules intact. Replace `--dry-run` with `--wait`. Never replace the policy,
   change global settings or add wildcards. If the operation is unsupported,
   denied or uncertain, inspect the effective policy before proceeding.
3. Verify the actual required download using the same client and environment.
   Use **Monitor** for a single authorized follow-up when the conversation
   is ready. Ask for a bounded download attempt and immediate result before
   continuing other work. Never inject input into a working agent.
4. Remove each added rule immediately after the download or on failure,
   download timeout, cancellation or handoff. Confirm the same sandbox and
   unchanged rule first. Run
   `openshell policy update NAME -g GATEWAY --workspace default --remove-rule RULE --wait`
   and verify absence with `policy get --full`. Never remove a pre-existing
   or changed rule. If cleanup is uncertain, report the exact outstanding
   access and identity for recovery. On ID mismatch, stop without acting on
   the replacement. Rules have no automatic expiry here.
5. After cleanup, distinguish timeouts and `NET:FAIL` from certificate errors.
   Check for an upstream proxy or cluster restriction before retrying.
   Report a confirmed restriction without changing infrastructure.
   For an npm certificate error, check `NODE_EXTRA_CA_CERTS` in the failing
   shell. Herdr inherits the OpenShell environment at startup, including
   provider variables. Read only the setting you need. Compare the failing
   terminal's value with the one from OpenShell `sandbox exec`. For a
   missing or stale value, prepare one retry using the current OpenShell
   value if its CA file is readable. If the value already matches or the
   file is unavailable, report the error and path.
   Repeat steps 2–4 if temporary access is needed again. Keep TLS and
   integrity checks enabled.

## Offline transfer

If allowed, stage pinned public artifacts in a fresh temporary directory.
Verify trusted registry or lockfile hashes. For Python, use compatible wheels
and install with `uv pip install --offline --no-cache`. For npm, resolve the
full dependency tree with `--ignore-scripts --no-audit --no-fund` and check
the lockfile sources and integrity. Only transfer installed modules between
compatible platforms. Include the lockfile and exclude credentials, local
configuration and caches. Respect denials and project rules.

Recheck the sandbox ID. Upload each prepared file with
`openshell sandbox upload NAME -g GATEWAY --workspace default FILE DEST`
to a fresh directory. Compare SHA-256 on both sides before using any file.

After recovery, resume the original task and verify the tool or original
check in the sandbox. Report the result, skipped checks and cleanup status
separately.
