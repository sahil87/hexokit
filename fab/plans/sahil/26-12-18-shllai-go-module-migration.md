# Migrate Go Module Paths (`github.com/sahil87/*` → `github.com/shllai/*`) Across All Toolkit Repos

> Plan doc, written 2026-12-18 from a `/fab-discuss` session in `hexokit`.
> **Phase 2 follow-up** to [`26-12-18-shllai-org-migration.md`](26-12-18-shllai-org-migration.md).
> Spans all 8 Go repositories under `/home/sahil/code/shllai/`:
> `shll-cli` (Wave 1), then `hexokit`, `fab-kit`, `gig`, `wt`, `hop`, `idea`, `tu` (Wave 2 — all 7 in parallel).
> *(Non-Go repos `hexokit-website` and `hexokit-telemetry` have no Go modules and are unaffected.)*
>
> **Status (2026-12-18).** Parked until prerequisite completes.
> **Prerequisite:** Execute [`26-12-18-shllai-org-migration.md`](26-12-18-shllai-org-migration.md) and cut a clean release for every affected repo first so release/update plumbing is fully stable under `shllai` before changing Go module identities.

---

## Problem & Why Do This

After the GitHub org transfer (`sahil87` → `shllai`, plus `shll` → `shll-cli`), every Go module across the toolkit still declares its old path:

| Repo | `go.mod` path(s) | Current `module` | Target `module` |
|---|---|---|---|
| `shll-cli` | `src/telemetry/go.mod` | `github.com/sahil87/shll/src/telemetry` | `github.com/shllai/shll-cli/src/telemetry` |
| `shll-cli` | `src/go.mod` | `github.com/sahil87/shll` | `github.com/shllai/shll-cli` |
| `hexokit` | `app/backend/go.mod` | `hexokit` *(unchanged)* | `hexokit` *(only updates `telemetry` dep)* |
| `fab-kit` | `src/go/fab/go.mod` | `github.com/sahil87/fab-kit/src/go/fab` | `github.com/shllai/fab-kit/src/go/fab` |
| `fab-kit` | `src/go/fab-kit/go.mod` | `github.com/sahil87/fab-kit/src/go/fab-kit` | `github.com/shllai/fab-kit/src/go/fab-kit` |
| `gig` | `src/go.mod` | `github.com/sahil87/gig` | `github.com/shllai/gig` |
| `wt` | `src/go.mod` | `github.com/sahil87/wt` | `github.com/shllai/wt` |
| `hop` | `src/go.mod` | `github.com/sahil87/hop` | `github.com/shllai/hop` |
| `idea` | `src/go.mod` | `github.com/sahil87/idea` | `github.com/shllai/idea` |
| `tu` | `src/go/go.mod` | `github.com/sahil87/tu` | `github.com/shllai/tu` |

Why migrate rather than leaving `github.com/sahil87/*` forever:
1. **`shll-cli/src/telemetry` is an active shared Go module across all 8 Go repos.** Future telemetry releases (`src/telemetry/v0.3.0+`) tagged on `shllai/shll-cli` must declare `module github.com/shllai/shll-cli/src/telemetry` to be fetchable cleanly via `proxy.golang.org` and `go get`.
2. **`go install github.com/shllai/<tool>/...@latest` fails today** with a module-path mismatch (`module declares its path as: github.com/sahil87/<tool> but was required as: github.com/shllai/<tool>`).
3. **Zero breakage for older commits/tags:** Existing `src/telemetry/v0.1.0`, `v0.2.0`, and `v0.2.1` remain permanently cached on `proxy.golang.org` under `github.com/sahil87/shll/src/telemetry`, so publishing `v0.3.0` under the new path is strictly additive.

---

## Decisions Already Taken (Do Not Reopen at Intake)

