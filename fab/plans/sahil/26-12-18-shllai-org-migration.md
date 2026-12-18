# Complete `sahil87` → `shllai` GitHub Org Migration Across All Toolkit Repos

> Plan doc, written 2026-12-18 from a `/fab-discuss` audit in `hexokit`.
> Spans all 10 local repositories under `/home/sahil/code/shllai/`:
> `shll-cli`, `hexokit-website`, `hexokit`, `fab-kit`, `hexokit-telemetry`, `hop`, `tu`, `wt`, `gig`, `idea`
> (plus GitHub/org housekeeping; `shllai/tmux` and `shllai/.github` need no changes).
>
> **Status (2026-12-18).** Ready for operator execution. All 10 code changes (`S1`, `M1`, `H1`, `F1`, `T1`, `O1`, `U1`, `W1`, `G1`, `I1`) are **100% independent and execute in parallel**; `S1` (`shll-cli`) is P0 urgent because `shll update` is broken right now and `hexokit-website`'s daily `Refresh: Help` cron (`07:13 UTC`) will fail until `RS` ships.

---

## Problem

All toolkit repositories were transferred from `github.com/sahil87/*` to `github.com/shllai/*` (with `sahil87/shll` renamed to `shllai/shll-cli`, `sahil87/hexokit-site` renamed to `shllai/hexokit-website`, and `sahil87/homebrew-tap` deprecated/frozen under `sahil87`).

1. **`shll update`, `shll install`, and `shll check-updates --source github` are broken across all 9 tools right now.**
   `shll-cli/src/internal/releases/releases.go` hardcodes `githubOwner = "sahil87"`, disables HTTP redirects (`http.ErrUseLastResponse`), and fails closed unless the first `Location` header contains `/releases/tag/`. GitHub's repo-transfer redirect now returns `301 → https://github.com/shllai/<repo>/releases/latest` as the first hop, aborting every target. Even updating only the owner to `"shllai"` leaves `shll` self-update broken because `shllSelf.Repo = "shll"` redirects `301 → shllai/shll-cli/releases/latest`.
2. **Scheduled CI & standalone scripts are broken or about to break.**
   - `hexokit-website/.github/workflows/refresh-help.yml` (`07:13 UTC` daily) runs `curl -fsSL https://shll.ai/install | sh`, which installs `shll v0.3.18` and immediately fails inside `shll update --setup`.
   - `shll-cli/.github/workflows/installer.yml` fails on the same step if triggered.
   - `fab-kit/scripts/install.sh` hardcodes `REPO="sahil87/fab-kit"` and uses `curl -fsSL -w '%{redirect_url}'` (prints empty string with `-L`), failing unconditionally.
3. **Runtime code, CI workflows, and websites still rely on fragile GitHub `301` transfer redirects** (`shll-cli` `list --json`/`changelog`/`pages.yml`, `hexokit` `xk desktop` & `ensure-pinned-tmux.sh`, `fab-kit` `download.go`, `hexokit-website` `refresh-readme.yml` & Astro components, `tu` maintenance scripts, `hexokit-telemetry` dashboard links).
4. **Deprecated Homebrew tap hints & stale docs remain.** Several CLI hints (`hexokit`, `fab-kit`, `hop`) and embedded skills (`tu`, `wt`) still direct users to `brew install sahil87/tap/...` instead of `shll`-based releases, and `shllai/idea` still holds an unused `HOMEBREW_TAP_TOKEN` secret.

---

## Decisions Already Taken (Do Not Reopen at Intake)

