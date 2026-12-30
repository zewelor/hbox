# Register only. Contact the gateway when completing a sandbox name.
_hbox() {
  local -a subcommands names start_opts
  local result
  start_opts=(
    '--help[Show usage]'
    '(--empty)--dirty[Include changes and non-ignored new files from the entire Git worktree]'
    '--size=[Select CPU and RAM limits]:size:(S M L)'
    '(--image)--variant=[Use a pinned image from hbox images]:variant name'
    '(--variant)--image=[Use a compatible sandbox image]:registry image'
  )
  if (( CURRENT == 2 )) || [[ $words[2] == -* ]]; then
    subcommands=(
      'spawn:Start another sandbox from local HEAD, a repository or --empty'
      'collect:Import commits (name optional for one worktree session)'
      'list:List managed sandboxes'
      'images:List available sandbox image variants'
      'attach:View the live terminal or saved output in Sheprd'
      'shell:Attach to persistent Bash'
      'status:Show sandbox and terminal state'
      'destroy:Confirm deletion by name (name optional for one worktree session)'
    )
    if (( CURRENT == 2 )); then
      # Let _arguments add flags on empty input, but keep a successful command match.
      _describe 'hbox starts or returns to this worktree in Sheprd' subcommands &&
        [[ -n $PREFIX ]] && return 0
    fi
    _arguments -S "${start_opts[@]}"
  elif [[ $words[2] == images ]]; then
    shift words
    (( CURRENT-- ))
    _arguments -S \
      '--refresh[Fetch the latest image catalog]' \
      '--json[Print names and descriptions as JSON]' \
      '--help[Show usage]'
  elif [[ $words[2] == spawn ]]; then
    shift words
    (( CURRENT-- ))
    # A positional message suppresses insertion of a matching option in Zsh.
    local positional='' input_files='_files'
    [[ $PREFIX == -* ]] && positional='()'
    # A separate value starting with '-' would be parsed as another flag.
    if [[ $words[CURRENT-1] == --input && ( -z $PREFIX || $PREFIX == -* ) ]]; then
      input_files='_files -P ./'
    fi
    _arguments -S "${start_opts[@]}" \
      '(--dirty)--empty[Skip the project upload]' \
      "*--input=[Copy a local file to /sandbox/inputs/ before launch]:file:$input_files" \
      "1:owner/repo, Git URL or sandbox name:$positional" \
      "2:sandbox name or initial message:$positional" \
      "3:initial message:$positional"
  elif [[ $words[2] == collect && $words[CURRENT-1] == --into ]]; then
    _directories
  elif (( CURRENT == 3 )); then
    case $words[2] in
      list) _values 'option' --names --help ;;
      attach|shell|status|collect|destroy)
        if [[ $PREFIX == -* ]]; then
          local -a flags=(--help)
          [[ $words[2] == collect ]] && flags+=(--into)
          _values 'option' "${flags[@]}"
          return
        fi
        [[ $words[2] == collect ]] && _values 'destination' --into
        result=$(timeout 3s hbox list --names) || { _message 'OpenShell unavailable'; return 1; }
        names=(${(f)result})
        _describe 'sandbox' names
        ;;
    esac
  elif [[ $words[2] == collect && $words[3] != -* && CURRENT -eq 4 ]]; then
    _values 'option' --into --help
  elif [[ $words[2] == list && $words[3] == --names && CURRENT -eq 4 ]]; then
    _values 'option' --help
  fi
}
if (( $+functions[zpcompdef] )); then
  zpcompdef _hbox hbox
else
  compdef _hbox hbox
fi
