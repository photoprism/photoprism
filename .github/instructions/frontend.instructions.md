---
applyTo: "frontend/**"
---

# Frontend Instructions (Vue 3)

**Last Updated:** December 17, 2026

Detailed rules live in `frontend/AGENTS.md`; dependency pins and the override layer are documented in `frontend/README.md`.

## Style

- Options API only. Do not introduce TypeScript (no `.ts` files, no `<script lang="ts">`), the Composition API, or `<script setup>`.
- Keep the SFC block order `<template>` → `<script>` → `<style>`, and prefer existing components and Vuetify defaults over new ones.
- Every method, computed property, and watcher that is not a trivial getter needs a compact doc comment.
- Run `make fmt-js` and `make lint-js`. ESLint owns JS and Vue, Prettier owns CSS/SCSS/SASS only, and ESLint no longer invokes Prettier — do not reflow JS to satisfy Prettier.

## State & Data

- Shared state lives in reactive singleton modules under `src/common/` and `src/app/`, for example `common/config.js` and `app/session.js`. Extend an existing singleton or add a new one alongside its peers; do not propose Vuex or Pinia.
- Route entity mutations through the model methods in `src/model/` instead of calling `$api` directly from components.
- Avoid unnecessary reactivity and re-renders. Version pins without a caret in `frontend/package.json` are intentional — check `frontend/README.md` before changing one, and justify any new dependency.

## Tests

- New functions, including helpers, and new components need Vitest coverage; update the existing tests when behavior changes.
- Cover each behavior change with a unit test, an acceptance test, or a stated reason, in the order `.claude/rules/go-testing.md` § Go Test Coverage describes.
- Run the tests with `make test-js` (watch mode: `make vitest-watch`). Do not suggest a bare `npx vitest run`: the npm script sets `TZ`, `BUILD_ENV`, `NODE_ENV`, and `BABEL_ENV`, and dozens of component and date tests fail spuriously without them.

## Translations

- Every user-visible string goes through `$gettext`; never hardcode a locale string. Standardized technical identifiers such as `Client ID`, `OIDC`, and `UUID` stay literal.
- Tooltips, labels, buttons, and short imperative phrases use Title Case; running prose, full sentences, and notifications use sentence case.
- A native void element (`<img>`, `<br>`, `<input>`) silently drops every following bare `{{ $gettext(...) }}` from the catalog — wrap the interpolation in an element such as `<span>`. `make lint-js` flags this pattern.
- Search `frontend/src/locales/translations.pot` before adding a string. Reuse an existing message if the meaning and context match.
- Unless the task explicitly includes a catalog update, do not run `make gettext-extract`, `make gettext-compile`, or equivalent commands that update catalogs. Keep catalogs under `frontend/src/locales/` and `assets/locales/` out of feature edits, commits, and PRs.
- A maintainer regenerates the catalogs in a separate commit before release. After adding or moving translated strings, run `make gettext-lint` and report any findings. Missing coverage for a new string is not permission to regenerate catalogs.
