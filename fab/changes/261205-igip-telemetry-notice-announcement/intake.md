# Intake: Telemetry notice announcement

**Change**: 261205-igip-telemetry-notice-announcement
**Created**: 2026-12-05

## Origin

Conversational, from a `/fab-discuss` session on 2026-12-05 about usage telemetry. The user agreed
that telemetry needs a one-time in-app notice ("Yes, we can probably have a one time banner in the
web-ui announcing this feature") and then asked for the banner to become a reusable announcements
mechanism, with the telemetry notice as its first entry.

The work was split into three changes so the two large ones can be built in parallel:

| Change | Depends on | Ships |
|---|---|---|
| `261205-w11i-version-announcement-banners` | nothing | the banner mechanism, with an empty registry |
| `261205-xlqa-anonymous-usage-telemetry` | nothing | the sender, dormant behind a closed notice gate |
| `261205-igip-telemetry-notice-announcement` (this) | **both merged to `main`** | the notice entry + opens the gate |

This change is small and is the only one of the three that turns telemetry on. **Do not start it until
both siblings are merged**: it edits code each of them introduces.

Pre-flight for whoever picks this up — confirm these exist on the base branch, and stop if any is
missing:

- `app/backend/internal/announce/` with the registry slice, `KindMustSee`, and
  `(*Store).FirstShownAt(id string) (time.Time, bool)`;
- `app/backend/internal/telemetry/` with the `NoticeGate` interface and `GracePeriod`;
- `app/backend/cmd/rk/serve.go` wiring a gate that always reports "not shown";
- `docs/site/telemetry.md`.

If a sibling shipped a different name or signature for one of these, adapt to what is there; the
intent below is what matters.

## Why

After the two sibling changes merge, HexoKit contains a complete telemetry sender that never sends,
and a banner mechanism with nothing to show. Telemetry was deliberately left dormant so that no
install could send a ping before a person had been told about it and given time to opt out. This
change supplies the notice and connects the two, which is the moment telemetry becomes real.

Doing it as its own change keeps the consent step reviewable on its own: the exact words users see,
the link to what is sent, the way to turn it off, and the rule that sending starts only after the
notice has been shown.

The alternative — folding this into the telemetry change — would have forced telemetry to wait for
announcements, and would have buried the one user-facing consent decision inside a large diff.

## What Changes

### 1. The first registry entry

Add one entry to the announcements registry in `app/backend/internal/announce`:

```go
{
    ID:    "telemetry-notice",
    Since: "<the release this first ships in>",
    Kind:  KindMustSee,
    Title: "HexoKit now sends anonymous usage pings",
    Body:  "Once a day while you use it, this install reports its version, platform and the kind of client connected. No names, paths or terminal content. Sending starts 24 hours after this notice first appears.",
    Links: []Link{
        {Label: "What is sent", Href: "<published URL of docs/site/telemetry.md>"},
        {Label: "Settings", Href: "?settings=<deep link to the telemetry.enabled row>"},
    },
}
```

- **`KindMustSee`**, so it shows on every install — fresh installs and upgrades alike — until
  dismissed. Existing installs must see it too; they are the ones being opted in.
- **`Since`**: the version this will first be released in. It affects ordering only (must-see ignores
  the baseline). Read the `VERSION` file and the release flow in
  `docs/memory/run-kit/build-and-release.md` to pick the right value.
- **"What is sent"** links to the public URL where `docs/site/telemetry.md` is served. Derive it from
  how other `docs/site` pages are linked from the app or README; do not guess a path.
- **"Settings"** opens the settings overlay at the `telemetry.enabled` row, using the existing
  `?settings=` search-param deep link (Constitution IV: the overlay is URL-addressable, it is not a
  route). Use whatever deep-link form the settings surface already supports for a single key; if it
  only supports a category or section, link to that.
- The body must stay true to the mechanism. If the grace period constant in `internal/telemetry` is
  not 24 hours, change the sentence to match the constant, not the other way round.
- The entry has to pass the registry's own invariants (title ≤ 60 runes, body ≤ 240 runes, at most
  two links).

Dismissing the notice does **not** opt out, and not dismissing it does not delay anything. The notice
only informs; the setting is the switch.

### 2. Open the gate

In `app/backend/cmd/rk/serve.go`, replace the always-closed `NoticeGate` with one backed by the
announcements store:

```go
type announceGate struct{ store *announce.Store }

func (g announceGate) ShownAt() (time.Time, bool) {
    return g.store.FirstShownAt("telemetry-notice")
}
```

Use a shared constant for the ID so the registry entry and the gate cannot drift apart.

The resulting behaviour, end to end:

1. A release build starts. Telemetry is enabled by default but the gate is closed: nothing is sent.
2. A client connects and the banner renders; the client reports it, and the daemon records
   `first_shown_at` durably.
