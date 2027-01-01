#!/usr/bin/env bash
# Run with bash plugins/sheprd-tab_test.sh. No desktop or gateway needed.
set -euo pipefail
helper=$(dirname "$0")/hbox/skills/delegate/sheprd-tab.sh
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
export CODEX_HOME=$tmp CODEX_THREAD_ID=current PATH="$tmp:$PATH"
unset HC_TERMINAL_ID
cat > "$tmp/sheprd" <<'STUB'
#!/usr/bin/env bash
if [[ -f $CODEX_HOME/busy ]]; then
  rm "$CODEX_HOME/busy"
  echo '{"error":{"code":"busy","message":"Sheprd is handling other requests"}}'
  exit 6
fi
case "$*" in
  'window list --json')
    if [[ -n ${CLOSED:-} ]]; then echo '{"error":{"message":"socket unreachable"}}'; exit 3; fi
    if [[ -n ${WINDOWS:-} ]]; then echo "$WINDOWS"; else echo '[{"id":11}]'; fi ;;
  'tab list --window 11 --json')
    if [[ -f $CODEX_HOME/launched && -n ${BURST:-} && ! -e $CODEX_HOME/ready ]]; then
      cat "$CODEX_HOME/tabs"
    elif [[ -f $CODEX_HOME/launched ]]; then
      jq --arg target "${TARGET:-here}" --arg mirror "${MIRROR:-}" '. + [
        {id:14,kind:"core_terminal",location:"t3",workspace:"here",host:"local:socket"},
        {id:15,kind:"core_terminal",location:"t4",workspace:$target,host:"local:socket"}
      ] | if $mirror == "1" then . + [(.[-1] + {id:16})] else . end' "$CODEX_HOME/tabs"
    else cat "$CODEX_HOME/tabs"; fi ;;
  'events --kind tab_opened --window 11 --json') echo '{"events":[],"next":"42:1"}'; exit 4 ;;
  'events --kind tab_opened --window 11 --json --after 42:'*' --wait 2')
    seq=${8#42:}
    if (( seq >= 4 )); then touch "$CODEX_HOME/ready"; fi
    printf '{"next":"42:%d"}\n' "$((seq+1))" ;;
  'tab list --workspace --window 11 --json')
    [[ $HC_TERMINAL_ID == t2 ]] || exit 5
    cat "$CODEX_HOME/workspace" ;;
  *) echo "$*" > "$CODEX_HOME/unexpected"; exit 1 ;;
esac
STUB
cat > "$tmp/herdr-core" <<'STUB'
#!/usr/bin/env bash
case "$1" in
  run)
    printf '%s\n' "$@" >> "$CODEX_HOME/launched"
    echo '{"address":"t4","state":"live"}'
    exit ;;
  get)
    [[ $2 == t4 ]] || exit 1
    if [[ -n ${BUSY:-} ]]; then echo '{"state":"finished","exit_code":1}'
    else echo '{"state":"live"}'; fi
    exit ;;
  ls) ;;
  *) echo "$*" > "$CODEX_HOME/unexpected"; exit 1 ;;
esac
jq -n --arg dir "$PWD" '{terminals:[{address:"t2",cwd:$dir,agent:"codex",state:"live",status:"working"}]}'
STUB
touch "$tmp/hbox"
chmod +x "$tmp/sheprd" "$tmp/herdr-core" "$tmp/hbox"
cat > "$tmp/session_index.jsonl" <<'JSON'
{"id":"current","thread_name":"Old name"}
{"id":"current","thread_name":"Wątek A\u0007"}
JSON
jq --arg dir "${PWD##*/}" '.[1].title += " | " + $dir' > "$tmp/tabs" <<'JSON'
[{"id":12,"kind":"core_terminal","title":"Old name | repo","workspace":"other","location":"t1","host":"local:socket"},
 {"id":13,"kind":"core_terminal","title":"Wątek A","workspace":"here","location":"t2","host":"local:socket"}]
