package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"hexokit/internal/snapshot"

	"github.com/spf13/cobra"
)

// withTestSnapshotStore points the command layer at a temp-dir store and a
// pinned clock for the test's duration.
func withTestSnapshotStore(t *testing.T, now time.Time) *snapshot.Store {
	t.Helper()
	store := snapshot.NewStore(t.TempDir())
	origStore, origNow := newSnapshotStore, snapshotNow
	newSnapshotStore = func() (*snapshot.Store, error) { return store, nil }
	snapshotNow = func() time.Time { return now }
	t.Cleanup(func() {
		newSnapshotStore, snapshotNow = origStore, origNow
	})
	return store
}

// newTestSnapshotTree builds a fresh snapshot subtree and returns its children.
// The constructor binds flag vars per instance, so tests drive flags through
// cobra's flag set — there is no shared package flag state to reset.
func newTestSnapshotTree(t *testing.T) (list, offers, show, restore *cobra.Command) {
	t.Helper()
	parent := newSnapshotCmd(false)
	for _, sub := range parent.Commands() {
		switch sub.Name() {
		case "list":
			list = sub
		case "offers":
			offers = sub
		case "show":
			show = sub
		case "restore":
			restore = sub
		}
	}
	if list == nil || offers == nil || show == nil || restore == nil {
		t.Fatal("snapshot subtree must carry list, offers, show, restore")
	}
	return list, offers, show, restore
}

func cliSnap(server string, takenAt time.Time) *snapshot.Snapshot {
	return &snapshot.Snapshot{
		Server:  server,
		TakenAt: takenAt,
		Sessions: []snapshot.Session{{
			Name:      "alpha",
			CreatedAt: takenAt.Add(-time.Hour).Unix(),
			Windows: []snapshot.Window{{
				Index: 1, ID: "@1", Name: "serve", Active: true,
				Panes: []snapshot.Pane{{ID: "%0", Index: 0, Cwd: "/proj", Command: "claude"}},
			}},
		}},
	}
}

func TestSnapshotListRendersLiveAndDied(t *testing.T) {
	now := time.Date(2026, 8, 5, 12, 0, 0, 0, time.UTC)
	store := withTestSnapshotStore(t, now)

	if _, err := store.Write(cliSnap("kit", now.Add(-2*time.Minute))); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Write(cliSnap("fabKit1", now.Add(-3*time.Hour))); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Tombstone("fabKit1", now.Add(-time.Hour), true); err != nil {
		t.Fatal(err)
	}

	list, _, _, _ := newTestSnapshotTree(t)
	var buf bytes.Buffer
	list.SetOut(&buf)
	if err := list.RunE(list, nil); err != nil {
		t.Fatal(err)
	}
	out := buf.String()

	if !strings.Contains(out, "2 snapshot(s):") {
		t.Errorf("header missing: %q", out)
	}
	if !strings.Contains(out, "kit") || !strings.Contains(out, "live") {
		t.Errorf("live row missing: %q", out)
	}
	if !strings.Contains(out, "died 1h ago (audited)") {
		t.Errorf("died/audited state missing: %q", out)
	}
	if !strings.Contains(out, "2m") { // live snapshot age
		t.Errorf("age column missing: %q", out)
	}

	// Server filter narrows to one row.
	buf.Reset()
	if err := list.RunE(list, []string{"fabKit1"}); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(buf.String(), "live") || !strings.Contains(buf.String(), "fabKit1") {
		t.Errorf("filtered list wrong: %q", buf.String())
	}

	// Invalid server name is a usage error before any store read.
	if err := list.RunE(list, []string{"bad/name"}); err == nil {
		t.Error("invalid server name must error")
	}
}

