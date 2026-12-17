# Consolidate Ecosystem Plumbing into `shll` (`shll.ai`) & Retire Homebrew Tap CI

> Plan doc, written 2026-12-17 from a `/fab-discuss` session in `hexokit` (HEAD `40aff3670`).
> Spans **`shll`** (`/home/sahil/code/sahil87/shll`), **`hexokit-site`**
> (`/home/sahil/code/sahil87/hexokit-site`), **`hexokit`** (`/home/sahil/code/sahil87/hexokit`),
> **`shll.ai`** (`sahil87/shll.ai` — retired), **`homebrew-tap`** (`sahil87/homebrew-tap` — frozen),
> and the six sibling CLI repos (`fab-kit`, `gig`, `wt`, `idea`, `tu`, `hop` under
> `/home/sahil/code/sahil87/`).
>
> **Status (2026-12-17).** Ready for operator execution.
> Prerequisite already met: `sahil87/homebrew-tap` already holds `Formula/shll.rb` at `0.3.12`
> (direct-download `shll` with `--allow-major` + brew migration) and `Formula/hexokit.rb` at
> `3.44.0` (`MajorUpdateConfirmDialog`), and `hexokit` `v4.0.0`/`v4.0.1` are released.

---

## Problem

1. **`hexokit-site` carries two unrelated jobs — website and ecosystem plumbing.**
   Today `sahil87/hexokit-site` (`hexokit.com`) owns both the Astro marketing/docs website *and*
   the shll toolkit's distribution plumbing (`/install`, `/link`, `/versions.json`, `versions-policy.json`,
   and `refresh-help.yml`), while a third repo (`sahil87/shll.ai`) exists solely to mirror
   `/install` and `/versions.json` from `hexokit.com` on a 2-hour-delayed daily cron and serve HTML
   redirect stubs.
2. **`https://hexokit.com/versions.json` is currently stuck at `hexokit 3.44.0`.**
   `hexokit-site/.github/workflows/refresh-help.yml` still runs `brew install sahil87/tap/<formula>`
   to capture `help/*.json`, which feeds `versions.json`. Because `Formula/hexokit.rb` is frozen at
   `3.44.0` (so legacy Homebrew users step safely through `MajorUpdateConfirmDialog` before `v4+`),
   `versions.json` — and therefore every `v3.44.0` user's ambient 6h `UpdateChip` — never sees
   `v4.0.0` / `v4.0.1`.
3. **All 7 other repos still run `Update Homebrew tap` on every release.**
   Now that `shll v0.3.10+` installs and upgrades directly from GitHub Releases and `shll 0.3.12` +
   `hexokit 3.44.0` are already frozen on `sahil87/homebrew-tap`, pushing Homebrew formulas on every
   release across 8 repos adds CI fragility and secret-management overhead (`HOMEBREW_TAP_TOKEN`)
   for zero value.

---

## Goal

Reduce 3 web/plumbing repos (`shll`, `hexokit-site`, `shll.ai`) down to **2 single-purpose repos**
and eliminate Homebrew tap pushes across all 8 tool repos:

| Repo | Domain | Single Responsibility |
|---|---|---|
| **`sahil87/shll`** | `https://shll.ai` (GitHub Pages) | CLI + Roster + **all ecosystem plumbing**: `/install` (`scripts/install.sh`), `/link` (`scripts/link.sh`), `/versions.json` (generated in ~3s directly from GitHub Releases API + `versions-policy.json`, refreshed every 2h), plus HTML redirects to `hexokit.com` for browser visits |
| **`sahil87/hexokit-site`** | `https://hexokit.com` | **Just the website** (Astro landing page, docs, guides, screenshots). Frozen 4-line forwarding shims at `/install` and `/link` keep old callers working indefinitely with zero workflows; `/versions.json` is removed (existing `shll` clients automatically fall back to `https://shll.ai/versions.json`!) |
| **`sahil87/shll.ai`** | *(retired)* | Archived once `shll.ai` custom domain moves to `sahil87/shll` Pages |
| **`sahil87/homebrew-tap`** | *(frozen bridge)* | Kept read-only at `shll 0.3.12` + `hexokit 3.44.0` with a deprecation README note; all 8 tool repos drop `Update Homebrew tap` from release CI |

