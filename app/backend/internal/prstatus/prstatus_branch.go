package prstatus

import (
	"context"
	"encoding/json"
	"errors"
	"net/url"
	"os/exec"
	"strings"
	"sync"
	"time"
)

// Branch→PR derivation (260705-dmex-generic-agent-state-tier).
//
// This is a distinct capability from the viewer-wide collector above: given a
// pane's repo directory and branch, it resolves the PR whose head is that branch
// via `gh pr list --head <branch> --state all` run in the repo, picking by
// precedence (open > merged > closed — pickBranchPR). run-kit derives
// PrURL/PrNumber this way for ANY pane on a branch with a PR — not only
// fab-change-bound windows (Constitution §X: PR links are derivable, not
// pushed). The viewer-wide
// URL-keyed collector still supplies the live state/checks/review join, keyed by
// the derived URL.
//
// Querying ALL states (not just open) is what makes a merged PR's purple/orange
// done-square DURABLE and RESTART-PROOF: the PR keeps resolving positive after it
// merges, derived freshly from gh each pass, so there is no in-memory grace clock
// to expire or to be wiped by an rk restart (status-pyramid.md § Open Decisions
// D2, revised — the earlier `--state open` + 10-min grace decayed the merged
// square into a green fab square minutes after merge).
//
// CRITICAL — no network on the SSE hot path. Resolution runs on a BACKGROUND
// refresher (mirroring Collector.Start's tick discipline), NOT inline in
// FetchSessions. The sessions enrichment loop only (a) REGISTERS the observed
// (repoDir, branch) pairs — a cheap, lock-guarded set insert — and (b) JOINS the
// derived PR from an in-memory snapshot. All gh subprocesses live on the
// refresher goroutine, so the 2.5s SSE poll never spawns a process. This
// preserves api/sse.go's documented zero-network-call hot-path invariant and
// code-review.md's 5s API cap.
//
// Cold start (260807-2ept-pr-status-cold-start). Two mechanisms make the first
// useful pass fast, without touching the 30s steady-state cadence:
//
//   - REGISTRATION WAKE. Start's immediate first refresh is a no-op at process
//     start (no pair is registered until the SSE enrichment loop has run), so the
//     first useful pass used to wait out a whole 30s tick. Register now signals a
//     coalescing wake channel on FIRST-SIGHT pairs only, and Start's loop debounces
//     it (branchPRWakeDebounce) so one SSE pass's burst of registrations triggers
//     ONE refresh — event-driven, ~2.5s after start.
//   - VIEWER HEAD-INDEX. The viewer-wide Collector's single batched GraphQL call
//     already fetches every recent PR the user authored, including each one's head
//     repository + ref. StoreViewerIndex keeps that as a
//     (host/owner/name, branch) → candidates index, and each pass JOINS against it
//     before falling back to `gh pr list` for misses only. Most observed pairs are
//     the user's own PRs, so a pass costs ~0 subprocesses instead of one per pair —
//     fixing both the cold-start latency and the O(N)-subprocess steady-state
//     volume. Identity is HOST-QUALIFIED so a gitlab/GHE pane can never join a
//     same-`owner/name` github.com PR.
//
// The two mechanisms wake the SAME channel: whichever of the two racing startup
// events lands second (the SSE registrations or the collector's first batched
// fetch) triggers the debounced pass, so cold start never depends on wiring order.
//
// An index miss is never an authoritative negative (the batch covers only
// viewer-authored PRs within its top-prFetchLimit window), so only the gh
// fallback or the default-branch exclusion may clear an entry.
//
// All subprocess execution uses exec.CommandContext with an explicit argv slice
// and a timeout; no shell string, no user input in argv beyond the branch name,
// which is passed as a discrete arg (Constitution §I).

const (
	// branchPRRefreshInterval is the background refresher's tick cadence: how
	// often it re-resolves every registered (repo, branch) pair. Faster than the
	// viewer-wide collector's 90s tick because a per-branch `gh pr list` is much
	// cheaper than the full graphql fetch and PR-link freshness (a newly opened
	// PR appearing on a window) wants to be reasonably prompt — but still slow
	// enough that gh traffic is bounded and decoupled from the 2.5s SSE cadence.
	branchPRRefreshInterval = 30 * time.Second

	// branchPRObservedTTL bounds how long a registered pair stays RESOLUTION-
	// ELIGIBLE without being re-observed. A pane whose window closed (or moved
	// off the branch) stops being registered; after this TTL the refresher stops
	// spending gh/git work on the pair and stops counting its repo toward the
	// per-repo cache liveness. Sized to a small multiple of the refresh interval
	// so a transiently-unobserved pair (one missed SSE tick) is not parked
	// mid-flight.
	branchPRObservedTTL = 5 * time.Minute

	// branchPRRetainTTL bounds how long an unobserved pair's ENTRY survives
	// before deletion. The gap between the two TTLs is the presence hold: a
	// dashboard closed past branchPRObservedTTL and reopened within this window
	// re-registers pairs whose last-good PR is still in the map, so the first
	// join tick serves it (no blank) while the next pass re-resolves fresh
	// values. Deletion at this bound keeps the map bounded (Constitution §II);
	// retention only holds entries — authoritative negatives still clear the
	// PR the moment they are derived.
	branchPRRetainTTL = 30 * time.Minute

	// branchPRAvailabilityTTL bounds how long a gh-availability verdict (positive
	// OR negative) is reused. The negative MUST be cached: an installed-but-
	// unauthenticated gh would otherwise re-run `gh auth status` for every pass,
	// forever. One availability probe per pass at most, and skipped entirely
	// while a fresh verdict stands.
	branchPRAvailabilityTTL = 60 * time.Second

	// branchDefaultBranchTTL bounds how long a per-repo default-branch verdict
	// (the resolved name OR a fail-open lookup failure) is reused. A default
	// branch essentially never changes, so a minutes-range TTL keeps each repo to
	// at most one `git symbolic-ref` per window regardless of how many pairs it
	// has — never one per pair per pass. Sized like branchPRObservedTTL (minutes
	// scale, comfortably longer than the 30s refresh tick).
	branchDefaultBranchTTL = 5 * time.Minute

	// branchOriginTTL bounds how long a per-repo origin-identity verdict (the
	// resolved `host/owner/name` OR a fail-open lookup failure) is reused. An origin
	// remote essentially never changes, so — exactly like branchDefaultBranchTTL —
	// a minutes-range TTL keeps each repo to at most one `git remote get-url` per
	// window regardless of pair count.
	branchOriginTTL = 5 * time.Minute

	// branchPRNegativeTTL bounds how long a gh-CONFIRMED negative ("no PR for
	// this (repo, branch)") suppresses the per-pair gh fallback. Without it, a
	// PR-less branch — the common case across many worktrees, since a viewer-
	// index miss is never authoritative — re-runs `gh pr list` on EVERY pass
	// forever. The TTL is the worst-case delay for a PR created by other means
	// (another author, another machine) to appear; viewer-authored PRs land
	// faster via the head-index join, which runs before the fallback and
	// overrides a fresh negative immediately. Only a negative derived by THIS
	// process's gh path starts the clock — seeded entries never do.
	branchPRNegativeTTL = 10 * time.Minute

	// branchPRWakeDebounce is the settle window a registration wake waits out
	// before running its refresh pass, draining any further wakes. One SSE
	// enrichment pass registers every observed pair back-to-back, so a burst of
	// dozens of first-sight registrations must collapse into ONE refresh — that
	// coalescing is what makes the wake seam cheap enough to be additive to the
	// 30s tick. The window is FIXED (drained wakes do not extend it), so a steady
	// trickle of new pairs can never postpone the pass indefinitely.
	branchPRWakeDebounce = 1 * time.Second
)

// BranchPR is the derived PR for a (repo, branch) pair. It carries the fields
// needed to populate WindowInfo.PrURL/PrNumber/PrIsDraft, to rank candidates by
// precedence, and to key the live-status join; the richer checks/review come
// from the viewer-wide collector.
type BranchPR struct {
	Number int    `json:"number"`
	URL    string `json:"url"`
	// State is GitHub's PR state — OPEN | MERGED | CLOSED (the `gh pr list --json
	// state` enum). It drives pickBranchPR's precedence ranking (open > merged >
	// closed); it is compared case-insensitively and not surfaced further (the
	// viewer-wide collector supplies the displayed prState via the URL join).
	State string `json:"state"`
	// UpdatedAt breaks ties WITHIN a state class — the most-recently-updated PR of
	// the winning class is chosen; it is not surfaced further.
	UpdatedAt time.Time `json:"updatedAt"`
	// IsDraft seeds WindowInfo.PrIsDraft. It lives on the BRANCH channel, not
	// only the viewer-wide collector, because that collector queries
	// `viewer { pullRequests }` — the authenticated user's OWN PRs — so a draft
	// authored by anyone else never hits the URL join and would silently render
	// as a non-draft. The branch channel is author-agnostic, so it is the only
	// source that covers a teammate's draft. Dual-sourced like State: the
	// collector still overrides on a URL hit. The two channels CAN disagree
	// transiently — this refresher ticks every branchPRRefreshInterval (30s), the
	// collector every api.prStatusPollInterval (90s) — and on a hit the STALER
	// collector wins, so a draft just marked ready-for-review can read as a draft
	// for up to one collector generation. That precedence is deliberate: it leaves
	// the self-authored case (which the collector already covered) behaving
	// exactly as before.
	IsDraft bool `json:"isDraft"`
	// HeadRefOid proves terminal-PR ownership when it is HEAD or its ancestor.
	// An empty value cannot establish ownership for a MERGED or CLOSED candidate.
	HeadRefOid string `json:"headRefOid"`
}