| Decision | Choice | Why |
|---|---|---|
| `shll-cli` redirect resilience | Update `githubOwner = "shllai"` **and** `shllSelf.Repo = "shll-cli"` **and** let `LatestTag()` follow bounded same-host (`github.com`) redirects (up to 3 hops) before checking `/releases/tag/` | Fixes all 9 targets immediately and prevents future repo renames or transfers from bricking deployed `shll` binaries |
| Canonical install & link URLs | **`https://shll.ai/install` and `https://shll.ai/link`** everywhere (update messages, CLI hints, READMEs, `docs/site/install.md`, What's New) — never `hexokit.com/install` or `hexokit.com/link` | `shll-cli` owns all ecosystem plumbing on `shll.ai`; `hexokit.com/{install,link}` remain only as frozen 4-line legacy forwarding shims in `hexokit-website/sites/astro-starlight-terminal1/public/{install,link}` |
| `sahil87/homebrew-tap` | **Deprecated — do NOT move to `shllai`.** Keep `sahil87/tap` in legacy cleanup / Cellar-fallback code only (`shll-cli` `tapName`, `hexokit` `selfpath.BrewFormula`, `gig`/`hop`/`idea`/`wt` `brewFormula`). Replace all *new-install hints & docs* with `shll install` / `https://shll.ai/install` | `github.com/shllai/homebrew-tap` is 404; legacy detection/migration code must keep recognizing `sahil87/tap/*`, while new users must be directed to `shll`-based releases |
| Go module paths | **Out of scope for this plan — do NOT touch `go.mod` module paths or `github.com/sahil87/shll/src/telemetry v0.2.1` imports** | All repos build cleanly via `proxy.golang.org` today; changing `telemetry` requires a lockstep release across 8 repos and triggers MAJOR constitution rules in `gig` and `wt` |
| Personal & OS identifiers | Keep `https://github.com/sahil87` personal author links (`TerminalPrompt.astro`) and Electron `appId: ai.shll.run-kit` unchanged | Author identity and OS bundle identity are independent of the GitHub org |
| Parallelism | Queue all 10 repo PRs in parallel (`depends_on: []`); treat `S1 → RS` as P0 fast-track | Every target repo already exists live under `github.com/shllai/*` (`HTTP 200`), so no repo's PR build or unit tests depend on another repo merging first |

---

## Rules for the Operator Executing This Plan

1. **Single parallel queue for all 10 code steps**: Queue `S1`, `M1`, `H1`, `F1`, `T1`, `O1`, `U1`, `W1`, `G1`, and `I1` in **one** `xk operator autopilot queue --group shllai-org-migration` call, with `"depends_on": []` on every single entry (do **not** omit `depends_on`, or autopilot will implicitly chain entries across repos!).
2. **Absolute repo paths**: Use the exact `/home/sahil/code/shllai/<repo>` path from the Steps table for every entry's `repo`.
3. **Pipeline vs plain**: 9 repos contain `fab/` and run the normal fab pipeline (`/fab-new` → `/fab-fff`). `/home/sahil/code/shllai/hexokit-telemetry` has no `fab/`, so `T1` automatically runs as a plain agent (no `"plain": true` needed, though setting it is harmless).
4. **Merge mode**: Because each repo has exactly one PR, all 10 spawn immediately in any merge mode. Confirm the mode with the user per standard queue flow (`merge-auto` lets green PRs land without bottlenecking `S1 → RS`; held modes wait for user word).
5. **Fast-track `S1 → RS` (do NOT wait for the other 9 PRs)**: `S1` (`shll-cli`) unbreaks `shll update` and `hexokit-website`'s daily `Refresh: Help` cron. The moment `S1`'s PR is green/merged, immediately notify the user to perform user action **`RS`** (cut `shll-cli v0.3.19` + re-bootstrap local `shll`), without waiting for the remaining 9 repos.
6. **User actions (`RS`, `RT`, `RW`, `K1`) are NOT queue entries**: Record a `note` ledger item for each user action naming its trigger condition, and remind the user as each trigger is satisfied.
7. **Binding guardrails for every worker**: Workers MUST use **`https://shll.ai/install`** and **`https://shll.ai/link`** (never `hexokit.com/install` or `hexokit.com/link`) for all install/update/link URLs (leaving the frozen legacy forwarders in `hexokit-website/sites/astro-starlight-terminal1/public/{install,link}` untouched); MUST NOT alter Go `module` paths or `github.com/sahil87/shll/src/telemetry` imports; MUST NOT rename `sahil87/tap` in legacy Homebrew cleanup/Cellar-fallback constants; and MUST NOT alter `ai.shll.run-kit` or personal `@sahil87` author links.

---

## Steps

| ID | Repo | Step | Depends on | Size | Gate |
|---|---|---|---|---|---|
| **S1** | `/home/sahil/code/shllai/shll-cli` | Fix `LatestTag` redirect handling + migrate owner/repo (`shllai/shll-cli`), scripts, `shll.ai` site builder, standards & docs (**P0**) | — | M | — |
| **M1** | `/home/sahil/code/shllai/hexokit-website` | Migrate `refresh-readme.yml`, `tool-roster.mjs` (`shll-cli`), `github-stars.ts`, Astro components & site docs to `shllai/*` | — | M | — |
| **H1** | `/home/sahil/code/shllai/hexokit` | Migrate `desktop.go`, `ensure-pinned-tmux.sh`, gig install hints, UI/archive links & docs to `shllai/*` | — | M | — |
| **F1** | `/home/sahil/code/shllai/fab-kit` | Migrate `download.go`, fix `scripts/install.sh`, switch `update.go` & `wt` hints to `shll.ai/install` & update docs to `shllai/*` | — | S | — |
| **T1** | `/home/sahil/code/shllai/hexokit-telemetry` | Migrate telemetry dashboard GitHub links (`page.ts`, test, README, comment) to `shllai/shll-cli` | — | XS | — |
| **O1** | `/home/sahil/code/shllai/hop` | Replace deprecated `brew` hints (`resolve.go`, `update.go`) with `shll.ai/install`, update `starter.yaml` & docs to `shllai/*` | — | S | — |
| **U1** | `/home/sahil/code/shllai/tu` | Update maintenance scripts, `update.go` (`shll.ai/install`), docs, embedded `skill.md`, fish completion & golden fixture | — | S | — |
| **W1** | `/home/sahil/code/shllai/wt` | Update `update.go` (`shll.ai/install`), docs & embedded `skill.md` (remove Homebrew update prose, switch to `shllai/*`) | — | S | — |
| **G1** | `/home/sahil/code/shllai/gig` | Update `update.go` + docs (`shll.ai/install`) and `README.md` / `fab/project/` references to `shllai/*` | — | S | — |
| **I1** | `/home/sahil/code/shllai/idea` | Update `update.go` (`shll.ai/install`), `README.md`, `docs/site/`, and `fab/project/` references to `shllai/*` | — | S | — |
| **RS** | `shllai/shll-cli` *(release)* | Tag & release `shll-cli v0.3.19`, verify `pages.yml` (`shll.ai/install`, `versions.json`), re-bootstrap local machines (`curl -fsSL https://shll.ai/install \| sh`), confirm `shll update --dry-run` passes | `S1` merged | S | **user action** |
| **RT** | `shllai/hexokit-telemetry` *(deploy)* | Run `wrangler deploy` so live `telemetry.hexokit.com` & `telemetry.shll.ai` reflect `T1` | `T1` merged | XS | **user action** |
| **RW** | `shllai/hexokit-website` *(workflows)* | Dispatch `Refresh: Help` (verifies `RS` in Actions) and `Refresh: README` (pulls updated `shllai/*` docs onto `hexokit.com`) | `RS` released, `M1` + Wave 1 tool PRs merged | XS | **user action** |
| **K1** | GitHub org / repo settings | Delete stale `HOMEBREW_TAP_TOKEN` secret on `shllai/idea`; update `sahil87/.github/SECURITY.md`; spot-check `shllai` org secrets/vars; optionally update `hexokit`/`gig` homepages & `fab-kit` Pages | — | XS | **user action** |

### Dependency Graph

```
Wave 1 — ALL 10 code PRs in parallel (depends_on: [])         Post-merge / Release User Actions
─────────────────────────────────────────────────────         ─────────────────────────────────
[S1: shll-cli (P0 — fast-track!)] ──────────────────────────▶ [RS: tag v0.3.19 + re-bootstrap] ──┐
                                                                                                 │
[M1: hexokit-website] ───────────────────────────────────────────────────────────────────────────┼──▶ [RW: dispatch Refresh: Help
[H1: hexokit]         ───────────────────────────────────────────────────────────────────────────┤     & Refresh: README on
[F1: fab-kit]         ───────────────────────────────────────────────────────────────────────────┤     shllai/hexokit-website]
[O1: hop]             ───────────────────────────────────────────────────────────────────────────┤
[U1: tu]              ───────────────────────────────────────────────────────────────────────────┤
[W1: wt]              ───────────────────────────────────────────────────────────────────────────┤
[G1: gig]             ───────────────────────────────────────────────────────────────────────────┤
[I1: idea]            ───────────────────────────────────────────────────────────────────────────┘

[T1: hexokit-telemetry] ────────────────────────────────────▶ [RT: wrangler deploy]

[K1: GitHub org/repo housekeeping] (independent — anytime)
```

---

## Briefs

### S1 Brief — `shll-cli` (P0: Unbreak `shll update` & Migrate Owner/Repo)

**Target repo:** `/home/sahil/code/shllai/shll-cli`
**Proposed change slug:** `shllai-org-migration`

1. **Fix `releases.LatestTag()` (`src/internal/releases/releases.go` + tests):**
   - Change `githubOwner = "sahil87"` (line 24) to `"shllai"`.
   - Update `LatestTag()` (lines 208–294) so that when `GET <base>/<owner>/<repo>/releases/latest` returns a `3xx` redirect whose `Location` does **not** yet point to `/releases/tag/` (e.g., a GitHub repo-transfer or rename `301`/`308` to another `github.com` `/releases/latest` URL), it follows up to **3 same-host redirects** (`Location` host matches request host, or relative path) before failing closed. Keep failing closed on cross-host redirects, non-3xx responses, hop-limit exhaustion, or a final location lacking `/releases/tag/`.
   - Add unit tests in `src/internal/releases/` covering: (a) direct `302 → /releases/tag/vX.Y.Z`, (b) `301` repo-rename hop `→ 302 → /releases/tag/vX.Y.Z`, (c) cross-host redirect rejection, and (d) redirect loop / hop-limit rejection.
2. **Update tool registry & self target (`src/cmd/shll/tools.go` + tests):**
   - Line 219: `githubOrgBase = "https://github.com/shllai/"`.
   - Line 329: set `shllSelf.Repo = "shll-cli"` (do NOT change `shllTargetToken` `"shll"` — the CLI/target name remains `shll`, only its GitHub repo name is `shll-cli`).
   - **Do NOT change** `tapName = "sahil87/tap"` (line 21) — legacy Homebrew tap stays under `sahil87`.
3. **Update changelog & install preview (`src/internal/changelog/changelog.go`, `src/cmd/shll/install.go`, help copy):**
   - `changelog.go:41`: change `owner = "sahil87"` → `"shllai"`, and verify `shll` self changelog uses repo `"shll-cli"` (not `"shll"`).
   - `src/cmd/shll/install.go:21`: change `tmuxPreviewRepo = "shllai/" + releases.TmuxRepo`. Update any `sahil87/` help copy in `root.go`, `install.go`, `update.go` (preserving legacy `sahil87/tap` cleanup explanations where applicable).
4. **Update shell scripts & `shll.ai` Pages generator:**
   - `scripts/install.sh:107`: default `SHLL_RELEASE_BASE_URL` → `https://github.com/shllai/shll-cli/releases/latest/download`.
   - `scripts/link.sh:17`: default `HEXOKIT_RELEASE_BASE_URL` → `https://github.com/shllai/hexokit/releases/latest/download`.
   - `scripts/refresh-versions.sh:9`: `REPO="shllai/shll-cli"`.
   - `site/lib.mjs:17`: `GITHUB_OWNER = 'shllai'`; lines 430–433: `renderSecurityTxt()` links → `https://github.com/shllai/.github/blob/main/SECURITY.md` and `https://github.com/shllai/.github/security/advisories/new`.
   - `versions-policy.json:5`: add `"envelope": "shll-cli", "formula": "shll"` on the `"shll"` entry so `site/build.mjs` queries `shllai/shll-cli` directly while emitting `"shll"` in `versions.json`. Update `site/build.test.mjs`.
5. **Update docs, embedded standards & `.claude/commands/`:**
   - Update `docs/site/standards/*.md` and synced `src/cmd/shll/standards/*.md` (`sahil87/hexokit-site` → `shllai/hexokit-website`, `sahil87/shll` → `shllai/shll-cli`, `sahil87/{hexokit,tmux}` → `shllai/{hexokit,tmux}`).
   - Update `.claude/commands/bulk-shll-fab-upgrade.md:17` (`shllai/hexokit-website`), `bulk-shll-op.md` examples, `fab/project/context.md:31` (`shll.ai/install` is canonical, not a copy of `hexokit.com/install`), and `README.md`.
   - **Do NOT touch** `src/go.mod` or `src/telemetry/go.mod` module paths.
6. **Verify:** Run the repo's Go test suite (`just test` / `go test ./...`), `node --test site/build.test.mjs`, and `shellcheck` on `scripts/install.sh` and `scripts/link.sh`.

---

### M1 Brief — `hexokit-website` (Workflows, Roster & Site Links)

**Target repo:** `/home/sahil/code/shllai/hexokit-website`
**Proposed change slug:** `shllai-org-migration`

1. **Workflow (`refresh-readme.yml`):**
   - `.github/workflows/refresh-readme.yml` (lines 138–239): replace `sahil87/$repo` with `shllai/$repo` for both `raw.githubusercontent.com` and `codeload.github.com`, ensuring the `shll` tool entry resolves to repo `shll-cli` (not `shll`).
2. **Site source (`sites/astro-starlight-terminal1/src/`):**
   - `src/lib/tool-roster.mjs:60`: change `shll`'s `repo` from `'shll'` → `'shll-cli'`.
   - `src/lib/github-stars.ts:34`: `GITHUB_API_REPOS = 'https://api.github.com/repos/shllai'`.
   - `src/lib/landing-data.ts:94`: `https://github.com/shllai/${hexokitRepo}`.
   - Update `github.com/sahil87/...` → `github.com/shllai/...` across `src/components/{GithubButton,HeaderNav,Head,CommandReference,VersionTable,ReadmeSlice}.astro` and `Footer.astro:31` (`https://github.com/shllai/hexokit-website/blob/main/LICENSE`).
   - Audit `src/content/docs/` (e.g., `desktop.md`, `toolkit/install.md`) and `src/lib/{tool-slugs.ts,shll-ai-redirects.ts}` for stale `sahil87/<repo>` URLs and any `hexokit.com/{install,link}` copy; update to `shllai/<repo>` (`shll-cli` for `shll`, `hexokit-website` for `hexokit-site`) and `https://shll.ai/{install,link}`.
   - **Keep unchanged:** personal author link `https://github.com/sahil87` in `src/components/TerminalPrompt.astro`, the frozen 4-line legacy forwarders in `sites/astro-starlight-terminal1/public/{install,link}` (plus `scripts/link-endpoint.test.mjs`), and any legacy-bridge explanation naming `sahil87/homebrew-tap`. Do not hand-edit generated `content/*/site/*.md` (refreshed by `RW`).
3. **Verify:** Run the repo's test & Astro build suite (e.g., `just test` / `pnpm test` / `pnpm build`).

---

### H1 Brief — `hexokit` (Runtime, Scripts, Hints, UI & Docs)

**Target repo:** `/home/sahil/code/shllai/hexokit`
**Proposed change slug:** `shllai-org-migration`

1. **Runtime & scripts:**
   - `app/backend/internal/desktop/desktop.go:47`: `DefaultRepo = "shllai/hexokit"` (update any corresponding unit tests).
   - `scripts/ensure-pinned-tmux.sh:74`: default `RK_TMUX_DOWNLOAD_BASE_URL` → `https://github.com/shllai/tmux/releases/download`.
   - `app/backend/internal/push/send.go:43`: `vapidSubscriber` → `https://github.com/shllai/hexokit`.
   - `app/desktop/package.json:6`: `homepage` → `https://github.com/shllai/hexokit` (**keep** `appId: ai.shll.run-kit` in `electron-builder.yml`).
2. **Retire deprecated Homebrew install hints (keep Cellar fallback intact):**
   - Replace `brew install sahil87/tap/gig` hints with `shll install gig` (or `https://shll.ai/install`) in `app/backend/cmd/xk/doctor_gig.go:89,111`, `app/backend/internal/gigfacts/events.go:207`, and `app/backend/internal/gigfacts/hint.go:8` (+ update matching tests).
   - Update CLI help/examples in `app/backend/cmd/xk/riff.go:76,561` (`shllai/wt`) and `app/backend/cmd/xk/operator_hooks.go:136` (`--repo shllai/hexokit`).
   - **Do NOT change** `BrewFormula = "sahil87/tap/hexokit"` in `app/backend/internal/selfpath/selfpath.go:45` or `app/backend/go.mod` (`github.com/sahil87/shll/src/telemetry`).
3. **In-app UI & What's New archive links:**
   - `app/frontend/src/components/global-chrome.tsx:20` and `app/frontend/src/components/sidebar/row-flyout-card.tsx:117`: `github.com/shllai/hexokit/blob/main/docs/site/{notifications,status-dot}.md`.
   - `app/backend/internal/announce/archive.html:775`: `https://github.com/shllai/hexokit`.
   - `docs/whats-new/4.0/index.html:103`: update `https://hexokit.com/link` → `https://shll.ai/link`.
4. **Docs & comments:**
   - `README.md` (raw image URLs, shields badges, repo links), `docs/site/*.md`, `fab/project/constitution.md:78` (`shllai/shll-cli`), `fab/project/context.md:64` (`shllai/tmux`), `configs/tmux/pinned-version.env:1,3`, and `justfile` / `scripts/test-*.sh` header comments.
5. **Verify:** Run `just lint`, `just test-backend-race`, `just test-frontend`, and `just build` (plus targeted e2e/demo if any UI behavior changes; note link-href-only updates without layout/behavior changes can use `No evidence:` if appropriate per Constitution § PR Evidence, or verify via Playwright).

---

### F1 Brief — `fab-kit` (`download.go`, `install.sh`, `wt` Hints & Docs)

**Target repo:** `/home/sahil/code/shllai/fab-kit`
**Proposed change slug:** `shllai-org-migration`

1. **Runtime release downloader (`src/go/fab-kit/internal/download.go:21`):**
   - Change `const githubRepo = "sahil87/fab-kit"` → `"shllai/fab-kit"` (verify `download_test.go` passes).
2. **Fix broken standalone installer (`scripts/install.sh:7,13,31`):**
   - Change `REPO="sahil87/fab-kit"` → `"shllai/fab-kit"`, and fix line 31 so version resolution works reliably (`curl -fsSL -o /dev/null -w '%{url_effective}' "https://github.com/$REPO/releases/latest"`, which resolves to `.../releases/tag/vX.Y.Z`).
3. **Standardize install/update URLs to `https://shll.ai/install` & replace deprecated Homebrew `wt` hints:**
   - `src/go/fab-kit/internal/update.go:34`: update `https://hexokit.com/install` → `https://shll.ai/install` (+ matching tests).
   - `src/go/fab/cmd/fab/batch_new.go:68`, `src/go/fab/cmd/fab/batch_switch.go:76`, their tests (`batch_new_test.go:234`, `batch_switch_test.go:89`), and `src/kit/skills/_cli-external.md:42`: replace `brew install sahil87/tap/wt` with `shll install wt` (or `curl -fsSL https://shll.ai/install | sh`).
4. **Docs & synced references:**
   - Update `README.md` (badges, `raw.githubusercontent.com/shllai/fab-kit/...`, links to `shllai/{fab-kit,wt,idea,shll-cli}`, drop "via Homebrew" prose), `docs/site/{install,workflows,fkf,skill}.md`, synced copies `src/kit/reference/fkf.md` and `src/go/fab/cmd/fab/skill.md`, and `fab/project/constitution.md` (`shllai/shll-cli`).
   - **Do NOT touch** `src/go/{fab,fab-kit}/go.mod` module paths or `telemetry` import.
5. **Verify:** Run `just test` (and test `scripts/install.sh` version resolution line against live `shllai/fab-kit`).

---

### T1 Brief — `hexokit-telemetry` (Dashboard Links & Test)

**Target repo:** `/home/sahil/code/shllai/hexokit-telemetry` *(no `fab/` — plain agent)*

1. Update `src/dashboard/page.ts:223` and `:235` from `https://github.com/sahil87/shll` / `sahil87/shll` → `https://github.com/shllai/shll-cli` / `shllai/shll-cli`.
2. Update the matching assertion in `test/page.test.ts:89`.
3. Update `README.md:18` and the comment in `wrangler.jsonc:25` (`shllai/hexokit-website`).
4. **Verify:** Run the repo's test suite (`npm test` / `pnpm test` / `vitest`). Commit, push, and open a draft PR against `main`.

---

### O1 Brief — `hop` (CLI Hints, Starter Config & Docs)

**Target repo:** `/home/sahil/code/shllai/hop`
**Proposed change slug:** `shllai-org-migration`

1. `src/cmd/hop/resolve.go:21`: replace `wtMissingHint` (`brew install sahil87/tap/wt`) with `shll install wt` / `https://shll.ai/install` (update tests).
2. `src/internal/update/update.go:115`: update manual-install hint from `brew install sahil87/tap/hop` to `https://shll.ai/install` (update tests). (**Keep** `brewFormula = "sahil87/tap/hop"` on line 33 for legacy Cellar detection.)
3. `src/internal/config/starter.yaml:15`: update `git@github.com:sahil87/hop.git` → `git@github.com:shllai/hop.git` (update tests if pinned).
4. Docs: update `README.md` (badges, links, drop "via Homebrew"), `docs/site/{install,skill,workflows}.md`, and `fab/project/constitution.md:37` (`shllai/shll-cli`).
5. **Do NOT touch** `src/go.mod` module path or `telemetry` import.
6. **Verify:** Run `just test` / `go test ./...`.

---

### U1 Brief — `tu` (Scripts, `update.go`, Docs & Embedded Skill)

**Target repo:** `/home/sahil/code/shllai/tu`
**Proposed change slug:** `shllai-org-migration`

1. `scripts/dogfood-install.sh:11` and `scripts/ci-gate-ruleset.sh:33`: update `sahil87/tu` → `shllai/tu`.
2. `src/go/internal/toolkit/update.go:186,219` (+ tests `src/go/internal/toolkit/update_test.go:274` and `src/go/cmd/tu/main_test.go:338`): update `https://hexokit.com/install` → `https://shll.ai/install`.
3. Docs & embedded skill:
   - `README.md`: update badges, links (`shllai/tu`, `shllai/shll-cli`), and remove "via Homebrew" install prose.
   - `docs/site/install.md`: replace `brew tap sahil87/tap` primary install instructions with `shll` (`curl -fsSL https://shll.ai/install | sh` / `shll install tu`) and update `sahil87/*` links.
   - `docs/site/skill.md` + synced `src/go/internal/toolkit/skill.md`, `src/go/internal/toolkit/completions/tu.fish:11`, and golden test fixture under `harness/golden/run/skill/`: replace "via Homebrew" update copy with `shll` / direct update prose and update URLs.
   - `fab/project/constitution.md:46` (`shllai/shll-cli`) and `fab/project/context.md:5`.
4. **Do NOT touch** `src/go/go.mod` module path or `telemetry` import.
5. **Verify:** Run `just test` (including golden harness tests).

---

### W1 Brief — `wt` (`update.go`, Docs & Embedded Skill)

**Target repo:** `/home/sahil/code/shllai/wt`
**Proposed change slug:** `shllai-org-migration`

1. `src/internal/update/update.go:30`: update `toolkitURL` from `https://hexokit.com` → `https://shll.ai/install` (update matching tests).
2. `README.md`: update badges and `sahil87/*` links → `shllai/*` (`shll-cli` for `shll`).
3. `docs/site/{install,workflows,skill}.md` and synced `src/cmd/wt/skill.md:57`: update `update` description (remove "via Homebrew"), ensure install URLs use `https://shll.ai/install`, and update `sahil87/*` links to `shllai/*`.
4. `fab/project/constitution.md:38` (`shllai/shll-cli`) and `fab/project/context.md:11`.
5. **Do NOT touch** `src/go.mod` module path, `telemetry` import, or legacy Cellar fallback `brewFormula = "sahil87/tap/wt"` in `src/internal/update/update.go:34`.
6. **Verify:** Run `just test` / `go test ./...`.

---

### G1 Brief — `gig` (`update.go` & Docs)

**Target repo:** `/home/sahil/code/shllai/gig`
**Proposed change slug:** `shllai-org-migration`

1. `src/internal/update/update.go:26`: update `installURL = "https://hexokit.com/install"` → `"https://shll.ai/install"`, and update tests (`src/internal/update/update_test.go:149,267`, `src/cmd/gig/update_test.go:40,153`).
2. `README.md`: update CI badge, `sahil87/{gig,fab-kit,hexokit,shll}` links → `shllai/{gig,fab-kit,hexokit,shll-cli}`, and line 142 (`https://hexokit.com/install` → `https://shll.ai/install`).
3. `docs/site/install.md`: update line 10 (`https://hexokit.com/install` → `https://shll.ai/install`) and line 38 (`git clone https://github.com/shllai/gig`).
4. `fab/project/constitution.md` (`shllai/shll-cli` standards pointer — **do NOT alter** the `github.com/sahil87/gig` Go module path rule) and `fab/project/context.md`.
5. **Do NOT touch** `src/go.mod` module path, `telemetry` import, or legacy Cellar fallback `brewFormula = "sahil87/tap/gig"` in `src/internal/update/update.go:23`.
6. **Verify:** Run `just test` / `go test ./...`.

---

### I1 Brief — `idea` (`update.go` & Docs)

**Target repo:** `/home/sahil/code/shllai/idea`
**Proposed change slug:** `shllai-org-migration`

1. `src/internal/idea/update.go:97`: update `reinstall shll from https://hexokit.com` → `https://shll.ai/install` (update matching tests).
2. `README.md`: update badges and `sahil87/*` links → `shllai/*` (`shll-cli` for `shll`), ensuring install URLs use `https://shll.ai/install`.
3. `docs/site/{install,workflows}.md`: update `sahil87/*` links → `shllai/*` and install URLs → `https://shll.ai/install`.
4. `fab/project/constitution.md:47` (`shllai/shll-cli`).
5. **Do NOT touch** `src/go.mod` module path, `telemetry` import, or legacy Cellar fallback `brewFormula = "sahil87/tap/idea"` in `src/internal/idea/update.go:37`.
6. **Verify:** Run `just test` / `go test ./...`.

---

### User Actions (`RS`, `RT`, `RW`, `K1`)

#### RS — Release `shll-cli v0.3.19` & Re-Bootstrap Local Machines *(trigger: immediately after `S1` merges)*
1. Tag and push `v0.3.19` on `shllai/shll-cli`; confirm `.github/workflows/release.yml` and `.github/workflows/pages.yml` both pass.
2. Verify `curl -fsSL https://shll.ai/versions.json` shows `"shll": { "latest": "0.3.19", ... }` and `curl -fsSL https://shll.ai/install | grep shllai/shll-cli` matches.
3. On each existing machine (deployed `<= v0.3.18` cannot self-update via `shll update`), re-bootstrap once:
   ```sh
   curl -fsSL https://shll.ai/install | sh
   ```
4. Confirm `shll --version` is `v0.3.19` and `shll update --dry-run` + `shll check-updates --source github` succeed across all 9 targets.

#### RT — Deploy `hexokit-telemetry` Worker *(trigger: after `T1` merges)*
1. Pull `main` in `/home/sahil/code/shllai/hexokit-telemetry` and run `wrangler deploy`.
2. Verify `https://telemetry.hexokit.com/` and `https://telemetry.shll.ai/` show `shllai/shll-cli` links.

#### RW — Refresh `hexokit.com` Docs & Help *(trigger: after `RS` is released + `M1` & tool PRs merge)*
1. Dispatch both workflows on `shllai/hexokit-website`:
   ```sh
   gh workflow run refresh-help.yml -R shllai/hexokit-website
   gh workflow run refresh-readme.yml -R shllai/hexokit-website
   ```
2. Confirm both runs succeed and trigger `deploy.yml`, refreshing `hexokit.com` with `shllai/*` READMEs and CLI docs.

#### K1 — GitHub Org & Repo Settings Housekeeping *(independent — anytime)*
1. Delete stale unused secret on `shllai/idea`:
   ```sh
   gh secret delete HOMEBREW_TAP_TOKEN -R shllai/idea
   ```
2. Update `sahil87/.github/SECURITY.md` so it no longer claims to be the policy for the moved `shllai` toolkit repos.
3. Check `shllai` org-level Actions secrets/variables in the GitHub UI (CLI token lacked `admin:org` scope).
4. *(Optional)* Update `shllai/hexokit` repo homepage (`https://shllai.github.io/hexokit/` → `https://hexokit.com/` or `https://releases.hexokit.com/`), set `shllai/gig` homepage (`https://hexokit.com/gig/`), and decide whether `shllai/fab-kit` still needs legacy GitHub Pages (`main:/docs`).

---

## End-to-End Verification Checklist

- [ ] `shll --version` ≥ `v0.3.19` after one-time `curl -fsSL https://shll.ai/install | sh`.
- [ ] `shll update --dry-run` exits `0` across all 9 targets (`shll`, `tmux`, `hexokit`, `fab-kit`, `gig`, `wt`, `idea`, `tu`, `hop`).
- [ ] `shll check-updates --source github` resolves every tool cleanly (zero `unavailable`).
- [ ] `shll list --json` emits `https://github.com/shllai/...` URLs (with `shllai/shll-cli` for `shll`).
- [ ] `shllai/shll-cli` `pages.yml` and `installer.yml` both pass.
- [ ] `shllai/hexokit-website` `refresh-help.yml`, `refresh-readme.yml`, and `deploy.yml` all pass.
- [ ] `https://telemetry.hexokit.com/` and `https://releases.hexokit.com/` link to `github.com/shllai/*`.
- [ ] `HOMEBREW_TAP_TOKEN` removed from `shllai/idea`.

---

## Explicitly Deferred (Separate Coordinated Phase)

**Go module path migration (`github.com/sahil87/*` → `github.com/shllai/*`)**: All Go repos currently build cleanly via `proxy.golang.org` with `github.com/sahil87/shll/src/telemetry v0.2.1`. If/when migrating Go module paths:
1. Migrate and tag `shll-cli/src/telemetry` first under `module github.com/shllai/shll-cli/src/telemetry`.
2. Update all 7 consumer repos (`hexokit`, `fab-kit`, `gig`, `hop`, `idea`, `tu`, `wt`) in a coordinated follow-up plan (noting `gig` and `wt` constitutions treat module-path renames as MAJOR).
