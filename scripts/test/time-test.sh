#!/usr/bin/env bash

# Tests time.sh with commands that print go test package results instead of running tests.
# The assertions are single-quoted on purpose and evaluated by check, which also reads rc, out and err.
# shellcheck disable=SC2016,SC2034,SC2329
set -uo pipefail

script="$(cd "$(dirname "$0")" && pwd)/time.sh"
tmp=$(mktemp -d) || exit 1
failed=0

cleanup() { rm -rf "$tmp"; }
trap cleanup EXIT

# check reports a failed assertion without stopping the remaining cases.
check() {
  if eval "$2"; then echo "ok   $1"; else echo "FAIL $1"; failed=1; fi
}

# run calls time.sh with the given arguments and stores its exit status, stdout and stderr.
run() {
  bash "$script" "$@" >"$tmp/out" 2>"$tmp/err"
  rc=$?
  out=$(cat "$tmp/out")
  err=$(cat "$tmp/err")
}

# emit prints its arguments as lines and exits with the status in $EMIT_STATUS.
cat >"$tmp/emit.sh" <<'EOF'
printf '%s\n' "$@"
exit "${EMIT_STATUS:-0}"
EOF
emit=(bash "$tmp/emit.sh")

text=$(printf 'ok  \texample.com/slow\t301.5s\nok  \texample.com/fast\t12.0s\nok  \texample.com/half\t300.0s\nok  \texample.com/above\t300.1s\nok  \texample.com/cached\t(cached)\nFAIL\texample.com/failed\t599.9s\nok  \texample.com/cover\t400.0s\tcoverage: 50.0%% of statements')
json='{"Time":"2026-12-07T10:00:00Z","Action":"pass","Package":"example.com/json","Elapsed":350.2}'
jsonFail='{"Time":"2026-12-07T10:00:00Z","Action":"fail","Package":"example.com/jsonfail","Elapsed":420}'
jsonTest='{"Time":"2026-12-07T10:00:00Z","Action":"pass","Package":"example.com/json","Test":"TestSlow","Elapsed":500}'
jsonOutput='{"Time":"2026-12-07T10:00:00Z","Action":"output","Package":"example.com/json","Output":"ok  \texample.com/json\t350.2s\n"}'

run --timeout=10m label "${emit[@]}" "$text"
check "TextPassesOutputThrough" '[[ $out == "$text" ]]'
check "TextWarnsAboveHalf" '[[ $err == *"warning: example.com/slow took 301.5s, 50.2% of its -timeout 10m"* ]]'
check "TextIgnoresBelowHalf" '[[ $err != *example.com/fast* ]]'
check "TextIgnoresHalf" '[[ $err != *example.com/half* ]]'
check "TextWarnsJustAboveHalf" '[[ $err == *"warning: example.com/above took 300.1s, 50.0% of its -timeout 10m"* ]]'
check "TextIgnoresCached" '[[ $err != *example.com/cached* ]]'
check "TextWarnsForFailedPackage" '[[ $err == *"warning: example.com/failed took 599.9s, 100.0% of its -timeout 10m"* ]]'
check "TextWarnsWithCoverage" '[[ $err == *"warning: example.com/cover took 400.0s"* ]]'
check "TextKeepsExitStatus" '(( rc == 0 ))'
check "TextReportsElapsed" '[[ $err == *"label: elapsed 0h 00m 0"* ]]'

run --timeout 10m label "${emit[@]}" "$jsonOutput" "$jsonTest" "$json" "$jsonFail"
check "JsonWarnsForPackage" '[[ $err == *"warning: example.com/json took 350.2s, 58.4% of its -timeout 10m"* ]]'
check "JsonWarnsForFailedPackage" '[[ $err == *"warning: example.com/jsonfail took 420.0s"* ]]'
check "JsonWarnsOncePerPackage" '(( $(grep -c "warning: example.com/json " <<<"$err") == 1 ))'
check "JsonPassesOutputThrough" '[[ $out == *"$jsonTest"* ]]'

