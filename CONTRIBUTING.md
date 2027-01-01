# Developing hbox

## Offline checks

Run these required offline checks on Linux with Go, Git, Bash, jq, coreutils, golangci-lint, Zsh,
`flock` and `script` from util-linux. The tests use temporary homes and Git repositories, and simulate
OpenShell and Herdr. They require no gateway or credentials.
Use the golangci-lint release pinned in [Verify](.github/workflows/verify.yaml).
With mise, run `mise x golangci-lint@VERSION -- golangci-lint run` with that
version in place of `golangci-lint run` below. Before working offline, run
`go mod download` once to cache Rapid, the only test dependency outside the
standard library.

```sh
go test ./...
go mod tidy -diff
go build -o /dev/null ./cmd/hbox
golangci-lint run
bash plugins/sheprd-tab_test.sh
```

The offline tests exercise Git round trips, interrupted transfers, gateway
selection, worktree collisions and terminal reconnection. Concrete command
sequences verify session transitions and exact message arguments. For the
positional CLI, explicit cases cover reserved words, leading dashes, message
boundaries and retries. The small set of parsing decisions and unchanged
concurrency model make a separate generated state machine or formal model
more expensive to maintain than these examples.

For `--input`, explicit cases cover one directory upload, name reuse before
the first lookup, later ID changes, missing or extra files, corruption and collisions
before and after upload. The transfer has a fixed order and no retries or
concurrent steps. Generated sequences or a formal model would duplicate
these checks.

For archive collection, use explicit cases for the finite combinations of
launch labels and for transfer failures before publication. Compare a
synthetic fixture's member listing and contents with an independent `tar`
command. Include an empty workspace, `--input`, a repository initialized
in the sandbox, ignored files and links. Verify failures for unreadable
files, missing `tar`, interrupted writes, changed sandbox ID and a late
destination collision. Confirm a failed Git collection leaves no archive.

For terminal connections, use explicit cases for foreground and background
launch, reconnecting to live and finished Codex, requesting Bash, and
refreshing an older temporary Herdr registration. These paths have a small
set of observable outcomes. A generated state machine or formal model would
add maintenance cost without covering more transitions.

Transfer tests cover replacement refs with explicit examples and, on Git
versions with configurable ref storage, all four local and sandbox pairings
of `files` and `reftable`. These cases exercise the same session transitions,
so a separate state machine would duplicate the round trips.

`TestCollectDisk` varies staged and on-disk changes and checks that collecting
the same files again with a reset index gives the same result. Replay it with
the seed Rapid prints.

```sh
go test ./cmd/hbox -run '^TestCollectDisk$' -count=1 -rapid.seed=SEED
```

The Zsh test runs Tab in a real line editor without executing the buffer.
It checks every unique prefix of the subcommands. This small, finite
set is cheaper to enumerate than to sample randomly. Update the list in
[`completion.zsh`](cmd/hbox/testdata/completion.zsh) when adding commands.

## Network policy changes

For network policy changes, run `openshell policy lint cmd/hbox/policy.yaml`.
Use a fresh disposable sandbox with the new policy and no policy updates.
For GitHub changes, have Codex run these checks inside the sandbox. The
first two requests and all three release downloads should succeed. Check the
last two requests separately in `openshell logs NAME`. Require an explicit
policy denial for the repository page and for the empty POST to the same
asset that allowed GET. An HTTP error from GitHub does not prove enforcement.

```sh
curl -fsS -o /dev/null https://api.github.com/repos/zewelor/hbox
curl -fsS -o /dev/null https://raw.githubusercontent.com/zewelor/hbox/main/README.md
curl -fsSL -o /dev/null https://github.com/golangci/golangci-lint/releases/download/v2.16.0/golangci-lint-2.16.0-checksums.txt
curl -fsSL -o /dev/null https://github.com/kubernetes-sigs/kustomize/releases/download/kustomize/v5.7.1/checksums.txt
curl -fsSL -o /dev/null https://github.com/mikefarah/yq/releases/latest/download/checksums
curl -I https://github.com/zewelor/hbox
curl -q -X POST -o /dev/null https://github.com/mikefarah/yq/releases/latest/download/checksums
```