// branchPRExec runs `gh pr list --head <branch> --state all` in repoDir and
// returns its raw stdout. It is a package var so tests can stub gh without a real
// binary (mirroring the ghExec seam on Collector). The default uses
// exec.CommandContext with a timeout and an explicit argv slice.
//
// The query is `--state all` (NOT `--state open`): a merged PR must keep being
// derived so its purple/orange DONE-square survives statelessly, restart-proof —
// there is no grace clock to remember it (status-pyramid.md D2, revised). The
// `state` field is requested so pickBranchPR can rank by precedence
// (open > merged > closed), and `isDraft` so a draft authored by someone other
// than the viewer still reaches WindowInfo (the viewer-wide collector only sees
// the authenticated user's own PRs). An explicit `--limit 100` overrides gh's
// default of 30, which `--state all` could otherwise exceed on a much-reused
// head and truncate the winning PR out of the result page.
var branchPRExec = func(ctx context.Context, repoDir, branch string) ([]byte, error) {
	queryCtx, cancel := context.WithTimeout(ctx, ghTimeout)
	defer cancel()
	cmd := exec.CommandContext(queryCtx, "gh", "pr", "list",
		"--head", branch,
		"--state", "all",
		// gh pr list defaults to 30 results; under --state all a branch's full
		// history (open + every prior merged/closed PR on the same head) can
		// exceed that and truncate the winning PR out of the page. A generous
		// explicit cap keeps pickBranchPR's precedence ranking correct without
		// unbounded output — a single head realistically never has this many PRs.
		"--limit", "100",
		"--json", "number,url,state,updatedAt,isDraft,headRefOid",
	)
	cmd.Dir = repoDir
	return cmd.Output()
}

// branchPRViewExec resolves one recorded PR URL on the background refresher,
// returning GitHub's canonical URL alongside state and draft metadata. The URL
// stays a discrete argv element and the call is bounded by ghTimeout.
var branchPRViewExec = func(ctx context.Context, rawURL string) ([]byte, error) {
	queryCtx, cancel := context.WithTimeout(ctx, ghTimeout)
	defer cancel()
	cmd := exec.CommandContext(queryCtx, "gh", "pr", "view", rawURL,
		"--json", "number,url,state,isDraft,updatedAt,headRefOid",
	)
	return cmd.Output()
}

// branchPRAvailable reports whether gh is installed and authenticated. A package
// var so tests can force it; defaults to the same ghAvailable guard the
// viewer-wide collector uses.
var branchPRAvailable = ghAvailable

// defaultBranchRef is the local symbolic ref that names a repo's default branch,
// and defaultBranchRefPrefix is the part stripped from a resolved
// `git symbolic-ref` value to yield the bare branch name (e.g.
// `refs/remotes/origin/main` → `main`).
const (
	defaultBranchRef       = "refs/remotes/origin/HEAD"
	defaultBranchRefPrefix = "refs/remotes/origin/"
)

// branchDefaultExec resolves a repo's default branch LOCALLY (no network) via
// `git symbolic-ref refs/remotes/origin/HEAD` run in repoDir, returning its raw
// stdout (e.g. `refs/remotes/origin/main\n`). It is a package var so tests can
// stub git without a real repo, mirroring the branchPRExec seam. The default
// uses exec.CommandContext with a timeout and an explicit argv slice; repoDir is
// set as cmd.Dir, never interpolated — no user input in argv (Constitution §I).
// The symbolic-ref read touches only a local ref file, so it never hits the
// network. An unset/missing ref makes git exit non-zero, which surfaces here as
// an error → the caller fails open.
var branchDefaultExec = func(ctx context.Context, repoDir string) ([]byte, error) {
	queryCtx, cancel := context.WithTimeout(ctx, ghTimeout)
	defer cancel()
	cmd := exec.CommandContext(queryCtx, "git", "symbolic-ref", defaultBranchRef)
	cmd.Dir = repoDir
	return cmd.Output()
}

// branchOriginExec resolves a repo's origin remote URL LOCALLY (no network) via
// `git remote get-url origin` run in repoDir, returning its raw stdout (e.g.
// `git@github.com:sahil87/run-kit.git\n`). It is a package var so tests can stub
// git without a real repo, mirroring the branchPRExec / branchDefaultExec seams.
// The default uses exec.CommandContext with a timeout and an explicit argv slice;
// repoDir is set as cmd.Dir, never interpolated — no user input in argv
// (Constitution §I). Reading a remote URL touches only local config, so it never
// hits the network. A missing repo/remote makes git exit non-zero, which surfaces
// here as an error → the caller fails open.
var branchOriginExec = func(ctx context.Context, repoDir string) ([]byte, error) {
	queryCtx, cancel := context.WithTimeout(ctx, ghTimeout)
	defer cancel()
	cmd := exec.CommandContext(queryCtx, "git", "remote", "get-url", "origin")
	cmd.Dir = repoDir
	return cmd.Output()
}

// branchHeadExec resolves local HEAD for ownership checks. It runs only on the
// background refresher, in repoDir, with an argv slice and ghTimeout.
var branchHeadExec = func(ctx context.Context, repoDir string) ([]byte, error) {
	queryCtx, cancel := context.WithTimeout(ctx, ghTimeout)
	defer cancel()
	cmd := exec.CommandContext(queryCtx, "git", "rev-parse", "HEAD")
	cmd.Dir = repoDir
	return cmd.Output()
}

// ancestryVerdict distinguishes a definite ownership result from an uncertain
// check; uncertain results keep last-good and are never cached.
type ancestryVerdict uint8

const (
	ancestryUnknown ancestryVerdict = iota
	ancestryNotOwned
	ancestryOwned
)

// branchAncestorExec reports whether oid is head or its ancestor. Exit 1 means
// not an ancestor; exit 128 means the object is absent locally, also not owned.
// Any other failure is unknown/transient and must not clear last-good state.
var branchAncestorExec = func(ctx context.Context, repoDir, oid, head string) ancestryVerdict {
	queryCtx, cancel := context.WithTimeout(ctx, ghTimeout)
	defer cancel()
	cmd := exec.CommandContext(queryCtx, "git", "merge-base", "--is-ancestor", oid, head)
	cmd.Dir = repoDir
	if err := cmd.Run(); err != nil {
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) && (exitErr.ExitCode() == 1 || exitErr.ExitCode() == 128) {
			return ancestryNotOwned
		}
		return ancestryUnknown
	}
	return ancestryOwned
}

// originSchemes are the URL schemes that carry a hosted-remote authority. A
// `file://` (or any other) scheme names a filesystem location, not a host, so it
// is rejected — it has no GitHub identity to join against.
var originSchemes = map[string]bool{"https": true, "http": true, "ssh": true, "git": true}

// parseOriginRepo normalizes a `git remote get-url origin` value to the
// HOST-QUALIFIED `host/owner/name` identity used to key the viewer head-index, so
// a local repoDir can be joined against the viewer-wide batch. The host is part of
// the identity because `owner/name` alone is NOT unique across forges: a pane
// whose origin is `gitlab.com/sahil87/tool` (or a GHE mirror) would otherwise join
// a `github.com/sahil87/tool` viewer PR, attach a wrong-host PR link, AND suppress
// the authoritative per-pair gh fallback that would have resolved it correctly.
//
// It accepts ONLY forms that carry an explicit host authority — a recognized
// scheme, or the scp-like `user@host:owner/name`:
//
//	https://github.com/owner/name.git      → github.com/owner/name
//	https://github.com/owner/name          → github.com/owner/name
//	git@github.com:owner/name.git          → github.com/owner/name  (scp-like)
//	ssh://git@github.com:22/owner/name.git → github.com/owner/name
//	git://github.com/owner/name.git        → github.com/owner/name
//	https://ghe.corp/owner/name.git        → ghe.corp/owner/name
//
// Everything else reports ok=false, notably every FILESYSTEM-path remote —
// absolute (`/srv/mirrors/foo`), relative (`../sibling/foo`), `file://`, and the
// dotted-relative-path lookalike (`cache.local/acme/tool`, which is a DIRECTORY,
// not a host). A dot in the first path segment is NOT evidence of a host; only the
// scheme or the scp-like colon is. ok=false is a fail-open signal: the caller
// resolves the pair via `gh pr list` instead, which is always correct — just not
// free.
func parseOriginRepo(out []byte) (string, bool) {
	s := strings.TrimSpace(string(out))
	if s == "" {
		return "", false
	}

	// Split into authority + path, requiring an explicit host authority.
	var authority, path string
	if i := strings.Index(s, "://"); i >= 0 {
		if !originSchemes[strings.ToLower(s[:i])] {
			return "", false // file:// and friends name a path, not a host
		}
		rest := s[i+3:]
		slash := strings.Index(rest, "/")
		if slash < 0 {
			return "", false // authority only, no repo path
		}
		authority, path = rest[:slash], rest[slash+1:]
	} else {
		// The scp-like `user@host:owner/name` is the ONLY schemeless form with a
		// host. Requiring the userinfo `@` before the `:` is what separates it from
		// a bare filesystem path (`/srv/x`, `../x`, `cache.local/acme/tool`) and
		// from a drive/path spec (`host:/abs/path`).
		at := strings.Index(s, "@")
		colon := strings.Index(s, ":")
		if at <= 0 || colon <= at {
			return "", false
		}
		authority, path = s[:colon], s[colon+1:]
		if strings.HasPrefix(path, "/") {
			return "", false // `user@host:/abs/path` is a local path spec
		}
	}

	// Reduce the authority to a bare host: drop userinfo and any port.
	host := authority
	if i := strings.LastIndex(host, "@"); i >= 0 {
		host = host[i+1:]
	}
	if i := strings.Index(host, ":"); i >= 0 {
		host = host[:i]
	}
	if host == "" {
		return "", false
	}

	// The path must be EXACTLY `owner/name`. A GitHub/GHE repository path never has
	// more (or fewer) segments, so a deeper path — a GitLab sub-group, a Bitbucket
	// `/scm/` prefix, a proxy prefix like `github.com/proxy/acme/tool` — is NOT an
	// `owner/name` identity: keeping only its trailing two segments would join the
	// viewer index under a repo the pane is not, attaching a wrong PR AND
	// suppressing the authoritative per-pair gh fallback (the same defect class as
	// the host-mismatch fixed in 260807-2ept, narrower trigger). Anything not
	// exactly two non-empty segments therefore fails open to the gh path.
	path = strings.TrimSuffix(strings.TrimRight(path, "/"), ".git")
	path = strings.TrimRight(path, "/")
	parts := strings.Split(path, "/")
	if len(parts) != 2 {
		return "", false // not an owner/name repository path
	}
	owner, name := parts[0], parts[1]
	if owner == "" || name == "" {
		return "", false
	}
	return host + "/" + owner + "/" + name, true
}

