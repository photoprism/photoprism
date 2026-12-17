#!/usr/bin/env bash

# Tests the s6 finish script of the photoprism service with stubs for date, sleep and s6-svstat.
# The assertions are single-quoted on purpose and evaluated by check, which also reads the run results.
# shellcheck disable=SC2016,SC2034,SC2329
set -uo pipefail

dir="$(cd "$(dirname "$0")/.." && pwd)/dist/services/photoprism"
tmp=$(mktemp -d) || exit 1
failed=0

cleanup() { rm -rf "$tmp"; }
trap cleanup EXIT

mkdir -p "$tmp/bin" "$tmp/svc"
sed "s#/command/s6-svstat#$tmp/bin/s6-svstat#" "$dir/finish" > "$tmp/svc/finish"

# The stubs print a fixed time, count sleeps instead of sleeping, and report the service as wanted up
# until the given number of checks has been made.
printf '#!/bin/sh\necho "$FAKE_NOW"\n' > "$tmp/bin/date"
printf '#!/bin/sh\necho x >> "%s/sleeps"\n' "$tmp" > "$tmp/bin/sleep"
printf '#!/bin/sh\necho x >> "%s/polls"\nn=$(wc -l < "%s/polls")\n[ "$n" -lt "$UP_POLLS" ] && echo true || echo false\n' \
  "$tmp" "$tmp" > "$tmp/bin/s6-svstat"
chmod +x "$tmp/bin/date" "$tmp/bin/sleep" "$tmp/bin/s6-svstat"

# check reports a failed assertion without stopping the remaining cases.
check() {
  if eval "$2"; then echo "ok   $1"; else echo "FAIL $1"; failed=1; fi
}

# finish runs the script at the given time and sets rc, out, sleeps and state.
finish() {
  : > "$tmp/sleeps"
  : > "$tmp/polls"
  out=$(cd "$tmp/svc" && FAKE_NOW=$1 UP_POLLS=${UP_POLLS:-100000} PATH="$tmp/bin:$PATH" sh ./finish 2>&1)
  rc=$?
  sleeps=$(wc -l < "$tmp/sleeps")
  state=$(cat "$tmp/svc/backoff" 2>/dev/null)
}

# The delays double for failed runs in a row, up to 300 seconds.
rm -f "$tmp/svc/backoff"
now=1800000000
delays=""
for _ in $(seq 1 12); do
  finish "$now"
  delays="$delays $sleeps"
  now=$((now + 10))
done
check 'delays double up to 300 seconds' '[ "$delays" = " 1 2 4 8 16 32 64 128 256 300 300 300" ]'
check 'state counts failed runs' '[ "$state" = "12 $((now - 10))" ]'
check 'delay is logged' '[ "$out" = "photoprism: starting again in 300s after 12 failed start(s) in a row" ]'

# A run of 10 minutes or longer starts over at 1 second.
echo "5 1800000000" > "$tmp/svc/backoff"
finish 1800000599
check 'run under 10 minutes counts as failed' '[ "$sleeps" = 32 ] && [ "$state" = "6 1800000599" ]'
echo "5 1800000000" > "$tmp/svc/backoff"
finish 1800000600
check 'run of 10 minutes starts over' '[ "$sleeps" = 1 ] && [ "$state" = "1 1800000600" ]'

# An invalid count or time is ignored, so the script never fails on its own state file.
while IFS='|' read -r content want; do
  printf '%s\n' "$content" > "$tmp/svc/backoff"
  finish 1800000100
  check "state \"$content\" gives ${want}s" '[ "$rc" = 0 ] && [ "$sleeps" = "$want" ]'
done <<'EOF'
|1
abc|1
08 1800000000|1
3 08|8
99999999999999999999 1800000000|1
3 99999999999999999999|8
-4 1800000000|1
2 1800000000 junk|4
EOF
rm -f "$tmp/svc/backoff"
finish 1800000100
check 'missing state file gives 1 second' '[ "$rc" = 0 ] && [ "$sleeps" = 1 ] && [ "$state" = "1 1800000100" ]'

# A service that is being stopped does not wait, and the state stays as it was.
echo "4 1800000000" > "$tmp/svc/backoff"
UP_POLLS=1 finish 1800000010
check 'stop before the wait' '[ "$rc" = 0 ] && [ "$sleeps" = 0 ] && [ "$state" = "4 1800000000" ] && [ -z "$out" ]'
UP_POLLS=3 finish 1800000010
check 'stop during the wait' '[ "$rc" = 0 ] && [ "$sleeps" = 2 ] && [ "$state" = "4 1800000000" ]'

# A state file that cannot be written never stops the service for good.
rm -f "$tmp/svc/backoff"
mkdir "$tmp/svc/backoff"
finish 1800000010
check 'unwritable state is not a permanent failure' '[ "$rc" != 125 ] && [ "$sleeps" = 1 ]'
rmdir "$tmp/svc/backoff"

# s6 must not end the wait before the longest delay has passed.
check 'timeout-finish exceeds the longest delay' '[ "$(cat "$dir/timeout-finish")" -gt 300000 ]'

exit "$failed"
