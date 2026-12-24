# Keep this Bash in the foreground so attach can find the tab after Codex exits.
set -eu -o pipefail
printf '\033[2J\033[H'
result=$(hc get "$1")
state=$(jq -er .state <<<"$result")
if [[ $state == live ]]; then
    # Codex can exit between get and attach. Recheck before reading history.
    status=0
    hc attach --history 1000 "$1" || status=$?
    result=$(hc get "$1")
    state=$(jq -er .state <<<"$result")
    if [[ $state == live ]]; then
        exit "$status"  # Detached from a running terminal or could not attach.
    fi
    printf '\033[2J\033[H'
fi
if [[ $state != finished ]]; then
    echo "Unknown Codex terminal state. Check hbox status." >&2
    exit 1
fi
if ! hc read "$1" --lines 1000; then
    echo "Codex history unavailable. Check hbox status or hbox shell." >&2
    exit 1
fi
printf '\nCodex finished (exit %s)\n' "$(jq -r '.exit_code // "unknown"' <<<"$result")"
read -rp 'Press Enter for Bash. ' || true