| Decision | Choice | Why |
|---|---|---|
| Shared telemetry version bump | Tag **`src/telemetry/v0.3.0`** on `shllai/shll-cli` (minor bump from `v0.2.1`) | Cleanly distinguishes the new `github.com/shllai/shll-cli/src/telemetry` module path while leaving `v0.1.0`–`v0.2.1` immutable on `proxy.golang.org` |
| `hexokit` module name | **Keep `module hexokit`** in `app/backend/go.mod` | Already org-agnostic and not imported externally; only its `require` + imports for `telemetry` need updating |
| Strict 2-wave order with proxy gate | **Wave 1 (`G-S1`: `shll-cli`) → `RTEL` (tag `src/telemetry/v0.3.0` + verify `proxy.golang.org` returns `200`) → Wave 2 (all 7 consumer repos in parallel)** | Wave 2 repos run `go mod tidy` / `go test` against `github.com/shllai/shll-cli/src/telemetry v0.3.0`, which cannot resolve until `src/telemetry/v0.3.0` is tagged and indexed on `proxy.golang.org` |
| Constitution compliance (`gig` & `wt`) | Both `gig` and `wt` constitutions declare *"The Go module path is `github.com/sahil87/<tool>`. Renames or relocations require a MAJOR constitution bump."* Update those clauses to `github.com/shllai/<tool>` and bump each constitution's **MAJOR** version in the same PR | Honors each repo's governance contract explicitly without blocking automation |
| `go.mod` / `go.sum` hygiene | Every touched module runs `go mod tidy`, `go vet ./...`, and its full test suite; zero leftover `github.com/sahil87/` lines in any `go.mod`, `go.sum`, or `.go` import | Ensures reproducible builds and prevents accidental dual-import of both old and new telemetry modules |

---

## Rules for the Operator Executing This Plan

1. **Prerequisite gate:** Do NOT start this plan until [`26-12-18-shllai-org-migration.md`](26-12-18-shllai-org-migration.md) has merged and cut releases across all repos (user confirms ready).
2. **Two-call queue split around the `RTEL` release gate:**
   - **Call 1 (Wave 1):** Queue **only `G-S1`** with `--group shllai-go-module-migration` and `"depends_on": []`. Hold all 7 Wave 2 steps (`G-H1`, `G-F1`, `G-G1`, `G-W1`, `G-O1`, `G-I1`, `G-U1`) out of Call 1, and record a `note` item naming `RTEL` (`src/telemetry/v0.3.0` tagged on `shllai/shll-cli` and live on `proxy.golang.org`) as the release gate they wait for.
   - **Gate (`RTEL` — user action):** Once `G-S1` merges, notify the user to run `RTEL` (tag & push `src/telemetry/v0.3.0`, verify `proxy.golang.org` returns HTTP 200 with `module github.com/shllai/shll-cli/src/telemetry`).
   - **Call 2 (Wave 2 — all 7 in parallel):** Once the user confirms `RTEL` is live, queue **`G-H1`, `G-F1`, `G-G1`, `G-W1`, `G-O1`, `G-I1`, and `G-U1`** together in one `xk operator autopilot queue --group shllai-go-module-migration` call, with **`"depends_on": []` on every single entry** so all 7 spawn in parallel.