For Sigstore policy changes, use a fresh `full` sandbox. Have Codex run the
[mise example](README.md#network-access) with signature verification enabled.
Require version 2.16.0 and an allowed request from `/usr/local/bin/mise` to
`tuf-repo-cdn.sigstore.dev` in `openshell logs NAME`. From a separate
`hbox shell NAME`, run `curl -I https://tuf-repo-cdn.sigstore.dev/` and
confirm an explicit policy denial in the logs. Reconnect and verify reuse
with `MISE_OFFLINE=1 MISE_AUTO_INSTALL=0 mise exec golangci-lint@2.16.0 -- golangci-lint version`.

For registry changes, use the following checks.
Check the executable paths in [the embedded policy](cmd/hbox/policy.yaml) and try
these downloads from a temporary directory with the matching tools installed.

```sh
npm install --cache "$(mktemp -d)" --ignore-scripts --no-audit --no-fund @el4cteo/fast-anything@4.0.1
UV_PYTHON_INSTALL_DIR="$(mktemp -d)" /usr/local/bin/uv python install --no-cache --no-bin 3.14
uv pip install --no-cache --target ./packages --only-binary=:all: click==8.2.1
python -m pip download --no-cache-dir --no-deps --only-binary=:all: click==8.2.1
GOPATH="$(mktemp -d)" GOPROXY=https://proxy.golang.org go mod download -json pgregory.net/rapid@v1.3.0
printf '%s\n' 'source "https://rubygems.org"' 'gem "rake", "13.2.1"' > Gemfile
BUNDLE_PATH=./vendor bundle install
```

In the default image, run `curl -I https://releases.astral.sh/`,
`curl -I https://registry.npmjs.org/click` and
`node -e 'require("https").get("https://pypi.org/simple/click/")'` separately.
Require an explicit denial for each request in `openshell logs NAME`.
A timeout alone does not demonstrate enforcement.

## Live verification

Before switching an existing installation, compare both versions on a disposable
repository and sandbox. Check login, interactive `hbox`, detach with
Ctrl+backslash and reconnect. Verify `hbox spawn NAME` returns with Codex
running and no Bash yet. Check `hbox attach NAME`, Bash signals and
persistence across `hbox shell NAME` connections, and saved output after
Codex exits. Test collection with and without commits, cancelled deletion,
and confirmed removal of the sandbox and disk. Verify your SSH configuration
and any existing Sheprd entries remain unchanged.

For Herdr startup changes, use a fresh disposable OpenShell sandbox.
Pass a harmless extra variable with OpenShell `--env` on the `sandbox exec`
that starts Herdr. In real Codex and a separate Bash, check that variable
and the `OPENSHELL_SANDBOX` marker. Compare their CA settings with those
from a separate OpenShell `sandbox exec`.
Check `HOME`, `PATH`, `SHELL`, `CODEX_HOME` and
`SQLITE_TMPDIR` against the image's runtime settings. From the terminals,
verify npm, Python Requests, pip, uv and Go with TLS verification enabled.
Disconnect and reattach, exit Codex, then collect through Git with Bash
still available. In disposable fixtures, test `status`, `shell` and `attach`
as the first contact after stopping Herdr. Verify an already running Herdr
server keeps its environment. With Herdr stopped and edits finished, also
check that collection succeeds without starting it.

### Sheprd preview

Use a disposable local Herdr 2 Space and a second Space in the same window.
From a working Codex thread in the first, run the
[helper](plugins/hbox/skills/delegate/sheprd-tab.sh) with Bash and no arguments.
Compare its result with `sheprd tab list --json`. To test without a gateway,
put a temporary executable named `hbox` first on the helper's PATH that prints
its arguments and waits for input. Run the helper twice concurrently with
different sandbox names while switching to the second Space. Verify both
returned terminal IDs appear in the first Space with the expected arguments
and that the second stays selected. Also test a viewer that exits immediately.
With a real sandbox, confirm the new tab displays Codex and detaching leaves
the remote session running.

## Attribution

The [login helper](cmd/hbox/prepare-auth.sh) uses jq in place of Node.js. It is adapted from
[OpenShell](https://github.com/ai-openshell/openshell/blob/v0.1.12/scripts/agents/runtime/harnesses/codex/prepare-auth.sh)
under the [Apache License 2.0](cmd/hbox/prepare-auth.sh.LICENSE).
