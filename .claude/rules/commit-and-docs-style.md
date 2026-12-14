## Commit Messages

Use concise, imperative subjects with a one-word prefix indicating the scope or topic:

- `Config: Add tests for "darktable-cli" path detection`

If the commit relates to specific issues or pull requests, reference their IDs in the message:

- `Docker: Use two stage build to reduce image size #123 #5632`

Commit messages must not exceed 80 characters in length.

Do not add `Co-Authored-By: Claude …` trailers (or any other AI-authorship trailer) to commit messages.

## GitHub Issues

Issue titles MUST be concise, use the imperative mood, and start with a single capitalized prefix followed by a colon and a space, e.g. `Search: Add filter for RAW image formats`. A `Bug` title states what does not work instead, e.g. `PWA: Unable to download or share files`.

Issue descriptions MUST begin with a one-sentence **User Story** in the format: `**As a <role>, I want <goal>, so that <outcome>.**` Use level-3 Markdown headings for sections within issue descriptions, for example `### Acceptance Criteria`. Follow the User Story with a clear summary of the expected behavior, rationale, technical considerations, and constraints.

Descriptions MUST conclude with a checklist of **Acceptance Criteria**:
- Use GitHub checklist formatting: `- [ ]`
- Criteria MUST be clear, testable, and unambiguous.
- Each item MUST use one of the following requirement-level keywords:
  - `MUST`   — required for the issue to be considered complete
  - `SHOULD` — strongly recommended but not strictly required
  - `MAY`    — optional enhancement
- Keep the checklist current: once the work for a criterion is implemented **and verified**, mark it done (`- [x]`).
- Leave items that are unverified, not yet implemented, or skipped optional (`MAY`) enhancements unchecked.
- An issue is complete only when every `MUST` is checked; never tick a box on the strength of a plan alone or an unrun test.
- When referencing an issue from a commit that fulfills some of its criteria, update the matching boxes first.

> Agents MUST create, edit, close, reopen, relabel, or otherwise modify GitHub issues only when explicitly requested by the user. Ticking the Acceptance Criteria checkboxes of an issue you are delivering against, for work that is committed and verified, is not a restricted modification.

The repo's issue templates use the GitHub `type:` property instead of `bug`/`idea` labels. The types are configured for the organization, not in this repo, so read them with `gh api orgs/photoprism/issue-types --jq '.[].name'` rather than assuming — as of September 2026 they are `Task`, `Bug`, `Feature`, `Enhancement` and `Epic`, and the templates name only some of them. `gh issue create --type <name>` sets the type when filing, and `gh issue edit --type <name>` changes it afterwards; neither needs the web UI.

### Which issue type to choose?

The types `Bug`, `Enhancement`, `Feature`, and `Task` are distinguished by what the code was already supposed to do, not by how much work is involved:

- **`Bug`** — Broken functionality that is implemented but does not work as documented.
- **`Enhancement`** — A new capability on top of functionality that already works.
- **`Feature`** — Entirely new functionality that does not yet exist.
- **`Task`** — Something that should work, but was never fully developed, needs refinement, or requires an update (e.g., a dependency upgrade). It is neither a regression nor an addition to working behavior.

The title is a quick test: if it reads naturally as a failure (`Faces: Slow recognition after a correction`), the issue is a `Bug`; if it reads naturally as an imperative, it is not. Once the type is chosen, word the title to match it.

A half-wired mechanism may look like a defect: helpers exist, the intent is legible in the code, and nothing calls them. This is not a `Bug` because nothing regressed; it was never finished. In this case, choose `Task` rather than arguing the intent into a defect. An `Epic` is a tracking issue that remains open until all sub-issues are closed.

## Specifications & Documentation

- Document headings use a **Chicago-style title case**, with additional code- and path-aware normalization rules (see below). Always spell the product name as `PhotoPrism`.
- Use US English spelling in all documentation, headings, issue and PR text, and commit messages (`behavior`, `color`, `labeled`, `license`, `analyze`, `normalize`, `optimize`) — not the British `-our` / `-ise` / `-re` / `-lled` variants. Leave code spans, identifiers, file paths, and quoted external text such as third-party license names verbatim. `.claude/rules/code-comments.md` applies the same rule to code comments.
- When writing CLI examples or scripts, place option flags before positional arguments unless the command requires a different order.
- **Do not hard-wrap Markdown prose.** Write each paragraph and list item on one line, in Markdown files and in text posted elsewhere: GitHub issue descriptions, issue and pull request comments, discussion posts, and email drafts. Markdown renders a soft-wrapped line the same, and agents read the source either way, so fixed-width wraps only add re-wrapping work and noisy diffs; this overrides any agent or editor default that wraps at a column. Keep line breaks where they carry meaning: code blocks, tables, front matter, and deliberate hard breaks. When editing an already wrapped paragraph, unwrap the paragraph you change and leave the rest alone. Commit message bodies and code comments are plain text and keep their own conventions.
- Name environment variables in full in user-facing docs, READMEs, examples, and templates (`PHOTOPRISM_DETECT_NSFW`, not `DETECT_NSFW`), since readers copy them verbatim. CLI flags (`--detect-nsfw`) and YAML option keys keep their own names.
- Use RFC 3339 UTC timestamps in request and response examples, and valid ID, UID and UUID examples in docs and tests.
- Technical specifications in the nested `specs/` subrepository may not be present in every clone or environment. Do not add `Makefile` targets in the main project that depend on `specs/` paths.
  - Auto-generated configuration and command references live under `specs/generated/`. Agents MUST NOT read, analyze, or modify anything in this directory.
  - Nested Git repositories may appear to be ignored; if so, change directories before staging or committing updates.
- **Never reference `specs/` paths from public artifacts** — issue bodies, PR descriptions, package READMEs (`frontend/README.md`, `internal/*/README.md`, etc.), top-level `CODEMAP.md`/`GLOSSARY.md`, code comments outside `specs/`. External readers cannot open those files, so a path to one is a dead link. Hints in `AGENTS.md`, `CLAUDE.md` and `.claude/rules/` files are the documented exception: they may say that the `specs/` repository exists and name a directory a rule depends on, such as `specs/generated/`, but point to "the related specs" rather than to specific files. Quick check: `grep -n "specs/" <file>` should return no matches before saving any public-facing file.

> **Title Case** rules (Chicago-style headline capitalization, with code- and path-aware normalization):
> - Capitalize the first word, the first word after a colon, dash, or end punctuation, and all major words, including the second part of a hyphenated major word.
> - Lowercase only articles, short conjunctions, and short prepositions of three letters or fewer when they are not in one of those positions.
> - Preserve known acronyms (for example, API, CLI, HTTP, JSON) and slash-separated acronym groups (for example, CSV/TSV) as uppercase.
> - Preserve RFC 2119 / RFC 8174 normative keywords (MUST, SHOULD, MAY, SHALL, REQUIRED, RECOMMENDED, OPTIONAL) as uppercase when used in their normative sense. A heading that uses one casually comes back mixed (`What You must Not`), because the formatter cannot tell a normative keyword from an ordinary verb — reword it (`What You Do Not`) rather than hand-editing, which the next format run would undo.
> - Preserve inline code spans (`` `foo` ``), file paths (e.g. `docs/foo-bar.md`), and slash commands (e.g. `/grill-me`) verbatim; do not recase their contents.
> - Use `&` instead of `And`/`Or` in headings.

> Refresh the `**Last Updated:**` date at the top of documents whenever you make changes to their contents, using the format `January 20, 2026` (without time); leave it as-is for simple formatting or whitespace-only edits.
