## Sources of Truth

- Makefile targets (always prefer existing targets): see the `Makefile`
- Developer Guide – Setup: https://docs.photoprism.app/developer-guide/setup/
- Developer Guide – Tests: https://docs.photoprism.app/developer-guide/tests/
- Contributing: `CONTRIBUTING.md`
- Security: `SECURITY.md`
- REST API: https://docs.photoprism.dev/ (Swagger), https://docs.photoprism.app/developer-guide/api/ (Docs)
- Code Maps: `CODEMAP.md` (Backend/Go), `frontend/CODEMAP.md` (Frontend/JS)
- Terminology Glossary: `GLOSSARY.md` (single source for term definitions across specs/docs)
- Package-level `README.md` files under `internal/`, `pkg/`, `frontend/`, and `frontend/src/` for detailed package documentation.
- Go symbol definitions, callers, and references: the `mcp__gopls__*` tools, when configured (see `.mcp.json.example` and `make tools-mcp`). They answer from the Go type checker, so a reference list is exact. They see Go only; `rg` remains the tool for the frontend, templates, and config. The `gopls-mcp` skill covers response cost and the non-Go fallback.
  - The tools are deferred: load them with `ToolSearch` first, e.g. `select:mcp__gopls__go_search,mcp__gopls__go_symbol_references,mcp__gopls__go_diagnostics`.
  - Before changing a shared Go function or type, get its references from `go_symbol_references` (or locate it with `go_search`). The list includes `plus/`, `pro/` and `portal/`, which a package-qualified grep misses, as do the gitignore-filtered results of the `LSP` tool.
  - After Go edits, run `go_diagnostics` on the edited files.
- Searches across editions: `plus/`, `pro/`, `portal/` and `specs/` are gitignored in the main checkout, so a plain `rg` skips them. Use `rg --no-ignore -g '!**/node_modules/**' -g '!.local/**' -g '!storage/**' -g '!*/storage/**' -g '!assets/static/build/**' -g '!specs/generated/**' <pattern>`.
- Frontend dependency pin rationale, override layer, and orphan-audit pattern: `frontend/README.md` (check before bumping any non-caret pin or adding/removing a top-level dep).

> Quick Tip: to inspect GitHub issue details without leaving the terminal, run `curl -s https://api.github.com/repos/photoprism/photoprism/issues/<id>`; if `gh` is set up, you MAY also run `gh issue view <id> -R photoprism/photoprism`.

> Frontend test sequences (Vitest / TestCafe / Playwright), hidden-route UI gotchas, and acceptance-test flow live in `frontend-rules.md`.