---

## Decisions Already Taken (Do Not Reopen at Intake)

| Decision | Choice | Why |
|---|---|---|
| Plumbing owner | **`sahil87/shll` publishes `https://shll.ai` directly via GitHub Pages** (retiring `sahil87/shll.ai`) | Co-locates `install.sh`, `link.sh`, `Roster`, `versions-policy.json`, and `versions.json` in one repo with zero cross-repo mirrors or extra repo hops |
| `versions.json` generation | Generate in `sahil87/shll` directly from **GitHub Releases API** + `versions-policy.json` (schema 1, byte-compatible) on push, `workflow_dispatch`, and **2-hour cron** | Takes ~3s (no `brew`, no `help-dump`, no Astro build), immediately picks up `hexokit v4.0.x`, and keeps `UpdateChip` fresh within 2h with zero push tokens in the 8 tool repos |
| Zero-wait cutover for `versions.json` | Publish `https://shll.ai/versions.json` first, then **remove `/versions.json` from `hexokit-site`** | Every already-deployed `shll` binary (`src/internal/versions/versions.go`) ALREADY falls back to `https://shll.ai/versions.json` on 404 from `hexokit.com/versions.json` — zero wait required |
| Legacy `hexokit.com/{install,link}` compatibility | Replace with **frozen 4-line POSIX forwarding shims** in `hexokit-site/public/{install,link}` pointing to `https://shll.ai/{install,link}` (zero workflows, zero future deploys) | Every old binary, README, and bookmark keeps working indefinitely while `hexokit-site` drops all install/link CI plumbing immediately; shims can be removed later (1+ month) after all callers point to `shll.ai` |
| `hexokit-site` `refresh-help.yml` | Decouple completely from `versions.json`; switch CLI doc capture from `brew install` to `curl -fsSL https://shll.ai/install \| sh` | Keeps CLI reference pages on `hexokit.com` current with `v4.0+` without Homebrew or coupling to `versions.json` |
| Homebrew tap CI retirement | Remove `Update Homebrew tap` + `.github/formula-template.rb` across **all 8 repos** (`shll`, `hexokit`, `fab-kit`, `gig`, `wt`, `idea`, `tu`, `hop`); keep `sahil87/homebrew-tap` repo frozen (not deleted) with a README notice | `shll 0.3.12` + `hexokit 3.44.0` are already live on the tap as the permanent stepping stone for legacy Brew users; dropping the CI step eliminates `HOMEBREW_TAP_TOKEN` across 8 repos |
| Client URL updates (`hexokit` + `shll`) | Switch defaults & copy to `https://shll.ai/{versions.json,install,link}` cleanly after `shll.ai` cutover (no rush; frozen shims cover the window) | Shorter copyable commands (`curl -fsSL https://shll.ai/link \| sh -s -- <fqdn>`) and eliminates the extra 404 hop on `versions.json` |

---

## Execution Plan, Dependencies & Parallelism

### Master Table