func TestSnapshotListCapsWithTruncationNotice(t *testing.T) {
	now := time.Date(2026, 8, 5, 12, 0, 0, 0, time.UTC)
	store := withTestSnapshotStore(t, now)
	for i := 0; i < snapshotListCap+4; i++ {
		if _, err := store.Write(cliSnap(fmt.Sprintf("srv%02d", i), now.Add(-time.Duration(i)*time.Minute))); err != nil {
			t.Fatal(err)
		}
	}

	list, _, _, _ := newTestSnapshotTree(t)
	var buf bytes.Buffer
	list.SetOut(&buf)
	if err := list.RunE(list, nil); err != nil {
		t.Fatal(err)
	}
	out := buf.String()
	if !strings.Contains(out, fmt.Sprintf("%d snapshot(s):", snapshotListCap+4)) {
		t.Errorf("header must carry the exact count: %q", out)
	}
	wantNotice := fmt.Sprintf("… and %d more; pass --all to list all", 4)
	if !strings.Contains(out, wantNotice) {
		t.Errorf("missing truncation notice %q in %q", wantNotice, out)
	}

	// --all lifts the cap.
	buf.Reset()
	if err := list.Flags().Set("all", "true"); err != nil {
		t.Fatal(err)
	}
	if err := list.RunE(list, nil); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(buf.String(), "pass --all") {
		t.Errorf("--all must not truncate: %q", buf.String())
	}
}

// snapshotListEnvelope parses the `list --json` document in tests.
type snapshotListEnvelope struct {
	OK     bool                  `json:"ok"`
	Result []snapshotListJSONRow `json:"result"`
}

// TestSnapshotListJSONEmitsEveryRow pins the --json contract on a 14-entry
// store (13 live + 1 audited tombstone): every row is carried (the 10-row
// display cap does not apply, and --all is inert), died_at is null exactly on
// live rows, and the order stays newest-first.
func TestSnapshotListJSONEmitsEveryRow(t *testing.T) {
	now := time.Date(2026, 8, 5, 12, 0, 0, 0, time.UTC)
	store := withTestSnapshotStore(t, now)
	for i := 0; i < 13; i++ {
		if _, err := store.Write(cliSnap(fmt.Sprintf("srv%02d", i), now.Add(-time.Duration(i)*time.Minute))); err != nil {
			t.Fatal(err)
		}
	}
	diedAt := now.Add(-time.Hour)
	if _, err := store.Write(cliSnap("dead", diedAt.Add(-time.Minute))); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Tombstone("dead", diedAt, true); err != nil {
		t.Fatal(err)
	}

	list, _, _, _ := newTestSnapshotTree(t)
	var buf bytes.Buffer
	list.SetOut(&buf)
	if err := list.Flags().Set("json", "true"); err != nil {
		t.Fatal(err)
	}
	run := func() snapshotListEnvelope {
		t.Helper()
		buf.Reset()
		if err := list.RunE(list, nil); err != nil {
			t.Fatal(err)
		}
		var doc snapshotListEnvelope
		if err := json.Unmarshal(buf.Bytes(), &doc); err != nil {
			t.Fatalf("stdout is not the envelope: %v\n%s", err, buf.String())
		}
		return doc
	}

	doc := run()
	if !doc.OK {
		t.Errorf("ok = false on a successful list: %s", buf.String())
	}
	if len(doc.Result) != 14 {
		t.Fatalf("result rows = %d, want 14 (the display cap must not apply)", len(doc.Result))
	}
	if got, want := doc.Result[0].TakenAt, now.UTC().Format(time.RFC3339); got != want {
		t.Errorf("first row taken_at = %q, want the newest %q (newest-first)", got, want)
	}
	var died *snapshotListJSONRow
	for i := range doc.Result {
		row := &doc.Result[i]
		if row.Server == "dead" {
			died = row
			continue
		}
		if row.DiedAt != nil {
			t.Errorf("live row %q carries died_at %q, want null", row.Server, *row.DiedAt)
		}
		if row.AuditedKill {
			t.Errorf("live row %q carries audited_kill true", row.Server)
		}
	}
	if died == nil {
		t.Fatal("the tombstone row is missing")
	}
	if died.DiedAt == nil || *died.DiedAt != diedAt.UTC().Format(time.RFC3339) {
		t.Errorf("tombstone died_at = %v, want %q", died.DiedAt, diedAt.UTC().Format(time.RFC3339))
	}
	if !died.AuditedKill {
		t.Error("the tombstone row must carry audited_kill true")
	}

	// --all is accepted but inert under --json.
	if err := list.Flags().Set("all", "true"); err != nil {
		t.Fatal(err)
	}
	doc = run()
	if len(doc.Result) != 14 {
		t.Errorf("--all under --json: result rows = %d, want 14", len(doc.Result))
	}
	if strings.Contains(buf.String(), "pass --all") {
		t.Errorf("--json must never print the truncation notice: %q", buf.String())
	}
}

