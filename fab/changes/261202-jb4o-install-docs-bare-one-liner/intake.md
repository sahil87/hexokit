# Intake: Install docs and the recover page point to the bare one-liner

**Change**: 261202-jb4o-install-docs-bare-one-liner
**Created**: 2026-12-02

## Origin

> Execute step H1 (Install docs and the recover page point to the bare one-liner) of the plan at /Users/sahil/code/sahil87/hexokit/fab/plans/sahil/26-12-02-install-and-autostart-fixes.md. Read the whole plan first (Decisions and Rules bind you), then implement only the H1 Brief.

One-shot, plan-driven. The plan (written 2026-12-02 from a `/fab-discuss` session, triaging the machine-setup todo list) splits install/autostart fixes into steps across four repos. This change is **H1 only**. The plan's Decisions table is binding and must not be reopened here. The relevant decision:

| Decision | Choice | Why |
|---|---|---|
| What the bare one-liner installs | The full shll roster (hexokit, rk-desktop, fab-kit, wt, idea, tu, hop) plus shell and agent setup. `sh -s -- hexokit` stays as the way to install less | Users miss the second `shll install` step |

The H1 Brief, verbatim:

> - `docs/site/install.md` (lines 10 and 103) and `README.md`: the documented command is
>   `curl -fsSL https://hexokit.com/install | sh`, which installs the whole toolkit. Remove the "then run
>   `shll install`" step; mention `sh -s -- hexokit` once as the minimal option. Keep the README "wt not
>   found" troubleshooting entry, reworded for someone who installed the minimal set.
> - Add a sentence: install your agent CLI (Claude Code, Codex, …) before HexoKit, or run `rk agent setup`
>   after installing one.
> - `app/desktop/src/recover.ts:136`: suggest the one-liner instead of `brew install sahil87/tap/hexokit`.
>   Shell recording of the recover page.
> - Check the `shll skill hexokit` bundle and `docs/site/skill*` for the same two-step wording.

Plan rules that bind this change: (6) update the memory and spec files it touches in the same change, and check toolkit-behavior docs against `shll standards`. (7) H1 changes the desktop recover page, so the PR carries a **shell recording**.

## Why

Setting up four Linux machines hit the same gap every time: the one-liner installed only shll + HexoKit, people missed the second `shll install` step, `wt` was missing, and `rk riff` failed. Step S1 (hexokit-site, a separate repo) changes the served `https://hexokit.com/install` so the bare one-liner installs the full roster. This step makes hexokit's own docs and desktop app say the same thing:

1. `docs/site/install.md` still documents `curl -fsSL https://hexokit.com/install | sh -s -- hexokit` as *the* install command (lines 10 and 103) and says it installs "HexoKit (plus the shll meta-CLI)". After S1, that is the minimal install, not the recommended one. Users following the guide would end up without `wt` again.
2. The desktop recover page's not-installed variant tells users to run `brew install sahil87/tap/hexokit`. That installs a single formula (no `wt`, no shell/agent setup) and is the per-formula install instruction the `install-composition` standard's Policy B steers docs away from.
3. Nothing tells users that agent hooks get wired only for agent CLIs already on `PATH` at install time. An agent installed later needs `rk agent setup` (plan item "no hint to re-run `rk agent setup` after installing an agent CLI").

If not fixed, the docs and the desktop app contradict the new default and keep producing half-installed machines.

## What Changes

### 1. `docs/site/install.md` § Install (lines ~7–27)

Replace the lead-in and curl block. Today:

```bash
curl -fsSL https://hexokit.com/install | sh -s -- hexokit
```

> This installs HexoKit (plus the shll meta-CLI) via Homebrew, … The legacy `sh -s -- run-kit` bootstrap argument still works — …

New: the block is the bare one-liner:

```bash
curl -fsSL https://hexokit.com/install | sh
```

and the paragraph says it installs the **whole toolkit** (HexoKit plus its siblings — `wt`, fab-kit, the desktop app CLI, etc., via the shll meta-CLI and Homebrew, handling tap trust), then wires shell completion and agent hooks. Keep the `hexokit`/`rk` alias sentence. Mention **once** that `curl -fsSL https://hexokit.com/install | sh -s -- hexokit` installs the minimal set (shll + HexoKit only; `rk riff` then needs `shll install wt`). The legacy `run-kit` argument note may be folded into that one minimal-option mention or dropped. Keep it short.

