#!/usr/bin/env bash
# Locate the local conversation, or open a separate hbox viewer in its workspace.
set -euo pipefail
auto=false
if [[ ${1:-} == --auto && $# == 2 ]]; then
  auto=true
  shift
fi
if (( $# > 1 )) || { (( $# == 1 )) && [[ -z $1 || $1 == -* ]]; }; then
  echo "Usage: bash sheprd-tab.sh [[--auto] NAME]" >&2
  exit 2
fi

# Only the optional post-launch preview may skip an unavailable desktop.
unavailable() {
  if $auto; then
    printf '{"skipped":"%s"}\n' "$1"
    exit 0
  fi
  echo "$1" >&2
  exit 3
}
command -v sheprd >/dev/null || unavailable "Sheprd not installed"

# Sheprd can reject concurrent reads as busy. Never retry a terminal launch.
sheprd_read() {
  local data status delay
  for delay in 0 0.1 0.3 0.6; do
    if [[ $delay != 0 ]]; then sleep "$delay"; fi
    if data=$(sheprd "$@"); then
      printf '%s\n' "$data"
      return 0
    else
      status=$?
    fi
    # An empty event batch returns a valid cursor with exit code 4.
    if [[ $1 == events && $status == 4 ]]; then
      printf '%s\n' "$data"
      return 0
    fi
    if (( status != 6 )); then break; fi
  done
  printf '%s\n' "$data" >&2
  return "$status"
}

# The shared Codex server may have no terminal ID or one from a different client.
# session_index.jsonl appends renames. Some TUI names end in the OSC bell.
index=${CODEX_HOME:-$HOME/.codex}/session_index.jsonl
windows=$(sheprd_read window list --json) || {
  rc=$?
  if (( rc == 3 )); then unavailable "Sheprd not running or inaccessible"; fi
  exit "$rc"
}
window=$(jq -er '
  if length > 1 then error("Multiple Sheprd windows") else .[0].id // "" end' <<<"$windows")
[[ -n $window ]] || unavailable "No Sheprd window"
[[ -n ${CODEX_THREAD_ID:-} ]] || unavailable "No local Codex thread"

# A title can be a bare thread name or include the project suffix. Check
# uniqueness in both directions, including threads without a visible tab.
tab=$(sheprd_read tab list --window "$window" --json |
  jq -c --slurpfile index "$index" --arg id "$CODEX_THREAD_ID" --arg dir "${PWD##*/}" '
    def matches_title($name; $title):
      $title == $name or $title == ($name + " | " + $dir);
    def name: .thread_name | rtrimstr("\u0007");
    (last($index[] | select(.id == $id) | name) // "") as $name
    | if $name == "" then error("Missing Codex conversation name") else . end
    | map(select(.kind == "core_terminal" and (.host | startswith("local:"))
        and matches_title($name; .title)))
    | if length > 1 then error("Ambiguous Sheprd tab") else .[] end
    | .title as $title
    # A tab can still display an old name after a rename.
    | if any($index[]; .id != $id and matches_title(name; $title))
      then error("Ambiguous Codex conversation name") else . end')
[[ -n $tab ]] || unavailable "No local Sheprd tab for this conversation"
terminal=$(jq -er '.location | select(test("^t[0-9a-z]+$"))' <<<"$tab")
if [[ -n ${HC_TERMINAL_ID:-} && $HC_TERMINAL_ID != "$terminal" ]]; then
  echo "Herdr terminal ID conflicts with the Codex conversation" >&2
  exit 1
fi

herdr-core ls --json | jq -e --arg id "$terminal" --arg cwd "$PWD" '
  any(.terminals[]; .address == $id and .cwd == $cwd and .state == "live"
      and .agent == "codex" and .status == "working")
  or error("No working local Codex in this directory at that terminal")
' >/dev/null

workspace=$(HC_TERMINAL_ID="$terminal" sheprd_read tab list --workspace --window "$window" --json)
caller=$(jq -sec --argjson window "$window" '
  .[0] as $tab
  | .[1].tabs | map(select(.caller and .id == $tab.id and .workspace == $tab.workspace
    and .host == $tab.host and .title == $tab.title
    and any(.panes[]; .caller and .backend == "herdr-core"
      and .agent == "codex" and .id == $tab.location)))
  | if length == 1 then .[0] else error("Sheprd caller changed or ambiguous") end
  | {window:$window, workspace, tab:.id, terminal:$tab.location}
' <<<"$tab $workspace")
if (( $# == 0 )); then
  echo "$caller"
  exit
fi

# Sheprd adopts labelled terminals asynchronously. Start the command as argv
# in our own terminal. Never paste into a shell or select a tab by creation order.
space=$(jq -er '.workspace | select(length > 0)' <<<"$caller")
host=$(jq -er '.host' <<<"$tab")
hbox=$(type -P hbox) || { echo "hbox not found in PATH" >&2; exit 1; }
events=(sheprd_read events --kind tab_opened --window "$window" --json)
cursor=$("${events[@]}" | jq -er .next)
viewer=$(herdr-core run --bg --json --no-parent --no-notify \
  --label "sheprd.workspace=$space" -- "$hbox" attach "$1" | jq -er .address)
echo "Started local viewer $viewer for hbox attach $1. Checking Sheprd." >&2
# Unrelated tab openings can wake the event stream immediately.
deadline=$((SECONDS + 6))
while (( SECONDS < deadline )); do
  cursor=$("${events[@]}" --after "$cursor" --wait 2 | jq -er .next)
  found=$(sheprd_read tab list --window "$window" --json |
    jq -c --arg id "$viewer" --arg space "$space" --arg host "$host" --argjson window "$window" '
      map(select(.kind == "core_terminal" and .location == $id and .host == $host))
      | if length > 1 then error("Ambiguous Sheprd viewer") else .[] end
      | if .workspace != $space then error("Viewer appeared in another workspace") end
      | {window:$window, workspace, tab:.id, terminal:.location}')
  herdr-core get "$viewer" --json | jq -e '
    .state == "live" or error("Local hbox viewer exited. Check its output")
  ' >/dev/null
  if [[ -n $found ]]; then
    echo "$found"
    exit
  fi
done
echo "Could not confirm a Sheprd tab for $viewer. Check that terminal before retrying." >&2
exit 1
