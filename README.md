# hbox

Run Codex in a remote [OpenShell](https://github.com/ai-openshell/openshell) sandbox, reconnect through Herdr, and bring work back for local review.

**Experimental** · Linux desktop · Go binary · OpenShell

After [setup](#setup), focus a Sheprd window and run these commands from a
local Git worktree with at least one commit. Use a SHA-1 repository with
full history. Shallow clones are unsupported.

> [!WARNING]
> **Use a disposable test repository.** The first launch sends the full history
> reachable from `HEAD`, including deleted files and any previously committed
> secrets. Staged, unstaged and untracked changes stay local by default.
> With `--dirty`, check your files for secrets too. There is no secret scan.

```sh
hbox                # Start Codex in Sheprd
hbox                # Return to the same sandbox without uploading again
hbox collect        # Import work for review without switching branches
hbox destroy        # After review, type the sandbox name to confirm deletion
```

To give Codex its first task, **replace the first command** with
`hbox -m "Review the parser and add a test"`. The long form is `--task`.
On first run, interactive Codex may ask **“Trust this folder?”** in Sheprd
before processing the message. Check the terminal before resending. If
disconnected, run `hbox status NAME` and `hbox attach NAME`. Reconnecting never
resends the prompt.

To run without opening Sheprd, start with
`hbox -d --size M -m "Fix the failing tests."`
and [check the task status](#start-with-a-task) before collecting.

## Delegate from local Codex

The optional **hbox** plugin adds one skill, `$hbox:delegate`. It needs a
local Codex CLI with `codex plugin add`, [hbox setup](#setup) and the
v0.2.0 CLI interface or compatible (including v0.2.1). Install it directly
from [zewelor/hbox](https://github.com/zewelor/hbox).

```sh
codex plugin marketplace add zewelor/hbox
codex plugin add hbox@hbox
```

Start a new Codex session in the disposable project you want to send.
Only use history you can share with your gateway, including deleted files.
Commit required edits first or explicitly request [a local snapshot](#start-with-local-changes).

```text
$hbox:delegate Fix the failing parser tests and show me the diff.
```

Save the sandbox name and base commit. After launch the task runs remotely
even with your laptop closed. Check progress with `hbox status NAME`.
To return, open Codex in the original worktree and substitute the saved
name and commit in this request.

```text
$hbox:delegate Resume sandbox NAME from base SHA and review the result.
```

The skill checks the existing task, reads [test output](#start-with-a-task)
and uses `hbox collect NAME` to review the diff under `refs/hbox/NAME/`.
Your branch, index and files stay in place. Keep the sandbox until you
have verified the result. [Deletion](#try-a-round-trip) requires confirmation.

## How it works

| Step | On your laptop | In the sandbox |
| --- | --- | --- |
| **Spawn** | Pack `HEAD` or the requested snapshot into a Git bundle. Open a dedicated Sheprd device unless detached. | Check out branch `work` in `/sandbox/work`. Start Codex and, for interactive sessions, Bash. |
| **Attach** | Select the device and focus the Codex tab. | Reuse the live terminal or start a fresh process if it exited. |
| **Collect** | Import commits under `refs/hbox/<name>/<commit>` and print a review command. | Include commits and uncommitted work on disk. |

Your local branch, index, and working files stay in place. Local remotes,
submodule repositories, and external Git LFS
objects stay behind. A new Codex process does not automatically resume a conversation.

hbox starts interactive sessions with `codex --no-daemon --approve-for-me`.
**Approve for me** uses `workspace-write` and sends approval
requests to an automatic reviewer that can approve or deny them. OpenShell
restrictions still apply. Reconnecting leaves a running process and its settings
unchanged.

New sandboxes use the [embedded policy](cmd/hbox/policy.yaml). Only the executable at
`/opt/codex/bin/codex` in the selected image gets access for experiment lookups
and read-only downloads from OpenAI and GitHub. Commands such as curl still
need separate approval. Updating hbox leaves existing sandbox policies unchanged.

### Start with local changes

Use `hbox --dirty` or `hbox spawn demo --dirty` for a new local session.
You need at least one commit. From a subdirectory this still includes the
**entire worktree**, including sibling directories. Check for secrets first.
hbox prints the snapshot ID and changed paths before upload and continues
without waiting for confirmation. Use a full worktree. Sparse checkouts and
separate Git metadata within the worktree outside `.git` are unsupported. This option cannot be combined with a remote
repository or `--empty`.

hbox runs `git add -A` on a temporary index seeded with your tracked paths
for the whole worktree.
Git includes tracked edits, deletions and non-ignored new files, with the usual
Git filters. The version on disk wins over staged content. Ignoring a file
that Git still tracks does not exclude it. Avoid editing during transfer.

If the resulting tree differs from `HEAD`, the bundle starts the clean
`work` branch at one snapshot commit whose parent is your original `HEAD`.
Otherwise the base stays at `HEAD`.
The printed diff starts at the uploaded base, so it shows only agent changes.
A normal merge can bring the snapshot into your history. Cherry-pick only
commits after the base or apply a patch from `git diff --binary BASE TIP`,
using the two revisions printed by `hbox collect`.

Run `hbox destroy demo` in the original repository. The local ref
`refs/hbox-base/demo` keeps the snapshot reachable through garbage collection
until confirmed deletion. Review refs under `refs/hbox/demo/` remain.
If setup failed or was interrupted, check `hbox status demo` before retrying.
Reconnecting does not repeat the upload. If you have
confirmed the sandbox is absent and the ref belongs to that attempt, run
`git update-ref --no-deref -d refs/hbox-base/demo SNAPSHOT_SHA` in the
original repository with the exact snapshot ID printed at launch.

### How hbox chooses a sandbox

New local sessions, including named `spawn` sessions, carry an OpenShell
label derived from the host name, Git worktree and Git directory paths, and
the Git directory inode and creation time. If the filesystem lacks creation
times, use explicit sandbox names. Subdirectories and later commits keep the
same session. Another clone or linked worktree has its own identity. The default
name is the lowercase worktree directory name. If it exceeds 19 characters
or is otherwise invalid, hbox uses `project-<hash>`.

With one match, `hbox`, `hbox collect` and `hbox destroy` check that the sandbox
is managed, ready and contains the initialized project. With no match, only
`hbox` creates a sandbox. If the name is taken, choose `hbox spawn NEW-NAME`.
For multiple matches, older sessions, remote repositories, empty sandboxes or
a moved checkout, use `hbox list` and the explicit names. Check the target
before running `hbox attach NAME`, `hbox collect NAME` or `hbox destroy NAME`.

### Start with a task

`hbox` and `hbox spawn` accept `-m` or `--task`, `-d` or `--detach`, `--dirty`, `--size` and `--image`
only for a new session. Run `hbox` without options to return, or use
`hbox spawn demo --task "Fix the failing tests."`
to start a separate interactive session. For text beginning with a dash,
use `--task=TEXT` or `-m=TEXT`. Keep secrets out of task text because command
arguments can appear in shell history and process listings.

To run one task without opening Sheprd, use `--detach` with `--task`.

```sh
hbox spawn owner/repo demo --size M --detach --task "Fix the failing tests."
hbox status demo
hbox collect demo --into ./review
```

Detached tasks run with `codex --no-daemon exec --approve-for-me`. A successful
launch means Herdr started the terminal. Wait for `codex finished (exit 0)`
before collecting. The shell is created on demand, so `shell missing` is
expected at first. To read the output, run `hbox shell demo` and then
`hc read codex --lines 200` in the sandbox. Read the output before reconnecting.
After the task exits, `hbox attach demo` (or `hbox` for a local session)
starts a new interactive process without repeating the task.

### Choose the sandbox size and image

Use `--size` to set CPU and memory limits for a new sandbox. Sizes are
case-insensitive.

| Size | CPU | RAM |
| --- | ---: | ---: |
| S | 0.5 | 1 GiB |
| M (default) | 1 | 2 GiB |
| L | 2 | 8 GiB |

```sh
hbox spawn demo --size L --image registry.example.org/team/codex:go
```

`--image` overrides `ghcr.io/zewelor/codex:latest` for this launch. Use a
trusted registry image with the tools listed under [prerequisites](#1-check-the-prerequisites).
hbox resolves the tag or digest with skopeo before creating the sandbox.
Existing sandboxes keep their image and limits.

## Setup

### 1. Check the prerequisites

| Component | Requirement |
| --- | --- |
| Desktop | Linux, Git, coreutils (including `stat`), skopeo, `herdr-core` and GNU `env`. Opening a device also requires Sheprd and OpenSSH. |
| OpenShell | CLI and exactly one registered gateway profile, active and using HTTPS with mutual TLS (mTLS) in workspace `default` |
| Authentication | A `codex-chatgpt` provider with a separately authorized ChatGPT session and your account UUID |
| Sandbox | Access to [the Codex image](https://github.com/users/zewelor/packages/container/package/codex) at `ghcr.io/zewelor/codex:latest` and support for the [sandbox policy](cmd/hbox/policy.yaml) |

The sandbox image supplies Git, Bash, Node.js (for login), Codex and Herdr
Core (`hc`). Optional name completion needs Zsh and GNU `timeout` on the desktop.

Check that `openshell gateway list` shows only your trusted gateway. A second
profile blocks hbox even if it is inactive. Replace `NAME` with the profile
name. Start it with an ASCII letter or digit and use only ASCII letters,
digits, dots, underscores and hyphens.

```sh
unset OPENSHELL_GATEWAY OPENSHELL_GATEWAY_ENDPOINT OPENSHELL_GATEWAY_INSECURE
openshell gateway list
openshell gateway select NAME
openshell status
```

hbox ignores these environment overrides and checks for an HTTPS endpoint
and `auth: "mtls"` in `openshell gateway list -o json`. Saved Herdr and SSH
commands use the same profile name. Keep the profile and its endpoint stable
while the sandbox exists.

Set `CODEX_ACCOUNT_ID` to the account UUID or store the UUID in
`~/.config/openshell/hbox-account-id` (under `$XDG_CONFIG_HOME` if set).
Keep personal CLI sessions, production repositories, and existing volumes out of the test.

### 2. Install the launcher

On Linux x86-64, download `hbox-linux-amd64.tar.gz` and `SHA256SUMS` from the
[latest release](https://github.com/zewelor/hbox/releases/latest) into an empty
directory. The executable embeds the policy and login helper.

```sh
sha256sum -c SHA256SUMS &&
  tar -xzf hbox-linux-amd64.tar.gz &&
  ./hbox --help
```

For a first installation, run `install -D -m 755 hbox ~/bin/hbox`.

For releases with a signed [Packslip](https://packslip.dev/) bundle
(`packslip.sigstore.json`), you can instead install the same Linux x86-64
build with [mise](https://mise.jdx.dev/):

```sh
mise use -g packslip:github.com/zewelor/hbox@latest
hbox --help
```

Alternatively, build with the Go version in [go.mod](go.mod) or newer.
For a first installation with `~/bin` on your `PATH`, run from a clean checkout:

```sh
mkdir -p ~/bin
go build -o ~/bin/hbox ./cmd/hbox
hbox --help
```

If `~/bin/hbox` is a symlink to the original launcher, keep its
checkout intact for rollback and use the update procedure below.

<details>
<summary>Optional Zsh completion</summary>

For the Packslip install, run the following command and follow the printed
instructions for adding the completion directory to `fpath` before `compinit`:

```sh
mise completion zsh --tool hbox --install
```

For a manual install, copy `hbox.zsh` from the extracted archive or
[the checkout](.zshrc.d/hbox.zsh) to a stable location. Source it after
`compinit` in `~/.zshrc`, adjusting the path as needed. The script uses
Zinit's `zpcompdef` when available and standard Zsh `compdef` otherwise.

```zsh
source ~/personal/hbox/.zshrc.d/hbox.zsh
```

Restart Zsh and try `hbox <Tab>` or `hbox attach <Tab>`. Only sandbox name
completion contacts the gateway.

</details>

### 3. Update or roll back

For mise, replace `latest` in the install command with the desired Packslip
version to switch releases. The following steps apply to manual installs.

After verifying and extracting the release, run `install -m 755 hbox ~/bin/hbox.new`.
If building from source, run this instead from a clean checkout of the desired revision:

```sh
go test ./... && go build -o ~/bin/hbox.new ./cmd/hbox
```

Once that succeeds, check the new executable and keep the previous installation,
including any symlink:

```sh
~/bin/hbox.new --help &&
  cp -aT --remove-destination ~/bin/hbox ~/bin/hbox.previous &&
  mv -T ~/bin/hbox.new ~/bin/hbox
```

To roll back, run `mv -T ~/bin/hbox.previous ~/bin/hbox`. If you also updated
the optional completion file, restore its previous copy and restart Zsh.
Existing sandboxes keep their original image.

## Try a round trip

Open Sheprd, focus the destination window, and enter a full SHA-1 Git checkout
with at least one commit. Pick a disposable project whose history you can share.

```sh
hbox spawn demo
```

Ask Codex to edit a file and create another one. No commit is needed.
Switch devices to leave the session running.

```sh
hbox list
hbox status demo
hbox attach demo
```

Once edits have stopped, run these commands in the original **local** repository.

```sh
hbox collect demo
git for-each-ref refs/hbox/demo/
```

Run the `git diff` command printed by `collect`. Review the changes before
integrating them. The diff starts at the uploaded base even if you kept editing
locally. Only work descending from that base is accepted.

`collect` keeps the agent's commits. If files differ from the sandbox HEAD,
it adds a snapshot on top for review, leaving both checkouts and indexes alone.
As with `--dirty`, Git filters apply. The snapshot includes deletions and
non-ignored new files. Disk contents win over staged versions. Check any
staged changes and save ignored files you need before deleting the sandbox.
Resolve conflicts and use a full checkout before collecting. Keep Git metadata
under `/sandbox/work/.git` or outside the worktree. If Git stores its metadata
elsewhere inside the worktree, `collect` stops before scanning project files
to avoid importing Git configuration and objects as agent changes.

If the final tree matches the base, `collect` reports `No changes` and exits
with status 1 without creating a review ref. After an interrupted transfer,
retry the same command. An unchanged result reuses the same ref.

> [!CAUTION]
> `hbox destroy demo` permanently deletes the sandbox, disk, and device after
> you type the name to confirm. Collect and verify your work first.

### Start without a local checkout

Run one of these commands from any directory. The optional last argument
sets the sandbox name if the repository name is unsuitable or already taken.

```sh
hbox spawn owner/repo demo
hbox spawn https://example.org/team/repo.git demo
hbox spawn git@example.org:team/repo.git demo
```

`owner/repo` uses GitHub over HTTPS. Git clones the default branch into a
temporary bare repository on your computer using your local Git authentication.
Use a credential helper or SSH, never a token in the URL. Only the committed
history reachable from the branch tip goes to the sandbox.

After Codex finishes, run this **outside a Git repository**.

```sh
hbox collect demo
```

The first successful transfer downloads the full history into a private
repository under `$XDG_DATA_HOME/hbox/reviews`. If `XDG_DATA_HOME` is unset,
empty or relative, the directory is `~/.local/share/hbox/reviews`. The copy
has no remote and starts with detached HEAD at the launch commit. Each
successful automatic collection prints the full path on stderr. Run the
printed `git -C … diff …` command to review the result.

Repeat the command from any directory outside Git to reuse the same copy.
Later transfers exclude history reachable from the launch commit and leave
earlier refs, HEAD, files and index alone. A new sandbox with the same name
gets a separate copy. **`hbox destroy` leaves the local copy in place.**
Remove it manually only after saving any work you need elsewhere.

Inside a repository, `hbox collect demo` imports into that repository if it
has the launch commit, even in a different clone. If the commit is missing,
the automatic copy cannot be verified, or you want a separate destination,
run `hbox collect demo --into ./review` with a **new** directory. For later
transfers into that copy, run `hbox collect demo` inside it without `--into`.

Sandboxes started with `--empty` have no base commit and cannot use `collect`.

## Command reference

| Command | Purpose |
| --- | --- |
| `hbox [options]` | Start or return to the local worktree session. Use options only on first launch. |
| `hbox spawn [options] [name]` | Send HEAD or use `--dirty` for a local snapshot. See `hbox spawn --help` for task, size and image options. |
| `hbox spawn [options] repo [name]` | Start from GitHub shorthand, HTTPS or SSH. |
| `hbox spawn [options] --empty [name]` | Start without uploading a project. Supply a name outside a Git checkout. |
| `hbox list [--names]` | List sandboxes managed by hbox. |
| `hbox status name` | Show the sandbox phase, available exit code and failure details on `Error`, or named terminal states on `Ready`. |
| `hbox attach name` | Open the sandbox device in Sheprd. |
| `hbox shell name` | Connect to a persistent Bash separate from the GUI shell. Detach with Ctrl+backslash. |
| `hbox collect [name] [--into dir]` | Import work here, into a private session copy outside Git, or into a new directory with `--into`. |
| `hbox destroy [name]` | Type the name to confirm deletion of the device, sandbox, and disk. |

## Troubleshooting

**Gateway unavailable.** Check the active profile and connection using the
[setup commands](#1-check-the-prerequisites). If your deployment uses port
forwarding, restart the tunnel in a separate terminal.

**Codex reports a `bwrap` error even when reading a file.**
[OpenShell](https://github.com/ai-openshell/openshell/blob/v0.1.12/docs/security/best-practices.mdx#L239)
can block `CLONE_NEWUSER`, which [Codex](https://github.com/openai/codex/blob/rust-v0.173.0/codex-rs/linux-sandbox/src/bwrap.rs#L352-L356)
needs to create a user namespace for its inner sandbox. Codex may request a
retry, which the automatic reviewer can decline. If Codex asks you directly,
review the exact command and grant one-time approval only if it is safe to run.

**Interrupted upload.** Run `hbox shell demo`, then `git -C /sandbox/work status`
in the sandbox. The shell works independently of the Codex login helper.
`attach` does not retry the upload and can start Codex in an empty directory.
Preserve any work before recreating an incomplete sandbox.

**Device conflicts.** hbox updates SSH configuration and the Sheprd device
catalog. Avoid editing either file during spawn, attach, or destroy. If you
replace a gateway, check for old local entries before reusing a sandbox name.

## Development

Run these required offline checks on Linux with Go, Git, Bash, coreutils, golangci-lint, Zsh,
`flock` and `script` from util-linux. The tests use temporary homes and Git repositories, and simulate
OpenShell, skopeo, Herdr and Sheprd. They require no gateway or credentials.
Use the golangci-lint release pinned in [Verify](.github/workflows/verify.yaml).
With mise, run `mise x golangci-lint@VERSION -- golangci-lint run` with that
version in place of the last command below. Before working offline, run
`go mod download` once to cache Rapid, the only test dependency outside the
standard library.

```sh
go test ./...
go mod tidy -diff
go build -o /dev/null ./cmd/hbox
golangci-lint run
```

The offline tests exercise Git round trips, interrupted transfers, gateway
selection, worktree collisions and terminal reconnection. Concrete command
sequences verify session transitions and exact message arguments.
`TestDeviceLifecycle` uses Rapid to generate sequences of device registration,
removal, interrupted cleanup and name conflicts. It checks the SSH files and
Sheprd catalog after each step.

`TestCollectDisk` varies staged and on-disk changes and checks that collecting
the same files again with a reset index gives the same result. Replay either
test with the seed Rapid prints, substituting the failing test name as needed.

```sh
go test ./cmd/hbox -run '^TestCollectDisk$' -count=1 -rapid.seed=SEED
```

The Zsh test runs Tab in a real line editor without executing the buffer.
It checks every unique prefix of the seven subcommands. This small, finite
set is cheaper to enumerate than to sample randomly. Update the list in
[`completion.zsh`](cmd/hbox/testdata/completion.zsh) when adding commands.

Before switching an existing installation, compare both versions on a disposable
repository and sandbox. Check login, device selection, Bash signals and detach,
reconnection, collection with and without commits, cancelled deletion and confirmed removal of the
sandbox, disk and device.

The [login helper](cmd/hbox/prepare-auth.sh) is distributed unchanged from
[OpenShell](https://github.com/ai-openshell/openshell/blob/v0.1.12/scripts/agents/runtime/harnesses/codex/prepare-auth.sh)
under the [Apache License 2.0](cmd/hbox/prepare-auth.sh.LICENSE).
