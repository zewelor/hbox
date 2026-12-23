# Register only. Contact the gateway when completing a sandbox name.
_hbox() {
  local -a subcommands names start_opts
  local result
  start_opts=(
    '(-m --task)-m=[Give Codex an initial prompt]:task'
    '(-m --task)--task=[Give Codex an initial prompt]:task'
    '(-d --detach)-d[Run the task once without opening Sheprd]'
    '(-d --detach)--detach[Run the task once without opening Sheprd]'
    '(--empty)--dirty[Include changes and non-ignored new files from the entire Git worktree]'
    '--size=[Select CPU and RAM limits]:size:(S M L)'
    '--image=[Use a compatible sandbox image]:registry image'
  )
  if (( CURRENT == 2 )) || [[ $words[2] == -* ]]; then
    subcommands=(
      'spawn:Start another sandbox from local HEAD, a repository or --empty'
      'collect:Import commits (name optional for one worktree session)'
      'list:List managed sandboxes'
      'attach:Select the Sheprd device'
      'shell:Attach to persistent Bash'
      'status:Show sandbox and terminal state'
      'destroy:Confirm deletion by name (name optional for one worktree session)'
    )
    if (( CURRENT == 2 )); then
      # Let _arguments add flags on empty input, but keep a successful command match.
      _describe 'hbox starts or returns to this worktree in Sheprd' subcommands &&
        [[ -n $PREFIX ]] && return 0
    fi
    _arguments "${start_opts[@]}"
  elif [[ $words[2] == spawn ]]; then
    shift words
    (( CURRENT-- ))
    # A positional message suppresses insertion of a matching option in Zsh.
    local positional=''
    [[ $PREFIX == -* ]] && positional='()'
    _arguments "${start_opts[@]}" \
      '(--dirty)--empty[Skip the project upload]' \
      "1:owner/repo, Git URL or sandbox name:$positional" \
      "2:sandbox name:$positional"
  elif [[ $words[2] == collect && $words[CURRENT-1] == --into ]]; then
    _directories
  elif (( CURRENT == 3 )); then
    case $words[2] in
      list) _values 'option' --names ;;
      attach|shell|status|collect|destroy)
        if [[ $words[2] == collect ]]; then
          _values 'destination' --into
          [[ $PREFIX == -* ]] && return
        fi
        result=$(timeout 3s hbox list --names) || { _message 'OpenShell unavailable'; return 1; }
        names=(${(f)result})
        _describe 'sandbox' names
        ;;
    esac
  elif [[ $words[2] == collect && $words[3] != --into && CURRENT -eq 4 ]]; then
    _values 'destination' --into
  fi
}
if (( $+functions[zpcompdef] )); then
  zpcompdef _hbox hbox
else
  compdef _hbox hbox
fi
