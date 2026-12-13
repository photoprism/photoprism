#!/usr/bin/env node
//
// gettext-lint.mjs — validate PhotoPrism's gettext catalogs for objective,
// non-linguistic defects that break rendering at runtime:
//
//   1. Placeholder integrity — the set of substitution placeholders in a
//      translation (msgstr) must match the source string (msgid). The frontend
//      uses named `%{name}` ($gettext), positional `{0}` (Vuetify UI messages)
//      and printf verbs (backend messages rendered by Tp); the backend (gotext)
//      uses printf verbs (`%s`, `%d`, `%.1f`, …). A translation that renames,
//      drops, or corrupts a placeholder silently fails to interpolate.
//   2. Whitespace / newline edges — leading/trailing spaces and a trailing
//      newline are structural; msgstr should mirror msgid at its edges.
//   3. Catalog coverage — every literal msgid passed to `$gettext` in the Vue/JS
//      sources must exist in translations.pot. The extractor drops some call and
//      markup forms silently, and a string it never sees renders English in every
//      locale with no other symptom.
//   4. Compiled catalogs - frontend/src/locales/json/*.json must hold what
//      `npm run gettext-compile` produces from the .po files. The check runs
//      that script into a temporary directory and compares content, not file
//      times, which git checkouts do not keep.
//
// It also shells out to `msgfmt -c --check-format` to surface gettext's own
// c-format fatals. Human summary to stderr, JSONL findings to stdout, and a
// non-zero exit when any finding exists (so it can gate CI if desired).
//
// Node stdlib only, apart from the frontend's installed gettext compiler that
// the compiled check runs; without it, that check is skipped with a warning.
// Run from the repository root:
//
//   node scripts/gettext-lint.mjs            # lint everything
//   node scripts/gettext-lint.mjs --json     # JSONL findings only (no summary)
//
// Frontend catalogs: frontend/src/locales/*.po
// Backend catalogs:  assets/locales/<locale>/default.po

import { readFileSync, readdirSync, existsSync, mkdtempSync, rmSync } from "node:fs";
import { spawnSync } from "node:child_process";
import { tmpdir } from "node:os";
import { basename, dirname, join, resolve } from "node:path";

const FRONTEND_DIR = "frontend/src/locales";
const BACKEND_DIR = "assets/locales";
// Extraction sources, mirroring scripts/gettext-extract.sh: the CE frontend plus
// whichever private edition overlays are present in this clone.
const SOURCE_DIRS = ["frontend/src", "plus/frontend", "pro/frontend", "portal/frontend"];
const POT_PATH = join(FRONTEND_DIR, "translations.pot");
const JSON_DIR = join(FRONTEND_DIR, "json");
const jsonOnly = process.argv.includes("--json");
let compiledSkipped = false;

// --- Minimal, multiline-aware .po parser -----------------------------------
// Returns [{ msgctxt, msgid, msgstr, plurals: [msgstr[0], msgstr[1], …] }, …],
// excluding the header entry (empty msgid). Escapes are kept verbatim, so an
// escaped newline reads as the two characters `\` + `n`.
function parsePo(path) {
  const entries = [];
  let cur = null;
  let field = null; // "msgctxt" | "msgid" | "msgid_plural" | "msgstr" | "plural:N"

  const push = () => {
    if (cur && (cur.msgid.length || cur.msgstr.length || cur.plurals.length)) {
      entries.push(cur);
    }
  };

  for (const raw of readFileSync(path, "utf8").split("\n")) {
    const line = raw.replace(/\r$/, "");
    if (line === "" || line.startsWith("#")) {
      continue; // blank lines and comments (incl. flags/refs) are not needed
    }
    const kw = line.match(/^(msgctxt|msgid|msgid_plural|msgstr(?:\[(\d+)\])?)\s+"(.*)"$/);
    if (kw) {
      const key = kw[1];
      const val = kw[3];
      if (key === "msgid") {
        push();
        cur = { msgctxt: "", msgid: "", msgstr: "", plurals: [] };
        field = "msgid";
        cur.msgid += val;
      } else if (key === "msgctxt") {
        field = "msgctxt";
        cur.msgctxt += val;
      } else if (key === "msgid_plural") {
        field = "msgid_plural"; // ignored for placeholder checks (uses msgid)
      } else {
        // msgstr or msgstr[N]
        const idx = kw[2];
        if (idx === undefined || idx === "0") {
          field = "msgstr";
          cur.msgstr += val;
        } else {
          field = `plural:${idx}`;
        }
        if (idx !== undefined) {
          cur.plurals[Number(idx)] = (cur.plurals[Number(idx)] || "") + val;
        }
      }
      continue;
    }
    const cont = line.match(/^"(.*)"$/);
    if (cont && cur && field) {
      if (field === "msgid") cur.msgid += cont[1];
      else if (field === "msgctxt") cur.msgctxt += cont[1];
      else if (field === "msgstr") cur.msgstr += cont[1];
      else if (field.startsWith("plural:")) {
        const n = Number(field.slice(7));
        cur.plurals[n] = (cur.plurals[n] || "") + cont[1];
      }
      // msgid_plural continuations are intentionally dropped
    }
  }
  push();
  return entries;
}

