# hbox

Run Codex in a remote [OpenShell](https://github.com/ai-openshell/openshell) sandbox, reconnect through Herdr, and bring work back for local review.

**Experimental** · Linux terminal · Go binary · OpenShell

After [setup](#setup), run these commands from a local Git worktree with at
least one commit. Use a SHA-1 repository with full history. Shallow clones
are unsupported.

> [!WARNING]
> **Use a trusted, disposable test repository.** The first launch sends the full history
> reachable from `HEAD`, including deleted files and any previously committed
> secrets. Staged, unstaged and untracked changes stay local by default.
> With `--dirty` or `--input`, check your files for secrets too. There is no secret scan.
> In new sandboxes, hbox marks only `/sandbox/work` as trusted in the sandbox's
> Codex configuration. Codex can load project configuration and run hooks
> without asking you to trust the folder. Existing sandbox configuration files
> are preserved. Hook approval and your laptop's trust settings stay unchanged.

```sh
hbox                # Start Codex here. Press Ctrl+backslash to detach
hbox                # Return to the same sandbox without uploading again
hbox collect        # Import work for review without switching branches
hbox destroy        # After review, type the sandbox name to confirm deletion
```

To [start with a task](#start-with-a-task), **replace the first command** with
`hbox "Review the parser and add a test"`. Codex stays interactive after
answering. Wait for edits to stop and check the results before collecting.

To launch in the background, run `hbox spawn demo "Review the parser"`.
It returns after starting Codex. Check progress with `hbox status demo`
and reconnect in your terminal with `hbox attach demo`. Press Ctrl+backslash
to detach and leave Codex running. Use `hbox shell demo` when you need
a separate persistent Bash session.

If the connection fails or prompt delivery is uncertain, check the existing
session with `hbox status NAME` and `hbox attach NAME`. Do not repeat the
launch or resend the prompt.

## Delegate from local Codex

The optional **hbox** plugin adds one skill, `$hbox:delegate`. It needs a
local Codex CLI with `codex plugin add`, [hbox setup](#setup) and the
hbox CLI with `[name [PROMPT]]` in `hbox spawn --help`. Install the plugin
directly from [zewelor/hbox](https://github.com/zewelor/hbox).

```sh
codex plugin marketplace add zewelor/hbox
codex plugin add hbox@hbox
```

Start a new Codex session in the disposable project you want to send.
Only use history you can share with your gateway, including deleted files.
Commit required edits first or explicitly request [a local snapshot](#start-with-local-changes).
For [additional inputs](#send-input-files), name each file you authorize
the skill to share. The launcher must list `--input FILE` in `hbox spawn --help`.

```text
$hbox:delegate Fix the failing parser tests and show me the diff.
```

Before upload, the skill checks the requested revision and identifies required
capabilities from the task and project files. If a known blocker prevents
the work, it suggests a local alternative. The remote agent checks uncertain
requirements in the sandbox before expensive work. For example, container
tests may require a running rootless daemon with access to the checkout.

The skill runs `hbox spawn [options] NAME -- "PROMPT"` once and monitors Codex through Herdr.
It reports blockers as it observes them or on resume, including skipped
checks, useful workarounds and any outputs that need separate recovery.

New sandboxes include [public package downloads](#network-access) by default.
For example, a Python project can also use an npm tool.

```text
$hbox:delegate Run the tests and verify @el4cteo/fast-anything@4.0.1.
```

The [dependency workflow](plugins/hbox/skills/delegate/dependencies.md)
covers Python, Node, Ruby, Go, Rust and offline analysis with the reverse
engineering image (`latest-rea`).
For a failed download, the local agent checks the effective rules and
requests any missing permission before adding temporary access.
If permitted, the agent can transfer verified public packages for offline use.
Monitoring requires the local agent to stay connected. If interrupted,
resume the session to check cleanup of any temporary rules.

Save the sandbox name and base commit. After launch the task runs remotely
even with your laptop closed. Check progress with `hbox status NAME`.
To return, open Codex in the original worktree and substitute the saved
name and commit in this request.

```text
$hbox:delegate Resume sandbox NAME from base SHA and review the result.
```

The skill checks the existing task, reads [test output](#reconnect-and-check-progress)
and uses `hbox collect NAME` to review the diff under `refs/hbox/NAME/`.
Your branch, index and files stay in place. After successful review, the
agent can ask to [delete the named sandbox and its entire disk](#try-a-round-trip).
Approving the work alone keeps the sandbox. If you explicitly approve deletion,
the agent rechecks the collected result and sandbox identity, confirms
`hbox destroy NAME` and verifies cleanup. Your local review ref remains.
If the work changes or any check fails before confirmation, the agent stops.

## How it works

| Step | On your laptop | In the sandbox |
| --- | --- | --- |
| **Spawn** | Pack `HEAD` or the requested snapshot into a Git bundle, or skip the project upload with `--empty`. Return after launch with `hbox spawn`, or attach with `hbox`. | Prepare `/sandbox/work` and start interactive Codex. |
| **Attach** | Connect through `herdr-core` in the current terminal. | Show live Codex or its saved output and exit status. |
| **Shell** | Connect through `herdr-core` in the current terminal. | Start or reuse a separate persistent Bash session. |
| **Collect** | Import a Git review ref or save a private [`work.tar` archive](#collect-without-a-git-base). | Use the launch metadata to select the transfer. |

Your local branch, index, and working files stay in place. Local remotes,
submodule repositories, and external Git LFS
objects stay behind.

Git bundles include the original history, even when `git replace` hides
some of it locally. Check `git --no-replace-objects log -p` before sharing
such a repository. hbox ignores replacement refs during transfer and in
the printed review command. `--dirty` and `collect` still use files on disk.

Before creating a sandbox, hbox prints the requested CPU and memory,
resolved image digest and Git bundle size when sending a project.
For local projects it warns when Git reports changes excluded from a
HEAD upload or commits missing from HEAD relative to the locally cached
upstream. The comparison uses local Git data and can be stale. Git status
can run configured clean filters. hbox leaves your branch unchanged and
continues without waiting for confirmation.

In a partial clone, creating the bundle can fetch missing objects from
the remote. Use `GIT_NO_LAZY_FETCH=1 hbox spawn NAME` to stop the upload
if Git needs those objects.

hbox relies on OpenShell for isolation. Inside the sandbox, Codex can access
files outside `/sandbox/work` and use the network wherever OpenShell allows.
An automatic reviewer can approve or deny eligible requests, but ordinary
commands run without review. Crossing the workspace boundary alone no longer
triggers a request. Only run projects you trust.

hbox starts new Codex processes with the following command. Reconnecting
keeps the running process and its settings.

```sh
codex --no-daemon --sandbox danger-full-access --ask-for-approval on-request -c approvals_reviewer=auto_review
```

### Network access

hbox passes its [embedded policy](cmd/hbox/policy.yaml) to OpenShell when
creating a sandbox. The `codex-chatgpt` provider adds access to `chatgpt.com`
for Codex over HTTPS. The embedded `codex_services` rule allows the Codex binary
to open a WebSocket and send text frames at `chatgpt.com/backend-api/codex/responses`.
OpenShell 0.1.15 or newer lets Codex fall back to HTTPS POST on the same URL
through the provider. Each destination also needs a route through the
cluster network and any upstream proxy.

Codex and tools it launches can read the GitHub API (`api.github.com`) and
raw files (`raw.githubusercontent.com`). On `github.com`, the policy allows
only `GET` and `HEAD` for release assets under `/OWNER/REPO/releases/download/TAG/`
or `/OWNER/REPO/releases/latest/download/`. Allow `release-assets.githubusercontent.com`
through the proxy too, since GitHub redirects downloads there. hbox supplies
no GitHub credentials. Keep private data out of URLs and logs. Adding proxy
routes can also enable API and raw file access in existing sandboxes whose
policies already allow those hosts.

Every new sandbox allows read-only HTTPS requests to these public sources
for its lifetime, even when the laptop is offline. Updating the launcher leaves
existing sandboxes unchanged. Updating the plugin alone cannot change policy.

| Registry | Executable in the image | Hosts |
| --- | --- | --- |
| npm | `/usr/local/bin/node` | `registry.npmjs.org` |
| PyPI | `/usr/local/bin/uv`, `/usr/local/bin/python3.15` | `pypi.org`, `files.pythonhosted.org` |
| Python interpreters | `/usr/local/bin/uv` | `releases.astral.sh` |
| RubyGems | `/usr/local/bin/ruby` | `rubygems.org`, `index.rubygems.org` |
| Go modules | `/usr/local/go/bin/go` | `proxy.golang.org`, `sum.golang.org` |

hbox starts Herdr with the environment of OpenShell `sandbox exec`. Codex
and Bash inherit the sandbox's certificate authority (CA) settings, account
ID and provider placeholders. Avoid printing the full environment in logs.
A running Herdr server keeps its original environment. If another client
starts Herdr first, CA settings may be missing. Reconnecting with hbox
leaves live terminals alone.
For TLS errors in an affected session, check the relevant CA
variable in the failing terminal, such as `NODE_EXTRA_CA_CERTS` for npm,
against its value in OpenShell `sandbox exec`. For an affected command, use
the current OpenShell value if its CA file is readable. Keep TLS verification
enabled.

Use `npm install --no-audit` because the audit sends a POST. Choose
`ghcr.io/zewelor/codex:latest-full` for Go. Ruby requires a compatible
image with Ruby installed. Check the real executable path in custom images.

[OpenShell network rules](https://docs.nvidia.com/openshell/v0.1.13/how-it-works/policies/network-rules)
can also apply to child processes. Any code using a listed interpreter can
make these requests. Read-only limits HTTP methods, so keep secrets and
private package names out of public requests.

### Send input files

Use one `--input FILE` per local file with `hbox spawn`. For example, from a
Git worktree, send HEAD and three extra files.

```sh
hbox spawn --input ../assets/images.zip --input ../assets/manifest.json \
  --input "../reports/QA report.txt" review-images -- \
  "Check the images against the manifest and QA report in /sandbox/inputs/."
```

Paths are relative to the directory where you run hbox, or absolute.
For a filename starting with a dash, use `--input ./-report` or `--input=-report`.
Use regular files with distinct UTF-8 filenames. hbox rejects directories,
symlinks and duplicate filenames, even across different directories.
It copies only the named inputs, including ignored files, without applying
Git filters or unpacking archives. Allow local temporary space for the copies.

Each file keeps its name in a new `/sandbox/inputs/` directory, outside
`/sandbox/work`. Mention the paths in your prompt. `collect` skips this
directory. The project upload is independent of these files. You can also
use `--input` with a remote repository, `--empty` or `--dirty`. The latter
still sends the entire snapshot.

hbox uploads the private copies as one directory under `/sandbox/.hbox-inputs`.
It checks the filenames and every SHA-256 checksum before moving the complete
directory to `/sandbox/inputs` and starting Codex. Both paths must be unused.

On every launch, hbox checks a random `hbox-launch` label set at creation
before accepting the sandbox ID. With `--input`, it also prints the sandbox
name, gateway and ID before sending any files. Keep this line in case the
transfer is interrupted.
Avoid reusing the name during launch. OpenShell selects the sandbox by name
and it can change between an ID check and the next command.
A failed transfer can leave partial files under `/sandbox/.hbox-inputs`.
Before inspecting with `hbox shell NAME`, compare the printed ID with the
current ID on the same gateway. Stop if the IDs differ or you cannot confirm
the original ID. Do not retry the launch blindly.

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
Otherwise the base stays at `HEAD`. If Git reports local changes, hbox
warns that the upload excludes them. This can happen when a staged edit
was reverted on disk.
The printed diff starts at the uploaded base, so it shows only agent changes.
A normal merge can bring the snapshot into your history. Cherry-pick only
commits after the base or apply a patch from
`git --no-replace-objects diff --binary BASE TIP` using the two revisions
printed by `hbox collect`.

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
name is the lowercase worktree directory name. If it exceeds 63 characters
or is otherwise invalid, hbox uses `project-<hash>`. Names longer than
19 characters require OpenShell 0.1.15 or newer.

With one match, `hbox`, `hbox collect` and `hbox destroy` check that the sandbox
is managed, ready and contains the initialized project. With no match, only
`hbox` creates a sandbox. If the name is taken, choose `hbox spawn NEW-NAME`.
For multiple matches, older sessions, remote repositories, empty sandboxes or
a moved checkout, use `hbox list` and the explicit names. Check the target
before running `hbox attach NAME`, `hbox collect NAME` or `hbox destroy NAME`.

### Start with a task

Pass the first message as one quoted argument. Keep secrets out of it because
command arguments can appear in shell history and process listings.
With `spawn`, supply a sandbox name before the prompt, even for a remote
repository. Choose one of these examples.

```sh
hbox "Review the parser and add a test"
hbox spawn demo "Fix the failing tests."
hbox spawn --size M owner/repo demo "Fix the failing tests."
```

When upgrading, replace `-m` or `--task` with the positional message and
remove `-d`, `--detach` or `--exec`. Update the delegate plugin and launcher
together. Scripts monitoring a reply should check the turn in Herdr.
Waiting for the Codex process to exit can now wait indefinitely.

Check command spelling before running hbox. A single unrecognized word,
including a typo, counts as a prompt and can start a sandbox and upload
history. Use `hbox -- "status"` for a prompt matching a command name.
For a leading dash, use `hbox -- "-leading prompt"` or
`hbox spawn demo -- "-leading prompt"`.

The prompt, `--dirty`, `--input`, `--size`, `--variant` and `--image` apply only to new sessions.
If a worktree session already exists, use bare `hbox` to return or
`hbox spawn NEW-NAME "PROMPT"` for a separate session. Start named sessions
one at a time because hbox locks local updates. Once launched, the remote
tasks can run in parallel. Commands that update local files share
`~/.local/state/hbox/lock` even when their `XDG_STATE_HOME` values differ.
`hbox destroy` releases this lock while waiting for confirmation, then
reacquires it and checks the sandbox ID before deletion.

### Reconnect and check progress

`hbox attach demo` and bare `hbox` on an existing worktree session show the
live terminal or, after Codex exits, the available output and exit status.
Herdr may retain only the last screen, including the Codex resume command.
Read the answer before exiting Codex if you need the full text.
Reconnecting never starts Codex or resends a task. Press Ctrl+backslash
to detach from Codex or from `hbox shell demo`. Bash starts only when
you request it, so a missing shell in `hbox status demo` is normal.

OpenShell keeps the sandbox running independently of your laptop, Codex
and Herdr. After Codex exits, you can still open the separate Bash and
collect work. If Herdr is unavailable, you can collect through OpenShell
while the sandbox is `Ready` and edits have stopped. Use `hbox status NAME`
to check a stopped or failed sandbox.

Check `hbox status demo` for the sandbox and terminal states. Codex can
finish a turn and stay open for follow-ups. A live terminal alone doesn't
tell you whether the turn finished. Read the reply and test results with
`hbox attach demo` or run `herdr-core read hbox-demo/codex --lines 200` locally.
If the local Herdr registration is missing, `hbox attach demo` or
`hbox shell demo` restores it. Both require a working SSH connection.

If multiple finished terminals share the name `codex`, status reports
`codex ambiguous`. Run `hc ls --all` in `hbox shell demo` to identify
the right terminal and read it by address.

### Choose the sandbox size and image

Use `--size` to set CPU and memory limits for a new sandbox. Sizes are
case-insensitive.

| Size | CPU | RAM |
| --- | ---: | ---: |
| S | 0.5 | 1 GiB |
| M (default) | 1 | 2 GiB |
| L | 2 | 8 GiB |

Check that `hbox --help` lists `images` first. Older versions can treat
`images` as a prompt and start a session. Use `hbox -- images` for that prompt.

```sh
hbox images
hbox spawn --variant full demo
```

`hbox images` works outside a project and without a gateway. It lists
[Codex variants](https://github.com/zewelor/codex-images) in preference order.
Use `hbox images --json` for an array of names and descriptions.
Pick the first variant that covers installation, the task and its checks.

New sessions use the `lean` variant by default. Launches using a variant and
the `hbox images` command fetch the [image catalog](https://raw.githubusercontent.com/zewelor/codex-images/catalog/images.json)
on first use and reuse it for 24 hours in `$XDG_CACHE_HOME/hbox/images.json`
(default `~/.cache/hbox/images.json`). Automatic refresh failures warn on
stderr and reuse a valid older copy. Run `hbox images --refresh` to require
a successful download, for example after a new variant ships.

hbox passes each variant's full image reference to OpenShell. It includes
the registry, repository and pinned multi-platform digest. The gateway needs
access to that image. If no valid catalog is available or the variant is
unknown, the launcher stops before creation.

Choose one of `--variant` and `--image`. For a custom image use

```sh
hbox spawn demo --size L --image registry.example.org/team/codex:go
```

hbox passes `--image` unchanged to OpenShell. Use a trusted image with an
explicit registry (a dotted host, `localhost` or a host with a port).
For Docker Hub, include `docker.io/` and the namespace. Your image must
include the tools listed under
[prerequisites](#1-check-the-prerequisites).

- With a tag or no explicit version, the gateway selects the image. A node
  may reuse a cached image after a tag moves. The requested tag alone does
  not tell you which digest ran.
- To pin a version, use `registry.example.org/team/codex@sha256:DIGEST` with
  64 lowercase hex digits. Choose an image index for multiple architectures
  or a manifest matching the gateway node.

The gateway needs pull access, including credentials for private images.
hbox does no local registry lookup. Missing images, access errors and
platform mismatches can surface during sandbox creation.
Local paths, archive files and transport prefixes are unsupported. OpenShell
can treat even a registry reference ending in `.tar`, `.tar.gz` or `.tgz` as
a local archive, so hbox rejects these suffixes regardless of case.

Existing sandboxes keep their image and limits.

## Setup

### 1. Check the prerequisites

| Component | Requirement |
| --- | --- |
| Local machine | Linux, Git, coreutils (including `stat` and GNU `env`), OpenSSH and `herdr-core`. |
| OpenShell | Gateway and supervisor 0.1.15 or newer, matching CLI and exactly one registered gateway profile, active and using HTTPS with mutual TLS (mTLS) in workspace `default` |
| Authentication | A `codex-chatgpt` provider with a separately authorized ChatGPT session and your account UUID |
| Sandbox | Access to the selected registry image, such as a [Codex variant](https://github.com/users/zewelor/packages/container/package/codex), and support for the [sandbox policy](cmd/hbox/policy.yaml) |

The sandbox image supplies Git, Bash, jq (for login), Codex and Herdr
Core (`hc`). Archive collection requires `tar` in the image. Input transfers
require `sha256sum` and GNU `mv` in the image.
Optional name completion needs Zsh and GNU `timeout` locally.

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
and `auth: "mtls"` in `openshell gateway list -o json`. Keep the profile and
its endpoint stable while the sandbox exists.

hbox uses OpenShell `sandbox exec` directly for startup and collection.
For terminal access, it registers a temporary `herdr-core` machine named
`hbox-NAME`. It connects with `ssh -F` using a private configuration from
OpenShell `sandbox ssh-config` in `~/.local/state/hbox/ssh/`. hbox leaves your
SSH configuration unchanged.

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

Before switching versions, let local hbox commands finish or cancel them,
including any pending `hbox destroy` prompts. Versions through v0.12.0 lock
the home directory and cannot coordinate with versions using the lockfile.
Remote sessions can keep running.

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

Choose a disposable project whose history you can share. Enter a full
SHA-1 Git checkout with at least one commit.

```sh
hbox spawn demo
hbox attach demo
```

Ask Codex to edit a file and create another one. No commit is needed.
Press Ctrl+backslash to leave the session running.

```sh
hbox list
hbox status demo
hbox attach demo
```

Once edits have stopped, detach again and run these commands in the
original **local** repository.

```sh
hbox collect demo
git for-each-ref refs/hbox/demo/
```

Run the review command printed by `collect`, including `--no-replace-objects`.
Review the changes before integrating them. The diff starts at the uploaded
base even if you kept editing locally. Only work descending from that base
is accepted.

`collect` keeps the agent's commits. If files differ from the sandbox HEAD,
it adds a snapshot on top for review, leaving both checkouts and indexes alone.
As with `--dirty`, Git filters apply. The snapshot includes deletions and
non-ignored new files. Disk contents win over staged versions. Check any
staged changes and save ignored files you need before deleting the sandbox.
If Git lists other worktrees, `collect` warns even when there are no changes
in `/sandbox/work`. It only collects that checkout. Inspect the other paths
with `git -C /sandbox/work worktree list` in the sandbox. In each worktree,
check `git ls-files -v` for `S` (skip-worktree) or lowercase markers
(assume-unchanged). Compare those files with the index and HEAD even if
`git status` looks clean. Save required artifacts separately and compare
SHA-256 sums before deletion.
Resolve conflicts and use a full checkout before collecting. Keep Git metadata
under `/sandbox/work/.git` or outside the worktree. If Git stores its metadata
elsewhere inside the worktree, `collect` stops before scanning project files
to avoid importing Git configuration and objects as agent changes.

If the final tree matches the base, `collect` reports `No changes` and exits
with status 1 without creating a review ref. After an interrupted transfer,
retry the same command. An unchanged result reuses the same ref.

> [!CAUTION]
> `hbox destroy demo` permanently deletes the sandbox and disk after
> you type the name to confirm. Collect and verify your work first.

### Start without a local checkout

Run one of these commands from any directory. The optional name after the
repository overrides the default sandbox name. Supply it when adding a prompt.

```sh
hbox spawn owner/repo demo
hbox spawn https://example.org/team/repo.git demo
hbox spawn git@example.org:team/repo.git demo
```

`owner/repo` uses GitHub over HTTPS. Git clones the default branch into a
temporary bare repository on your computer using your local Git authentication.
Use a credential helper or SSH, never a token in the URL. The Git bundle
contains only committed history reachable from the branch tip.

Once edits have stopped, run this **outside a Git repository**.

```sh
hbox collect demo
```

This creates `./demo`, named after the session, even when you run the
command from your home directory. The new repository has the full history,
no remote and a detached HEAD at the launch commit. Run the printed
`git -C 'demo' --no-replace-objects diff …` command from the same directory
to review the result.

For later transfers, run the command **inside the copy**.

```sh
cd demo
hbox collect demo
```

If `./demo` already exists, hbox leaves it untouched. Enter it only if
it is your earlier copy. To choose a new directory instead, run
`hbox collect demo --into ./review`. The destination must be unused,
even if an existing directory is empty.

Inside any repository with the launch commit, including a review copy
created by v0.6.0, `hbox collect demo` imports the result there. It skips
history reachable from the launch commit and preserves earlier refs, HEAD,
files and the index. If the launch commit is missing, use `--into` with a
new directory. **`hbox destroy` leaves local copies in place.** Remove them
manually only after saving any work you need elsewhere.

### Collect without a Git base

Start an empty workspace with `hbox spawn --empty NAME`. You can still
[send input files](#send-input-files). When the sandbox is `Ready` and edits
have stopped, run `hbox collect NAME` outside Git to create `./NAME/work.tar`.
Inside a Git worktree, use an explicit new destination, for example
`hbox collect NAME --into ../review` to create `../review/work.tar`.
Use an unused directory for every archive transfer.

The archive contains `work/` from `/sandbox/work`, including hidden and
ignored files and any Git metadata created there. It records symlinks
without following them. `/sandbox/inputs` is outside the archive. Check
the scope for secrets before collecting or sharing the result. Special
files may be omitted. Wait for writes to stop before collecting.

hbox saves the archive with mode `0600`. Use `tar -tvf ./NAME/work.tar`
to inspect the contents. Treat member names, links and contents as untrusted.
Review them before copying selected files into a fresh private directory.
Keep the archive out of a worktree you plan to upload.

The launch determines the collection method. Running `git init` in an
empty sandbox still produces an archive. A Git project uses its uploaded
base and fails if the metadata or checkout is invalid. If collection
fails, preserve the sandbox for inspection.

## Command reference

| Command | Purpose |
| --- | --- |
| `hbox [options] [PROMPT]` | Start or return to Codex in this terminal. Use options and a prompt only on first launch. |
| `hbox images [--refresh] [--json]` | [List image variants](#choose-the-sandbox-size-and-image) for a new session. |
| `hbox spawn [options] [name [PROMPT]]` | Start Codex in the background with HEAD or a `--dirty` snapshot. Repeat [`--input FILE`](#send-input-files) for extra files. See `hbox spawn --help` for size and image options. |
| `hbox spawn [options] repo [name [PROMPT]]` | Start in the background from GitHub shorthand, HTTPS or SSH. |
| `hbox spawn [options] --empty [name [PROMPT]]` | Start in the background without uploading a project. Supply a name outside a Git checkout. |
| `hbox list [--names]` | List sandboxes managed by hbox. |
| `hbox status name` | Show the sandbox phase, available exit code and failure details on `Error`, or named terminal states on `Ready`. |
| `hbox attach name` | Attach here or show saved output and exit status. Detach with Ctrl+backslash. |
| `hbox shell name` | Start or return to a separate persistent Bash. Detach with Ctrl+backslash. |
| `hbox collect [name] [--into dir]` | Import a Git review ref or save `work.tar` for a session started without a Git base. Outside Git the default new directory is `./NAME`. |
| `hbox destroy [name]` | Type the name to confirm deletion of the sandbox and disk. |

## Troubleshooting

**Gateway unavailable.** Check the active profile and connection using the
[setup commands](#1-check-the-prerequisites). If your deployment uses port
forwarding, restart the tunnel in a separate terminal.

**An older session reports a `bwrap` error even when reading a file.**
The old `--approve-for-me` preset enables Codex's inner sandbox.
[OpenShell](https://github.com/ai-openshell/openshell/blob/v0.1.15/docs/security/best-practices.mdx)
blocks the user namespaces that [Bubblewrap needs](https://github.com/openai/codex/blob/rust-v0.180.0/codex-rs/linux-sandbox/src/bwrap.rs#L318).
Preserve your work and start a fresh session with the updated hbox.
Attaching to the old session keeps its original permissions.

**Interrupted upload.** If you used `--input`, first
[confirm the original sandbox ID](#send-input-files). Run `hbox shell demo`.
For a Git project, run `git -C /sandbox/work status` in the sandbox.
The shell works independently of the Codex login helper.
`attach` cannot retry the upload or start Codex.
Preserve any work before recreating an incomplete sandbox.

**Reconnecting after an upgrade.** `hbox attach NAME` refreshes older
temporary hbox registrations in Herdr. SSH entries and Sheprd devices
created by earlier versions remain untouched, even after `hbox destroy`.
If Herdr reports an unrelated machine using `hbox-NAME`, inspect
`herdr-core machine ls` before changing anything.

## Development

Run these required offline checks on Linux with Go, Git, Bash, jq, coreutils, golangci-lint, Zsh,
`flock` and `script` from util-linux. The tests use temporary homes and Git repositories, and simulate
OpenShell and Herdr. They require no gateway or credentials.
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

For registry changes, use the following checks.
Check the executable paths in [Network access](#network-access) and try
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

The [login helper](cmd/hbox/prepare-auth.sh) uses jq in place of Node.js. It is adapted from
[OpenShell](https://github.com/ai-openshell/openshell/blob/v0.1.12/scripts/agents/runtime/harnesses/codex/prepare-auth.sh)
under the [Apache License 2.0](cmd/hbox/prepare-auth.sh.LICENSE).