// TestSnapshotListJSONEmptyStoreIsEmptyArray pins "result": [] (never null)
// for an empty store.
func TestSnapshotListJSONEmptyStoreIsEmptyArray(t *testing.T) {
	now := time.Date(2026, 8, 5, 12, 0, 0, 0, time.UTC)
	withTestSnapshotStore(t, now)

	list, _, _, _ := newTestSnapshotTree(t)
	var buf bytes.Buffer
	list.SetOut(&buf)
	if err := list.Flags().Set("json", "true"); err != nil {
		t.Fatal(err)
	}
	if err := list.RunE(list, nil); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(buf.String(), `"result": []`) {
		t.Errorf("empty store must emit \"result\": [], got: %q", buf.String())
	}
	var doc snapshotListEnvelope
	if err := json.Unmarshal(buf.Bytes(), &doc); err != nil {
		t.Fatalf("stdout is not the envelope: %v\n%s", err, buf.String())
	}
	if !doc.OK || doc.Result == nil || len(doc.Result) != 0 {
		t.Errorf("parsed envelope = %+v, want ok:true with an empty non-null result", doc)
	}
}

func TestSnapshotShowPrintsLayoutTree(t *testing.T) {
	now := time.Date(2026, 8, 5, 12, 0, 0, 0, time.UTC)
	store := withTestSnapshotStore(t, now)
	if _, err := store.Write(cliSnap("kit", now.Add(-time.Minute))); err != nil {
		t.Fatal(err)
	}

	_, _, show, _ := newTestSnapshotTree(t)
	var buf bytes.Buffer
	show.SetOut(&buf)
	if err := show.RunE(show, []string{"kit"}); err != nil {
		t.Fatal(err)
	}
	out := buf.String()
	for _, want := range []string{
		`Snapshot of server "kit"`,
		"session alpha",
		"window 1: serve  (active)",
		"pane 0: /proj  [claude]",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("show output missing %q:\n%s", want, out)
		}
	}

	// Unknown server errors.
	if err := show.RunE(show, []string{"ghost"}); err == nil {
		t.Error("show of unknown server must error")
	}

	// Negative --at is a usage error.
	if err := show.Flags().Set("at", "-5"); err != nil {
		t.Fatal(err)
	}
	if err := show.RunE(show, []string{"kit"}); err == nil {
		t.Error("negative --at must error")
	}
}

func TestSnapshotRestoreRendersReport(t *testing.T) {
	now := time.Date(2026, 8, 5, 12, 0, 0, 0, time.UTC)
	store := withTestSnapshotStore(t, now)
	if _, err := store.Write(cliSnap("kit", now.Add(-time.Minute))); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Tombstone("kit", now, false); err != nil {
		t.Fatal(err)
	}

	var gotServer string
	var gotSnap *snapshot.Snapshot
	var gotOpts snapshot.RestoreOptions
	origRestore := snapshotRestoreFn
	snapshotRestoreFn = func(ctx context.Context, server string, snap *snapshot.Snapshot, opts snapshot.RestoreOptions) (*snapshot.Report, error) {
		gotServer = server
		gotSnap = snap
		gotOpts = opts
		return &snapshot.Report{
			Server: snap.Server,
			Sessions: []snapshot.RestoredSession{{
				Name: "alpha",
				Windows: []snapshot.RestoredWindow{{
					Index: 1, Name: "serve", Panes: 1,
					FormerCommands: []string{"claude"},
					Notes:          []string{"cwd /gone missing on disk — pane at server default dir"},
				}},
			}},
			Skipped: []string{`session "alpha" window 3 (agent): index in use`},
		}, nil
	}
	t.Cleanup(func() { snapshotRestoreFn = origRestore })

	_, _, _, restore := newTestSnapshotTree(t)
	var buf bytes.Buffer
	restore.SetOut(&buf)
	if err := restore.RunE(restore, []string{"kit"}); err != nil {
		t.Fatal(err)
	}
	if gotOpts.ResumeAgents {
		t.Fatal("default restore must have ResumeAgents=false")
	}
	if gotSnap == nil || gotSnap.Server != "kit" || gotSnap.DiedAt == nil {
		t.Fatalf("restore engine received wrong snapshot: %+v", gotSnap)
	}
	if gotServer != "kit" {
		t.Fatalf("restore engine received server %q, want the validated CLI argument", gotServer)
	}
	out := buf.String()
	for _, want := range []string{
		`Restored server "kit"`,
		"window 1: serve — 1 pane(s)  was running: claude",
		"note: cwd /gone missing",
		"Skipped:",
		"nothing was relaunched",
		"tmux -L kit attach",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("report missing %q:\n%s", want, out)
		}
	}

	// Invalid server name is rejected before store/engine.
	if err := restore.RunE(restore, []string{"../evil"}); err == nil {
		t.Error("invalid server name must error")
	}
}

