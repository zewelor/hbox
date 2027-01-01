# hbox guide

See the [quick start and setup](README.md) for your first session.

- [Launch options](#start-with-a-task) · [Local changes](#start-with-local-changes) · [Extra files](#send-input-files) · [Images and sizes](#choose-the-sandbox-size-and-image)
- [Reconnect](#reconnect-and-check-progress) · [Review changes](#try-a-round-trip) · [Remote repositories](#start-without-a-local-checkout) · [Empty workspaces](#collect-without-a-git-base)
- [Codex plugin](#delegate-from-local-codex) · [Network access](#network-access) · [Troubleshooting](#troubleshooting)
- [Zsh completion](#zsh-completion) · [Update or roll back](#update-or-roll-back)

## Start with a task

Pass the first message as one quoted argument. Keep secrets out of it because
command arguments can appear in shell history and process listings.
With `spawn`, supply a sandbox name before the prompt, even for a remote
repository. Choose one of these examples.

```sh
hbox "Review the parser and add a test"
hbox spawn demo "Fix the failing tests."
hbox spawn --size M owner/repo demo "Fix the failing tests."
```

Check command spelling before running hbox. A single unrecognized word,
including a typo, counts as a prompt and can start a sandbox and upload
history. Use `hbox -- "status"` for a prompt matching a command name.
For a leading dash, use `hbox -- "-leading prompt"` or
`hbox spawn demo -- "-leading prompt"`.

The prompt, `--dirty`, `--input`, `--size`, `--variant` and `--image` apply only to new sessions.
If a worktree session already exists, use bare `hbox` to return or
`hbox spawn NEW-NAME "PROMPT"` for a separate session. Start named sessions
one at a time because hbox locks local updates. Once launched, the remote
tasks can run in parallel.

## How hbox chooses a sandbox

hbox matches sessions to the local worktree. Subdirectories and new commits
keep the same identity. A linked worktree or another clone gets its own.
The default name is the lowercase worktree directory name, or `project-<hash>`
if that name is invalid. Use explicit names if your filesystem lacks creation times.

With one match, `hbox`, `hbox collect` and `hbox destroy` check that the sandbox
is managed, ready and contains the initialized project. With no match, only
`hbox` creates a sandbox. If the name is taken, choose `hbox spawn NEW-NAME`.
For multiple matches, remote repositories, empty sandboxes or
a moved checkout, use `hbox list` and the explicit names. Check the target
before running `hbox attach NAME`, `hbox collect NAME` or `hbox destroy NAME`.

## What gets uploaded

Your local branch, index, and working files stay in place. Local remotes,
submodule repositories, and external Git LFS
objects stay behind.

Git bundles include the original history, even when `git replace` hides
some of it locally. Check `git --no-replace-objects log -p` before sharing
such a repository. hbox ignores replacement refs during transfer and in
the printed review command. `--dirty` and `collect` still use files on disk.

Before uploading a local project, hbox runs `git status`. This can run
configured Git clean filters on your laptop even without `--dirty`.

hbox prints the resources, image and bundle size before launch. It warns
about excluded edits and commits missing from HEAD relative to the cached
upstream, which may be stale. Launch continues without confirmation.

In a partial clone, creating the bundle can fetch missing objects from
the remote. Use `GIT_NO_LAZY_FETCH=1 hbox spawn NAME` to stop the upload
if Git needs those objects.

## Start with local changes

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

## Send input files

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

hbox verifies filenames and checksums before starting Codex. Keep the
printed sandbox name, gateway and ID in case the upload is interrupted.

Avoid reusing the name during launch. OpenShell selects the sandbox by name
and it can change between an ID check and the next command.
A failed transfer can leave partial files under `/sandbox/.hbox-inputs`.
Before inspecting with `hbox shell NAME`, compare the printed ID with the
current ID on the same gateway. Stop if the IDs differ or you cannot confirm
the original ID. Do not retry the launch blindly.

## Choose the sandbox size and image

Use `--size` to set CPU and memory limits for a new sandbox. Sizes are
case-insensitive.

| Size | CPU | RAM |
| --- | ---: | ---: |
| S | 0.5 | 1 GiB |
| M (default) | 1 | 2 GiB |
| L | 2 | 8 GiB |

```sh
hbox images
hbox spawn --variant full demo
```

`hbox images` lists [available variants](https://github.com/zewelor/codex-images)
without a gateway. The default is `lean`. Variants use pinned image digests.
hbox caches the catalog for 24 hours and may reuse an older copy if a refresh
fails. Run `hbox images --refresh` to require a fresh copy.

Choose one of `--variant` and `--image`. For a custom image use

```sh
hbox spawn demo --size L --image registry.example.org/team/codex:go
```

hbox passes `--image` unchanged to OpenShell. Use a trusted image with an
explicit registry (a dotted host, `localhost` or a host with a port).
For Docker Hub, include `docker.io/` and the namespace. Your image must
include the tools listed under
[prerequisites](README.md#1-check-the-prerequisites).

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

## Reconnect and check progress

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

## Try a round trip

From a disposable local project, run `hbox spawn demo`, then `hbox attach demo`.
Ask Codex to edit a file and create another one. No commit is needed.

Once edits have stopped, detach with Ctrl+backslash and run these commands in the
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

## Start without a local checkout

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

## Collect without a Git base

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

## Delegate from local Codex

After [setup](README.md#setup), install the optional [hbox plugin](https://github.com/zewelor/hbox)
in your local Codex CLI to use `$hbox:delegate`.

```sh
codex plugin marketplace add zewelor/hbox
codex plugin add hbox@hbox
```

Start a new Codex session in the disposable project you want to send.
Only use history you can share with your gateway, including deleted files.
Commit required edits first or explicitly request [a local snapshot](#start-with-local-changes).
For [additional inputs](#send-input-files), name each file you authorize
the skill to share.

```text
$hbox:delegate Fix the failing parser tests and show me the diff.
```

The skill checks the project, starts Codex and monitors progress while
connected. See the [dependency workflow](plugins/hbox/skills/delegate/dependencies.md)
for failed downloads and permissions. If interrupted, resume to check
any temporary access rules.

After a successful launch, the skill uses `--auto` to detect Sheprd and
open `hbox attach NAME` in another tab of the conversation's Space.
If Sheprd is unavailable or the conversation has no local tab, the skill
continues monitoring without opening a preview. You can also ask to skip it.
For an existing session, ask `$hbox:delegate Open a Sheprd preview for NAME`.
The [helper](plugins/hbox/skills/delegate/sheprd-tab.sh) uses Bash, jq and
the local Codex session index. It expects one Sheprd window and a unique
matching conversation name. A name previously used by another conversation
also counts as ambiguous because a tab can still show its old title.
The helper works with the shared Codex daemon.

The helper starts a separate Herdr terminal with the
[`sheprd.workspace` label](https://github.com/sheprd-labs/sheprd/blob/e624476351b71037cd424b451a0f4d472844294d/crates/sheprd-session/src/saved.rs#L96-L110).
Sheprd adds it to the Space without the helper changing focus or typing
into an existing shell. This depends on Sheprd's terminal adoption behavior.
If the tab cannot be confirmed, check the reported terminal before opening
another one. You can always run `hbox attach NAME` manually when hbox is
free. A preview failure leaves the remote task running.

Save the sandbox name and base commit. After launch the task runs remotely
even with your laptop closed. Check progress with `hbox status NAME`.
To return, open Codex in the original worktree and substitute the saved
name and commit in this request.

```text
$hbox:delegate Resume sandbox NAME from base SHA and review the result.
```

The skill reviews the result locally with `hbox collect NAME`.
It needs separate approval to delete the sandbox and disk. Local review
refs survive deletion.

## Network access

OpenShell applies the [embedded policy](cmd/hbox/policy.yaml) when the
sandbox is created. Check it for allowed hosts, paths and executables.
The gateway network and any upstream proxy must also allow the traffic.
For npm, use `npm install --no-audit` because the audit sends a POST.

Codex and tools it launches can read the GitHub API (`api.github.com`) and
raw files (`raw.githubusercontent.com`). On `github.com`, the policy allows
only `GET` and `HEAD` for release assets under `/OWNER/REPO/releases/download/TAG/`
or `/OWNER/REPO/releases/latest/download/`. Allow `release-assets.githubusercontent.com`
through the proxy too, since GitHub redirects downloads there. hbox supplies
no GitHub credentials. Keep private data out of URLs and logs. Adding proxy
routes can also enable API and raw file access in existing sandboxes whose
policies already allow those hosts.

For signature verification, `/usr/local/bin/mise` and its child processes
can read Sigstore trust metadata from `tuf-repo-cdn.sigstore.dev` over HTTPS.
The proxy must also allow this host. Keep signature verification enabled.

### TLS errors

Herdr keeps the environment it started with. If TLS fails, compare the
relevant certificate setting (for example `NODE_EXTRA_CA_CERTS`) in the
failing terminal with the value from OpenShell `sandbox exec`. Use the
OpenShell value if its CA file is readable. Keep TLS verification enabled
and avoid printing the full environment.

## Gateway and SSH

hbox ignores the [gateway overrides](README.md#1-check-the-prerequisites) and checks for an HTTPS endpoint
and `auth: "mtls"` in `openshell gateway list -o json`. Keep the profile and
its endpoint stable while the sandbox exists.

hbox uses OpenShell `sandbox exec` directly for startup and collection.
For terminal access, it registers a temporary `herdr-core` machine named
`hbox-NAME`. It connects with `ssh -F` using a private configuration from
OpenShell `sandbox ssh-config` in `~/.local/state/hbox/ssh/`. hbox leaves your
SSH configuration unchanged.

## Troubleshooting

**Gateway unavailable.** Check the active profile and connection using the
[setup commands](README.md#1-check-the-prerequisites). If your deployment uses port
forwarding, restart the tunnel in a separate terminal.

**Interrupted upload.** If you used `--input`, first
[confirm the original sandbox ID](#send-input-files). Run `hbox shell demo`.
For a Git project, run `git -C /sandbox/work status` in the sandbox.
The shell works independently of the Codex login helper.
`attach` cannot retry the upload or start Codex.
Preserve any work before recreating an incomplete sandbox.

**Herdr name conflict.** If another machine uses `hbox-NAME`, inspect
`herdr-core machine ls` before changing anything.

## Zsh completion

For the [Packslip install](README.md#2-install-the-launcher), run the following command and follow the printed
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

## Update or roll back

Before updating, finish or cancel local hbox commands, including pending
`hbox destroy` prompts. Remote sessions can keep running.

For mise, replace `latest` in the [install command](README.md#2-install-the-launcher) with the desired Packslip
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
