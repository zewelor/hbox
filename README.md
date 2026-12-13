# hbox

Run Codex in a remote [OpenShell](https://github.com/ai-openshell/openshell) sandbox, reconnect through Herdr, and bring commits back for local review.

```sh
hbox spawn demo     # Send the current Git commit and open Codex in Sheprd
hbox attach demo    # Return to the live terminal later
hbox collect demo   # Bring back commits without switching branches
```

**Pilot status** · Linux desktop · Go binary · OpenShell 0.1.12

hbox is a desktop client for an existing OpenShell deployment. The Git round trip
has been tested offline. End-to-end verification on a live cluster is still pending.

> [!WARNING]
> **Use a disposable test repository.** By default, `spawn` sends all history
> reachable from `HEAD`, including deleted files and any secrets committed in
> the past. Run `hbox spawn --empty demo` to skip the upload entirely.

## How it works

| Step | On your laptop | In the sandbox |
| --- | --- | --- |
| **Spawn** | Pack `HEAD` into a Git bundle. Open a dedicated Sheprd device. | Check out branch `work` in `/sandbox/work`. Start Codex and Bash. |
| **Attach** | Select the device and focus the Codex tab. | Reuse the live terminal or start a fresh process if it exited. |
| **Collect** | Import commits under `refs/hbox/<name>/<commit>` and print a review command. | Export new commits from a clean working tree. |

Your local branch, index, and working files stay in place. Local remotes,
uncommitted edits, untracked files, submodule repositories, and external Git LFS
objects stay behind. A new Codex process does not automatically resume a conversation.

## Setup

### 1. Check the prerequisites

The pilot uses the following settings. Gateway, workspace, provider, and image
names are currently fixed in [the launcher](cmd/hbox).

| Component | Requirement |
| --- | --- |
| Desktop | Linux, Git, OpenSSH, skopeo, `herdr-core`, Sheprd and GNU `env` |
| OpenShell | CLI and a reachable gateway named `pilot` with mutual TLS and workspace `default` |
| Authentication | A `codex-chatgpt` provider with a separately authorized ChatGPT session and your account UUID |
| Sandbox | Access to [the Codex image](https://github.com/zewelor/docker-images/tree/main/codex) at `ghcr.io/zewelor/codex:latest` and support for the [sandbox policy](cmd/hbox/policy.yaml) |

The sandbox image supplies Git, Bash, Node.js (for login), Codex and Herdr
Core (`hc`). Optional name completion needs Zsh and GNU `timeout` on the desktop.

Set `CODEX_ACCOUNT_ID` to the account UUID or store the UUID in
`~/.config/openshell/hbox-account-id` (under `$XDG_CONFIG_HOME` if set).
Keep personal CLI sessions, production repositories, and existing volumes out of the pilot.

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

Alternatively, build with the Go version in [go.mod](go.mod) or newer.
For a first installation with `~/bin` on your `PATH`, run from a clean checkout:

```sh
mkdir -p ~/bin
go build -o ~/bin/hbox ./cmd/hbox
hbox --help
openshell status -g pilot
```

If `~/bin/hbox` is a symlink to the original launcher, keep its
checkout intact for rollback and use the update procedure below.

<details>
<summary>Optional Zsh completion</summary>

Source [the completion script](.zshrc.d/hbox.zsh) after `compinit` in
`~/.zshrc`. Adjust the checkout path or copy just that script to a stable location.

```zsh
(( $+functions[zpcompdef] )) || zpcompdef() { compdef "$@" }
source ~/personal/hbox/.zshrc.d/hbox.zsh
```

Restart Zsh and try `hbox <Tab>` or `hbox attach <Tab>`. Only sandbox name
completion contacts the gateway.

</details>

### 3. Update or roll back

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

Ask Codex to make a small change and commit it. The default sandbox author is
`Codex <codex@hbox.invalid>`. Switch devices to leave the session running.

```sh
hbox list
hbox status demo
hbox attach demo
```

Once the sandbox working tree is clean, run the following in the original
**local** repository:

```sh
hbox collect demo
git for-each-ref refs/hbox/demo/
```

Run the `git diff` command printed by `collect`. Review the changes before
integrating them. Only commits descending from the original commit are accepted.

> [!CAUTION]
> `hbox destroy demo` permanently deletes the sandbox, disk, and device after
> you type the name to confirm. Collect and verify your work first.

## Command reference

| Command | Purpose |
| --- | --- |
| `hbox spawn [name]` | Use the Git root directory name by default. Resolve the latest image to a digest for each new sandbox. |
| `hbox spawn --empty name` | Start without a project, including outside a Git checkout. |
| `hbox list [--names]` | List sandboxes managed by hbox. |
| `hbox status name` | Show the sandbox phase and named terminal states when ready. |
| `hbox attach name` | Open the sandbox device in Sheprd. |
| `hbox shell name` | Connect to a persistent Bash separate from the GUI shell. Detach with Ctrl+backslash. |
| `hbox collect name` | Import the sandbox's committed work for review. |
| `hbox destroy name` | Remove the device, sandbox, and disk. |

## Troubleshooting

**Gateway unavailable.** Check `openshell gateway list` and `openshell status -g pilot`.
If your deployment uses port forwarding, restart the tunnel in a separate
terminal. For example, adapt the namespace, service, and ports to your cluster:

```sh
kubectl -n openshell-pilot port-forward --address 127.0.0.1 service/openshell-pilot 18080:8080
```

**Interrupted upload.** Run `hbox shell demo`, then `git -C /sandbox/work status`
in the sandbox. The shell works independently of the Codex login helper.
`attach` does not retry the upload and can start Codex in an empty directory.
Preserve any work before recreating an incomplete sandbox.

**Device conflicts.** hbox updates SSH configuration and the Sheprd device
catalog. Avoid editing either during spawn, attach, or destroy. Inspect any
conflicting entries before retrying.

## Development

Run these required offline checks on Linux with Go, Git, Bash, coreutils and `flock` from
util-linux. The tests use temporary homes and Git repositories, and simulate
OpenShell, skopeo, Herdr and Sheprd. They require no gateway or credentials.

```sh
go test ./...
go mod tidy -diff
go build -o /dev/null ./cmd/hbox
mise x golangci-lint@2.16.0 -- golangci-lint run
```

The tests exercise Git round trips, interrupted transfers and device changes
through concrete command sequences. For the pilot, these cover the known
failure cases without maintaining separate input generators or a state model.

Before switching an existing installation, compare both versions on a disposable
repository and sandbox. Check login, device selection, Bash signals and detach,
reconnection, commit collection, cancelled deletion and confirmed removal of the
sandbox, disk and device.

The [login helper](cmd/hbox/prepare-auth.sh) is distributed unchanged from
[OpenShell v0.1.12](https://github.com/ai-openshell/openshell/blob/v0.1.12/scripts/agents/runtime/harnesses/codex/prepare-auth.sh)
under the [Apache License 2.0](cmd/hbox/prepare-auth.sh.LICENSE).
