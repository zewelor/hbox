# Register only. Contact the gateway when completing a sandbox name.
_hbox() {
  local -a commands names
  local result
  if (( CURRENT == 2 )); then
    commands=(
      'spawn:Send HEAD with history and open Sheprd (--empty skips Git)'
      'collect:Import committed work for local review'
      'list:List managed sandboxes'
      'attach:Select the Sheprd device'
      'shell:Attach to persistent Bash'
      'status:Show sandbox and terminal state'
      'destroy:Delete sandbox, disk and device'
    )
    _describe 'hbox command' commands
  elif (( CURRENT == 3 )); then
    case $words[2] in
      list) _values 'option' --names ;;
      spawn) _values 'option or sandbox name' --empty ;;
      attach|shell|status|collect|destroy)
        result=$(timeout 3s hbox list --names) || { _message 'OpenShell unavailable'; return 1; }
        names=(${(f)result})
        _describe 'sandbox' names
        ;;
    esac
  fi
}
zpcompdef _hbox hbox