// parseDefaultBranch extracts the bare default-branch name from
// `git symbolic-ref refs/remotes/origin/HEAD` output. It strips the
// `refs/remotes/origin/` prefix and any surrounding whitespace (the trailing
// newline git emits). It reports ok=false for output that does not carry the
// expected prefix or that yields an empty name — treated by the caller as a
// lookup failure (fail-open).
func parseDefaultBranch(out []byte) (string, bool) {
	ref := strings.TrimSpace(string(out))
	if !strings.HasPrefix(ref, defaultBranchRefPrefix) {
		return "", false
	}
	name := strings.TrimSpace(strings.TrimPrefix(ref, defaultBranchRefPrefix))
	if name == "" {
		return "", false
	}
	return name, true
}

// branchEntry is a cached derivation for one (repo, branch) pair. observedAt is
// bumped on every Register so the refresher can age out pairs no window reports
// anymore; pr is the last-good result (nil == either not-yet-resolved OR a
// confirmed "no PR" — both serve nothing from Snapshot, which is the only
// distinction the join cares about).
//
// Because the branch query is `--state all`, a merged PR keeps resolving to a
// positive result on every pass — its done-square is durable STATELESSLY, so
// there is no grace clock to remember it across the merge boundary or across an
// rk restart (status-pyramid.md D2, revised).
type branchEntry struct {
	pr         *BranchPR // last-known PR
	observedAt time.Time // last Register time — drives age-out
	// negativeAt is the wall-clock time THIS process's gh path last confirmed
	// "no PR" for the pair (a successfully parsed empty `gh pr list` result).
	// Zero for not-yet-resolved, seeded, and positive entries — it is stamped
	// only at the gh-path true-negative write and zeroed by every other write
	// (gh positive, index hit, default-branch exclusion). While fresh (within
	// branchPRNegativeTTL) the pass skips the pair's gh fallback; the exclusion
	// and index join still run first and override immediately.
	negativeAt time.Time
	// checkedAt is the wall-clock time THIS process's gh fallback (r.exec) last
	// resolved a positive PR for the pair. While fresh (within
	// branchPRNegativeTTL) on a regular tick, outside-index CLOSED and OPEN
	// entries whose local HEAD still matches headRefOid skip r.exec.
	checkedAt time.Time
	// seeded marks an entry whose pr came from the DISK SEED rather than from this
	// process's own derivation — either seeded directly (SeedEntries) or resolved
	// from a seed-originated head-index. It is cleared the moment a pass writes a
	// freshly-derived result (index hit on a fresh index, gh result, or the
	// default-branch exclusion). Its only consumer is DiscardSeeded: when a
	// successful fetch reveals the gh account changed, still-marked entries are the
	// only state carrying the previous account's data (byURL, the viewer list, and
	// the index are all replaced wholesale by that fetch).
	seeded bool
}

// urlEntry is the last-good resolution for one recorded fab PR URL. observedAt
// drives the same liveness TTLs as branch entries; failedAt backs off failed gh
// lookups without discarding the last-good PR; checkedAt throttles outside-index
// CLOSED and OPEN gh pr view calls on regular ticks.
type urlEntry struct {
	pr         *BranchPR
	observedAt time.Time
	failedAt   time.Time
	checkedAt  time.Time
}

// originEntry is a per-repo cached origin-identity verdict. Like
// defaultBranchEntry it caches BOTH a successful resolution (repo set, ok=true)
// AND a lookup failure (repo "", ok=false → the caller fails open to the per-pair
// gh path), each with a taken-at timestamp, so a repo costs at most one
// `git remote get-url origin` per branchOriginTTL window.
type originEntry struct {
	repo string    // resolved `host/owner/name` (empty on a cached failure)
	ok   bool      // true when the lookup succeeded; false is a cached fail-open verdict
	at   time.Time // wall-clock time the verdict was taken
}

// defaultBranchEntry is a per-repo cached default-branch verdict. It caches BOTH
// a successful resolution (name set, ok=true) AND a lookup failure (name "",
// ok=false → the caller fails open), each with a taken-at timestamp, so a repo
// costs at most one `git symbolic-ref` per branchDefaultBranchTTL window — never
// one per pair per pass. Mirrors the availValid/availAt gh-availability cache.
type defaultBranchEntry struct {
	name string    // resolved default branch (empty on a cached failure)
	ok   bool      // true when the lookup succeeded; false is a cached fail-open verdict
	at   time.Time // wall-clock time the verdict was taken
}

// ancestryKey identifies an immutable ancestry question between two commits in
// one repository, so a definite verdict never needs a freshness TTL.
type ancestryKey struct {
	repoDir string
	oid     string
	head    string
}

// branchHeadResult memoizes one repo's HEAD lookup for a refresh pass. ok is
// false when HEAD could not be resolved, making ownership unknown.
type branchHeadResult struct {
	sha string
	ok  bool
}

// BranchRefresher resolves registered (repo, branch) pairs → their PR (any
// state, open > merged > closed by precedence) on a background tick and serves
// the result from an in-memory snapshot. The sessions
// enrichment REGISTERS pairs (cheap) and reads via Snapshot (no exec); the
// refresher goroutine owns all gh subprocesses, keeping the SSE hot path
// network-free.
type BranchRefresher struct {
	mu       sync.RWMutex
	entries  map[string]branchEntry
	interval time.Duration

	// refreshMu SERIALIZES whole refresh passes (the interval tick / registration
	// wake vs an on-demand RefreshNow), mirroring Collector.refreshMu. Without it a
	// tick pass blocked in `gh pr list` (up to ghTimeout) can return a stale
	// parsed-empty result and clear an entry that a concurrent wake/forced pass just
	// resolved positively — blanking a PR glyph until the next pass. It is DISTINCT
	// from mu: mu guards the maps for the hot-path Register/Snapshot readers and is
	// never held across a subprocess, while refreshMu is held for the whole pass
	// INCLUDING every subprocess. Blocking is acceptable because both callers are
	// background: the tick owns this type's goroutine, and RefreshNow is invoked
	// from the DETACHED goroutine behind POST /api/status/refresh, never inline in
	// a handler.
	refreshMu sync.Mutex

	// Cached gh-availability verdict (positive AND negative). Guarded by mu.
	// availAt is the wall-clock time the verdict was taken; a verdict older than
	// branchPRAvailabilityTTL is re-probed on the next pass (at most once/pass).
	availValid bool
	availAt    time.Time

	// Per-repo default-branch cache (keyed by repoDir), guarded by mu. Caches
	// both a resolved name and a fail-open failure verdict, each with a taken-at
	// timestamp; a verdict older than branchDefaultBranchTTL is re-probed. This
	// is what keeps a repo to one `git symbolic-ref` per TTL window regardless of
	// how many pairs it registers.
	defaultBranches map[string]defaultBranchEntry

	// Per-repo origin-identity cache (keyed by repoDir), guarded by mu. Same
	// shape and lifecycle as defaultBranches: both outcomes cached with a
	// taken-at timestamp, re-probed past branchOriginTTL, pruned when no live
	// pair observes the repo. Feeds the viewer-index join (see viewerIndex).
	origins map[string]originEntry

	// ancestry caches immutable ownership verdicts for fixed commit pairs.
	ancestry map[ancestryKey]bool

	// urlEntries caches recorded fab PR URLs and their last-good resolutions.
	urlEntries map[string]urlEntry

	// viewerIndex is the head-index seeded from the viewer-wide Collector's ONE
	// batched GraphQL call: (origin `host/owner/name`, headRefName) → candidate PRs
	// (see viewerIndexKey). It is replaced WHOLESALE by StoreViewerIndex on each
	// successful collector parse and consulted by every refresh pass before the
	// per-pair `gh pr list` fallback — which is what collapses N sequential gh
	// subprocesses per pass into one already-fetched batch. Guarded by mu.
	viewerIndex map[string][]BranchPR
	// viewerURLs joins recorded URLs to collector data before gh is consulted.
	viewerURLs map[string]BranchPR

	// viewerIndexSeeded reports whether the CURRENT viewerIndex came from the disk
	// seed (SeedViewerIndex) rather than from a live collector fetch
	// (StoreViewerIndex). A pair resolved from a seed-originated index is still the
	// previous process's data, so the entry it produces inherits the seed mark and
	// stays discardable on an account switch. Guarded by mu.
	viewerIndexSeeded bool

	// wake is the coalescing registration-wake channel (capacity 1, non-blocking
	// send). Register signals it when a pair is FIRST seen so the refresher's
	// first useful pass starts as soon as the SSE enrichment loop has reported
	// its pairs (~2.5s after start) instead of waiting out the first 30s tick.
	// A capacity-1 buffer plus the wakeDebounce settle window collapse a burst of
	// registrations into a single pass.
	wake chan struct{}

	// wakeDebounce is the settle window Start waits out after a wake before
	// refreshing (defaults to branchPRWakeDebounce; a field so tests can shrink
	// it, mirroring the now/exec per-instance seams).
	wakeDebounce time.Duration

	// exec runs the branch-list gh query; available reports gh installed+
	// authenticated; defaultExec resolves a repo's default branch via git
	// symbolic-ref; originExec resolves a repo's origin remote URL via git remote
	// get-url. All are fields so tests can stub them per instance (matching the
	// ghExec/available seams on Collector). They default to the package-var
	// seams.
	exec         func(ctx context.Context, repoDir, branch string) ([]byte, error)
	available    func(ctx context.Context) bool
	defaultExec  func(ctx context.Context, repoDir string) ([]byte, error)
	originExec   func(ctx context.Context, repoDir string) ([]byte, error)
	headExec     func(ctx context.Context, repoDir string) ([]byte, error)
	ancestorExec func(ctx context.Context, repoDir, oid, head string) ancestryVerdict
	viewExec     func(ctx context.Context, rawURL string) ([]byte, error)

	// onRefreshed, when non-nil, is called at the TAIL of a refresh pass that had
	// pairs to resolve — the disk-cache write seam (SeedCache.branchRefreshed).
	// Nil (every unwired/test refresher) is a no-op, so an unwired refresher
	// behaves exactly as before. It runs on the refresher goroutine, never on the
	// SSE hot path. Guarded by mu.
	onRefreshed func()

	// now is a clock seam for tests (defaults to time.Now).
	now func() time.Time
}