run --timeout 1h30m label "${emit[@]}" "$text"
check "LongerTimeoutNoWarning" '[[ $err != *warning:* ]]'

run --timeout 0 label "${emit[@]}" "$text"
check "ZeroTimeoutNoWarning" '[[ $err != *warning:* && $out == "$text" ]]'

run label "${emit[@]}" "$text"
check "NoTimeoutNoWarning" '[[ $err != *warning:* && $out == "$text" ]]'

EMIT_STATUS=3 run --timeout 10m label "${emit[@]}" "$text"
check "FailureKeepsExitStatus" '(( rc == 3 )) && [[ $err == *"exit status 3"* ]]'
check "FailureStillWarns" '[[ $err == *"warning: example.com/slow"* ]]'

EMIT_STATUS=3 run label "${emit[@]}" "$text"
check "FailureKeepsExitStatusWithoutTimeout" '(( rc == 3 ))'

if command -v script >/dev/null; then
  # A terminal gets the output as the command prints it and no warning.
  script -qec "bash $(printf '%q ' "$script" --timeout 10m label "${emit[@]}" "$text")" /dev/null >"$tmp/tty" 2>&1
  tty=$(tr -d '\r' <"$tmp/tty")
  check "TerminalNoWarning" '[[ $tty == *example.com/slow* && $tty != *warning:* && $tty == *"label: elapsed"* ]]'
else
  echo "skip TerminalNoWarning (script not installed)"
fi

run --timeout 10x label "${emit[@]}" "$text"
check "UnreadableTimeoutStillRuns" '(( rc == 0 )) && [[ $out == "$text" && $err == *"cannot read timeout"* && $err != *warning:* ]]'

run --timeout= label "${emit[@]}" "$text"
check "EmptyTimeoutNoWarning" '(( rc == 0 )) && [[ $out == "$text" && $err != *warning:* ]]'

# Output redirected to a file keeps every line of both streams and what the file already held.
both=(bash -c 'for i in $(seq 1 40); do echo "out-$i"; echo "err-$i" >&2; done; printf "ok  \texample.com/slow\t400.0s\n"')
bash "$script" --timeout=10m label "${both[@]}" >"$tmp/log" 2>&1
log=$(cat "$tmp/log")
check "FileKeepsBothStreams" '(( $(grep -cE "^(out|err)-" <<<"$log") == 80 )) && [[ $log == *"warning: example.com/slow took 400.0s"* ]]'
echo earlier >"$tmp/log"
bash "$script" --timeout=10m label "${both[@]}" >>"$tmp/log" 2>&1
log=$(cat "$tmp/log")
check "FileAppendKeepsEarlierContent" '[[ $log == earlier* && $log == *warning:* ]] && (( $(grep -cE "^(out|err)-" <<<"$log") == 80 ))'

# A process the command leaves running with its own stdio does not hold up the report.
start=$SECONDS
bash "$script" --timeout=10m label bash -c 'sleep 4 </dev/null >/dev/null 2>&1 & echo started' >"$tmp/leftover" 2>&1
took=$((SECONDS - start))
check "LeftoverProcessDoesNotBlock" '(( took < 3 )) && [[ $(cat "$tmp/leftover") == *"label: elapsed"* ]]'

# A line reaches the reader while the command still runs, so output is not lost when a run is killed.
bash "$script" --timeout 10m label bash -c 'echo first; sleep 2' >"$tmp/live" 2>/dev/null &
pid=$!
sleep 1
live=$(cat "$tmp/live")
wait "$pid"
check "PassesOutputThroughPromptly" '[[ $live == first ]]'

run --timeout 10m label
check "MissingCommandRefused" '(( rc == 2 )) && [[ $err == *Usage:* ]]'

for d in "90s:90" "1m30s:90" "1.5m:90" "2h:7200" "500ms:0.5"; do
  value=$(bash -c 'source <(sed -n "/^duration_seconds()/,/^}/p" "$1"); duration_seconds "$2"' _ "$script" "${d%%:*}")
  check "Duration ${d%%:*}" '[[ $value == "${d##*:}" ]]'
done

exit "$failed"
