#!/usr/bin/env bash

# Reports elapsed wall time and preserves the wrapped command's exit status.
# With --timeout and stdout not a terminal, it also warns about each Go test package that took more
# than half of that timeout; terminal output stays as the command prints it.
set -u

usage() {
  echo "Usage: $0 [--timeout=<go duration>] <label> <command> [args...]" >&2
  exit 2
}

# duration_seconds prints a duration made of h, m, s and ms parts, such as 10m, 1h30m or 1.5s, in seconds.
# It fails for other forms Go accepts, such as us, ns or a sign.
duration_seconds() {
  awk -v d="$1" 'BEGIN {
    if (d == "0") { print 0; exit 0 }
    if (d !~ /^([0-9]+(\.[0-9]+)?(h|m|s|ms))+$/) exit 1
    total = 0
    while (match(d, /^[0-9]+(\.[0-9]+)?(h|m|s|ms)/)) {
      part = substr(d, 1, RLENGTH); d = substr(d, RLENGTH + 1)
      unit = part; sub(/^[0-9.]+/, "", unit); value = part + 0
      total += value * (unit == "h" ? 3600 : unit == "m" ? 60 : unit == "s" ? 1 : 0.001)
    }
    print total
  }'
}

timeout=""

case ${1:-} in
  --timeout=*)
    timeout=${1#--timeout=}
    shift
    ;;
  --timeout)
    (( $# >= 2 )) || usage
    timeout=$2
    shift 2
    ;;
esac

(( $# >= 2 )) || usage

limit=0

if [[ -n $timeout ]] && ! limit=$(duration_seconds "$timeout"); then
  echo "$0: cannot read timeout \"$timeout\", not checking package times" >&2
  limit=0
fi

label=$1
shift
SECONDS=0

if [[ ! -t 1 ]] && awk -v l="$limit" 'BEGIN { exit !(l > 0) }'; then
  # awk reads a copy of the output on fd 4 and scans the package results go test prints as text or with -json,
  # while tee passes the output to stdout as it arrives, without reopening a file that stdout points to.
  # The command does not inherit fd 4, so a process it leaves running cannot hold the scan open.
  exec 4> >(awk -v limit="$limit" -v timeout="$timeout" '
    /^(ok|FAIL)[ \t]+[^ \t]+[ \t]+[0-9.]+s([ \t]|$)/ {
      split($0, f, /[ \t]+/); pkg = f[2]; secs = f[3]; sub(/s$/, "", secs); check(pkg, secs + 0)
    }
    /^\{/ && /"Action":"(pass|fail)"/ && !/"Test":/ && match($0, /"Package":"[^"]*"/) {
      pkg = substr($0, RSTART + 11, RLENGTH - 12)
      if (match($0, /"Elapsed":[0-9.]+/)) check(pkg, substr($0, RSTART + 10, RLENGTH - 10) + 0)
    }
    function check(pkg, secs) {
      if (secs > limit / 2) slow[++n] = sprintf("%s took %.1fs, %.1f%% of its -timeout %s", pkg, secs, secs * 100 / limit, timeout)
    }
    END { for (i = 1; i <= n; i++) print "warning: " slow[i] > "/dev/stderr" }
  ')
  scan=$!
  # GNU tee where the image provides it, since uutils tee loses lines when stdout is a file shared with stderr.
  "$@" 4>&- | "$(command -v gnutee || echo tee)" -p /dev/fd/4
  status=${PIPESTATUS[0]}
  exec 4>&-
  wait "$scan"
else
  "$@"
  status=$?
fi

elapsed=$SECONDS
printf '\n%s: elapsed %dh %02dm %02ds (%ds)' \
  "$label" "$((elapsed / 3600))" "$((elapsed / 60 % 60))" \
  "$((elapsed % 60))" "$elapsed" >&2
if (( status != 0 )); then
  printf ', exit status %d' "$status" >&2
fi
printf '\n' >&2
exit "$status"