// TestSnapshotAliasRunsWithDeprecationPointer pins the deprecation-alias
// contract on the EXECUTED-child path: `rk snapshot list` still lists (against
// the temp store seam) AND prints the cobra deprecation pointer. Cobra fires
// Deprecated only on the executed command — never the parent's — which is why
// the alias children carry the same string (see newSnapshotCmd).
func TestSnapshotAliasRunsWithDeprecationPointer(t *testing.T) {
	now := time.Date(2026, 8, 5, 12, 0, 0, 0, time.UTC)
	store := withTestSnapshotStore(t, now)

	stdout, stderr, err := runRootArgs(t, "snapshot", "list")
	if err != nil {
		t.Fatalf("xk snapshot list alias run error: %v", err)
	}
	if !strings.Contains(stdout, "No snapshots found.") {
		t.Errorf("alias must list identically, got stdout: %q", stdout)
	}
	if got := stdout + stderr; !strings.Contains(got, `Command "list" is deprecated, use `+"`xk mux snapshot`") {
		t.Errorf("the executed child must print the deprecation pointer, got stdout: %q stderr: %q", stdout, stderr)
	}
	if !newSnapshotAliasCmd().Hidden {
		t.Error("the snapshot alias must be hidden from help and the help-dump")
	}

	// The notice also fires on `show` — a successful executed-child path that
	// resolves a snapshot. (Cobra prints the deprecation at the top of
	// execute(), before Args validation, so the pointer appears on failing
	// invocations too; OutOrStderr resolves to the root's SetOut buffer in
	// tests — stderr in production.)
	if _, err := store.Write(cliSnap("kit", now.Add(-time.Minute))); err != nil {
		t.Fatal(err)
	}
	stdout, stderr, err = runRootArgs(t, "snapshot", "show", "kit")
	if err != nil {
		t.Fatalf("xk snapshot show kit alias run error: %v", err)
	}
	if !strings.Contains(stdout, `Snapshot of server "kit"`) {
		t.Errorf("alias show must render identically, got stdout: %q", stdout)
	}
	if got := stdout + stderr; !strings.Contains(got, `Command "show" is deprecated, use `+"`xk mux snapshot`") {
		t.Errorf("the executed show child must print the deprecation pointer, got stdout: %q stderr: %q", stdout, stderr)
	}

	// A child that fails arg validation still classifies usage (exit 2) via the
	// pre-wrapped validator.
	_, _, err = runRootArgs(t, "snapshot", "show")
	if err == nil {
		t.Fatal("xk snapshot show with no arg: expected a usage error, got nil")
	}
	if got := exitCode(err); got != exitUsage {
		t.Errorf("exit code = %d, want %d (usage)", got, exitUsage)
	}
}

// TestMuxSnapshotNoDeprecation pins the other half of the contract: the
// canonical family form `rk mux snapshot list` runs warning-free.
func TestMuxSnapshotNoDeprecation(t *testing.T) {
	now := time.Date(2026, 8, 5, 12, 0, 0, 0, time.UTC)
	withTestSnapshotStore(t, now)

	stdout, stderr, err := runRootArgs(t, "mux", "snapshot", "list")
	if err != nil {
		t.Fatalf("xk mux snapshot list run error: %v", err)
	}
	if !strings.Contains(stdout, "No snapshots found.") {
		t.Errorf("family member must list identically, got stdout: %q", stdout)
	}
	if got := stdout + stderr; strings.Contains(got, "deprecated") {
		t.Errorf("the family form must not print a deprecation warning, got stdout: %q stderr: %q", stdout, stderr)
	}
}