| ID | Repo | Summary | Depends On | Size | Gate / Notes |
|---|---|---|---|---|---|
| **P1** | `shll` | Add `scripts/link.sh`, `versions-policy.json`, `versions.json` generator (GitHub Releases API → schema-1 JSON), absorbed `shll.ai` HTML redirect stubs (`site/`), and `.github/workflows/pages.yml` (push + `workflow_dispatch` + 2h cron) publishing `dist/{install,link,versions.json,CNAME,redirects…}` to GitHub Pages | — | M | **Wave 1** |
| **G1** | GitHub Pages *(manual/gh)* | Move `shll.ai` custom domain from `sahil87/shll.ai` Pages settings → `sahil87/shll` Pages settings, run `pages.yml`, verify `https://shll.ai/{versions.json,install,link}` + web redirect, archive `sahil87/shll.ai` | `P1` merged | S | **Cutover gate** (30s domain swap; `versions.json` immediately shows `hexokit 4.0.x`!) |
| **W1** | `hexokit-site` | Reduce `hexokit-site` to website-only: remove `versions.json` route + `versions-policy.json` + `Fetch install script` + `check-install.mjs`, replace `public/{install,link}` with frozen 4-line forwarding shims to `shll.ai`, switch `refresh-help.yml` from `brew` to `shll.ai/install` | `G1` verified | M | **Wave 2 (parallel with `P2`, `H1`, `T1`–`T8`)** |
| **P2** | `shll` | Flip `manifestURLDefault` in `src/internal/versions/versions.go` to `https://shll.ai/versions.json` (drop `hexokit.com` primary probe), update `uninstall.go` / docs hints to `https://shll.ai/install`, remove `Update Homebrew tap` + `.github/formula-template.rb` from `release.yml`, cut `shll` release | `G1` verified | S | **Wave 2 (parallel)** |
| **H1** | `hexokit` | Update `LINK_SCRIPT_URL`, `bootstrapDefaultInstallURL`, `upgrade.go`, and `install_hint.go` from `hexokit.com/{install,link}` → `shll.ai/{install,link}`, and remove the gated `Update Homebrew tap` step + `.github/formula-template.rb` from `release.yml` | `G1` verified | S | **Wave 2 (parallel)** |
| **T1–T6** | `fab-kit`, `gig`, `wt`, `idea`, `tu`, `hop` | Remove `Update Homebrew tap` job step + `.github/formula-template.rb` from each repo's `.github/workflows/release.yml` (6 tiny identical PRs) | `G1` verified | S (×6) | **Wave 2 (all 6 in parallel!)** |
| **T7** | `homebrew-tap` | Add brief deprecation note to `README.md` explaining the tap is frozen at `shll 0.3.12` / `hexokit 3.44.0` as a migration bridge and new installs use `curl -fsSL https://shll.ai/install \| sh` | `G1` verified | XS | **Wave 2 (parallel)** |
| **C1** | `hexokit-site` *(deferred ~1 mo)* | Optional later cleanup: delete the frozen `public/install` and `public/link` shims once old binaries/links have cycled out | `H1` + `P2` + 1 month soak | XS | **Wave 3 (deferred)** |

### Dependency Graph

```
Wave 1              Cutover Gate          Wave 2 (ALL 10 repos in parallel!)                  Wave 3 (1 mo later)
──────              ────────────          ──────────────────────────────────                  ───────────────────
[P1: shll owns  ──▶ [G1: swap shll.ai ──┬▶ [W1: hexokit-site pure website + frozen shims] ──▶ [C1: drop shims]
 shll.ai Pages      Pages custom domain │▶ [P2: shll default shll.ai + drop brew tap CI]
 + versions.json    + archive shll.ai]  │▶ [H1: hexokit shll.ai URLs + drop brew tap CI]
 + install/link]                        │▶ [T1..T6: 6 sub-tools drop brew tap CI]
                                        └▶ [T7: homebrew-tap frozen README notice]
```

---

## Step Specifications (Operator-Ready)

### P1 — `shll`: Own & Publish `https://shll.ai` (GitHub Pages)

**Target repo:** `/home/sahil/code/sahil87/shll`
**Proposed change slug:** `shll-ai-pages-plumbing`

1. **Add canonical `scripts/link.sh`:**
   - Copy the proven SHA256-verified static `hexokit` bootstrapper from `hexokit-site` (`sites/astro-starlight-terminal1/public/link`) into `scripts/link.sh` (updating usage comments to `https://shll.ai/link`). Keep all work inside `main() { ... }; main "$@"`.
2. **Add `versions-policy.json` at repo root:**
   - Mirror the existing policy from `hexokit-site/versions-policy.json` (preserving `"run-kit"` and `"hexokit"` rows identically for backward compatibility with older binaries):
     ```json
     {
       "run-kit": { "notify": "minor", "envelope": "hexokit", "formula": "hexokit" },
       "hexokit": { "notify": "minor" },
       "fab-kit": { "notify": "minor" },
       "shll": { "notify": "patch" },
       "tu": { "notify": "minor" },
       "wt": { "notify": "minor" },
       "idea": { "notify": "minor" },
       "hop": { "notify": "minor" },
       "gig": { "notify": "minor" }
     }
     ```
