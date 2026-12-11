#!/usr/bin/env bash

# Tests the compiled-catalog check of gettext-lint.mjs against a scratch copy of the de and fr catalogs.
# The assertions are single-quoted on purpose and evaluated by check, which also reads rc and out.
# shellcheck disable=SC2016,SC2034,SC2329
set -uo pipefail
unset GETTEXT_JSON_PATH

root="$(cd "$(dirname "$0")/../.." && pwd)"
tmp=$(mktemp -d) || exit 1
failed=0

cleanup() { rm -rf "$tmp"; }
trap cleanup EXIT

# check reports a failed assertion without stopping the remaining cases.
check() {
  if eval "$2"; then echo "ok   $1"; else echo "FAIL $1"; failed=1; fi
}

# lint runs the copied script in the scratch tree and stores its exit code and output in rc and out.
lint() {
  out=$(cd "$tmp/tree" && TMPDIR="$tmp/t" node scripts/gettext-lint.mjs 2>&1)
  rc=$?
}

# compiled prints the number of compiled findings from the lint summary.
compiled() {
  sed -n 's/^  compiled  *frontend=\([0-9]*\).*/\1/p' <<<"$out"
}

if [[ ! -x "$root/node_modules/.bin/vue-gettext-compile" ]]; then
  echo "skip gettext-lint tests: run 'make -C frontend install' first"
  exit 0
fi

locales="$tmp/tree/frontend/src/locales"
mkdir -p "$tmp/t" "$tmp/tree/scripts" "$locales/json" "$tmp/node_modules/.bin"
# npm adds node_modules/.bin of every parent directory to PATH, so the scratch tree pins node and sh, the binaries its npm scripts start.
ln -s "$(command -v node)" "$tmp/node_modules/.bin/node"
ln -s "$(command -v sh)" "$tmp/node_modules/.bin/sh"
cp "$root/scripts/gettext-lint.mjs" "$tmp/tree/scripts/"
cp "$root/frontend/package.json" "$root/frontend/gettext.config.js" "$tmp/tree/frontend/"
ln -s "$root/node_modules" "$tmp/tree/frontend/node_modules"
for l in de fr; do
  cp "$root/frontend/src/locales/$l.po" "$locales/"
  cp "$root/frontend/src/locales/json/$l.json" "$locales/json/"
done

lint
check "passes when the json matches the po files" '[[ $rc -eq 0 && $(compiled) == 0 ]]'
check "removes its temporary directory" '! compgen -G "$tmp/t/gettext-lint-*" >/dev/null'

touch -d "2000-01-01" "$locales/json/de.json"
lint
check "ignores file times" '[[ $rc -eq 0 && $(compiled) == 0 ]]'

node -e 'const f=process.argv[1];const fs=require("fs");fs.writeFileSync(f,JSON.stringify(JSON.parse(fs.readFileSync(f,"utf8")),null,2)+"\n")' "$locales/json/fr.json"
lint
check "ignores json formatting" '[[ $rc -eq 0 && $(compiled) == 0 ]]'

node -e 'const f=process.argv[1];const fs=require("fs");const j=JSON.parse(fs.readFileSync(f,"utf8"));const m=j.fr;j.fr=Object.fromEntries(Object.keys(m).reverse().map((k)=>[k,m[k]]));fs.writeFileSync(f,JSON.stringify(j))' "$locales/json/fr.json"
lint
check "ignores key order" '[[ $rc -eq 0 && $(compiled) == 0 ]]'

sed -i '/^msgid "Cancel"$/{n;s/^msgstr "Annuler"$/msgstr "Abandonner"/}' "$locales/fr.po"
lint
check "fails when a po file changed without a compile" '[[ $rc -eq 1 && $(compiled) == 1 ]]'
check "names the stale locale and message" '[[ $out == *"\"locale\":\"fr\""*"stale (1 messages differ)"*"\"msgids\":[\"Cancel\"]"* && $out != *"\"locale\":\"de\""* ]]'
check "removes its temporary directory after a finding" '! compgen -G "$tmp/t/gettext-lint-*" >/dev/null'

(cd "$tmp/tree/frontend" && npm run --silent gettext-compile >/dev/null 2>&1)
lint
check "passes again after gettext-compile" '[[ $rc -eq 0 && $(compiled) == 0 ]]'

sed -i 's/^msgstr "Abbrechen"$/msgstr ""/' "$locales/de.po"
lint
check "fails when a translation was removed" '[[ $rc -eq 1 && $out == *"\"locale\":\"de\""*"stale (1 messages differ)"*"\"msgids\":[\"Cancel\"]"* ]]'
(cd "$tmp/tree/frontend" && npm run --silent gettext-compile >/dev/null 2>&1)

cp "$locales/json/de.json" "$locales/json/xx.json"
rm "$locales/json/fr.json"
lint
check "fails on json without a po file" '[[ $rc -eq 1 && $out == *"\"locale\":\"xx\",\"detail\":\"no matching .po file,"* ]]'
check "fails on a po file without json" '[[ $out == *"\"locale\":\"fr\",\"detail\":\"missing, run"* && $(compiled) == 2 ]]'
rm "$locales/json/xx.json"
(cd "$tmp/tree/frontend" && npm run --silent gettext-compile >/dev/null 2>&1)

sed -i '/^"Language: de\\n"$/d' "$locales/de.po"
lint
check "fails when gettext-compile fails" '[[ $rc -eq 1 && $out == *"gettext-compile failed: Error: No Language headers found!"* && $(compiled) == 1 ]]'
check "removes its temporary directory after a failed compile" '! compgen -G "$tmp/t/gettext-lint-*" >/dev/null'
cp "$root/frontend/src/locales/de.po" "$locales/"

# The compiler lookup walks up from the scratch tree, so it must not lie inside the repository.
if [[ $tmp != "$root"/* ]]; then
  rm "$tmp/tree/frontend/node_modules"
  lint
  check "skips with a warning without the compiler" '[[ $rc -eq 0 && $out == *"compiled check skipped"* && $out == *"compiled          skipped (frontend dependencies missing)"* ]]'
else
  echo "skip skips with a warning without the compiler (scratch tree inside the repository)"
fi

exit "$failed"
