# hbox

Run Codex in a remote [OpenShell](https://github.com/ai-openshell/openshell)
sandbox. Close your laptop, reconnect through Herdr and review the changes
locally without switching branches.

**Experimental** · Linux · [Setup](#setup) · [User guide](GUIDE.md) · [Development](#development)

## Quick start

After [setup](#setup), open a trusted Git worktree with at least one commit.
Use a full SHA-1 checkout. Start with a disposable project.

> [!WARNING]
> hbox sends the entire history reachable from `HEAD`, including deleted files
> and previously committed secrets. It does no secret scanning. Uncommitted
> changes stay local by default. Codex trusts `/sandbox/work` and can load
> project configuration and run hooks. OpenShell limits file and network
> access. Codex can work outside the project within those limits, and only
> some commands go through automatic review.

```sh
hbox "Review the parser and add a test"
```

Press **Ctrl+backslash** to detach. Codex keeps running remotely.
Run `hbox` in the same worktree to reconnect without uploading again.
You can also start with just `hbox` and type your task after connecting.

Once edits have stopped, run `hbox collect` in the original worktree.
Run the printed Git diff command to review the result. Your branch,
index and working files stay in place. Codex does not need to commit its edits.

> [!CAUTION]
> Git collection covers only `/sandbox/work`. Save ignored files, staged-only
> content and work in other checkouts separately. After review, `hbox destroy`
> permanently deletes the sandbox and disk when you type its name to confirm.
> [What collection includes](GUIDE.md#try-a-round-trip)

## Run in the background

```sh
hbox spawn demo "Fix the failing tests"
hbox status demo       # Check sandbox and terminal state
hbox attach demo       # Read the reply or continue the conversation
hbox shell demo        # Open a separate persistent Bash session
```

Detaching leaves Codex running. Once all edits have stopped, run
`hbox collect demo` in the original local worktree to review the changes.

Use `hbox list` to find the name. If delivery is uncertain, check the
existing session before resending anything. Codex can stay open after
finishing a task. [Check progress](GUIDE.md#reconnect-and-check-progress)

## Launch options

| Goal | Example |
| --- | --- |
| [Include local edits and non-ignored new files across the whole worktree](GUIDE.md#start-with-local-changes) | `hbox --dirty` |
| [Copy an extra file, even if ignored](GUIDE.md#send-input-files) | `hbox spawn --input ../notes.txt demo` |
| [Choose resources and tools](GUIDE.md#choose-the-sandbox-size-and-image) | `hbox spawn --size L --variant full demo` |
| [Start from a remote repository](GUIDE.md#start-without-a-local-checkout) | `hbox spawn owner/repo demo` |
| [Start empty and collect a tar archive](GUIDE.md#collect-without-a-git-base) | `hbox spawn --empty demo` |

Options and prompts apply to new sessions. Keep secrets out of prompts and
check inputs before upload. A single unknown word can start a session as a
prompt, so check spelling. See `hbox --help` and `hbox spawn --help`.

## Delegate from local Codex

With the optional [hbox plugin](GUIDE.md#delegate-from-local-codex), ask
local Codex to launch a task, monitor it and review the result.

```text
$hbox:delegate Fix the failing parser tests and show me the diff.
```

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

Check that `openshell gateway list` shows only your trusted gateway. An
inactive second profile also blocks hbox. Replace `NAME` with the profile name.

```sh
unset OPENSHELL_GATEWAY OPENSHELL_GATEWAY_ENDPOINT OPENSHELL_GATEWAY_INSECURE
openshell gateway list
openshell gateway select NAME
openshell status
```

Set `CODEX_ACCOUNT_ID` to your account UUID or save the UUID in
`~/.config/openshell/hbox-account-id` (under `$XDG_CONFIG_HOME` if set).
Keep the gateway and endpoint stable while the sandbox exists.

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

For existing installations, see [update or roll back](GUIDE.md#update-or-roll-back).
[Zsh completion](GUIDE.md#zsh-completion) is optional.

### Fresh Codex profiles

When hbox creates `/sandbox/.codex/config.toml`, it trusts `/sandbox/work`
and then runs the image's optional `/usr/local/bin/codex-setup` once,
before preparing login or starting the agent. The hook takes no arguments
and runs with `HOME=/sandbox` and `CODEX_HOME=/sandbox/.codex`. Images can
use it to enable bundled plugins offline. hbox skips setup if the hook is
absent or the config already exists.

If setup fails, hbox stops before sending the prompt. Inspect the retained
sandbox with `hbox shell NAME`. Setup may have left a partial profile, and
`hbox attach NAME` cannot retry it. After fixing the cause, run
`hbox spawn` with a new name and the original inputs.

### Network access

OpenShell restricts outbound traffic. The default [policy](cmd/hbox/policy.yaml)
allows Codex services, selected public GitHub downloads and reads from
supported package registries. hbox supplies no GitHub credentials. Keep
secrets and private package names out of requests. Updating hbox leaves
existing sandboxes unchanged.

In a new `full` or `rea` sandbox, Codex can use `mise` to install a pinned
tool from GitHub Releases and verify its signature with Sigstore metadata.
For example, have Codex run these commands inside the sandbox.

```sh
mise install golangci-lint@2.16.0
mise exec golangci-lint@2.16.0 -- golangci-lint version
```

Other sources may be blocked. Keep signature verification enabled.
The default `lean` image does not include `mise`.

See [network access and TLS](GUIDE.md#network-access) or
[troubleshooting](GUIDE.md#troubleshooting) if a request fails.

## Development

See [CONTRIBUTING.md](CONTRIBUTING.md) for the required
[offline checks](CONTRIBUTING.md#offline-checks),
[network policy tests](CONTRIBUTING.md#network-policy-changes) and
[live verification](CONTRIBUTING.md#live-verification).