// --- Placeholder extraction -------------------------------------------------
// Named `%{name}` (frontend). Literal `%%` is not a placeholder.
function namedPlaceholders(s) {
  return (s.replace(/%%/g, "").match(/%\{[^}]*\}/g) || []).sort();
}
// Positional `{0}` (Vuetify messages); the closing brace is optional, so a broken `{0` mismatches.
function positionalPlaceholders(s) {
  return s.match(/(?<!%)\{\d+\}?/g) || [];
}
// Go verbs in backend messages rendered by Tp(); same pattern as interpolatePositional in common/gettext.js.
function frontendVerbs(s) {
  return (s.replace(/%%/g, "").match(/%[-+0#]*\d*(?:\.\d+)?[vTtbcdoOqxXUeEfFgGsp]/g) || []);
}
// Frontend placeholders: named, positional, and Go verbs when the msgid has any.
// Verbs are skipped otherwise, so prose like "100%-ban" is not read as a verb.
function frontendPlaceholders(s, withVerbs) {
  return [...namedPlaceholders(s), ...positionalPlaceholders(s), ...(withVerbs ? frontendVerbs(s) : [])].sort();
}
// printf verbs (backend). Matches Go fmt verbs incl. width/precision/index.
function printfVerbs(s) {
  return (s.replace(/%%/g, "").match(/%(?:\d+\$)?[-+ #0]*\d*(?:\.\d+)?[bcdeEfFgGoqstTvxXsdp]/g) || []).sort();
}

function multisetEqual(a, b) {
  if (a.length !== b.length) return false;
  for (let i = 0; i < a.length; i++) if (a[i] !== b[i]) return false;
  return true;
}

// Edge-whitespace / trailing-newline signature.
function edgeSig(s) {
  return {
    lead: /^ /.test(s),
    trail: / $/.test(s),
    nl: s.endsWith("\\n"),
  };
}
function edgeEqual(a, b) {
  const x = edgeSig(a);
  const y = edgeSig(b);
  return x.lead === y.lead && x.trail === y.trail && x.nl === y.nl;
}

// --- msgfmt -c --------------------------------------------------------------
function msgfmtCheck(path) {
  const r = spawnSync("msgfmt", ["-c", "--check-format", "-o", "/dev/null", path], {
    encoding: "utf8",
  });
  if (r.error) return []; // msgfmt not installed → skip silently
  const out = `${r.stdout || ""}${r.stderr || ""}`;
  // Keep only fatal/error lines, drop header-field warnings (Weblate-owned).
  return out
    .split("\n")
    .filter((l) => l.trim() && !/warning: header field/.test(l) && !/warning: /.test(l))
    .map((l) => l.trim());
}

// --- Lint one catalog -------------------------------------------------------
function lintFile(path, side) {
  const findings = [];
  for (const e of parsePo(path)) {
    if (!e.msgid) continue; // header
    const withVerbs = frontendVerbs(e.msgid).length > 0;
    const getPlaceholders = side === "backend" ? printfVerbs : (s) => frontendPlaceholders(s, withVerbs);
    // Compare the primary msgstr and any plural forms that carry content.
    const targets = [e.msgstr, ...e.plurals.filter(Boolean)];
    for (const str of targets) {
      if (!str) continue; // untranslated → not a defect
      const idP = getPlaceholders(e.msgid);
      const strP = getPlaceholders(str);
      if (!multisetEqual(idP, strP)) {
        findings.push({
          file: path,
          side,
          check: "placeholder",
          msgctxt: e.msgctxt || undefined,
          msgid: e.msgid,
          msgstr: str,
          expected: idP,
          found: strP,
        });
      }
      if (!edgeEqual(e.msgid, str)) {
        const ie = edgeSig(e.msgid);
        // A msgid that itself carries edge whitespace is a *source-string* smell:
        // the stray space usually separates adjacent `{{ }}` interpolations and is
        // rendering-sensitive, so it must be fixed at the source (and verified in a
        // browser), not blindly trimmed from each translation. Reported separately
        // from a genuine translation-only whitespace defect (clean msgid).
        findings.push({
          file: path,
          side,
          check: ie.lead || ie.trail || ie.nl ? "source-whitespace" : "whitespace",
          msgctxt: e.msgctxt || undefined,
          msgid: e.msgid,
          msgstr: str,
          idEdges: ie,
          strEdges: edgeSig(str),
        });
      }
    }
  }
  for (const err of msgfmtCheck(path)) {
    findings.push({ file: path, side, check: "msgfmt", detail: err });
  }
  return findings;
}

// --- Catalog coverage (source → POT) ---------------------------------------
// Blanks comments so commented-out code never counts as a live string. Over-
// stripping only hides a finding, so the crude line/block match is preferred
// over a tokenizer that could mistake a comment for source.
function stripComments(src) {
  return src
    .replace(/<!--[\s\S]*?-->/g, "")
    .replace(/\/\*[\s\S]*?\*\//g, "")
    .split("\n")
    .map((line) => (/^\s*\/\//.test(line) ? "" : line))
    .join("\n");
}

// Converts a JS string literal's body to the escaped form used inside a .po msgid.
function poEscape(body, quote) {
  const unescaped = body
    .replace(/\\n/g, "\n")
    .replace(/\\t/g, "\t")
    .replace(new RegExp(`\\\\\\${quote}`, "g"), quote)
    .replace(/\\\\/g, "\\");
  return unescaped
    .replace(/\\/g, "\\\\")
    .replace(/"/g, '\\"')
    .replace(/\n/g, "\\n")
    .replace(/\t/g, "\\t");
}

const LITERAL = /^\s*(`([^`\\]*)`|"((?:[^"\\]|\\.)*)"|'((?:[^'\\]|\\.)*)')/;

// Collects every literal msgid passed to a gettext call in one source file.
// `$pgettext`/`$npgettext` take the context first, so the msgid is their second
// argument; plural forms are checked via the singular, which the POT also carries.
// One receiver level (`view.$gettext(…)`) is matched; the extractor matches any depth.
function sourceMsgids(path) {
  const out = [];
  const src = stripComments(readFileSync(path, "utf8"));
  const calls = /(?:^|[^\w.$])(?:[\w$]+\.)?\$(n?p?)gettext\(([\s\S]{0,400}?)\)/g;
  for (const call of src.matchAll(calls)) {
    let args = call[2];
    if (call[1].includes("p")) {
      const ctx = args.match(LITERAL);
      if (!ctx) continue; // context is not a literal → nothing reliable to check
      args = args.slice(ctx[0].length).replace(/^\s*,/, "");
    }
    const hit = args.match(LITERAL);
    if (!hit) continue; // dynamic argument → intentionally absent from the catalog
    const body = hit[2] ?? hit[3] ?? hit[4];
    if (body === undefined || (hit[1].startsWith("`") && body.includes("${"))) continue;
    out.push({
      msgid: poEscape(body, hit[1][0]),
      line: src.slice(0, call.index).split("\n").length,
    });
  }
  return out;
}

function sourceFiles(dir) {
  const out = [];
  for (const e of readdirSync(dir, { withFileTypes: true })) {
    if (e.isDirectory()) {
      if (["node_modules", "dist", "locales", ".git"].includes(e.name)) continue;
      out.push(...sourceFiles(join(dir, e.name)));
    } else if (/\.(vue|js|ts)$/.test(e.name)) {
      out.push(join(dir, e.name));
    }
  }
  return out;
}

// Flags live `$gettext` literals that never reached the POT.
function lintCoverage() {
  if (!existsSync(POT_PATH)) return [];
  const known = new Set(parsePo(POT_PATH).map((e) => e.msgid));
  const findings = [];
  for (const dir of SOURCE_DIRS.filter((d) => existsSync(d))) {
    for (const file of sourceFiles(dir)) {
      for (const { msgid, line } of sourceMsgids(file)) {
        if (!msgid || known.has(msgid)) {
          continue;
        }
        findings.push({ file, side: "frontend", check: "coverage", msgid, line });
      }
    }
  }
  return findings;
}

// --- Compiled catalogs (.po -> json) ---------------------------------------
// Serializes a value with sorted object keys, so formatting and key order do not count as a difference.
function canonicalJson(value) {
  if (Array.isArray(value)) return `[${value.map(canonicalJson).join(",")}]`;
  if (value && typeof value === "object") {
    const keys = Object.keys(value).sort();
    return `{${keys.map((k) => `${JSON.stringify(k)}:${canonicalJson(value[k])}`).join(",")}}`;
  }
  return JSON.stringify(value);
}

// Reads a compiled catalog as { locale: { msgid: translation } }, or null if it does not parse.
function readCatalog(path) {
  try {
    return JSON.parse(readFileSync(path, "utf8"));
  } catch {
    return null;
  }
}

// Lists the msgids whose translation differs between two compiled catalogs of one locale.
function changedMsgids(locale, a, b) {
  const x = (a && a[locale]) || {};
  const y = (b && b[locale]) || {};
  return [...new Set([...Object.keys(x), ...Object.keys(y)])].filter(
    (id) => canonicalJson(x[id]) !== canonicalJson(y[id])
  );
}

// Reports whether vue-gettext-compile is installed where npm run looks for it, from dir upwards.
function hasCompiler(dir) {
  for (let d = dir; ; d = dirname(d)) {
    if (existsSync(join(d, "node_modules", ".bin", "vue-gettext-compile"))) return true;
    if (dirname(d) === d) return false;
  }
}

// Returns the first error line of a failed compile, since Node prints the stack trace after it.
function compileError(r) {
  if (r.error) return r.error.message;
  const lines = (r.stderr || "").split("\n").map((l) => l.trim()).filter(Boolean);
  return lines.find((l) => /^\w*Error\b.*:/.test(l)) || lines[0] || `exit status ${r.status}`;
}


// Compiles the .po files into a temporary directory with the frontend's own script and flags
// every committed json/*.json whose content differs, is missing, or has no .po file.
function lintCompiled() {
  if (!existsSync(join("frontend", "gettext.config.js"))) return [];
  if (!hasCompiler(resolve("frontend"))) {
    process.stderr.write("gettext-lint: compiled check skipped, run 'make -C frontend install' first\n");
    compiledSkipped = true;
    return [];
  }
  let tmp;
  try {
    tmp = resolve(mkdtempSync(join(tmpdir(), "gettext-lint-")));
    const r = spawnSync("npm", ["run", "--silent", "gettext-compile"], {
      cwd: "frontend",
      env: { ...process.env, GETTEXT_JSON_PATH: tmp },
      encoding: "utf8",
      stdio: ["ignore", "ignore", "pipe"],
    });
    if (r.error || r.status !== 0) {
      return [{ file: JSON_DIR, side: "frontend", check: "compiled", detail: `gettext-compile failed: ${compileError(r)}` }];
    }
    const findings = [];
    const compiled = readdirSync(tmp).filter((f) => f.endsWith(".json")).sort();
    const committed = existsSync(JSON_DIR) ? readdirSync(JSON_DIR).filter((f) => f.endsWith(".json")) : [];
    for (const name of compiled) {
      const locale = basename(name, ".json");
      const file = join(JSON_DIR, name);
      const want = readCatalog(join(tmp, name));
      const have = existsSync(file) ? readCatalog(file) : undefined;
      if (have === undefined || have === null || canonicalJson(have) !== canonicalJson(want)) {
        const msgids = have ? changedMsgids(locale, have, want) : [];
        const state = have === undefined ? "missing" : have === null ? "unreadable" : msgids.length ? `stale (${msgids.length} messages differ)` : "stale";
        findings.push({
          file,
          side: "frontend",
          check: "compiled",
          locale,
          detail: `${state}, run 'make gettext-compile'`,
          msgids: msgids.length ? msgids.slice(0, 5) : undefined,
        });
      }
    }
    for (const name of committed.filter((f) => !compiled.includes(f)).sort()) {
      findings.push({
        file: join(JSON_DIR, name),
        side: "frontend",
        check: "compiled",
        locale: basename(name, ".json"),
        detail: "no matching .po file, remove it or add the .po file",
      });
    }
    return findings;
  } catch (err) {
    return [{ file: JSON_DIR, side: "frontend", check: "compiled", detail: `compiled check failed: ${err.message}` }];
  } finally {
    if (tmp) rmSync(tmp, { recursive: true, force: true });
  }
}

// --- Collect catalogs -------------------------------------------------------
function frontendFiles() {
  if (!existsSync(FRONTEND_DIR)) return [];
  return readdirSync(FRONTEND_DIR)
    .filter((f) => f.endsWith(".po"))
    .map((f) => join(FRONTEND_DIR, f))
    .sort();
}
function backendFiles() {
  if (!existsSync(BACKEND_DIR)) return [];
  const out = [];
  for (const d of readdirSync(BACKEND_DIR, { withFileTypes: true })) {
    if (!d.isDirectory()) continue;
    const p = join(BACKEND_DIR, d.name, "default.po");
    if (existsSync(p)) out.push(p);
  }
  return out.sort();
}

// --- Run --------------------------------------------------------------------
const raw = [];
for (const f of frontendFiles()) raw.push(...lintFile(f, "frontend"));
for (const f of backendFiles()) raw.push(...lintFile(f, "backend"));
raw.push(...lintCoverage());
raw.push(...lintCompiled());

// Collapse source-whitespace findings to one per (side, msgid): the same stray
// space in the source string surfaces once per locale, but it's a single defect.
const all = [];
const seenSource = new Set();
for (const f of raw) {
  if (f.check === "source-whitespace") {
    const key = `${f.side} ${f.msgid}`;
    if (seenSource.has(key)) continue;
    seenSource.add(key);
  }
  all.push(f);
}

for (const finding of all) process.stdout.write(`${JSON.stringify(finding)}\n`);

if (!jsonOnly) {
  const by = (side, check) =>
    all.filter((f) => f.side === side && f.check === check).length;
  const files = (check) => new Set(all.filter((f) => f.check === check).map((f) => f.file)).size;
  const w = (s) => process.stderr.write(`${s}\n`);
  w("");
  w("gettext-lint summary");
  w("--------------------");
  w(`  placeholder       frontend=${by("frontend", "placeholder")}  backend=${by("backend", "placeholder")}  (files=${files("placeholder")})`);
  w(`  whitespace        frontend=${by("frontend", "whitespace")}  backend=${by("backend", "whitespace")}  (translation-side defects, files=${files("whitespace")})`);
  w(`  source-whitespace frontend=${by("frontend", "source-whitespace")}  backend=${by("backend", "source-whitespace")}  (distinct source strings — fix in source, verify rendering)`);
  w(`  msgfmt            frontend=${by("frontend", "msgfmt")}  backend=${by("backend", "msgfmt")}`);
  w(`  coverage          frontend=${by("frontend", "coverage")}  (live $gettext literals missing from the POT)`);
  w(`  compiled          ${compiledSkipped ? "skipped (frontend dependencies missing)" : `frontend=${by("frontend", "compiled")}`}  (json/*.json differing from the .po files — make -C frontend install, then make gettext-compile)`);
  w(`  TOTAL findings: ${all.length}`);
  w("");
}

process.exit(all.length ? 1 : 0);