// SetRefreshHook installs the callback invoked at the tail of a refresh pass (the
// disk-cache write seam, wired by SeedCache.Attach). Passing nil clears it.
func (r *BranchRefresher) SetRefreshHook(fn func()) {
	r.mu.Lock()
	r.onRefreshed = fn
	r.mu.Unlock()
}

// SeedEntries pre-fills the refresher's derivation cache from the disk seed
// (prstatus_disk.go), before Start. Only POSITIVE entries are seeded — a seed
// exists to fill blanks, and a negative re-derives cheaply.
//
// Each seeded entry's observedAt is stamped at LOAD TIME, not preserved:
// observedAt is a LIVENESS field driving the branchPRObservedTTL age-out, not a
// freshness field. Preserving a pre-restart timestamp would let the first refresh
// pass delete every seeded entry before the SSE enrichment loop (~2.5s) had
// re-registered the live ones — exactly the blank window the seed exists to
// remove. Load-time stamping keeps each seeded entry serveable for one TTL window;
// entries for windows that no longer exist age out like any unobserved pair.
//
// A pair already present is never overwritten (the live derivation always wins),
// and seeding does NOT signal the wake channel: no pair is registered yet, so a
// woken pass would have nothing to resolve — Register fires the wake on first
// sight moments later.
func (r *BranchRefresher) SeedEntries(seed []SeedBranchPR) {
	if len(seed) == 0 {
		return
	}
	now := r.now()
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, s := range seed {
		if s.RepoDir == "" || s.Branch == "" || s.PR.URL == "" {
			continue
		}
		key := branchPRCacheKey(s.RepoDir, s.Branch)
		if _, present := r.entries[key]; present {
			continue // live state wins over a seed
		}
		pr := s.PR
		r.entries[key] = branchEntry{pr: &pr, observedAt: now, seeded: true}
	}
}

// SeedViewerIndex stores a head-index from the DISK SEED. It shares
// StoreViewerIndex's store/skip/key rules exactly, differing in two ways: the
// stored index is flagged seed-originated (so entries resolved from it inherit the
// mark — see refresh), and no wake is signalled (nothing is registered yet at seed
// time).
func (r *BranchRefresher) SeedViewerIndex(prs []ViewerPR) {
	r.storeViewerIndex(prs, true)
}

