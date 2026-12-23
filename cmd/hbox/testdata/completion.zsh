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

commands_to_test=(spawn collect list attach shell status destroy)
for cmd in $commands_to_test; do
  for (( i=1; i<=${#cmd}; i++ )); do
    prefix=$cmd[1,i]
    matches=(${(M)commands_to_test:#${prefix}*})
    if (( $#matches == 1 )); then
      check "$prefix" "$cmd"
    fi
  done
done
check s s
check --ta --task
check --d --d
check --de --detach
check --di --dirty
check --im --image
check --si --size
check 'spawn --em' 'spawn --empty'
check 'spawn --di' 'spawn --dirty'
check 'spawn --si' 'spawn --size'
check 'list --n' 'list --names'
check 'collect --i' 'collect --into'
(( failures == 0 ))