- The follow-on quick-start block keeps `rk daemon start` / `open` / `rk riff`. The `shll setup agent  # optional, once per machine` line becomes unnecessary as a manual step (the full install runs it). Drop it or keep it as a re-run hint. There must be **no "then run `shll install`" step** anywhere.
- Line ~25 "The last step also needs `wt` and your agent CLI on `PATH`" → `wt` comes with the full install; only the agent CLI is still the user's to install.
- **Add the agent-CLI sentence** (the § Install section, near the `shll setup agent` paragraph): *Install your agent CLI (Claude Code, Codex, …) before HexoKit, or run `rk agent setup` after installing one.* The install wires hooks only for agent CLIs already on `PATH`.

### 2. `docs/site/install.md` § Desktop app, Linux block (line ~103)

```bash
curl -fsSL https://hexokit.com/install | sh -s -- hexokit   # installs the CLI
rk desktop install                                          # installs the app
```

→ first line becomes `curl -fsSL https://hexokit.com/install | sh` with a comment like `# installs the toolkit, including the CLI`. Keep `rk desktop install` as the second line. Whether the full roster's `rk-desktop` already installs the app is for S1/shll to decide, so the app-install step stays.

### 3. `docs/site/install.md` § Prerequisites (line ~126)

`wt` bullet: today "included with the [full-toolkit install](https://shll.ai), or `shll install wt`". Reword so it reads as included with the standard one-liner, with `shll install wt` for a minimal install. Keep the shll.ai link (Policy B: sibling prerequisites point at `shll install <tool>` + a shll.ai link).

### 4. `README.md`

- § Install (line 14) already shows the bare `| sh` and line 17 already says "Installs the entire HexoKit toolkit". Add the one-time minimal-option mention only if it reads naturally. The brief says "once", and install.md is the natural single home, so README may stay as is apart from the agent-CLI sentence.
- Add the agent-CLI sentence (README § Install or the Quick-start "Two optional extras" `shll setup agent` bullet at line ~43).
- § Troubleshooting (line 240), today: `**`rk riff` fails with "wt not found"** — install `wt` via `shll install wt`, or install the full toolkit from [https://shll.ai](https://shll.ai).` Reword it for someone who installed the minimal set, e.g. *you installed the minimal set (`sh -s -- hexokit`) — add `wt` with `shll install wt`, or re-run `curl -fsSL https://hexokit.com/install | sh` for the full toolkit.* Keep `shll install wt` and a shll.ai or hexokit.com link (Policy B).

### 5. `app/desktop/src/recover.ts:136` (recover page, not-installed variant)

```ts
installCommand: "brew install sahil87/tap/hexokit",
```

→

```ts
installCommand: "curl -fsSL https://hexokit.com/install | sh",
```

The **Copy command** button copies this string, and the page keeps polling every 3 s and picks up the install. Update `app/desktop/src/recover.test.ts:125` (`assert.equal(missing.installCommand, …)`) to match. Check that the command's rendered width fits the recover layout (it is ~45 chars vs ~32). Fix any overflow/wrapping in the recover page CSS if it breaks.

### 6. `app/desktop/src/welcome/welcome.html:460` (welcome page "This Mac" not-installed hint)

```html
Serve from this machine: <code>brew install sahil87/tap/hexokit</code>
```