3. **Add `versions.json` + Pages site generator (`site/build.mjs` — zero-dependency Node 22, or Go `cmd/gen-site`):**
   - Prefer **Go (`src/cmd/gen-pages/` or `scripts/build-pages.mjs`)** — Go can directly import `Roster` from `shll` (or read `versions-policy.json`) so tool list never drifts; Node 22 zero-dep also cleanly absorbs `sahil87/shll.ai`'s `sites/shll-ai-redirect-stub/{build.mjs,lib.mjs,fixtures/shll-ai-paths.txt}` verbatim!
   - Emits into `dist/`:
     - `dist/CNAME` → `shll.ai`
     - `dist/install` → verbatim copy of `scripts/install.sh` (validated: non-empty, ends with `main "$@"`)
     - `dist/link` → verbatim copy of `scripts/link.sh` (validated: non-empty, ends with `main "$@"`)
     - `dist/versions.json` → schema 1 JSON (`{ schema: 1, generated_at: "<ISO-8601>", tools: { ... } }`) by querying `https://api.github.com/repos/sahil87/<repo>/releases/latest` (authenticated with `GITHUB_TOKEN` in Actions — zero rate-limit issues, takes ~2–3s total!) for each tool (`shll`, `hexokit`, `fab-kit`, `gig`, `wt`, `idea`, `tu`, `hop`), stripping leading `v` from `tag_name`, pairing with `versions-policy.json`, and duplicating `hexokit` under `run-kit` with `"formula": "hexokit"`. **Fail closed** if any tool's latest version cannot be fetched or is not valid semver so a bad run never overwrites live Pages!
     - HTML redirect stubs for web paths (`/` → `https://hexokit.com/`, plus the redirect map fetched from `https://hexokit.com/shll-ai-redirects.json` with graceful fallback to committed `fixtures/shll-ai-paths.txt` so a `hexokit.com` hiccup never blocks publishing fresh `versions.json` / `install` / `link`!), `robots.txt`, `.well-known/security.txt`, and `404.html`.
   - Unit tests verifying: schema-1 `versions.json` output, fail-closed on missing/malformed release version, `install`/`link` verbatim copies & `main "$@"` guard, redirect HTML generation.
4. **Add `.github/workflows/pages.yml`:**
   - Triggers:
     - `push` to `main` (paths: `scripts/install.sh`, `scripts/link.sh`, `versions-policy.json`, `site/**`, `.github/workflows/pages.yml`)
     - `workflow_dispatch`
     - `schedule: [{ cron: '13 */2 * * *' }]` (every 2 hours — ~30s per run, keeps `versions.json` fresh within 2h across all 8 repos without any cross-repo push tokens!)
   - Permissions: `contents: read`, `pages: write`, `id-token: write`.
   - Builds `dist/` using `GITHUB_TOKEN: ${{ secrets.GITHUB_TOKEN }}`, uploads via `actions/upload-pages-artifact@v3`, deploys via `actions/deploy-pages@v4`.

---

### G1 — Cutover Gate: Move `shll.ai` Custom Domain to `sahil87/shll`

*(Operator / maintainer action via `gh api` or GitHub repo Settings → Pages)*

1. On `sahil87/shll.ai`: remove `shll.ai` custom domain from Pages settings (frees the domain binding in GitHub Pages).
2. On `sahil87/shll`: enable GitHub Pages (Source: GitHub Actions), bind custom domain `shll.ai` with Enforce HTTPS, and trigger `gh workflow run pages.yml --repo sahil87/shll`.
3. Verify live endpoints:
   - `curl -fsSL https://shll.ai/versions.json` → schema 1 JSON showing `"hexokit": { "latest": "4.0.x", ... }` and current versions for all 8 tools.
   - `curl -fsSL https://shll.ai/install | head -n 5` and `tail -n 3` → ends with `main "$@"`.
   - `curl -fsSL https://shll.ai/link | head -n 5` and `tail -n 3` → ends with `main "$@"`.
   - `curl -fsSL https://shll.ai/` → HTML redirect to `https://hexokit.com/`.