JSON
show_caller() {
  jq '{tabs:[(.[1]+{caller:true,panes:[{id:"t2",caller:true,backend:"herdr-core",agent:"codex"}]})]}' "$tmp/tabs" > "$tmp/workspace"
}
show_caller
expect_missing() {
  if bash "$helper" "${@:2}" demo > "$tmp/out" 2>"$tmp/error" || [[ -s $tmp/out ]]; then
    echo "Expected no match for $1" >&2
    exit 1
  fi
}
bash "$helper" | jq -e '. == {window:11,workspace:"here",tab:13,terminal:"t2"}' >/dev/null
expect_skip() {
  bash "$helper" --auto demo > "$tmp/out" 2>"$tmp/error"
  "$jq_bin" -e '.skipped and (has("terminal") | not)' "$tmp/out" >/dev/null
  test ! -e "$tmp/launched"
}
jq_bin=$(command -v jq)
mkdir "$tmp/empty"
ln -s "$BASH" "$tmp/empty/bash"
PATH="$tmp/empty" expect_skip
CLOSED=1 expect_skip
grep -q 'socket unreachable' "$tmp/error"
WINDOWS='[]' expect_skip
CODEX_THREAD_ID='' expect_skip
WINDOWS='[{"id":11},{"id":12}]' expect_missing 'multiple windows' --auto
CLOSED=1 expect_missing 'explicit preview while Sheprd is unavailable'
HC_TERMINAL_ID=t1 expect_missing 'conflicting inherited ID'
cp "$tmp/session_index.jsonl" "$tmp/current"
CODEX_THREAD_ID=unknown expect_missing 'unindexed conversation'
echo '{"id":"other","thread_name":"Wątek A"}' >> "$tmp/session_index.jsonl"
expect_missing 'duplicate conversation names' --auto
echo '{"id":"other","thread_name":"Different"}' >> "$tmp/session_index.jsonl"
expect_missing 'stale title after another conversation was renamed' --auto
grep -q 'Ambiguous Codex conversation name' "$tmp/error"
cp "$tmp/current" "$tmp/session_index.jsonl"
jq -nc --arg dir "${PWD##*/}" '{id:"other",thread_name:("Wątek A | "+$dir)}' >> "$tmp/session_index.jsonl"
expect_missing 'another name equals the displayed title'
sed -i '$d' "$tmp/session_index.jsonl"
cp "$tmp/tabs" "$tmp/original"
jq '. + [ (.[1] + {id:14}) ]' "$tmp/original" > "$tmp/tabs"
expect_missing 'mirrored tab'
jq '.[1].host="ssh:remote"' "$tmp/original" > "$tmp/tabs"
expect_skip
expect_missing 'remote host with the same terminal ID'
jq '.[1].title="Wątek A | another task | repo"' "$tmp/original" > "$tmp/tabs"
show_caller
expect_missing 'partial title match'
cp "$tmp/original" "$tmp/tabs"
show_caller
jq '.tabs += .tabs' "$tmp/workspace" > "$tmp/mirror"
mv "$tmp/mirror" "$tmp/workspace"
expect_missing 'ambiguous caller after lookup'
echo '{"tabs":[]}' > "$tmp/workspace"
expect_missing 'tab closed while looking it up'
show_caller
test ! -e "$tmp/launched"
for tool in jq cat; do ln -s "$(command -v "$tool")" "$tmp/empty/$tool"; done
ln -s "$tmp/sheprd" "$tmp/empty/sheprd"
ln -s "$tmp/herdr-core" "$tmp/empty/herdr-core"
PATH="$tmp/empty" expect_missing 'missing hbox executable'
grep -q 'hbox not found' "$tmp/error"
touch "$tmp/busy"
bash "$helper" --auto demo | jq -e '.tab == 15 and .terminal == "t4" and .workspace == "here"' >/dev/null
check_one_launch() {
  printf '%s\n' run --bg --json --no-parent --no-notify --label sheprd.workspace=here \
    -- "$tmp/hbox" attach demo | diff -u - "$tmp/launched"
  rm "$tmp/launched"
}
check_one_launch
BURST=1 bash "$helper" demo | jq -e '.terminal == "t4"' >/dev/null
check_one_launch
BUSY=1 expect_missing 'attach exited due to a busy gateway'
grep -q 'viewer exited' "$tmp/error"
check_one_launch
TARGET=other expect_missing 'correct terminal appeared in another workspace'
grep -q 'another workspace' "$tmp/error"
check_one_launch
MIRROR=1 expect_missing 'mirrored viewer in the same workspace'
grep -q 'Ambiguous Sheprd viewer' "$tmp/error"
check_one_launch
test ! -e "$tmp/unexpected"
echo 'Sheprd lookup and preview passed'
