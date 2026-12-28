#!/usr/bin/env bash

# Reports elapsed wall time and the CPU time of the processes the command waited for, and preserves its exit status.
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
    printf "%.10g\n", total
  }'
}

# child_cpu prints the user and system CPU seconds of the waited-for children of this shell from the output of
# bash's times builtin in a file, which the caller writes itself, since times in a subshell reports its own.
child_cpu() {
  local user sys
  { read -r _ && read -r user sys; } <"$1" || return 1
  user=$(duration_seconds "${user//,/.}") && sys=$(duration_seconds "${sys//,/.}") || return 1
  echo "$user $sys"
}

# hms prints a number of whole seconds as hours, minutes and seconds.
hms() {
  printf '%dh %02dm %02ds' "$(($1 / 3600))" "$(($1 / 60 % 60))" "$(($1 % 60))"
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

# The CPU time is read from two snapshots of times, parsed only after the command so parsing is not counted.
cpu_dir=$(mktemp -d 2>/dev/null) || cpu_dir=""
cpu_started=""
if [[ -n $cpu_dir ]]; then
  trap 'rm -rf -- "$cpu_dir"' EXIT
  { times >"$cpu_dir/start"; } 2>/dev/null && cpu_started=1
fi

SECONDS=0
wall_start=${EPOCHREALTIME:-}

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
  # The tee of macOS has no -p option and would exit without passing on any output.
  tee_cmd=("$(command -v gnutee || echo tee)")
  "${tee_cmd[0]}" -p </dev/null >/dev/null 2>&1 && tee_cmd+=(-p)
  "$@" 4>&- | "${tee_cmd[@]}" /dev/fd/4
  status=${PIPESTATUS[0]}
  exec 4>&-
  # Bash before 4.4 cannot wait for a process substitution, so poll until the scan has printed its warnings.
  wait "$scan" 2>/dev/null || while kill -0 "$scan" 2>/dev/null; do sleep 0.1; done
else
  "$@"
  status=$?
fi

elapsed=$SECONDS
wall_end=${EPOCHREALTIME:-}
cpu_start="" cpu_end=""
if [[ -n $cpu_started ]] && { times >"$cpu_dir/end"; } 2>/dev/null; then
  cpu_start=$(child_cpu "$cpu_dir/start") && cpu_end=$(child_cpu "$cpu_dir/end") || cpu_end=""
fi

printf '\n%s: elapsed %s (%ds)' "$label" "$(hms "$elapsed")" "$elapsed" >&2
if (( status != 0 )); then
  printf ', exit status %d' "$status" >&2
fi
if [[ -n $cpu_end ]]; then
  # The average number of busy cores is the CPU time divided by the wall time, measured in microseconds where bash has them.
  read -r cpu user sys cores < <(awk -v start="$cpu_start" -v end="$cpu_end" -v w0="${wall_start/,/.}" -v w1="${wall_end/,/.}" -v secs="$elapsed" 'BEGIN {
    split(start, a, " "); split(end, b, " ")
    user = b[1] - a[1]; sys = b[2] - a[2]
    wall = (w0 != "" && w1 != "") ? w1 - w0 : secs
    printf "%d %.1f %.1f %s\n", user + sys + 0.5, user, sys, (wall > 0 ? sprintf("%.1f", (user + sys) / wall) : "-")
  }')
  printf ', CPU %s (user %ss, sys %ss)' "$(hms "$cpu")" "$user" "$sys" >&2
  if [[ $cores != - ]]; then
    printf ', %s cores on average' "$cores" >&2
  fi
fi
printf '\n' >&2
exit "$status"