4. Archive `sahil87/shll.ai` (`gh repo archive sahil87/shll.ai --yes`).

---

### W1 — `hexokit-site`: Reduce to Pure Website + Frozen Shims

**Target repo:** `/home/sahil/code/sahil87/hexokit-site` (depends on `G1` verified live)
**Proposed change slug:** `hexokit-site-website-only`

1. **Remove `versions.json` plumbing:**
   - Delete `versions-policy.json`, `sites/astro-starlight-terminal1/src/pages/versions.json.ts`, `src/lib/versions-manifest.ts`, `scripts/versions-manifest.test.mjs` (and any imports/references in tests or `shll-ai-redirects.ts`).
   - Confirm `https://hexokit.com/versions.json` will return 404 after deploy — immediately routing all existing `shll` binaries onto their built-in `https://shll.ai/versions.json` fallback!
2. **Freeze `/install` and `/link` as zero-maintenance 4-line forwarding shims:**
   - Remove the `Fetch install script` and `Check the fetched install script` steps from `.github/workflows/deploy.yml`, and delete `scripts/check-install.mjs` + `scripts/check-install.test.mjs`.
   - Commit static `sites/astro-starlight-terminal1/public/install`:
     ```sh
     #!/bin/sh
     # Legacy compatibility forwarder — canonical installer now lives at https://shll.ai/install
     set -eu
     main() { s=$(curl -fsSL https://shll.ai/install); printf '%s\n' "$s" | sh -s -- "$@"; }
     main "$@"
     ```
   - Replace `sites/astro-starlight-terminal1/public/link` with the matching forwarder to `https://shll.ai/link`:
     ```sh
     #!/bin/sh
     # Legacy compatibility forwarder — canonical link bootstrapper now lives at https://shll.ai/link
     set -eu
     main() { s=$(curl -fsSL https://shll.ai/link); printf '%s\n' "$s" | sh -s -- "$@"; }
     main "$@"
     ```
   - Update landing/docs copy on `hexokit.com` to show `curl -fsSL https://shll.ai/install | sh` (or keep `hexokit.com/install` if preferred for marketing — both work identically via the shim!).
3. **Switch `.github/workflows/refresh-help.yml` off Homebrew (docs-only):**
   - Replace the Homebrew tap/trust/`brew install sahil87/tap/$formula` loop with a single `curl -fsSL https://shll.ai/install | sh` (with `PATH="$HOME/.local/share/shll/bin:$PATH"`), then run `<binary> help-dump` for each tool to refresh CLI docs pages (`help/*.json`) cleanly on `v4.0+`.
4. **Verify:** run `hexokit-site` tests (`pnpm test` / `pnpm build`), merge, confirm `deploy.yml` succeeds, and verify `curl -fsSL https://hexokit.com/versions.json` returns 404 while `shll check-updates` succeeds cleanly via `https://shll.ai/versions.json`!

---

### P2 — `shll`: Flip Primary Manifest URL to `shll.ai` & Drop Homebrew Tap CI

**Target repo:** `/home/sahil/code/sahil87/shll` (depends on `G1` verified live)
**Proposed change slug:** `shll-ai-primary-and-drop-tap-ci`

1. In `src/internal/versions/versions.go`: set `manifestURLDefault = "https://shll.ai/versions.json"` and `manifestURLs = []string{manifestURLDefault}` (drop the `hexokit.com` primary probe so `shll check-updates` makes 1 HTTPS GET instead of 2).
2. Update `src/cmd/shll/check_updates.go` help text, `src/cmd/shll/uninstall.go` reinstall hint (`https://shll.ai/install`), and `src/internal/releases/` fallback URL (if referencing `hexokit.com/versions.json`) to `https://shll.ai/versions.json`.
3. Remove the `Update Homebrew tap` step from `.github/workflows/release.yml` and delete `.github/formula-template.rb`.
4. Run `just test` / Go tests, merge, and cut the next `shll` patch release.

---

### H1 — `hexokit`: Point URLs to `shll.ai` & Drop Homebrew Tap CI