→ the same one-liner. This is the same "HexoKit isn't installed locally" suggestion on the sibling desktop surface (the welcome page's local section collapses to it when not installed). Leaving it would keep the two desktop surfaces inconsistent.

### 7. Skill bundle check (no edit expected)

Checked during intake: `docs/site/skill.md`, `docs/site/skill/*.md` and the live `shll skill hexokit` output have **no** two-step install wording, `sh -s --`, `shll install`, or `brew install` hit. Apply re-greps (`grep -rn -E 'sh -s --|shll install|brew install|hexokit.com/install' docs/site/skill.md docs/site/skill/`) to confirm and edits only if something appears.

### 8. Shell recording (PR evidence)

The desktop-shell diff (`app/desktop/src/`) requires a shell recording via `just demo` with a spec under `app/desktop/tests/demo/`, labelled Before/After. The existing `dead-host-recovery.demo.ts` does **not** cover the not-installed variant. Apply extends it or adds a focused demo that renders the not-installed recover page (and ideally the welcome local hint) showing the one-liner and the Copy-command action. Throwaway rig only, never the live daemon (Constitution § PR Evidence).

### Standards check

Constitution § Toolkit Standards: README.md and docs/site/ changes are checked against `shll standards install-composition` (Policy B: no per-formula `brew install` instruction, guidance points at the hexokit.com bootstrap + `shll install <tool>`) and `readme-extraction` (README install section links `docs/site/install.md`; heading structure is load-bearing for site extraction, so do **not** rename `## Install`, `## Prerequisites`, `## Desktop app` headings). This change *removes* a brew hit from the desktop app and adds none to docs.

## Affected Memory

- `run-kit/desktop-shell`: (modify) recover-copy table not-installed row (`brew install sahil87/tap/hexokit` → `curl -fsSL https://hexokit.com/install | sh`) and the welcome local-section "not installed" row (section collapses to the one-liner)
- `run-kit/toolkit-standards`: (modify) install-composition Policy B requirement/PASS notes. The subset is `sh -s -- hexokit` (not `run-kit`). `docs/site/install.md`'s curl block is now the bare one-liner with the minimal option mentioned once. The README "wt not found" entry is worded for a minimal install. Note that the desktop app no longer suggests a per-formula brew install.

## Impact

- **Docs**: `docs/site/install.md` (Install, Desktop app Linux block, Prerequisites), `README.md` (Install/Quick start, Troubleshooting). Both render on hexokit.com/shll.ai.
- **Desktop shell**: `app/desktop/src/recover.ts` (+ `recover.test.ts`), `app/desktop/src/welcome/welcome.html`. Pure string changes, possibly a CSS tweak for the longer command.
- **Demo**: a new or extended `app/desktop/tests/demo/*.demo.ts` for the shell recording.
- **Not touched**: `rk remote`'s fixed bootstrap literal (`curl -fsSL https://shll.ai/install | sh -s -- run-kit`, `docs/memory/run-kit/remote-hosts.md`), which intentionally installs a minimal set on a remote, and is not in the H1 brief. The Policy-A binary hint in `rk update` (`brew install sahil87/tap/hexokit`) is mandated binary output. The autostart docs are H4's.
- **Ordering caveat**: the docs say the bare one-liner installs the whole toolkit, which is true only once S1 (hexokit-site) deploys. The plan runs S1 and H1 in parallel and Z1 verifies both after release. This is accepted by the plan, not reopened here.

## Open Questions

- None blocking. The scope calls the brief leaves open (welcome.html hint included; minimal option mentioned only in install.md) are recorded as Confident rows below.

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Certain | The bare one-liner (no `sh -s --` arguments) is the documented install; it installs the full roster | Plan Decisions table, binding — do not reopen | S:95 R:85 A:95 D:95 |
| 2 | Certain | `sh -s -- hexokit` mentioned exactly once as the minimal option; no "then run `shll install`" step anywhere | H1 Brief verbatim | S:95 R:90 A:90 D:90 |
| 3 | Certain | Recover page not-installed `installCommand` becomes the one-liner; `recover.test.ts` updated to match | H1 Brief names recover.ts:136; test asserts the literal | S:95 R:90 A:95 D:95 |
| 4 | Certain | PR carries a `just demo` shell recording of the recover page (Before/After) | Plan rule 7 + Constitution § PR Evidence for `app/desktop/src/` diffs | S:90 R:85 A:95 D:90 |
| 5 | Confident | Also change `welcome.html:460` local hint to the one-liner | Same "not installed here" suggestion on the sibling desktop surface; brief names the intent (desktop points at the one-liner), not every line; leaving it creates an inconsistency | S:55 R:90 A:70 D:65 |
| 6 | Confident | Skill bundle (`docs/site/skill*`, `shll skill hexokit`) needs no edit | Grepped during intake: no two-step / `sh -s --` / `brew install` wording; apply re-greps | S:80 R:90 A:85 D:85 |
| 7 | Confident | The agent-CLI sentence goes in install.md § Install and the README (Install or Quick start) | Brief says "add a sentence" without location; those are the two install surfaces | S:65 R:95 A:75 D:70 |
| 8 | Confident | README keeps its existing bare one-liner Install block; the single minimal-option mention lives in install.md | README already matches the new default; "mention once" is satisfied by install.md | S:60 R:95 A:70 D:65 |
| 9 | Confident | `rk remote`'s bootstrap literal and `rk update`'s Policy-A brew hint are out of scope | Not in the H1 brief; one is an intentional remote minimal install, the other mandated binary output | S:70 R:85 A:80 D:75 |
| 10 | Confident | Memory updates: `run-kit/desktop-shell` and `run-kit/toolkit-standards` | Both record the strings being changed (recover copy table, welcome table, Policy B notes); plan rule 6 | S:75 R:90 A:85 D:80 |
| 11 | Confident | Linux desktop block keeps `rk desktop install` as a second step after the bare one-liner | Whether the roster's `rk-desktop` auto-installs the app is S1/shll's concern; keeping the explicit step is safe | S:60 R:90 A:65 D:70 |

11 assumptions (6 certain, 5 confident, 0 tentative, 0 unresolved).
