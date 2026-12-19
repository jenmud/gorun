# Sourced by the record.sh scripts.
# stop_ours PATH [SIGNAL] stops the programs running from the binary PATH, or from one under the
# folder PATH, and nothing else, so a gorun web the person has running on the same machine is left alone.
stop_ours() {
  local p
  for p in /proc/[0-9]*; do
    case $(readlink "$p/exe" 2>/dev/null) in
      "$1" | "$1"/*) kill -"${2:-TERM}" "${p#/proc/}" 2>/dev/null || true ;;
    esac
  done
}