// TestMuxSnapshotRejectsExplicitServerFlag pins the -L guard on the snapshot
// children: an explicitly-set inherited --server is a usage error (exit 2)
// before any store read.
func TestMuxSnapshotRejectsExplicitServerFlag(t *testing.T) {
	for _, args := range [][]string{
		{"mux", "-L", "zzz-nope", "snapshot", "list"},
		{"mux", "-L", "zzz-nope", "snapshot", "list", "--json"},
		{"mux", "-L", "zzz-nope", "snapshot", "offers"},
		{"mux", "-L", "zzz-nope", "snapshot", "offers", "--json"},
		{"mux", "-L", "zzz-nope", "snapshot", "show", "kit"},
		{"mux", "-L", "zzz-nope", "snapshot", "restore", "kit"},
	} {
		_, _, err := runRootArgs(t, args...)
		if err == nil {
			t.Errorf("rk %v: expected a usage error, got nil", args)
			continue
		}
		if got := exitCode(err); got != exitUsage {
			t.Errorf("rk %v: exit code = %d, want %d (usage)", args, got, exitUsage)
		}
		if !strings.Contains(err.Error(), "--server") {
			t.Errorf("rk %v: error must name --server, got: %v", args, err)
		}
	}
}

func TestFormatSnapshotAge(t *testing.T) {
	now := time.Date(2026, 8, 5, 12, 0, 0, 0, time.UTC)
	origNow := snapshotNow
	snapshotNow = func() time.Time { return now }
	t.Cleanup(func() { snapshotNow = origNow })

	cases := map[string]string{
		now.Add(-30 * time.Second).Format(time.RFC3339Nano): "30s",
		now.Add(-5 * time.Minute).Format(time.RFC3339Nano):  "5m",
		now.Add(-26 * time.Hour).Format(time.RFC3339Nano):   "1d",
	}
	for in, want := range cases {
		ts, _ := time.Parse(time.RFC3339Nano, in)
		if got := formatSnapshotAge(ts); got != want {
			t.Errorf("formatSnapshotAge(%s) = %q, want %q", in, got, want)
		}
	}
	if got := formatSnapshotAge(time.Time{}); got != "-" {
		t.Errorf("zero time = %q, want -", got)
	}
}

