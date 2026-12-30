set -e
zmodload zsh/complist
autoload -Uz compinit
compinit -i -D
source ../../.zshrc.d/hbox.zsh
# Keep external commands, including timeout and hbox, out of reach.
path=()
# Use command-line completion inside vared. Its buffer is never executed.
_comp_setup+="; compstate[vared]="
zstyle ':completion:*:*:*:*:*' menu select
zstyle ':completion:*' group-name ''
zstyle ':completion:*' matcher-list 'm:{a-z}={A-Z}' 'r:|[._-]=* r:|=*' 'l:|=* r:|=*'
zstyle ':completion:*' completer _complete _match _approximate
zstyle ':completion:*:match:*' original only
zstyle ':completion:*:approximate:*' max-errors 1 numeric
zstyle ':completion:*:corrections' format 'corrections (errors: %e)'

zle-line-init() {
  zle -U $'\t\r'
}
zle -N zle-line-init

failures=0
check() {
  local line="hbox $1"
  vared line
  if [[ $line != "hbox $2" ]]; then
    print -r -- "Tab on <$1>: got <$line>, wanted <hbox $2>"
    (( ++failures ))
  fi
}

check_prefixes() {
  local before=$1 word prefix i
  local -a candidates=("${@:2}") matches
  for word in $candidates; do
    for (( i=1; i<=${#word}; i++ )); do
      prefix=$word[1,i]
      matches=(${(M)candidates:#${prefix}*})
      if (( $#matches == 1 )); then
        check "$before$prefix" "$before$word"
      fi
    done
  done
}

check_prefixes '' spawn collect list images attach shell status destroy
check s s
start_flags=(dirty size image variant help)
check_prefixes '--' $start_flags
check_prefixes 'spawn --' $start_flags empty input
check 'spawn --input one --inp' 'spawn --input one --input'
(
  cd "$HOME"
  : > ./-report.txt
  check 'spawn --input ' 'spawn --input ./-report.txt'
  check 'spawn --input -rep' 'spawn --input ./-report.txt'
  check 'spawn --input=-rep' 'spawn --input=-report.txt'
  : > ./report.txt
  check 'spawn --input rep' 'spawn --input report.txt'
  (( failures == 0 ))
)
check_prefixes 'images --' refresh json help
check_prefixes 'images --refresh --' json help
check_prefixes 'images --json --' refresh help
check_prefixes 'list --' names help
check_prefixes 'list --names --' help
check_prefixes 'collect --' into help
check_prefixes 'collect demo --' into help
for cmd in attach shell status destroy; do
  check_prefixes "$cmd --" help
done
for before in '' 'spawn ' 'collect ' 'list ' 'images '; do
  check "${before}-- --he" "${before}-- --he"
done
(( failures == 0 ))
