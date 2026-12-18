# Intake: Migrate HexoKit Org References to `shllai/*` (H1)

**Change**: 261218-6xt7-shllai-org-migration
**Created**: 2026-12-18

## Origin

> Execute step H1 (Migrate desktop.go, ensure-pinned-tmux.sh, gig install hints, UI/archive links & docs to shllai/*) of the plan at /home/sahil/code/shllai/hexokit/fab/plans/sahil/26-12-18-shllai-org-migration.md. Read the whole plan first (Decisions and Rules bind you), then implement only the H1 Brief.

One-shot invocation from the cross-repo migration plan `/home/sahil/code/shllai/hexokit/fab/plans/sahil/26-12-18-shllai-org-migration.md` (Step **H1** — `hexokit` slice). All architectural decisions and cross-repo guardrails were pre-decided in the plan's **Decisions Already Taken** and **Rules** sections and bind this change without reopening.

## Why

All toolkit repositories were transferred from `github.com/sahil87/*` to `github.com/shllai/*` (with `sahil87/shll` renamed to `shllai/shll-cli`, `sahil87/hexokit-site` renamed to `shllai/hexokit-website`, and `sahil87/homebrew-tap` deprecated and frozen read-only under `sahil87`).

In `hexokit`, runtime code, build/test scripts, CLI hints, in-app help links, What's New archive pages, and published docs still point at `github.com/sahil87/*`, deprecated `brew install sahil87/tap/gig` hints, and a legacy `https://hexokit.com/link` URL:

1. **Fragile transfer redirects in runtime & test infrastructure:** `internal/desktop` queries `api.github.com/repos/sahil87/hexokit/releases/...`, `scripts/ensure-pinned-tmux.sh` downloads pinned tmux archives from `https://github.com/sahil87/tmux/releases/download`, and `internal/push` sets VAPID `sub` to `https://github.com/sahil87/hexokit`. Relying on GitHub's `301` transfer redirects is brittle and breaks whenever redirect chains change or strict HTTP clients are involved.
2. **Deprecated Homebrew hints & legacy link URL:** Missing-`gig` CLI errors and `xk doctor` hints still instruct users to run `brew install sahil87/tap/gig` against a deprecated, frozen tap instead of `shll install gig` / `https://shll.ai/install`. `docs/whats-new/4.0/index.html` still points at the frozen forwarding shim `https://hexokit.com/link` instead of the canonical `https://shll.ai/link`.
3. **Stale in-app UI links & documentation:** In-app help links (`NOTIFICATIONS_HELP_URL`, `STATUS_DOT_DOCS_URL`), the What's New archive footer, `app/desktop/package.json`, `README.md`, `docs/site/*.md`, `fab/project/{constitution,context}.md`, and test-script comments still point at `sahil87/*`.

Updating all H1 surfaces to `shllai/*` and `https://shll.ai/{install,link}` — while strictly preserving legacy Homebrew Cellar fallback constants (`selfpath.BrewFormula`), Go module paths / `telemetry` imports, and `appId: ai.shll.run-kit` — eliminates transfer-redirect dependency and aligns `hexokit` with the rest of the Wave 1 toolkit migration.

## What Changes

### 1. Runtime & Scripts

- **`app/backend/internal/desktop/desktop.go:47`**:
  Change `DefaultRepo` from `"sahil87/hexokit"` to `"shllai/hexokit"`.
  - Update unit tests in `app/backend/internal/desktop/release_test.go` (lines 80–81 and 174) to assert `/repos/shllai/hexokit/releases/latest` and `/repos/shllai/hexokit/releases/tags/v3.13.0`.
- **`scripts/ensure-pinned-tmux.sh:2,74`**:
  Update default `RK_TMUX_DOWNLOAD_BASE_URL` on line 74 from `https://github.com/sahil87/tmux/releases/download` to `https://github.com/shllai/tmux/releases/download`, and update header comment on line 2 (`sahil87/tmux` → `shllai/tmux`).
- **`app/backend/internal/push/send.go:43`**:
  Change `const vapidSubscriber = "https://github.com/sahil87/hexokit"` to `"https://github.com/shllai/hexokit"`.
- **`app/desktop/package.json:6`**:
  Change `"homepage": "https://github.com/sahil87/hexokit"` to `"https://github.com/shllai/hexokit"`.
  - **Keep unchanged:** `appId: ai.shll.run-kit` in `app/desktop/electron-builder.yml` and do not touch `app/desktop/src/`.

### 2. Retire Deprecated Homebrew `gig` Install Hints & Update CLI Help/Examples

Replace deprecated `(brew install sahil87/tap/gig)` copy with `shll install gig (https://shll.ai/install)` across all four CLI/internal hint sites and their matching unit tests:

- **`app/backend/cmd/xk/doctor_gig.go:89`**:
  ```go
  return errors.New("gig is not installed — install it with shll install gig (https://shll.ai/install)")
  ```
- **`app/backend/cmd/xk/doctor_gig.go:111`**:
  ```go
  Hint: "install gig with shll install gig (https://shll.ai/install)",
  ```
- **`app/backend/internal/gigfacts/events.go:207`**:
  ```go
  var errGigRequired = fmt.Errorf("%w — install it with shll install gig (https://shll.ai/install)", gigsettings.ErrNotInstalled)
  ```
- **`app/backend/internal/gigfacts/hint.go:8`**:
  ```go
  const installHintFormat = "gig is required for %s: install it with shll install gig (https://shll.ai/install)"
  ```
- **Matching tests:**
  - `app/backend/cmd/xk/doctor_test.go:2662` → `"install gig with shll install gig (https://shll.ai/install)"`
  - `app/backend/cmd/xk/gig_facts_test.go:148` → `"gig is required for xk mux process: install it with shll install gig (https://shll.ai/install)"`
  - `app/backend/internal/gigfacts/gigfacts_test.go:44` → `"gig is required for starting an agent: install it with shll install gig (https://shll.ai/install)"`
  - (`app/backend/internal/gigfacts/events_test.go:198` checks `strings.Contains(err.Error(), "shll install")` — continues to pass.)
- **CLI help & examples:**
  - `app/backend/cmd/xk/riff.go:76`: `- 'wt' must be on your PATH (https://github.com/shllai/wt).`
  - `app/backend/cmd/xk/riff.go:561`: `"xk riff: wt not found on PATH (required companion tool — see https://github.com/shllai/wt)"`
  - `app/backend/cmd/xk/operator_hooks.go:136`: `  xk operator hooks forward --repo shllai/hexokit`

### 3. In-App UI & What's New Archive Links

- **`app/frontend/src/components/global-chrome.tsx:20`**:
  Change `NOTIFICATIONS_HELP_URL` to `"https://github.com/shllai/hexokit/blob/main/docs/site/notifications.md"`.
- **`app/frontend/src/components/sidebar/row-flyout-card.tsx:117`**:
  Change `STATUS_DOT_DOCS_URL` to `"https://github.com/shllai/hexokit/blob/main/docs/site/status-dot.md"`.
  - Update e2e assertion in `app/frontend/tests/e2e/row-flyout.spec.ts:314` to `"https://github.com/shllai/hexokit/blob/main/docs/site/status-dot.md"`.
- **`app/backend/internal/announce/archive.html:775`**:
  Change `<a href="https://github.com/sahil87/hexokit" ...>` to `<a href="https://github.com/shllai/hexokit" ...>`.
- **`docs/whats-new/4.0/index.html:103`**:
  Change `https://hexokit.com/link` to `https://shll.ai/link`.

### 4. Docs, Project Metadata & Comments

- **`README.md`**:
  - Update raw image URLs (lines 1, 66, 131), shields.io badges & release/stargazer links (line 5), and GitHub repo links (`shllai/hexokit`, `shllai/wt`, `shllai/fab-kit`, `shllai/gig` on lines 9, 60, 103, 149).
  - Replace stale "via Homebrew" install/upgrade prose (lines 17, 48, 241) with direct `shll` install/update wording consistent with `https://shll.ai/install` and `shll standards install-composition`.
- **`docs/site/*.md`**:
  - `docs/site/gui.md:3`: `https://github.com/shllai/hexokit/blob/main/README.md`
  - `docs/site/notifications.md:3`: `https://github.com/shllai/hexokit/blob/main/README.md`
  - `docs/site/cron-schedule-kinds.md:3,5`: `https://github.com/shllai/hexokit/blob/main/README.md` and `https://github.com/shllai/hexokit/blob/main/docs/specs/cron.md`
  - `docs/site/status-dot.md:3,28,72`: `shllai/hexokit` blob and raw URLs
  - `docs/site/workflows.md:11,14`: `https://github.com/shllai/wt` and `https://github.com/shllai/gig`
  - `docs/site/agent-hooks.md:95`: `https://github.com/shllai/hexokit/pull/1089`
  - `docs/site/telemetry.md:5`: `https://github.com/shllai/shll-cli/tree/main/src/telemetry` and `https://github.com/shllai/shll-cli/blob/main/src/telemetry/contract-v1.md`
  - `docs/site/install.md`:
    - Lines 37, 112, 129: `shllai/hexokit` and `shllai/wt` links.
    - Lines 13, 85: replace stale "via Homebrew" install/update prose with `shll` direct-release prose (`https://shll.ai/install`).
    - Line 89 (legacy formula migration callout): keep historical `sahil87/tap/rk`, `sahil87/tap/run-kit`, `sahil87/tap/hexokit` keg names intact (deprecated tap stays under `sahil87`), and replace the trailing `brew install sahil87/tap/hexokit` reinstall suggestion with `curl -fsSL https://shll.ai/install | sh`.
- **Project files & config/script comments**:
  - `fab/project/constitution.md:78`: `sahil87/shll` → `shllai/shll-cli`
  - `fab/project/context.md:64`: `sahil87/tmux` → `shllai/tmux`
  - `configs/tmux/pinned-version.env:1,3`: `sahil87/tmux` → `shllai/tmux` and `https://github.com/shllai/tmux/releases/download/v<TMUX_VERSION>/checksums.txt`
  - `justfile:100`, `scripts/test-backend.sh:2`, `scripts/test-backend-race.sh:2`, `scripts/test-demo.sh:130`, `app/backend/tests/demo/retire-tmux-shim.demo:1`: `sahil87/tmux` → `shllai/tmux`

### 5. Explicit Non-Changes (Binding Guardrails)

- **Do NOT change** `BrewFormula = "sahil87/tap/hexokit"` in `app/backend/internal/selfpath/selfpath.go:45` or its legacy Homebrew fallback tests (`upgrade_test.go`, `api/update_test.go`, `updatecheck_test.go`).
- **Do NOT change** Go module paths or `github.com/sahil87/shll/src/telemetry v0.2.1` imports in `app/backend/go.mod`, `app/backend/go.sum`, or Go import statements.
- **Do NOT change** `appId: ai.shll.run-kit` in `app/desktop/electron-builder.yml` and do not modify `app/desktop/src/`.
- **Do NOT churn** unrelated synthetic test-fixture repo strings (e.g., `prstatus_test.go`, `status-bar.test.tsx`, `workspace-launcher.spec.ts`) that do not assert changed production constants.
- **Never introduce** `https://hexokit.com/install` or `https://hexokit.com/link`.

### 6. Verification & PR Evidence

- Run `just lint`, `just test-backend-race`, `just test-pinned-tmux`, `just test-frontend`, `just build`, and targeted e2e (`just pw test row-flyout` or `just test-e2e`).
- Add a CLI transcript demo (`app/backend/tests/demo/shllai-org-migration.demo`) exercising `xk riff --help` and missing-`wt`/missing-`gig` CLI hints (per Constitution § PR Evidence for changed `xk` CLI output) and run `just demo shllai-org-migration --before`. Frontend changes are `href`-only URL updates covered by `row-flyout.spec.ts` (no layout/visual behavior change).

## Affected Memory

- `hexokit/build-and-release`: (modify) Update pinned tmux manifest/download URL references from `sahil87/tmux` to `shllai/tmux` (keep frozen `sahil87/homebrew-tap` bridge and `sahil87/tap/hexokit` fallback prose unchanged).
- `hexokit/architecture/backend-packages`: (modify) Update `internal/desktop` `DefaultRepo` (`shllai/hexokit`) and telemetry contract link (`shllai/shll-cli`), keeping `selfpath.BrewFormula = "sahil87/tap/hexokit"` and `github.com/sahil87/shll/src/telemetry` Go module import unchanged.
- `hexokit/architecture/overview`: (modify) Update canonical GitHub repo from `sahil87/hexokit` to `shllai/hexokit` (preserving legacy `sahil87/tap/hexokit` formula name).
- `hexokit/architecture/testing`: (modify) Update pinned `sahil87/tmux` test harness documentation to `shllai/tmux`.
- `hexokit/toolkit-standards`: (modify) Update `docs/site` absolute GitHub URLs (`shllai/hexokit`), `shllai/shll-cli` canonical standards reference, and updated `wt` URL (`https://github.com/shllai/wt`).
- `hexokit/telemetry`: (modify) Update public telemetry contract link from `sahil87/shll` to `shllai/shll-cli` (keeping `github.com/sahil87/shll/src/telemetry` Go module path).
- `hexokit/tmux-guard-shim`: (modify) Update `sahil87/tmux` references to `shllai/tmux`.

## Impact

- **Backend Go (`app/backend/`)**: `internal/desktop`, `internal/push`, `internal/gigfacts`, `internal/announce`, `cmd/xk` (`doctor_gig.go`, `riff.go`, `operator_hooks.go`), plus matching unit tests and a new CLI demo file under `app/backend/tests/demo/`.
- **Scripts & Config (`scripts/`, `configs/`, `justfile`)**: `scripts/ensure-pinned-tmux.sh`, `configs/tmux/pinned-version.env`, `scripts/test-{backend,backend-race,demo}.sh`, `justfile`.
- **Desktop packaging (`app/desktop/`)**: `app/desktop/package.json` (`homepage` field only; no `app/desktop/src/` changes).
- **Frontend (`app/frontend/`)**: `global-chrome.tsx` (`NOTIFICATIONS_HELP_URL`), `row-flyout-card.tsx` (`STATUS_DOT_DOCS_URL`), and `tests/e2e/row-flyout.spec.ts`.
- **Docs & Project (`README.md`, `docs/site/`, `docs/whats-new/`, `fab/project/`)**: Published docs, What's New 4.0 page, `fab/project/constitution.md`, `fab/project/context.md`.

## Open Questions

None — all scope choices and guardrails are locked by `/home/sahil/code/shllai/hexokit/fab/plans/sahil/26-12-18-shllai-org-migration.md`.

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Certain | Follow all plan Decisions & Rules verbatim: keep `selfpath.BrewFormula = "sahil87/tap/hexokit"`, Go `go.mod` / `github.com/sahil87/shll/src/telemetry` imports, and `appId: ai.shll.run-kit`; use `https://shll.ai/{install,link}` exclusively | Explicitly locked in `26-12-18-shllai-org-migration.md` § Decisions Already Taken and § Rules (Do Not Reopen at Intake) | S:95 R:95 A:95 D:95 |
| 2 | Confident | Format retired `gig` install hints as `shll install gig (https://shll.ai/install)` across `doctor_gig.go`, `gigfacts/events.go`, and `gigfacts/hint.go` | H1 Brief allows `shll install gig` or `https://shll.ai/install`; including both preserves `events_test.go`'s `"shll install"` check, aligns with `settings-agents-panel.tsx`, and gives non-shll users the canonical bootstrap URL | S:70 R:95 A:80 D:65 |
| 3 | Confident | Leave `app/desktop/src/` and unrelated synthetic test-fixture repo strings untouched, updating only H1 Brief files and tests asserting changed production constants | Matches H1 Brief scope, keeps diff clean, and avoids touching `app/desktop/src/` which would require an unnecessary Electron shell demo recording | S:70 R:85 A:85 D:60 |
| 4 | Confident | Update stale "via Homebrew" / `brew install sahil87/tap/hexokit` reinstall prose in `README.md` and `docs/site/install.md` to `shll` / `https://shll.ai/install` while keeping historical `sahil87/tap/*` keg names in the legacy migration note | Aligns with plan decision to replace new-install hints & docs with `shll` while keeping `sahil87/tap` strictly for legacy migration explanation | S:75 R:90 A:80 D:65 |
| 5 | Confident | Provide a CLI transcript demo (`just demo shllai-org-migration --before`) for the changed `xk` CLI output; treat `NOTIFICATIONS_HELP_URL` and `STATUS_DOT_DOCS_URL` as `href`-only updates verified by `row-flyout.spec.ts` | Conforms to Constitution § PR Evidence and H1 Brief § 5 note | S:70 R:90 A:80 D:60 |

5 assumptions (1 certain, 4 confident, 0 tentative, 0 unresolved).