3. **Absolute repo paths:** Use the exact `/home/sahil/code/shllai/<repo>` path from the Steps table for every entry. All 8 repos have `fab/` and run the normal fab pipeline.
4. **Merge mode:** In Wave 1 there is 1 PR; in Wave 2 there is 1 PR per repo (zero same-repo chaining). Confirm the merge mode with the user per standard queue flow.
5. **Dual-module prohibition (binding on every Wave 2 worker):** After updating imports and running `go mod tidy`, `rg "github\.com/sahil87/"` across `go.mod`, `go.sum`, and `*.go` MUST return **zero** import/module matches (only intentional test fixtures or non-import prose if explicitly exempted, e.g., `gig`'s `import_chat_test.go` fixture if not updated).

---

## Steps

| ID | Repo | Step | Depends on | Size | Gate |
|---|---|---|---|---|---|
| **G-S1** | `/home/sahil/code/shllai/shll-cli` | Migrate `src/telemetry/go.mod` (`github.com/shllai/shll-cli/src/telemetry`), `src/go.mod` (`github.com/shllai/shll-cli`), replace directive, and all Go imports | — | M | — |
| **RTEL** | `shllai/shll-cli` *(release)* | Tag & push `src/telemetry/v0.3.0`, verify `proxy.golang.org` serves `v0.3.0.mod` (`HTTP 200`), and optionally cut next `shll-cli` release | `G-S1` merged | XS | **user action** (released) |
| **G-H1** | `/home/sahil/code/shllai/hexokit` | Bump `app/backend/go.mod` + imports to `github.com/shllai/shll-cli/src/telemetry v0.3.0` (keep `module hexokit`) | `RTEL` released | S | — |
| **G-F1** | `/home/sahil/code/shllai/fab-kit` | Migrate both `src/go/fab/go.mod` & `src/go/fab-kit/go.mod` to `github.com/shllai/fab-kit/...` + telemetry `v0.3.0` & rewrite imports | `RTEL` released | M | — |
| **G-G1** | `/home/sahil/code/shllai/gig` | Migrate `src/go.mod` to `github.com/shllai/gig` + telemetry `v0.3.0`, rewrite imports, and MAJOR-bump `constitution.md` § Module Path Stability | `RTEL` released | M | — |
| **G-W1** | `/home/sahil/code/shllai/wt` | Migrate `src/go.mod` to `github.com/shllai/wt` + telemetry `v0.3.0`, rewrite imports, and MAJOR-bump `constitution.md` § Module Path Stability | `RTEL` released | S | — |
| **G-O1** | `/home/sahil/code/shllai/hop` | Migrate `src/go.mod` to `github.com/shllai/hop` + telemetry `v0.3.0` & rewrite imports | `RTEL` released | S | — |
| **G-I1** | `/home/sahil/code/shllai/idea` | Migrate `src/go.mod` to `github.com/shllai/idea` + telemetry `v0.3.0` & rewrite imports | `RTEL` released | S | — |
| **G-U1** | `/home/sahil/code/shllai/tu` | Migrate `src/go/go.mod` to `github.com/shllai/tu` + telemetry `v0.3.0` & rewrite imports | `RTEL` released | S | — |

### Dependency Graph

```
Wave 1                         Release Gate (user action)          Wave 2 — ALL 7 consumer Go repos in parallel!
──────                         ──────────────────────────          ─────────────────────────────────────────────
[G-S1: shll-cli                [RTEL: tag src/telemetry/v0.3.0     ┌▶ [G-H1: hexokit (telemetry dep only; keep module hexokit)]
 src/telemetry/go.mod      ──▶  on shllai/shll-cli + verify    ────┼▶ [G-F1: fab-kit (src/go/fab + src/go/fab-kit)]
 + src/go.mod + imports]        proxy.golang.org 200]              ├▶ [G-G1: gig (+ constitution MAJOR bump)]
                                                                   ├▶ [G-W1: wt (+ constitution MAJOR bump)]
                                                                   ├▶ [G-O1: hop]
                                                                   ├▶ [G-I1: idea]
                                                                   └▶ [G-U1: tu]
```

---

## Briefs

### G-S1 Brief — `shll-cli` (Wave 1: Telemetry & Root Go Module Paths)

**Target repo:** `/home/sahil/code/shllai/shll-cli`
**Proposed change slug:** `shllai-go-module-paths`

1. **Telemetry module (`src/telemetry/`):**
   - `src/telemetry/go.mod`: change `module github.com/sahil87/shll/src/telemetry` → `module github.com/shllai/shll-cli/src/telemetry`.
   - Rewrite all Go imports across `src/telemetry/**/*.go` from `github.com/sahil87/shll/src/telemetry...` → `github.com/shllai/shll-cli/src/telemetry...`.
   - Update `src/telemetry/README.md` import example (`import "github.com/shllai/shll-cli/src/telemetry"`).
2. **CLI module (`src/`):**
   - `src/go.mod`:
     - `module github.com/sahil87/shll` → `module github.com/shllai/shll-cli`
     - `require github.com/sahil87/shll/src/telemetry v0.0.0` → `require github.com/shllai/shll-cli/src/telemetry v0.0.0`
     - `replace github.com/sahil87/shll/src/telemetry => ./telemetry` → `replace github.com/shllai/shll-cli/src/telemetry => ./telemetry`
   - Rewrite all Go imports across `src/**/*.go` from `github.com/sahil87/shll...` → `github.com/shllai/shll-cli...`.
3. **Tidy & verify:**
   - Run `go mod tidy` in both `src/telemetry/` and `src/`.
   - Verify `rg "github\.com/sahil87/shll" src/` returns zero matches in `go.mod`, `go.sum`, and `*.go`.
   - Run full test suite (`just test`, plus `(cd src/telemetry && go test -race ./...)` and `(cd src && go test -race ./...)`).

---

### RTEL — Release Gate: Publish `src/telemetry/v0.3.0` *(user action — after `G-S1` merges)*

1. Pull `main` in `/home/sahil/code/shllai/shll-cli` and tag the telemetry submodule:
   ```sh
   git -C /home/sahil/code/shllai/shll-cli pull --ff-only
   git -C /home/sahil/code/shllai/shll-cli tag -a src/telemetry/v0.3.0 -m "src/telemetry/v0.3.0: migrate module path to github.com/shllai/shll-cli/src/telemetry"
   git -C /home/sahil/code/shllai/shll-cli push origin src/telemetry/v0.3.0
   ```
2. Warm and verify `proxy.golang.org` (required before queuing Wave 2):
   ```sh
   GOPROXY=https://proxy.golang.org curl -fsSL https://proxy.golang.org/github.com/shllai/shll-cli/src/telemetry/@v/v0.3.0.mod
   ```
   Confirm HTTP `200` and output `module github.com/shllai/shll-cli/src/telemetry`.
3. *(Optional)* Tag the next `shll-cli` CLI release if desired, then instruct the operator to queue Wave 2 (`G-H1`, `G-F1`, `G-G1`, `G-W1`, `G-O1`, `G-I1`, `G-U1`).

---

### G-H1 Brief — `hexokit` (Wave 2: Telemetry Import Only)

**Target repo:** `/home/sahil/code/shllai/hexokit`
**Proposed change slug:** `shllai-telemetry-module-path`

1. **Keep `module hexokit` unchanged** in `app/backend/go.mod`.
2. In `app/backend/go.mod`: replace `github.com/sahil87/shll/src/telemetry v0.2.1` with `github.com/shllai/shll-cli/src/telemetry v0.3.0`.
3. Rewrite imports in `app/backend/internal/telemetry/sender.go`, `status.go`, and any other `app/backend/**/*.go` files importing `github.com/sahil87/shll/src/telemetry...` → `github.com/shllai/shll-cli/src/telemetry...`.
4. Run `(cd app/backend && go mod tidy)`, confirm zero `github.com/sahil87/` entries remain in `app/backend/go.mod`, `app/backend/go.sum`, or `app/backend/**/*.go`.
5. **Verify:** Run `just lint`, `just test-backend-race`, and `just build`.

---

### G-F1 Brief — `fab-kit` (Wave 2: Dual Go Modules + Telemetry)

**Target repo:** `/home/sahil/code/shllai/fab-kit`
**Proposed change slug:** `shllai-go-module-paths`

1. **`src/go/fab/`**:
   - `src/go/fab/go.mod`: `module github.com/shllai/fab-kit/src/go/fab`, require `github.com/shllai/shll-cli/src/telemetry v0.3.0`.
   - Rewrite all Go imports in `src/go/fab/**/*.go` (`github.com/sahil87/fab-kit/src/go/fab...` → `github.com/shllai/fab-kit/src/go/fab...` and `github.com/sahil87/shll/src/telemetry...` → `github.com/shllai/shll-cli/src/telemetry...`).
   - Run `(cd src/go/fab && go mod tidy)`.
2. **`src/go/fab-kit/`**:
   - `src/go/fab-kit/go.mod`: `module github.com/shllai/fab-kit/src/go/fab-kit`, require `github.com/shllai/shll-cli/src/telemetry v0.3.0`.
   - Rewrite all Go imports in `src/go/fab-kit/**/*.go` (including `cmd/fab/telemetry_test.go`).
   - Run `(cd src/go/fab-kit && go mod tidy)`.
3. Verify zero `github.com/sahil87/` entries remain in `go.mod`, `go.sum`, or `*.go`.
4. **Verify:** Run `just test`.

---

### G-G1 Brief — `gig` (Wave 2: Module Path + Telemetry + Constitution MAJOR Bump)

**Target repo:** `/home/sahil/code/shllai/gig`
**Proposed change slug:** `shllai-go-module-path`

1. `src/go.mod`: `module github.com/shllai/gig`, require `github.com/shllai/shll-cli/src/telemetry v0.3.0`.
2. Rewrite all Go imports in `src/**/*.go` (`github.com/sahil87/gig...` → `github.com/shllai/gig...` and `github.com/sahil87/shll/src/telemetry...` → `github.com/shllai/shll-cli/src/telemetry...`). Check test assertions (`src/cmd/gig/models_test.go`, `src/internal/doctor/files_test.go`, `src/internal/chats/import_chat_test.go`) and update module-path references accordingly.
3. Run `(cd src && go mod tidy)` and confirm zero `github.com/sahil87/` entries remain in `src/go.mod`, `src/go.sum`, or Go imports.
4. **Constitution & context update (required by `gig`'s governance rule):**
   - In `fab/project/constitution.md`: update § Module Path Stability (`github.com/shllai/gig`), update § Usage Telemetry (`github.com/shllai/shll-cli/src/telemetry`), and bump the **MAJOR** version in `## Governance` (updating `Last Amended`).
   - Update `fab/project/context.md` module path references.
5. **Verify:** Run `just test` / `(cd src && go test -race ./...)`.

---

### G-W1 Brief — `wt` (Wave 2: Module Path + Telemetry + Constitution MAJOR Bump)

**Target repo:** `/home/sahil/code/shllai/wt`
**Proposed change slug:** `shllai-go-module-path`

1. `src/go.mod`: `module github.com/shllai/wt`, require `github.com/shllai/shll-cli/src/telemetry v0.3.0`.
2. Rewrite all Go imports in `src/**/*.go` (`github.com/sahil87/wt...` → `github.com/shllai/wt...` and `github.com/sahil87/shll/src/telemetry...` → `github.com/shllai/shll-cli/src/telemetry...`).
3. Run `(cd src && go mod tidy)` and confirm zero `github.com/sahil87/` entries remain in `src/go.mod`, `src/go.sum`, or Go imports.
4. **Constitution & context update (required by `wt`'s governance rule):**
   - In `fab/project/constitution.md`: update § Module Path Stability (`github.com/shllai/wt`) and bump `## Governance` MAJOR version (`1.3.0` → `2.0.0`, updating `Last Amended`).
   - Update `fab/project/context.md` module path reference.
5. **Verify:** Run `just test` / `(cd src && go test -race ./...)`.

---

### G-O1 Brief — `hop` (Wave 2: Module Path + Telemetry)

**Target repo:** `/home/sahil/code/shllai/hop`
**Proposed change slug:** `shllai-go-module-path`

1. `src/go.mod`: `module github.com/shllai/hop`, require `github.com/shllai/shll-cli/src/telemetry v0.3.0`.
2. Rewrite all Go imports in `src/**/*.go` (`github.com/sahil87/hop...` → `github.com/shllai/hop...` and `github.com/sahil87/shll/src/telemetry...` → `github.com/shllai/shll-cli/src/telemetry...`).
3. Run `(cd src && go mod tidy)` and confirm zero `github.com/sahil87/` entries remain in `src/go.mod`, `src/go.sum`, or Go imports.
4. **Verify:** Run `just test` / `(cd src && go test -race ./...)`.

---

### G-I1 Brief — `idea` (Wave 2: Module Path + Telemetry)

**Target repo:** `/home/sahil/code/shllai/idea`
**Proposed change slug:** `shllai-go-module-path`

1. `src/go.mod`: `module github.com/shllai/idea`, require `github.com/shllai/shll-cli/src/telemetry v0.3.0`.
2. Rewrite all Go imports in `src/**/*.go` (`github.com/sahil87/idea...` → `github.com/shllai/idea...` and `github.com/sahil87/shll/src/telemetry...` → `github.com/shllai/shll-cli/src/telemetry...`).
3. Run `(cd src && go mod tidy)` and confirm zero `github.com/sahil87/` entries remain in `src/go.mod`, `src/go.sum`, or Go imports.
4. **Verify:** Run `just test` / `(cd src && go test -race ./...)`.

---

### G-U1 Brief — `tu` (Wave 2: Module Path + Telemetry)

**Target repo:** `/home/sahil/code/shllai/tu`
**Proposed change slug:** `shllai-go-module-path`

1. `src/go/go.mod`: `module github.com/shllai/tu`, require `github.com/shllai/shll-cli/src/telemetry v0.3.0`.
2. Rewrite all Go imports in `src/go/**/*.go` (`github.com/sahil87/tu...` → `github.com/shllai/tu...` and `github.com/sahil87/shll/src/telemetry...` → `github.com/shllai/shll-cli/src/telemetry...`).
3. Run `(cd src/go && go mod tidy)` and confirm zero `github.com/sahil87/` entries remain in `src/go/go.mod`, `src/go/go.sum`, or Go imports.
4. Update `fab/project/context.md:5` (`github.com/shllai/tu`).
5. **Verify:** Run `just test` (including golden harness tests).

---

## End-to-End Verification Checklist

- [ ] `curl -fsSL https://proxy.golang.org/github.com/shllai/shll-cli/src/telemetry/@v/v0.3.0.mod` returns `200` with `module github.com/shllai/shll-cli/src/telemetry`.
- [ ] Zero `github.com/sahil87/` lines remain in any `go.mod` or `go.sum` across all 8 Go repos (`shll-cli`, `hexokit`, `fab-kit`, `gig`, `wt`, `hop`, `idea`, `tu`).
- [ ] Every repo's CI suite passes cleanly on `main`.
- [ ] `gig` and `wt` constitutions reflect the new module paths with bumped MAJOR versions.
- [ ] `go list -m all` in each consumer repo shows `github.com/shllai/shll-cli/src/telemetry v0.3.0` (and no duplicate `github.com/sahil87/shll/src/telemetry`).