3. For the next 24 hours nothing is sent. `rk telemetry status` reads
   `off — notice shown <time>; sending starts <time>`.
4. After 24 hours, on the next active day, the first ping is sent — unless the user turned the
   setting off in the meantime, in which case nothing is ever sent and no install ID is ever created.

An install whose announcements state file is lost or corrupt has no `first_shown_at`, so the gate
closes again, the notice shows again, and the 24 hours restart. That is the safe direction and needs
no special handling.

### 3. The public page

Update `docs/site/telemetry.md` only where needed so it matches what now happens: it should mention
that an in-app notice is shown first and name it the way the UI does. No other content change.

### 4. Tests and evidence

- **Go**: the registry test passes with the new entry; a test that the gate is closed before
  `first_shown_at`, closed inside the grace period, and open after it, using the real store against a
  temp state dir and the real gate type; a test that the registry contains exactly one entry with the
  shared ID constant and that it is `KindMustSee`.
- **Playwright e2e** with intent comments, on a fresh rig (the e2e rig has a fresh temporary state
  home, so the must-see notice shows without mocking): the notice is visible on first load; "Settings"
  opens the settings overlay at the telemetry row; turning the setting off there works; dismissing the
  notice removes it and it stays gone after a reload. Desktop and mobile viewports.
- **Existing e2e specs**: a must-see banner now appears on every fresh rig, which adds a row under
  the top bar in every spec. Check for layout-sensitive specs and screenshot baselines (notably
  `control-gallery.spec.ts` and anything measuring the top of the page) and handle it once in shared
  setup — for example by dismissing the notice in the common fixture — rather than per spec. Do not
  weaken or special-case the product code for tests (Constitution § Test Integrity).
- **PR evidence** (Constitution § PR Evidence): a `just demo` recording on desktop and mobile showing
  the notice, the "Settings" link, turning telemetry off, and dismissing. "Before" is the base branch
  with no notice.
- **No test may contact the real collector.** Dev and e2e builds have no collector URL, so they cannot.
- Run the gates in `fab/project/code-quality.md` § Verification.

### Out of scope

- Any change to the announcements mechanism or the telemetry sender beyond the gate wiring.
- Any change to the collector or its contract.
- Adding a link to this page from the collector's `GET /` response (that is in the private
  `sahil87/hexokit-telemetry` repo).

## Affected Memory

- `run-kit/telemetry`: (modify) the gate is now backed by the `telemetry-notice` announcement; the end-to-end sequence from first notice to first ping
- `run-kit/announcements`: (modify) the registry's first entry and the shared ID constant

## Impact

- `app/backend/internal/announce/` (one registry entry, one exported ID constant);
  `app/backend/cmd/rk/serve.go` (gate wiring); `docs/site/telemetry.md` (wording);
  e2e shared setup and a new spec + demo spec under `app/frontend/tests/`.
- **Behavioural impact is large even though the diff is small**: after this ships in a release,
  every install shows the notice once and, unless opted out, starts sending one ping per active day
  24 hours later.
- Every e2e spec is affected by the new banner row on fresh rigs (see § 4).

## Open Questions

- None. The notice wording in § 1 was approved by the user on 2026-12-05 ("Use as drafted"); ship it verbatim.

## Assumptions

| # | Grade | Decision | Rationale | Scores |
|---|-------|----------|-----------|--------|
| 1 | Certain | The telemetry notice is the first announcement entry and telemetry does not send until it has been shown | Discussed — user agreed to a one-time banner and asked for it to be the first use of an announcements mechanism | S:90 R:70 A:85 D:90 |
| 2 | Certain | This change waits for both siblings to merge and is the only one that opens the gate | Follows from the three-way split made so the siblings can run in parallel | S:85 R:80 A:90 D:90 |
| 3 | Confident | The entry is `must-see`, so existing installs see it as well as fresh ones | Existing installs are the ones being opted in; a `whats-new` entry would skip fresh installs | S:70 R:75 A:85 D:80 |
| 4 | Confident | Sending starts 24 hours after the notice is first shown; dismissing is not required and does not opt out | The grace period was proposed in the discussion and not objected to; "shown" rather than "dismissed" avoids punishing users who ignore banners | S:65 R:75 A:75 D:70 |
| 5 | Confident | Two links: the public "what is sent" page and a deep link to the setting | The page and the setting are the two things a reader needs; `?settings=` deep links already exist | S:55 R:90 A:80 D:70 |
| 6 | Confident | e2e handles the always-present notice once in shared setup rather than per spec | A must-see banner on every fresh rig would otherwise shift every layout-sensitive spec | S:50 R:80 A:75 D:65 |
| 7 | Certain | The exact title and body text in § 1 | Clarified — user chose "Use as drafted" when shown the wording on 2026-12-05 | S:90 R:85 A:90 D:90 |

7 assumptions (3 certain, 4 confident, 0 tentative, 0 unresolved).