func TestSnapshotOffersAndRestoreResumeAll(t *testing.T) {
	now := time.Date(2026, 12, 14, 12, 0, 0, 0, time.UTC)
	store := withTestSnapshotStore(t, now)

	origListServers := snapshotListServersFn
	snapshotListServersFn = func(context.Context) ([]string, error) { return []string{"live"}, nil }
	t.Cleanup(func() { snapshotListServersFn = origListServers })

	t.Run("empty cohort offers --json and restore --all exit cleanly", func(t *testing.T) {
		_, offersCmd, _, restoreCmd := newTestSnapshotTree(t)
		var buf bytes.Buffer
		offersCmd.SetOut(&buf)
		if err := offersCmd.Flags().Set("json", "true"); err != nil {
			t.Fatal(err)
		}
		if err := offersCmd.RunE(offersCmd, nil); err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(buf.String(), `"result": []`) {
			t.Errorf("empty offers --json = %q, want empty array", buf.String())
		}

		buf.Reset()
		restoreCmd.SetOut(&buf)
		if err := restoreCmd.Flags().Set("all", "true"); err != nil {
			t.Fatal(err)
		}
		if err := restoreCmd.RunE(restoreCmd, nil); err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(buf.String(), "No pre-shutdown workspaces") {
			t.Errorf("empty restore --all = %q", buf.String())
		}
	})

	// Seed cohort with kit (1 agent pane) and work (0 agents).
	kitSnap := &snapshot.Snapshot{
		Server: "kit", TakenAt: now.Add(-10 * time.Minute),
		Sessions: []snapshot.Session{{
			Name: "main", CreatedAt: now.Add(-time.Hour).Unix(),
			Windows: []snapshot.Window{{
				Index: 1, ID: "@1", Name: "agent",
				Panes: []snapshot.Pane{{ID: "%0", Index: 0, Cwd: "/proj", Command: "claude", AgentSession: "claude:abc123"}},
			}},
		}},
	}
	if _, err := store.Write(kitSnap); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Write(cliSnap("work", now.Add(-5*time.Minute))); err != nil {
		t.Fatal(err)
	}
	if err := store.WriteShutdownCohort(&snapshot.ShutdownCohort{
		BootID:     "boot-1",
		ShutdownAt: now.Add(-2 * time.Minute),
		Servers:    []string{"kit", "work"},
	}); err != nil {
		t.Fatal(err)
	}

	// `show` renders captured AgentSession alongside [command].
	_, _, showCmd, _ := newTestSnapshotTree(t)
	var showBuf bytes.Buffer
	showCmd.SetOut(&showBuf)
	if err := showCmd.RunE(showCmd, []string{"kit"}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(showBuf.String(), "[claude · claude:abc123]") {
		t.Errorf("show output missing agentSession:\n%s", showBuf.String())
	}

	// `offers` lists both cohort members in human and JSON modes.
	_, offersCmd, _, _ := newTestSnapshotTree(t)
	var offersBuf bytes.Buffer
	offersCmd.SetOut(&offersBuf)
	if err := offersCmd.RunE(offersCmd, nil); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(offersBuf.String(), "2 restorable workspace(s):") || !strings.Contains(offersBuf.String(), "kit") || !strings.Contains(offersBuf.String(), "work") {
		t.Errorf("offers human output = %q", offersBuf.String())
	}

	// `restore --all` + `<server>` or `--at` is exit 2 usage error.
	for _, badArgs := range [][]string{
		{"mux", "snapshot", "restore", "--all", "kit"},
		{"mux", "snapshot", "restore", "--all", "--at", "123"},
	} {
		_, _, err := runRootArgs(t, badArgs...)
		if err == nil || exitCode(err) != exitUsage {
			t.Errorf("rk %v: err=%v code=%d, want exit %d", badArgs, err, exitCode(err), exitUsage)
		}
	}

	// `restore --all --resume --json` invokes restore with ResumeAgents:true
	// for every cohort server and clears .last-shutdown.json.
	var seenServers []string
	origRestore := snapshotRestoreFn
	snapshotRestoreFn = func(ctx context.Context, server string, snap *snapshot.Snapshot, opts snapshot.RestoreOptions) (*snapshot.Report, error) {
		if !opts.ResumeAgents {
			t.Errorf("server %s: ResumeAgents = false, want true", server)
		}
		seenServers = append(seenServers, server)
		var resumed []string
		if server == "kit" {
			resumed = []string{"claude:abc123"}
		}
		return &snapshot.Report{
			Server: server,
			Sessions: []snapshot.RestoredSession{{
				Name:    snap.Sessions[0].Name,
				Windows: []snapshot.RestoredWindow{{Index: 1, Name: "w", Panes: 1, ResumedAgents: resumed}},
			}},
		}, nil
	}
	t.Cleanup(func() { snapshotRestoreFn = origRestore })

	_, _, _, restoreCmd := newTestSnapshotTree(t)
	var restoreBuf bytes.Buffer
	restoreCmd.SetOut(&restoreBuf)
	_ = restoreCmd.Flags().Set("all", "true")
	_ = restoreCmd.Flags().Set("resume", "true")
	_ = restoreCmd.Flags().Set("json", "true")
	if err := restoreCmd.RunE(restoreCmd, nil); err != nil {
		t.Fatal(err)
	}
	if len(seenServers) != 2 {
		t.Fatalf("restored servers = %v, want 2", seenServers)
	}
	var env struct {
		OK     bool                        `json:"ok"`
		Result []snapshotRestoreJSONReport `json:"result"`
	}
	if err := json.Unmarshal(restoreBuf.Bytes(), &env); err != nil {
		t.Fatalf("decode restore --json: %v\n%s", err, restoreBuf.String())
	}
	if !env.OK || len(env.Result) != 2 {
		t.Fatalf("restore --json envelope = %+v", env)
	}
	if c, err := store.LoadShutdownCohort(); err != nil || c != nil {
		t.Errorf("shutdown cohort after restore --all = %+v, %v, want nil", c, err)
	}
}