**Target repo:** `/home/sahil/code/sahil87/hexokit` (depends on `G1` verified live)
**Proposed change slug:** `shll-ai-urls-and-drop-tap-ci`

1. Update script URLs from `https://hexokit.com/{install,link}` → `https://shll.ai/{install,link}`:
   - `app/frontend/src/components/settings-remote-other-hosts.tsx` (`LINK_SCRIPT_URL = "https://shll.ai/link"`) + unit/e2e/demo tests
   - `app/backend/cmd/xk/hosts_link_bootstrap.go` (`bootstrapDefaultInstallURL = "https://shll.ai/install"`)
   - `app/backend/cmd/xk/upgrade.go` (reinstall hints)
   - `app/backend/internal/tmux/install_hint.go` (`shllInstallScript`)
2. Remove the gated `Update Homebrew tap` step and `update_homebrew_tap` output from `.github/workflows/release.yml` and delete `.github/formula-template.rb`.
3. Update `docs/memory/hexokit/build-and-release.md`, `hosts.md`, and `ui/dialogs-and-state.md`.
4. Verify with `just lint`, `just test-backend-race`, `just test-frontend`, `just test-e2e "settings-remote"`, `just demo` (updated Link New Host command), and `just build`.

---

### T1–T6 — Six Sibling CLI Repos: Drop `Update Homebrew tap` from Release CI

**Target repos (all 6 in parallel after `G1`):**
- **T1:** `/home/sahil/code/sahil87/fab-kit`
- **T2:** `/home/sahil/code/sahil87/gig`
- **T3:** `/home/sahil/code/sahil87/wt`
- **T4:** `/home/sahil/code/sahil87/idea`
- **T5:** `/home/sahil/code/sahil87/tu`
- **T6:** `/home/sahil/code/sahil87/hop`

**Identical tiny change per repo:**
1. Remove the `Update Homebrew tap` step from `.github/workflows/release.yml`.
2. Delete `.github/formula-template.rb`.
3. Update any README/memory line referencing automatic tap pushes if present, run repo tests, and merge.

*(Note: After `P2`, `H1`, and `T1`–`T6` merge, revoke/delete the now-unused `HOMEBREW_TAP_TOKEN` secret across the 8 repos.)*

---

### T7 — `homebrew-tap`: Freeze Notice

**Target repo:** `sahil87/homebrew-tap` (parallel in Wave 2)

- Add a brief top banner to `README.md` noting that `sahil87/homebrew-tap` is frozen at `shll 0.3.12` / `hexokit 3.44.0` as a migration bridge for existing Homebrew installs, and all new installs & updates use `curl -fsSL https://shll.ai/install | sh`. Do **not** delete the formulas or the repo.

---

### C1 — `hexokit-site` *(Deferred Cleanup — ~1 Month Post-Cutover)*

- Delete the frozen `sites/astro-starlight-terminal1/public/install` and `public/link` shims once existing installs have rotated onto `shll.ai` URLs (optional — keeping the 4-line static shims costs zero maintenance if you prefer permanent link longevity).

---

## End-to-End Verification Checklist

- [ ] `curl -fsSL https://shll.ai/versions.json` returns schema 1 JSON with `hexokit: 4.0.x` and current versions for all 8 tools.
- [ ] `curl -fsSL https://shll.ai/install | sh` and `curl -fsSL https://shll.ai/link | sh -s -- <fqdn>` work end-to-end on a clean Linux container and macOS.
- [ ] Legacy `curl -fsSL https://hexokit.com/install | sh` and `curl -fsSL https://hexokit.com/link | sh -s -- <fqdn>` forward cleanly via the frozen 4-line shims.
- [ ] Existing `shll 0.3.12` (`manifestURLDefault = hexokit.com`) falls back seamlessly to `https://shll.ai/versions.json` after `hexokit.com/versions.json` returns 404, and `v3.44.0` hosts immediately light up the amber `⬆ v4.0.x (major)` chip.
- [ ] `sahil87/shll.ai` is archived; `sahil87/homebrew-tap` stays frozen at `shll 0.3.12` + `hexokit 3.44.0`; none of the 8 tool repos push to `homebrew-tap` on release.