// PositiveEntries returns the currently-resolved POSITIVE derivations as the disk
// cache's persistence shape, with explicit repoDir/branch (never the internal
// NUL-joined key). Negative and unresolved entries are omitted. Hot-path safe in
// the same sense as Snapshot — a lock-guarded map read, no subprocess — though its
// only caller is the cache writer on a background goroutine.
func (r *BranchRefresher) PositiveEntries() []SeedBranchPR {
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make([]SeedBranchPR, 0, len(r.entries))
	for key, e := range r.entries {
		if e.pr == nil {
			continue
		}
		repoDir, branch := splitBranchPRKey(key)
		if repoDir == "" || branch == "" {
			continue
		}
		out = append(out, SeedBranchPR{RepoDir: repoDir, Branch: branch, PR: *e.pr})
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

// ObservedEntries returns the positive derivations a LIVE window currently
// registers: observedAt within branchPRObservedTTL and not seed-originated.
// PositiveEntries is the persistence snapshot — it retains unobserved entries
// for the presence hold and stamps seeds at load time, so an idle daemon would
// read previously cached PRs from it; ObservedEntries is the change detector's
// source set, where an idle daemon must yield nothing. A seeded entry whose
// window re-registers joins the set once a refresh resolves it under this
// process (which clears the seed mark).
func (r *BranchRefresher) ObservedEntries() []SeedBranchPR {
	r.mu.RLock()
	defer r.mu.RUnlock()
	now := r.now()
	out := make([]SeedBranchPR, 0, len(r.entries))
	for key, e := range r.entries {
		if e.pr == nil || e.seeded || now.Sub(e.observedAt) > branchPRObservedTTL {
			continue
		}
		repoDir, branch := splitBranchPRKey(key)
		if repoDir == "" || branch == "" {
			continue
		}
		out = append(out, SeedBranchPR{RepoDir: repoDir, Branch: branch, PR: *e.pr})
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

// ObservedURLEntries returns resolved URL derivations currently observed by a
// live fab-bound window, using the same liveness window as ObservedEntries.
func (r *BranchRefresher) ObservedURLEntries() []BranchPR {
	r.mu.RLock()
	defer r.mu.RUnlock()
	now := r.now()
	out := make([]BranchPR, 0, len(r.urlEntries))
	for _, e := range r.urlEntries {
		if e.pr == nil || e.pr.URL == "" || now.Sub(e.observedAt) > branchPRObservedTTL {
			continue
		}
		out = append(out, *e.pr)
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

// DiscardSeeded clears the PR of every entry still marked seed-originated. It is
// the account-switch invalidation step: called once, from the tail of the first
// successful fetch that reports a DIFFERENT gh viewer login than the loaded cache
// was written under (SeedCache.collectorRefreshed). That fetch has already
// replaced byURL, the viewer list, and the head-index wholesale, so still-seeded
// branch entries are the only place the previous account's data can survive.
//
// The entry itself is kept (cleared to a negative), not deleted: the pair is still
// observed by a live window, so deleting it would drop its registration and
// observedAt and force a spurious first-sight wake. A cleared entry simply serves
// nothing until the next pass resolves it under the new account.
func (r *BranchRefresher) DiscardSeeded() {
	r.mu.Lock()
	defer r.mu.Unlock()
	for key, e := range r.entries {
		if !e.seeded {
			continue
		}
		e.pr = nil
		e.seeded = false
		r.entries[key] = e
	}
}

// NewBranchRefresher creates a branch→PR refresher that re-resolves every
// registered pair on the given interval. Call Start to begin the background
// goroutine.
func NewBranchRefresher(interval time.Duration) *BranchRefresher {
	return &BranchRefresher{
		entries:         make(map[string]branchEntry),
		defaultBranches: make(map[string]defaultBranchEntry),
		origins:         make(map[string]originEntry),
		ancestry:        make(map[ancestryKey]bool),
		urlEntries:      make(map[string]urlEntry),
		interval:        interval,
		wake:            make(chan struct{}, 1),
		wakeDebounce:    branchPRWakeDebounce,
		exec:            branchPRExec,
		available:       branchPRAvailable,
		defaultExec:     branchDefaultExec,
		originExec:      branchOriginExec,
		headExec:        branchHeadExec,
		ancestorExec:    branchAncestorExec,
		viewExec:        branchPRViewExec,
		now:             time.Now,
	}
}

// DefaultBranchRefresher is the process-wide refresher instance. router.go
// Start()s it next to the viewer-wide collector; internal/sessions registers
// observed pairs and joins from its snapshot via the package-level Register /
// SnapshotBranchPR helpers. A single shared instance keeps FetchSessions'
// signature unchanged (no per-call refresher plumbing) while the resolution work
// still lives entirely off the hot path.
var DefaultBranchRefresher = NewBranchRefresher(branchPRRefreshInterval)

// branchPRCacheKey builds the (repoDir, branch) cache key. A NUL separator
// avoids any collision between a repo path and a branch name.
func branchPRCacheKey(repoDir, branch string) string {
	return repoDir + "\x00" + branch
}

// Register records that a (repoDir, branch) pair is currently observed by a live
// window. It is a cheap lock-guarded set touch plus (on a FIRST-SIGHT pair) one
// non-blocking channel send — NO subprocess, NO network, never blocking — so it
// is safe on the SSE hot path. The background refresher resolves registered
// pairs; unobserved pairs age out (branchPRObservedTTL). Empty inputs are
// ignored.
//
// The wake fires ONLY when the key was not already present. Every SSE
// enrichment pass (2.5s) re-registers every observed pair, so waking on any
// registration would degenerate the refresher into a 2.5s gh poll; first-sight
// only keeps the 30s steady-state cadence intact while still starting the first
// useful pass as soon as the pairs exist. A pair the disk seed pre-filled
// (SeedEntries, before Start) is therefore NOT first-sight and fires no wake —
// deliberately: Start's immediate pass already covers every seeded pair, and the
// seeded entry is already serving in the meantime.
func (r *BranchRefresher) Register(repoDir, branch string) {
	if repoDir == "" || branch == "" {
		return
	}
	key := branchPRCacheKey(repoDir, branch)
	now := r.now()
	r.mu.Lock()
	e, seen := r.entries[key] // zero value on first sight (pr=nil, observedAt=0)
	e.observedAt = now
	r.entries[key] = e
	r.mu.Unlock()
	if !seen {
		r.signalWake()
	}
}

// signalWake performs the coalescing non-blocking send on the wake channel: a
// wake already pending absorbs this one (capacity 1), and a full channel drops
// the send rather than blocking the caller — the standard coalescing-wake shape
// (mirroring api/sse.go's per-server wake seam). Safe from any goroutine,
// including the SSE hot path.
func (r *BranchRefresher) signalWake() {
	if r.wake == nil {
		return
	}
	select {
	case r.wake <- struct{}{}:
	default:
	}
}

// Snapshot returns the last-good derived PR for a (repoDir, branch) pair from the
// in-memory cache. It NEVER runs a subprocess — this is the hot-path join. It
// returns (pr, true) only when the refresher has resolved the pair to a PR;
// (nil, false) for an unregistered pair, an as-yet-unresolved pair, or a resolved
// negative ("no PR") entry.
func (r *BranchRefresher) Snapshot(repoDir, branch string) (*BranchPR, bool) {
	if repoDir == "" || branch == "" {
		return nil, false
	}
	key := branchPRCacheKey(repoDir, branch)
	r.mu.RLock()
	e, ok := r.entries[key]
	r.mu.RUnlock()
	if !ok || e.pr == nil {
		return nil, false
	}
	// Return a copy so callers can't mutate the cached value.
	pr := *e.pr
	return &pr, true
}

// RegisterURL records a fab PR URL observed by a live window. It only touches
// the in-memory entry and wakes first sight, so the SSE hot path spawns no work.
func (r *BranchRefresher) RegisterURL(rawURL string) {
	if rawURL == "" {
		return
	}
	now := r.now()
	r.mu.Lock()
	e, seen := r.urlEntries[rawURL]
	e.observedAt = now
	r.urlEntries[rawURL] = e
	r.mu.Unlock()
	if !seen {
		r.signalWake()
	}
}

// SnapshotURL returns a copy of a recorded URL's last-good resolution without
// running a subprocess. An unresolved or expired entry reports false.
func (r *BranchRefresher) SnapshotURL(rawURL string) (*BranchPR, bool) {
	if rawURL == "" {
		return nil, false
	}
	r.mu.RLock()
	e, ok := r.urlEntries[rawURL]
	r.mu.RUnlock()
	if !ok || e.pr == nil {
		return nil, false
	}
	pr := *e.pr
	return &pr, true
}

// viewerIndexKey builds the viewer head-index key from a HOST-QUALIFIED head
// repository identity (`host/owner/name` — the shape parseOriginRepo returns, and
// what StoreViewerIndex composes from a node's URL host + nameWithOwner) and a
// head ref name.
//
// The host is part of the key because `owner/name` is not unique across forges: a
// gitlab.com or GHE pane must MISS a same-named github.com PR rather than attach
// it (and thereby suppress the authoritative gh fallback). The identity half is
// LOWERCASED — hostnames are case-insensitive, GitHub repository identities are
// case-insensitive, and nameWithOwner returns the canonical case while a local
// `origin` URL may be typed differently, so folding case prevents a spurious miss.
// Branch names are NOT folded (git refs are case-sensitive). The NUL separator
// avoids any identity/ref collision.
func viewerIndexKey(hostRepo, headRef string) string {
	return strings.ToLower(hostRepo) + "\x00" + headRef
}

// StoreViewerIndex replaces the viewer head-index WHOLESALE from one batched
// viewer-wide fetch (wired to Collector.SetViewerPRSink in router.go). Candidates
// are grouped by (head repo, head ref) so a refresh pass can join a
// (repoDir, branch) pair against PRs the process ALREADY fetched, instead of
// spawning one `gh pr list` per pair.
//
// Nodes with no URL (malformed/partial JSON — a URL-less PR can never key the
// live-status join), no URL HOST (the host is half the index identity — see
// viewerIndexKey), no head ref, or no head repository (a deleted fork) carry no
// joinable identity and are skipped. Wholesale replacement mirrors the
// collector's byURL rebuild: a PR that aged out of the batch simply stops being
// an index candidate, so there is no eviction logic. The live index is in-memory
// only; a fresh process may PRE-FILL it from the droppable startup seed
// (SeedViewerIndex — Constitution §II's $XDG_STATE_HOME/hexokit/ carve-out), which this
// method then replaces on the first successful fetch.
//
// A NON-EMPTY store signals the coalescing wake channel, so a seed that lands
// AFTER the first registrations still triggers one debounced index-served pass.
// This is what makes startup ordering safe WITHOUT relying on wiring order: the
// collector's first batched fetch completes at an unpredictable time relative to
// the first SSE registrations (and on the restart path the registrations win the
// race), so both orderings must converge on an index-served pass. An EMPTY store
// (no gh PRs, or every node unjoinable) signals nothing — there is no index to
// serve a pass from, so a wake would only burn a `gh pr list` per pair.
func (r *BranchRefresher) StoreViewerIndex(prs []ViewerPR) {
	r.storeViewerIndex(prs, false)
}

// storeViewerIndex is the shared implementation behind StoreViewerIndex (fresh
// collector batch) and SeedViewerIndex (disk seed). `seeded` records where the
// stored index came from — a pair resolved from a seed-originated index inherits
// the mark — and a seeded store never signals the wake (see SeedViewerIndex).
func (r *BranchRefresher) storeViewerIndex(prs []ViewerPR, seeded bool) {
	next := make(map[string][]BranchPR, len(prs))
	nextURLs := make(map[string]BranchPR, len(prs))
	for _, p := range prs {
		if p.URL == "" {
			continue
		}
		candidate := BranchPR{
			Number:     p.Number,
			URL:        p.URL,
			State:      p.State,
			UpdatedAt:  p.UpdatedAt,
			HeadRefOid: p.HeadOid,
		}
		nextURLs[p.URL] = candidate
		if p.HeadRef == "" || p.HeadRepo == "" {
			continue
		}
		host, ok := prURLHost(p.URL)
		if !ok {
			continue // no host authority → no joinable identity (see viewerIndexKey)
		}
		key := viewerIndexKey(host+"/"+p.HeadRepo, p.HeadRef)
		next[key] = append(next[key], candidate)
	}
	r.mu.Lock()
	r.viewerIndex = next
	r.viewerURLs = nextURLs
	r.viewerIndexSeeded = seeded
	r.mu.Unlock()
	if !seeded && len(nextURLs) > 0 {
		r.signalWake()
	}
}

// prURLHost extracts the bare host authority from a PR's canonical URL. The
// batched viewer query carries no `--hostname`, so the PR URL is the ONLY host
// authority available for a node — and the host is half the index identity
// (viewerIndexKey), since an `owner/name` alone would let a gitlab.com or GHE
// pane join a github.com PR. A URL that does not parse, or that carries no host,
// yields ok=false and its node is skipped.
func prURLHost(rawURL string) (string, bool) {
	u, err := url.Parse(rawURL)
	if err != nil {
		return "", false
	}
	host := u.Hostname() // drops any :port
	if host == "" {
		return "", false
	}
	return host, true
}

// RefreshNow triggers an on-demand re-resolve of every registered
// (repo, branch) pair (used by the POST /api/status/refresh endpoint). It
// delegates to the same private refresh the background tick runs, mirroring
// Collector.RefreshNow. Best-effort: errors are swallowed per pair
// (stale-while-revalidate) — a transient gh failure keeps the last-good entry
// rather than downgrading it, exactly as the tick-driven path behaves.
func (r *BranchRefresher) RefreshNow(ctx context.Context) {
	r.refresh(ctx)
}

// RefreshURLs re-resolves branch pairs whose last-good PR URL changed and URL
// entries registered under either their recorded or resolved canonical URL. It
// is the change detector's targeted path and uses the tick's resolver order and
// refreshMu single-flight. Full-tick age-out and cache pruning are skipped; an
// empty set is a no-op.
func (r *BranchRefresher) RefreshURLs(ctx context.Context, urls []string) {
	if len(urls) == 0 {
		return
	}
	set := make(map[string]bool, len(urls))
	for _, u := range urls {
		if u != "" {
			set[u] = true
		}
	}
	if len(set) == 0 {
		return
	}
	r.refreshWhere(ctx, set)
}

// Start begins the background refresh goroutine. It runs one refresh
// immediately (so the snapshot warms before the first tick) then ticks on the
// interval, exiting when ctx is cancelled — the same lifecycle as
// metrics.Collector / prstatus.Collector.
//
// The loop additionally selects on the registration wake channel. On an UNSEEDED
// start the immediate first refresh is a no-op (no pair is registered yet —
// registration only happens once the SSE enrichment loop observes panes), so
// without the wake the first USEFUL pass would wait out a whole interval; the
// wake makes it event-driven instead (~2.5s after start). When the disk seed ran
// first (SeedEntries, before Start — see AttachSeedCache's call site in
// api/router.go) the immediate pass already has the seeded pairs to re-resolve,
// and those pairs never fire a wake: they are present in the map before their
// first Register, so Register sees them as already-seen. The wake still covers
// every pair the seed did not carry. Steady-state cadence is unchanged: the
// ticker keeps running and the wake is purely additive, firing only for
// first-sight pairs.
func (r *BranchRefresher) Start(ctx context.Context) {
	go func() {
		r.refresh(ctx)
		ticker := time.NewTicker(r.interval)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				r.refresh(ctx)
			case <-r.wake:
				if !r.settle(ctx) {
					return // ctx cancelled mid-settle
				}
				r.refresh(ctx)
			}
		}
	}()
}

// settle waits out the wakeDebounce window after a wake, DRAINING any further
// wakes so a burst of registrations from one SSE enrichment pass yields exactly
// one refresh pass. It reports whether the window elapsed (true) or ctx was
// cancelled (false — the caller must exit without refreshing). The window is
// fixed: a drained wake does not restart it, so a steady trickle of new pairs
// can never postpone the pass. A wake arriving AFTER the window (including
// during the refresh itself) stays buffered and triggers one more pass — the
// same at-least-once guarantee the SSE hub's wake seam gives.
func (r *BranchRefresher) settle(ctx context.Context) bool {
	timer := time.NewTimer(r.wakeDebounce)
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			return false
		case <-r.wake:
			// Absorbed into this pass; keep waiting out the same window.
		case <-timer.C:
			return true
		}
	}
}

// refresh runs the full tick pass over every currently-registered pair.
func (r *BranchRefresher) refresh(ctx context.Context) {
	r.refreshWhere(ctx, nil)
}

// refreshWhere is the shared pass implementation. A nil onlyURLs runs the full
// tick over live branch pairs and URL entries, with age-out and cache pruning;
// a non-nil set runs only matching entries and skips that full-tick work.
//
// Each branch pair resolves by default-branch exclusion, viewer index, then gh.
// MERGED/CLOSED candidates require ancestry ownership before precedence picking;
// uncertain ownership keeps last-good, an all-filtered index is a miss, and an
// all-filtered gh result is an authoritative negative. Transient gh failures
// likewise keep last-good. URL entries then resolve viewer-first, falling back
// to gh pr view, with failures and parse errors keeping last-good.
//
// Gh availability is probed lazily at most once per pass, outside r.mu, and only
// when a fallback needs it. The entire pass is SINGLE-FLIGHTED by refreshMu.
func (r *BranchRefresher) refreshWhere(ctx context.Context, onlyURLs map[string]bool) {
	r.refreshMu.Lock()
	defer r.refreshMu.Unlock()

	now := r.now()

	// Age out unobserved pairs and collect the live keys to resolve (full tick
	// only — a targeted pass touches none of this). Done under
	// the lock; the (cheap) resolution loop below runs the gh calls WITHOUT the
	// lock held so Register/Snapshot never block on a hung gh. The set of live
	// repoDirs is collected here too, so stale per-repo default-branch entries
	// (repos no window observes anymore) can be pruned symmetrically with the
	// per-pair age-out — keeping defaultBranches bounded (Constitution §II).
	r.mu.Lock()
	type pending struct {
		key             string
		repoDir, branch string
		pr              *BranchPR
		checkedAt       time.Time
		seeded          bool
		// freshNegative carries the entry's gh-confirmed-negative freshness,
		// captured under the same lock that built the todo list, so the gh
		// fallback below can skip the pair without re-taking r.mu per pair.
		freshNegative bool
	}
	var todo []pending
	var urlTodo []string
	liveRepos := make(map[string]struct{})
	for key, e := range r.entries {
		if onlyURLs != nil {
			// Targeted pass: only positive entries currently pointing at a
			// changed URL. A positive entry never carries a fresh negative
			// (the gh-negative clock zeroes on every positive write).
			if e.pr == nil || !onlyURLs[e.pr.URL] {
				continue
			}
			repoDir, branch := splitBranchPRKey(key)
			todo = append(todo, pending{key: key, repoDir: repoDir, branch: branch, pr: e.pr, checkedAt: e.checkedAt, seeded: e.seeded})
			continue
		}
		age := now.Sub(e.observedAt)
		if age > branchPRRetainTTL {
			delete(r.entries, key)
			continue
		}
		if age > branchPRObservedTTL {
			// Retained: Snapshot keeps serving the last-good PR (the presence
			// hold), but the pair costs no resolution work and does not keep its
			// repo's per-repo verdicts alive. A re-registration bumps observedAt
			// back under the threshold and the next pass re-resolves it.
			continue
		}
		repoDir, branch := splitBranchPRKey(key)
		liveRepos[repoDir] = struct{}{}
		todo = append(todo, pending{
			key: key, repoDir: repoDir, branch: branch,
			pr:        e.pr,
			checkedAt: e.checkedAt,
			seeded:    e.seeded,
			freshNegative: !e.negativeAt.IsZero() && now.Sub(e.negativeAt) < branchPRNegativeTTL,
		})
	}
	for rawURL, e := range r.urlEntries {
		if onlyURLs != nil {
			if !onlyURLs[rawURL] && (e.pr == nil || !onlyURLs[e.pr.URL]) {
				continue
			}
			urlTodo = append(urlTodo, rawURL)
			continue
		}
		age := now.Sub(e.observedAt)
		if age > branchPRRetainTTL {
			delete(r.urlEntries, rawURL)
			continue
		}
		if age <= branchPRObservedTTL {
			urlTodo = append(urlTodo, rawURL)
		}
	}
	// Prune per-repo default-branch verdicts for repos no live pair observes
	// anymore. Best-effort, timestamp-guarded: a repo whose newest verdict is
	// still within branchDefaultBranchTTL is kept (it may be re-observed within
	// the window and re-used), so this never fights an in-flight re-probe.
	// Full-tick only: a targeted pass reasons about URLs, not liveness.
	if onlyURLs == nil {
		for repoDir, e := range r.defaultBranches {
			if _, live := liveRepos[repoDir]; live {
				continue
			}
			if now.Sub(e.at) > branchDefaultBranchTTL {
				delete(r.defaultBranches, repoDir)
			}
		}
		// Prune per-repo origin-identity verdicts the same way, on the same guard —
		// the two caches share a lifecycle (Constitution §II: bounded in-memory maps).
		for repoDir, e := range r.origins {
			if _, live := liveRepos[repoDir]; live {
				continue
			}
			if now.Sub(e.at) > branchOriginTTL {
				delete(r.origins, repoDir)
			}
		}
		for key := range r.ancestry {
			if _, live := liveRepos[key.repoDir]; !live {
				delete(r.ancestry, key)
			}
		}
	}
	r.mu.Unlock()

	if len(todo) == 0 && len(urlTodo) == 0 {
		return
	}

	// At most ONE availability check per pass, resolved LAZILY — only when a pair
	// actually reaches the gh fallback below — and memoized for the rest of the
	// pass (the cross-pass branchPRAvailabilityTTL cache inside checkAvailable still
	// applies on top).
	//
	// Laziness is load-bearing for cold start: `gh auth status` is a subprocess that
	// can burn up to ghTimeout (10s) when the network hangs, and the two resolvers
	// ahead of the fallback — the default-branch exclusion and the viewer head-index
	// join — need no gh at all. A pass in which every pair resolves that way must
	// therefore issue NO gh subprocess whatsoever, or the wake-driven first pass
	// would stall behind a probe whose answer it never uses.
	//
	// NOTE: this is NOT an early return. The exclusion needs only local
	// `git symbolic-ref`, so it MUST run even when gh is unavailable — otherwise a
	// stale positive (the #480 fork-PR case) would never be cleared while gh is
	// down, defeating the whole point of the exclusion. Only the gh execution path
	// (r.exec) is gated on availability. The closure is confined to this pass, which
	// runs on one goroutine, so the memo needs no lock.
	ghProbed, ghOK := false, false
	ghAvailableNow := func() bool {
		if !ghProbed {
			ghOK = r.checkAvailable(ctx, now)
			ghProbed = true
		}
		return ghOK
	}
	headMemo := make(map[string]branchHeadResult)

	for _, p := range todo {
		// Default-branch exclusion: a pane parked on the repo's DEFAULT branch
		// never "has its own PR" — every `gh pr list --head <default>` match is
		// degenerate (a fork PR sharing the name, or an old PR whose head was the
		// default branch). Resolve the repo's default branch locally (cached
		// per-repo; runs `git symbolic-ref` at most once per TTL window) and, when
		// the pair's branch equals it, resolve the entry to an AUTHORITATIVE
		// NEGATIVE without any gh call. Authoritative (not skip/transient) is what
		// CLEARS a stale positive — e.g. a fork-PR match cached before the ref
		// resolved — within one pass. On lookup FAILURE the (name,ok) verdict is
		// ok=false → fall through to the normal gh path (fail-open): a missing
		// local ref must not silently disable the feature repo-wide.
		if defName, ok := r.defaultBranch(ctx, now, p.repoDir); ok && p.branch == defName {
			r.mu.Lock()
			if e, present := r.entries[p.key]; present { // may have aged out concurrently
				e.pr = nil
				e.seeded = false // freshly derived (an authoritative negative), no longer a seed
				// A different negative kind: re-derived from the local cache each
				// pass, never via gh — it carries no gh-confirmation clock.
				e.negativeAt = time.Time{}
				e.checkedAt = time.Time{}
				r.entries[p.key] = e
			}
			r.mu.Unlock()
			continue
		}

		// Viewer head-index join: the pair's PR may already have been fetched by
		// the viewer-wide collector's ONE batched GraphQL call (most observed pairs
		// are the user's own PRs). On a hit this resolves the pair with NO
		// subprocess at all — the mechanism that turns an N-sequential-`gh pr list`
		// pass into a join, and that makes the wake-driven first pass resolve
		// immediately instead of over minutes.
		//
		// A MISS is never authoritative: the batch covers only viewer-authored PRs
		// inside the top-prFetchLimit recently-updated window, so it cannot
		// distinguish "no PR" from "not covered". Misses therefore fall THROUGH to
		// the gh path, which alone may write a negative.
		pr, seeded, hit, ownershipUnknown := r.viewerIndexPR(ctx, now, p.repoDir, p.branch, headMemo)
		if ownershipUnknown {
			continue
		}
		if hit {
			r.mu.Lock()
			if e, present := r.entries[p.key]; present { // may have aged out concurrently
				e.pr = pr
				// A hit against a SEED-originated index is still the previous
				// process's data, so the entry inherits the mark and stays
				// discardable on an account switch; a hit against a freshly-fetched
				// index clears it. The mark travels WITH the candidate (captured in
				// the same critical section that read it) rather than being re-read
				// here, so a concurrent index replacement can never leave account A's
				// data written unmarked.
				e.seeded = seeded
				// An index hit is a positive resolution — it overrides (and
				// clears) any standing gh-confirmed negative immediately.
				e.negativeAt = time.Time{}
				e.checkedAt = time.Time{}
				r.entries[p.key] = e
			}
			r.mu.Unlock()
			continue
		}

		// Outside the viewer index on a regular tick: a MERGED entry whose local
		// HEAD still equals headRefOid is terminal and never re-queries gh until
		// HEAD moves; a CLOSED or OPEN entry checked within branchPRNegativeTTL
		// skips r.exec while HEAD is unchanged (Detector's RefreshURLs passes
		// non-nil onlyURLs and bypasses both). Checked before ghAvailableNow so
		// throttled passes spawn zero gh subprocesses.
		if onlyURLs == nil && !p.seeded && p.pr != nil && p.pr.HeadRefOid != "" {
			if strings.EqualFold(p.pr.State, "MERGED") {
				if head := r.repoHead(ctx, p.repoDir, headMemo); head.ok && head.sha == p.pr.HeadRefOid {
					continue
				}
			} else if !p.checkedAt.IsZero() && now.Sub(p.checkedAt) < branchPRNegativeTTL {
				if head := r.repoHead(ctx, p.repoDir, headMemo); head.ok && head.sha == p.pr.HeadRefOid {
					continue
				}
			}
		}

		// gh path: only reachable for a non-default branch the index did not cover.
		// A fresh gh-confirmed negative suppresses the fallback entirely — checked
		// BEFORE the availability probe so a pass whose every pair is fresh-negative
		// issues no gh subprocess at all (the same laziness rule the probe itself
		// follows). The exclusion and index join above already ran, so a PR newly
		// visible to either has already overridden the negative.
		if p.freshNegative {
			continue
		}
		// This is also the FIRST point at which gh availability matters, so it is
		// where the probe is resolved (once per pass, memoized). Skip the pair when
		// gh is unavailable (keeping last-good, stale-while-revalidate) — the
		// exclusion above already ran regardless of gh.
		if !ghAvailableNow() {
			continue
		}

		out, err := r.exec(ctx, p.repoDir, p.branch)
		if err != nil {
			// Transient exec/network error: keep last-good (stale-while-
			// revalidate). Do NOT downgrade a good entry to a negative.
			continue
		}
		candidates, parseErr := parseBranchPRs(out)
		if parseErr != nil {
			// Partial/malformed gh output (broken JSON): treat like a transient
			// error and keep last-good rather than clearing a previously-good PR
			// mapping. Only a successfully parsed result updates the entry.
			continue
		}
		candidates, ownershipUnknown = r.ownedCandidates(ctx, p.repoDir, candidates, headMemo)
		if ownershipUnknown {
			continue
		}
		pr = pickBranchCandidate(candidates)
		r.mu.Lock()
		if e, ok := r.entries[p.key]; ok { // may have aged out concurrently
			// A successfully parsed result is authoritative: a picked PR (open/
			// merged/closed) is the positive entry; a genuine empty/no-PR result
			// clears to a true negative. No grace retention — `--state all` keeps
			// a merged PR resolving positive, so the done-square is stateless.
			e.pr = pr
			e.seeded = false // derived by THIS process, no longer a seed
			if pr == nil {
				// gh confirmed "no PR" — start (or restart) the negative TTL
				// clock so subsequent passes skip this pair's fallback until
				// branchPRNegativeTTL elapses.
				e.negativeAt = now
				e.checkedAt = time.Time{}
			} else {
				e.negativeAt = time.Time{}
				e.checkedAt = now
			}
			r.entries[p.key] = e
		}
		r.mu.Unlock()
	}

	for _, rawURL := range urlTodo {
		r.refreshURL(ctx, rawURL, onlyURLs != nil, ghAvailableNow)
	}

	// Mirror the new last-good derivations to the disk cache. Nil for every
	// unwired refresher. The document this assembles carries the COLLECTOR's state
	// too, whose fetchedAt is re-stamped by every successful 90s pass — the dedup
	// key zeroes that freshness stamp (Store.dedupKey), so a quiet 30s pass writes
	// nothing here rather than inheriting the collector's churn.
	r.mu.RLock()
	saved := r.onRefreshed
	r.mu.RUnlock()
	if saved != nil {
		saved()
	}
}

// refreshURL resolves one recorded URL from viewer data or gh pr view. It keeps
// the recorded key while storing the canonical PR URL, treats MERGED as terminal,
// throttles outside-index CLOSED and OPEN gh lookups for branchPRNegativeTTL on
// regular ticks (bypassed when targeted is true), and suppresses failing gh
// lookups for branchPRNegativeTTL.
func (r *BranchRefresher) refreshURL(ctx context.Context, rawURL string, targeted bool, ghAvailableNow func() bool) {
	r.mu.RLock()
	entry, present := r.urlEntries[rawURL]
	lookupURL := rawURL
	if entry.pr != nil && entry.pr.URL != "" {
		lookupURL = entry.pr.URL
	}
	viewerPR, covered := r.viewerURLs[lookupURL]
	r.mu.RUnlock()
	if !present || (entry.pr != nil && strings.EqualFold(entry.pr.State, "MERGED")) {
		return
	}

	pr := viewerPR
	var checkedAt time.Time
	if !covered {
		now := r.now()
		if !targeted && entry.pr != nil && !entry.checkedAt.IsZero() && now.Sub(entry.checkedAt) < branchPRNegativeTTL {
			return
		}
		if !entry.failedAt.IsZero() && now.Sub(entry.failedAt) < branchPRNegativeTTL {
			return
		}
		if !ghAvailableNow() {
			return
		}
		out, err := r.viewExec(ctx, rawURL)
		if err != nil || json.Unmarshal(out, &pr) != nil || pr.URL == "" {
			r.mu.Lock()
			if current, ok := r.urlEntries[rawURL]; ok {
				current.failedAt = now
				r.urlEntries[rawURL] = current
			}
			r.mu.Unlock()
			return
		}
		checkedAt = now
	}

	r.mu.Lock()
	if current, ok := r.urlEntries[rawURL]; ok {
		current.pr = &pr
		current.failedAt = time.Time{}
		current.checkedAt = checkedAt
		r.urlEntries[rawURL] = current
	}
	r.mu.Unlock()
}

// checkAvailable returns the cached gh-availability verdict, re-probing only when
// the cached verdict is older than branchPRAvailabilityTTL. Caches the negative
// result too, so an installed-but-unauthenticated gh probes at most once per TTL,
// never once per registered pair.
func (r *BranchRefresher) checkAvailable(ctx context.Context, now time.Time) bool {
	r.mu.RLock()
	valid := r.availValid
	at := r.availAt
	r.mu.RUnlock()
	if !at.IsZero() && now.Sub(at) < branchPRAvailabilityTTL {
		return valid
	}
	ok := r.available == nil || r.available(ctx)
	r.mu.Lock()
	r.availValid = ok
	r.availAt = now
	r.mu.Unlock()
	return ok
}

// defaultBranch returns the repo's default branch, resolving it via the git
// symbolic-ref seam and caching the verdict per-repo for branchDefaultBranchTTL.
// The bool reports whether the lookup SUCCEEDED — ok=false is a fail-open signal
// (the caller then resolves the pair normally via gh). BOTH outcomes are cached
// (a failure just as much as a success) so a missing local ref does not trigger
// a per-pass `git symbolic-ref` retry storm. It NEVER runs a subprocess when a
// fresh verdict stands. Runs on the refresher goroutine only (off the hot path).
func (r *BranchRefresher) defaultBranch(ctx context.Context, now time.Time, repoDir string) (string, bool) {
	r.mu.RLock()
	e, cached := r.defaultBranches[repoDir]
	r.mu.RUnlock()
	if cached && !e.at.IsZero() && now.Sub(e.at) < branchDefaultBranchTTL {
		return e.name, e.ok
	}

	name, ok := "", false
	if r.defaultExec != nil {
		if out, err := r.defaultExec(ctx, repoDir); err == nil {
			name, ok = parseDefaultBranch(out)
		}
	}

	r.mu.Lock()
	r.defaultBranches[repoDir] = defaultBranchEntry{name: name, ok: ok, at: now}
	r.mu.Unlock()
	return name, ok
}

// repoHead returns the repository's local HEAD SHA, memoized once per repo per
// refresh pass.
func (r *BranchRefresher) repoHead(ctx context.Context, repoDir string, headMemo map[string]branchHeadResult) branchHeadResult {
	head, memoized := headMemo[repoDir]
	if !memoized {
		if r.headExec != nil {
			if out, err := r.headExec(ctx, repoDir); err == nil {
				head.sha = strings.TrimSpace(string(out))
				head.ok = head.sha != ""
			}
		}
		headMemo[repoDir] = head
	}
	return head
}

// ownedCandidates filters terminal PRs by commit ancestry before ranking. Any
// URL-bearing OPEN candidate short-circuits all git work. HEAD is memoized per
// repo per pass, definite verdicts are cached, and unknown results tell the
// caller to keep last-good rather than write a positive or negative.
func (r *BranchRefresher) ownedCandidates(ctx context.Context, repoDir string, candidates []BranchPR, headMemo map[string]branchHeadResult) ([]BranchPR, bool) {
	for _, candidate := range candidates {
		if candidate.URL != "" && strings.EqualFold(candidate.State, "OPEN") {
			return candidates, false
		}
	}

	owned := make([]BranchPR, 0, len(candidates))
	unknown := false
	for _, candidate := range candidates {
		if candidate.URL == "" {
			continue
		}
		state := strings.ToUpper(candidate.State)
		if state != "MERGED" && state != "CLOSED" {
			owned = append(owned, candidate)
			continue
		}
		if candidate.HeadRefOid == "" {
			continue
		}

		head := r.repoHead(ctx, repoDir, headMemo)
		if !head.ok {
			unknown = true
			continue
		}

		key := ancestryKey{repoDir: repoDir, oid: candidate.HeadRefOid, head: head.sha}
		r.mu.RLock()
		cached, present := r.ancestry[key]
		r.mu.RUnlock()
		if present {
			if cached {
				owned = append(owned, candidate)
			}
			continue
		}
		verdict := r.ancestorExec(ctx, repoDir, candidate.HeadRefOid, head.sha)
		if verdict == ancestryUnknown {
			unknown = true
			continue
		}
		r.mu.Lock()
		r.ancestry[key] = verdict == ancestryOwned
		r.mu.Unlock()
		if verdict == ancestryOwned {
			owned = append(owned, candidate)
		}
	}
	return owned, unknown
}

// viewerIndexPR resolves a (repoDir, branch) pair against the stored viewer
// head-index, reporting hit=false for every "not covered" case — no index seeded
// yet, origin identity unresolvable, or no candidate under the pair's
// HOST-QUALIFIED key (so a same-`owner/name` repo on a different forge is a MISS,
// not a wrong-host hit) — all of which fall through to the per-pair gh path. It
// NEVER writes a negative entry: the batch cannot prove a branch has no PR.
//
// A hit is ranked with pickBranchCandidate — the SAME precedence helper the gh
// path's pickBranchPR uses — so indexed and gh-derived results agree on the
// winner (open > merged > closed, most-recently-updated within a class).
// Runs on the refresher goroutine only (it may resolve origin identity, a
// subprocess), never on the hot path.
//
// The returned `seeded` flag is the PROVENANCE of the candidate, read in the SAME
// critical section that read the candidate itself. Re-reading r.viewerIndexSeeded
// at the caller's write point would be a TOCTOU: a collector pass replacing the
// index (StoreViewerIndex clears the flag) and running the account-switch
// DiscardSeeded can land in between, and the entry would then be written with
// account A's data but NOT marked seed-originated — invisible to any later
// discard, and persisted under account B's login.
func (r *BranchRefresher) viewerIndexPR(ctx context.Context, now time.Time, repoDir, branch string, headMemo map[string]branchHeadResult) (pr *BranchPR, seeded, hit, unknown bool) {
	r.mu.RLock()
	indexSize := len(r.viewerIndex)
	r.mu.RUnlock()
	if indexSize == 0 {
		// No seed yet (collector unwired, or its first fetch has not landed).
		// Short-circuit BEFORE resolving origin identity so an unwired collector
		// costs zero `git remote get-url` subprocesses.
		return nil, false, false, false
	}

	repo, ok := r.originRepo(ctx, now, repoDir)
	if !ok {
		return nil, false, false, false // identity unresolvable → fail open to the gh path
	}

	r.mu.RLock()
	candidates := r.viewerIndex[viewerIndexKey(repo, branch)]
	seeded = r.viewerIndexSeeded
	r.mu.RUnlock()
	candidates, unknown = r.ownedCandidates(ctx, repoDir, candidates, headMemo)
	if unknown {
		return nil, false, false, true
	}
	pr = pickBranchCandidate(candidates)
	if pr == nil {
		return nil, false, false, false
	}
	return pr, seeded, true, false
}

// originRepo returns the repo's HOST-QUALIFIED `host/owner/name` origin identity,
// resolving it via the git-remote seam and caching the verdict per-repo for
// branchOriginTTL (see parseOriginRepo for why the host is part of it). The
// bool reports whether the lookup SUCCEEDED — ok=false is a fail-open signal (the
// caller then resolves the pair via gh). BOTH outcomes are cached (a failure just
// as much as a success) so a pathless/remoteless repo does not trigger a per-pass
// retry storm. It NEVER runs a subprocess when a fresh verdict stands. Runs on
// the refresher goroutine only, with the subprocess OUTSIDE the mu critical
// section — exactly like defaultBranch, so a hung git never blocks
// Register/Snapshot.
func (r *BranchRefresher) originRepo(ctx context.Context, now time.Time, repoDir string) (string, bool) {
	r.mu.RLock()
	e, cached := r.origins[repoDir]
	r.mu.RUnlock()
	if cached && !e.at.IsZero() && now.Sub(e.at) < branchOriginTTL {
		return e.repo, e.ok
	}

	repo, ok := "", false
	if r.originExec != nil {
		if out, err := r.originExec(ctx, repoDir); err == nil {
			repo, ok = parseOriginRepo(out)
		}
	}

	r.mu.Lock()
	r.origins[repoDir] = originEntry{repo: repo, ok: ok, at: now}
	r.mu.Unlock()
	return repo, ok
}

// splitBranchPRKey inverts branchPRCacheKey.
func splitBranchPRKey(key string) (repoDir, branch string) {
	for i := 0; i < len(key); i++ {
		if key[i] == '\x00' {
			return key[:i], key[i+1:]
		}
	}
	return key, ""
}

// Register / SnapshotBranchPR are the package-level façade over
// DefaultBranchRefresher used by internal/sessions so it need not hold a
// refresher reference.

// Register records an observed (repoDir, branch) pair on the default refresher.
func Register(repoDir, branch string) {
	DefaultBranchRefresher.Register(repoDir, branch)
}

// SnapshotBranchPR joins the last-good derived PR for a (repoDir, branch) pair
// from the default refresher's in-memory snapshot — no subprocess (hot-path safe).
func SnapshotBranchPR(repoDir, branch string) (*BranchPR, bool) {
	return DefaultBranchRefresher.Snapshot(repoDir, branch)
}

// RegisterURL records a fab PR URL on the process-wide refresher without doing
// subprocess or network work on the caller's hot path.
func RegisterURL(rawURL string) {
	DefaultBranchRefresher.RegisterURL(rawURL)
}

// SnapshotURLPR joins a recorded URL's last-good resolution from the process-
// wide in-memory snapshot without running a subprocess.
func SnapshotURLPR(rawURL string) (*BranchPR, bool) {
	return DefaultBranchRefresher.SnapshotURL(rawURL)
}

// MapBranchState collapses a branch-derived PR's raw GitHub state enum
// (OPEN|MERGED|CLOSED, case-insensitive) to the frontend display value
// open|merged|closed. Unlike the viewer-wide collector's mapState (which
// defaults unknown/empty to "open"), an unrecognized or empty state maps to ""
// here: a branch fallback with no confident state MUST NOT default to "open",
// or a stateless dead PR would wrongly own the status dot. Used by the sessions
// enrichment to seed WindowInfo.PrState as a fallback when the URL-keyed
// collector join misses (e.g. a closed PR outside the viewer's top-$limit
// window) — without it, prOwnsDot sees prNumber set + prState "" and wrongly
// paints a solid done-square for a dead PR.
func MapBranchState(state string) string {
	switch strings.ToUpper(state) {
	case "OPEN":
		return "open"
	case "MERGED":
		return "merged"
	case "CLOSED":
		return "closed"
	default:
		return ""
	}
}

// branchStateRank maps a GitHub PR state to its precedence rank — LOWER wins.
// Open outranks merged outranks closed (status-pyramid.md D2, revised): an open
// PR always owns the branch (the branch-reuse edge — a reopened branch's live PR
// must beat an older merged one), else the most recent merged PR, else the most
// recent closed PR (still derived for the register/tip; the frontend prOwnsDot
// excludes closed from dot ownership). Comparison is case-insensitive — `gh pr
// list --json state` emits GitHub's uppercase enum (OPEN|MERGED|CLOSED), the same
// values the viewer-wide collector's mapState handles. An unknown/empty state
// sorts last (rank 3) so a future enum value never silently outranks a real one.
func branchStateRank(state string) int {
	switch strings.ToUpper(state) {
	case "OPEN":
		return 0
	case "MERGED":
		return 1
	case "CLOSED":
		return 2
	default:
		return 3
	}
}

// parseBranchPRs decodes a gh pr list result for ownership filtering and
// precedence ranking. Parse failures leave last-good untouched.
func parseBranchPRs(out []byte) ([]BranchPR, error) {
	var prs []BranchPR
	if err := json.Unmarshal(out, &prs); err != nil {
		return nil, err
	}
	return prs, nil
}

// pickBranchCandidate is the precedence ranker shared by BOTH derivation paths —
// the `gh pr list` fallback (via parseBranchPRs) and the viewer head-index join
// (via viewerIndexPR) — so an indexed candidate set and a gh result set can never
// disagree on the winner. Precedence: open > merged > closed (branchStateRank),
// ties WITHIN a class broken by most-recently-updated. URL-less candidates are
// skipped (they could never key the live-status join). Returns nil when the slice
// is empty or every candidate was skipped, and always returns a COPY so callers
// cannot mutate the backing array.
func pickBranchCandidate(prs []BranchPR) *BranchPR {
	best := -1
	for i := range prs {
		if prs[i].URL == "" {
			continue
		}
		if best < 0 {
			best = i
			continue
		}
		rank, bestRank := branchStateRank(prs[i].State), branchStateRank(prs[best].State)
		switch {
		case rank < bestRank:
			// A higher-precedence state class wins outright.
			best = i
		case rank == bestRank && prs[i].UpdatedAt.After(prs[best].UpdatedAt):
			// Within the same class, most-recently-updated wins.
			best = i
		}
	}
	if best < 0 {
		return nil
	}
	chosen := prs[best]
	return &chosen
}
