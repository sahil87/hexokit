package daemon

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"hexokit/internal/gigfacts"
	"hexokit/internal/tmux"
)

func waitForCondition(t *testing.T, timeout time.Duration, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("timed out after %v waiting for condition", timeout)
}

func TestChatStatsWorkerTransitionTPSDedupAndPreservation(t *testing.T) {
	const uuid = "6f0d9e2a-1c3b-4f7e-9a2d-8b5c4e1f0a37"
	const ref = "claude:" + uuid
	t0 := time.Date(2026, 12, 12, 5, 7, 40, 0, time.UTC)

	var (
		mu       sync.Mutex
		now      = t0.Add(4 * time.Second)
		options  = map[string]string{}
		queries  int
		stamps   int
		stampedS []string
	)

	model := "claude-opus-4-6"
	effort := "high"
	capTokens := 200000
	outTokens := 400

	w := NewChatStatsWorker(context.Background(), ChatStatsConfig{
		ChatStatsFn: func(_ context.Context, gotRef string) (gigfacts.ChatStatsResult, error) {
			mu.Lock()
			queries++
			mu.Unlock()
			return gigfacts.ChatStatsResult{
				Chat:           gotRef,
				CLI:            "claude",
				ID:             uuid,
				Model:          &model,
				Effort:         &effort,
				UsedTokens:     86000,
				CapacityTokens: &capTokens,
				OutputTokens:   &outTokens,
				TPS:            nil,
				ObservedAt:     "2026-12-12T05:07:44Z",
			}, nil
		},
		SetPaneOptionFn: func(_ context.Context, _, _, opt, val string) error {
			mu.Lock()
			options[opt] = val
			mu.Unlock()
			return nil
		},
		UnsetPaneOptionFn: func(_ context.Context, _, _, opt string) error {
			mu.Lock()
			delete(options, opt)
			mu.Unlock()
			return nil
		},
		NowFn: func() time.Time {
			mu.Lock()
			defer mu.Unlock()
			return now
		},
		OnStamped: func(server string) {
			mu.Lock()
			stamps++
			stampedS = append(stampedS, server)
			mu.Unlock()
		},
	})
	defer w.Close()

	stepStart := fmt.Sprintf("%d:4242", t0.UnixMilli())
	options[tmux.PaneStepStartOption] = stepStart

	// 1. Active turn_start observation does not query gig.
	w.ObserveWindows("srv", []*tmux.WindowInfo{{
		WindowID: "@1",
		Panes: []tmux.PaneInfo{{
			PaneID:          "%7",
			AgentPID:        4242,
			AgentState:      tmux.AgentStateActive,
			AgentStateEpoch: t0.Unix(),
			AgentProvider:   "claude",
			AgentSessionRef: uuid,
			StepStartRaw:    stepStart,
		}},
	}})
	time.Sleep(20 * time.Millisecond)
	mu.Lock()
	if queries != 0 {
		t.Fatalf("active turn_start queried gig %d times, want 0", queries)
	}
	mu.Unlock()

	// 2. Transition to idle queries gig once, computes step TPS (400 / 4.0s = 100),
	// stamps @rk_pane_context_usage, unsets @rk_pane_step_start, and wakes SSE.
	idleWin := []*tmux.WindowInfo{{
		WindowID: "@1",
		Panes: []tmux.PaneInfo{{
			PaneID:          "%7",
			AgentPID:        4242,
			AgentState:      tmux.AgentStateIdle,
			AgentStateEpoch: t0.Unix() + 4,
			AgentProvider:   "claude",
			AgentSessionRef: uuid,
			StepStartRaw:    stepStart,
		}},
	}}
	w.ObserveWindows("srv", idleWin)
	waitForCondition(t, 2*time.Second, func() bool {
		mu.Lock()
		defer mu.Unlock()
		return stamps == 1
	})

	mu.Lock()
	gotUsage := options[tmux.PaneContextUsageOption]
	gotStep := options[tmux.PaneStepStartOption]
	gotQueries := queries
	gotSrv := stampedS[0]
	mu.Unlock()

	if gotQueries != 1 {
		t.Errorf("queries = %d, want 1", gotQueries)
	}
	if gotSrv != "srv" {
		t.Errorf("OnStamped server = %q, want %q", gotSrv, "srv")
	}
	if gotStep != "" {
		t.Errorf("@rk_pane_step_start = %q, want unset", gotStep)
	}
	if !strings.HasPrefix(gotUsage, "86000|200000|100|") || !strings.HasSuffix(gotUsage, "|"+ref+"|claude-opus-4-6|400|high") {
		t.Errorf("@rk_pane_context_usage = %q, want 86000|200000|100|...|%s|claude-opus-4-6|400|high", gotUsage, ref)
	}

	// 3. Steady-state polls (both with stale pre-unset stepStart and with cleared
	// stepStart) trigger 0 additional gig queries.
	for i := 0; i < 3; i++ {
		w.ObserveWindows("srv", idleWin)
		w.ObserveWindows("srv", []*tmux.WindowInfo{{
			WindowID: "@1",
			Panes: []tmux.PaneInfo{{
				PaneID:          "%7",
				AgentPID:        4242,
				AgentState:      tmux.AgentStateIdle,
				AgentStateEpoch: t0.Unix() + 4,
				AgentProvider:   "claude",
				AgentSessionRef: uuid,
				ContextUsageRaw: gotUsage,
				StepStartRaw:    "",
			}},
		}})
	}
	time.Sleep(25 * time.Millisecond)
	mu.Lock()
	if queries != 1 {
		t.Errorf("steady-state polls triggered extra queries: got %d, want 1", queries)
	}
	mu.Unlock()

	// 4. Subsequent idle fire (e.g. Notification(idle_prompt) advancing stateEpoch)
	// for the SAME observation preserves the 100 t/s even after @rk_pane_step_start is gone.
	w.ObserveWindows("srv", []*tmux.WindowInfo{{
		WindowID: "@1",
		Panes: []tmux.PaneInfo{{
			PaneID:          "%7",
			AgentPID:        4242,
			AgentState:      tmux.AgentStateIdle,
			AgentStateEpoch: t0.Unix() + 5,
			AgentProvider:   "claude",
			AgentSessionRef: uuid,
			ContextUsageRaw: gotUsage,
			StepStartRaw:    "",
		}},
	}})
	waitForCondition(t, 2*time.Second, func() bool {
		mu.Lock()
		defer mu.Unlock()
		return stamps == 2
	})
	mu.Lock()
	secondUsage := options[tmux.PaneContextUsageOption]
	mu.Unlock()
	if secondUsage != gotUsage {
		t.Errorf("repeat idle overwrote preserved TPS: got %q, want %q", secondUsage, gotUsage)
	}
}

func TestChatStatsWorkerNativeTPSEdgeBoundsAndErrors(t *testing.T) {
	const uuid = "6f0d9e2a-1c3b-4f7e-9a2d-8b5c4e1f0a37"
	t0 := time.Date(2026, 12, 12, 5, 7, 40, 0, time.UTC)

	var (
		mu      sync.Mutex
		options = map[string]string{}
		nextRes gigfacts.ChatStatsResult
		nextErr error
		calls   int
		stamps  int
	)

	w := NewChatStatsWorker(context.Background(), ChatStatsConfig{
		ChatStatsFn: func(_ context.Context, _ string) (gigfacts.ChatStatsResult, error) {
			mu.Lock()
			calls++
			res, err := nextRes, nextErr
			mu.Unlock()
			return res, err
		},
		SetPaneOptionFn: func(_ context.Context, _, _, opt, val string) error {
			mu.Lock()
			options[opt] = val
			mu.Unlock()
			return nil
		},
		UnsetPaneOptionFn: func(_ context.Context, _, _, opt string) error {
			mu.Lock()
			delete(options, opt)
			mu.Unlock()
			return nil
		},
		NowFn: func() time.Time { return t0.Add(5 * time.Second) },
		OnStamped: func(string) {
			mu.Lock()
			stamps++
			mu.Unlock()
		},
	})
	defer w.Close()

	// 1. Native TPS wins over step duration.
	nativeTPS := 72.5
	outTokens := 500
	mu.Lock()
	nextRes = gigfacts.ChatStatsResult{
		Chat:         "claude:" + uuid,
		CLI:          "claude",
		ID:           uuid,
		UsedTokens:   50000,
		OutputTokens: &outTokens,
		TPS:          &nativeTPS,
		ObservedAt:   "2026-12-12T05:07:45Z",
	}
	nextErr = nil
	mu.Unlock()

	w.ObserveWindows("srv", []*tmux.WindowInfo{{
		WindowID: "@1",
		Panes: []tmux.PaneInfo{{
			PaneID:          "%7",
			AgentPID:        100,
			AgentState:      tmux.AgentStateWaiting,
			AgentStateEpoch: t0.Unix() + 5,
			AgentProvider:   "claude",
			AgentSessionRef: uuid,
			StepStartRaw:    fmt.Sprintf("%d:100", t0.UnixMilli()),
		}},
	}})
	waitForCondition(t, 2*time.Second, func() bool {
		mu.Lock()
		defer mu.Unlock()
		return stamps == 1
	})
	mu.Lock()
	if !strings.HasPrefix(options[tmux.PaneContextUsageOption], "50000|0|72.5|") {
		t.Errorf("native TPS = %q, want 50000|0|72.5|...", options[tmux.PaneContextUsageOption])
	}
	mu.Unlock()

	// 2. Mismatched step PID must not fabricate TPS.
	mu.Lock()
	nextRes = gigfacts.ChatStatsResult{
		Chat:         "claude:" + uuid,
		CLI:          "claude",
		ID:           uuid,
		UsedTokens:   60000,
		OutputTokens: &outTokens,
		TPS:          nil,
		ObservedAt:   "2026-12-12T05:07:46Z",
	}
	nextErr = nil
	mu.Unlock()

	w.ObserveWindows("srv", []*tmux.WindowInfo{{
		WindowID: "@1",
		Panes: []tmux.PaneInfo{{
			PaneID:          "%7",
			AgentPID:        100,
			AgentState:      tmux.AgentStateIdle,
			AgentStateEpoch: t0.Unix() + 6,
			AgentProvider:   "claude",
			AgentSessionRef: uuid,
			StepStartRaw:    fmt.Sprintf("%d:999999", t0.UnixMilli()),
		}},
	}})
	waitForCondition(t, 2*time.Second, func() bool {
		mu.Lock()
		defer mu.Unlock()
		return stamps == 2
	})
	mu.Lock()
	if !strings.HasPrefix(options[tmux.PaneContextUsageOption], "60000|0|0|") {
		t.Errorf("mismatched PID fabricated TPS: %q", options[tmux.PaneContextUsageOption])
	}
	savedUsage := options[tmux.PaneContextUsageOption]
	mu.Unlock()

	// 3. ErrInvalidChat (older gig) leaves existing @rk_pane_context_usage untouched.
	mu.Lock()
	nextErr = gigfacts.ErrInvalidChat
	mu.Unlock()
	w.ObserveWindows("srv", []*tmux.WindowInfo{{
		WindowID: "@1",
		Panes: []tmux.PaneInfo{{
			PaneID:          "%7",
			AgentPID:        100,
			AgentState:      tmux.AgentStateIdle,
			AgentStateEpoch: t0.Unix() + 7,
			AgentProvider:   "claude",
			AgentSessionRef: uuid,
			ContextUsageRaw: savedUsage,
		}},
	}})
	waitForCondition(t, 2*time.Second, func() bool {
		mu.Lock()
		defer mu.Unlock()
		return calls == 3
	})
	time.Sleep(15 * time.Millisecond)
	mu.Lock()
	if options[tmux.PaneContextUsageOption] != savedUsage {
		t.Errorf("ErrInvalidChat modified usage: got %q, want %q", options[tmux.PaneContextUsageOption], savedUsage)
	}
	mu.Unlock()

	// 4. Malformed ObservedAt leaves existing @rk_pane_context_usage untouched.
	mu.Lock()
	nextErr = nil
	nextRes.ObservedAt = "not-a-timestamp"
	mu.Unlock()
	w.ObserveWindows("srv", []*tmux.WindowInfo{{
		WindowID: "@1",
		Panes: []tmux.PaneInfo{{
			PaneID:          "%7",
			AgentPID:        100,
			AgentState:      tmux.AgentStateIdle,
			AgentStateEpoch: t0.Unix() + 8,
			AgentProvider:   "claude",
			AgentSessionRef: uuid,
			ContextUsageRaw: savedUsage,
		}},
	}})
	waitForCondition(t, 2*time.Second, func() bool {
		mu.Lock()
		defer mu.Unlock()
		return calls == 4
	})
	time.Sleep(15 * time.Millisecond)
	mu.Lock()
	if options[tmux.PaneContextUsageOption] != savedUsage {
		t.Errorf("malformed ObservedAt modified usage: got %q, want %q", options[tmux.PaneContextUsageOption], savedUsage)
	}
	mu.Unlock()

	// 5. ErrChatStatsUnavailable clears @rk_pane_context_usage and notifies SSE.
	mu.Lock()
	nextErr = fmt.Errorf("wrapped: %w", gigfacts.ErrChatStatsUnavailable)
	mu.Unlock()
	w.ObserveWindows("srv", []*tmux.WindowInfo{{
		WindowID: "@1",
		Panes: []tmux.PaneInfo{{
			PaneID:          "%7",
			AgentPID:        100,
			AgentState:      tmux.AgentStateIdle,
			AgentStateEpoch: t0.Unix() + 9,
			AgentProvider:   "claude",
			AgentSessionRef: uuid,
			ContextUsageRaw: savedUsage,
		}},
	}})
	waitForCondition(t, 2*time.Second, func() bool {
		mu.Lock()
		defer mu.Unlock()
		return stamps == 3
	})
	mu.Lock()
	if options[tmux.PaneContextUsageOption] != "" {
		t.Errorf("ErrChatStatsUnavailable did not clear usage: got %q", options[tmux.PaneContextUsageOption])
	}
	mu.Unlock()
}

func TestChatStatsStepTPSBoundsFutureObservedAtAndSegmentPreservation(t *testing.T) {
	const uuid = "6f0d9e2a-1c3b-4f7e-9a2d-8b5c4e1f0a37"
	const ref = "claude:" + uuid
	t0 := time.Date(2026, 12, 12, 5, 7, 40, 0, time.UTC)
	outTokens := 400

	// 1. Step duration below 200ms (150ms) does not fabricate TPS.
	w := NewChatStatsWorker(context.Background(), ChatStatsConfig{
		NowFn: func() time.Time { return t0.Add(150 * time.Millisecond) },
	})
	defer w.Close()

	job := chatStatsJob{
		obs:          chatStatsObsKey{sessionRef: ref, agentPID: 42, stepStartMS: t0.UnixMilli()},
		stepStartPID: 42,
		hasStepStart: true,
	}
	resShort := gigfacts.ChatStatsResult{OutputTokens: &outTokens}
	if tps := w.computeTPS(resShort, t0.Add(150*time.Millisecond), t0.Unix(), 42, ref, job); tps != 0 {
		t.Errorf("elapsed 150ms (<200ms) fabricated TPS = %v, want 0", tps)
	}

	// 2. Step duration above 600_000ms (601s) does not fabricate TPS.
	wLong := NewChatStatsWorker(context.Background(), ChatStatsConfig{
		NowFn: func() time.Time { return t0.Add(601 * time.Second) },
	})
	defer wLong.Close()
	if tps := wLong.computeTPS(resShort, t0.Add(601*time.Second), t0.Add(601*time.Second).Unix(), 42, ref, job); tps != 0 {
		t.Errorf("elapsed 601s (>600_000ms) fabricated TPS = %v, want 0", tps)
	}

	// 3. Future ObservedAt (obsMS > nowMS) falls back to nowMS - stepStartMS.
	// now is t0+4s (400 / 4.0s = 100.0 t/s), while ObservedAt is t0+8s (would be 50.0 t/s).
	wFuture := NewChatStatsWorker(context.Background(), ChatStatsConfig{
		NowFn: func() time.Time { return t0.Add(4 * time.Second) },
	})
	defer wFuture.Close()
	futureObs := t0.Add(8 * time.Second)
	if tps := wFuture.computeTPS(resShort, futureObs, futureObs.Unix(), 42, ref, job); tps != 100.0 {
		t.Errorf("future ObservedAt TPS = %v, want 100.0 (nowMS - stepStartMS fallback)", tps)
	}

	// 4. preservedSameObservationTPS preserves TPS across 7-, 8-, and 9-segment values.
	obsUnix := t0.Add(4 * time.Second).Unix()
	seg7 := tmux.FormatPaneContextUsage(86000, 200000, 0, 88.5, obsUnix, 42, ref, "claude-opus-4-6")
	seg8 := tmux.FormatPaneContextUsage(86000, 200000, 400, 91.2, obsUnix, 42, ref, "claude-opus-4-6")
	seg9 := tmux.FormatPaneContextUsage(86000, 200000, 400, 95.4, obsUnix, 42, ref, "claude-opus-4-6", "high")
	for _, tc := range []struct {
		name string
		raw  string
		want float64
	}{
		{"7-segment", seg7, 88.5},
		{"8-segment", seg8, 91.2},
		{"9-segment", seg9, 95.4},
	} {
		if got := preservedSameObservationTPS(tc.raw, obsUnix, 42, ref); got != tc.want {
			t.Errorf("%s preservedSameObservationTPS(%q) = %v, want %v", tc.name, tc.raw, got, tc.want)
		}
	}

	// 5. hasMatchingContextUsageRef requires matching PID as well as ref.
	if !hasMatchingContextUsageRef(seg9, ref, 42) {
		t.Errorf("hasMatchingContextUsageRef matching PID = false, want true")
	}
	if hasMatchingContextUsageRef(seg9, ref, 999) {
		t.Errorf("hasMatchingContextUsageRef mismatched PID = true, want false")
	}
}

func TestChatStatsWorkerToolStartStartupSkipAndNotifyPane(t *testing.T) {
	const uuid = "6f0d9e2a-1c3b-4f7e-9a2d-8b5c4e1f0a37"
	t0 := time.Date(2026, 12, 12, 5, 7, 40, 0, time.UTC)

	var (
		mu      sync.Mutex
		queries int
		options = map[string]string{}
	)

	w := NewChatStatsWorker(context.Background(), ChatStatsConfig{
		ChatStatsFn: func(_ context.Context, ref string) (gigfacts.ChatStatsResult, error) {
			mu.Lock()
			queries++
			mu.Unlock()
			return gigfacts.ChatStatsResult{
				Chat:       ref,
				CLI:        "claude",
				ID:         uuid,
				UsedTokens: 42000,
				ObservedAt: "2026-12-12T05:07:45Z",
			}, nil
		},
		SetPaneOptionFn: func(_ context.Context, paneID, _, opt, val string) error {
			mu.Lock()
			options[paneID+":"+opt] = val
			mu.Unlock()
			return nil
		},
		UnsetPaneOptionFn: func(_ context.Context, paneID, _, opt string) error {
			mu.Lock()
			delete(options, paneID+":"+opt)
			mu.Unlock()
			return nil
		},
		ReadPaneOptionsFn: func(_ context.Context, paneID, _ string, _ ...string) ([]string, error) {
			return []string{
				fmt.Sprintf("idle:%d:777", t0.Unix()+10),
				"claude:" + uuid,
				"",
				fmt.Sprintf("%d:777", t0.UnixMilli()),
			}, nil
		},
		NowFn: func() time.Time { return t0.Add(5 * time.Second) },
	})
	defer w.Close()

	// 1. Already-populated idle pane on daemon start with no step_start does NOT re-query.
	w.ObserveWindows("srv", []*tmux.WindowInfo{{
		WindowID: "@1",
		Panes: []tmux.PaneInfo{{
			PaneID:          "%1",
			AgentPID:        111,
			AgentState:      tmux.AgentStateIdle,
			AgentStateEpoch: t0.Unix(),
			AgentProvider:   "claude",
			AgentSessionRef: uuid,
			ContextUsage:    &tmux.PaneContextUsage{AgentSession: "claude:" + uuid},
		}},
	}})
	time.Sleep(20 * time.Millisecond)
	mu.Lock()
	if queries != 0 {
		t.Fatalf("already-populated startup pane triggered %d queries, want 0", queries)
	}
	mu.Unlock()

	// 2. tool_start: active with unchanged stepStartMS and advancing stateEpoch triggers once.
	stepStart := fmt.Sprintf("%d:222", t0.UnixMilli())
	w.ObserveWindows("srv", []*tmux.WindowInfo{{
		WindowID: "@1",
		Panes: []tmux.PaneInfo{{
			PaneID:          "%2",
			AgentPID:        222,
			AgentState:      tmux.AgentStateActive,
			AgentStateEpoch: t0.Unix(),
			AgentProvider:   "claude",
			AgentSessionRef: uuid,
			StepStartRaw:    stepStart,
		}},
	}})
	w.ObserveWindows("srv", []*tmux.WindowInfo{{
		WindowID: "@1",
		Panes: []tmux.PaneInfo{{
			PaneID:          "%2",
			AgentPID:        222,
			AgentState:      tmux.AgentStateActive,
			AgentStateEpoch: t0.Unix() + 3,
			AgentProvider:   "claude",
			AgentSessionRef: uuid,
			StepStartRaw:    stepStart,
		}},
	}})
	waitForCondition(t, 2*time.Second, func() bool {
		mu.Lock()
		defer mu.Unlock()
		return options["%2:"+tmux.PaneContextUsageOption] != ""
	})

	// 3. NotifyPane reads pane options directly and stamps @rk_pane_context_usage.
	w.NotifyPane("srv", "%3")
	waitForCondition(t, 2*time.Second, func() bool {
		mu.Lock()
		defer mu.Unlock()
		return options["%3:"+tmux.PaneContextUsageOption] != ""
	})
}

func TestChatStatsWorkerConcurrencyCapCoalescingAndRetain(t *testing.T) {
	const uuid = "6f0d9e2a-1c3b-4f7e-9a2d-8b5c4e1f0a37"
	t0 := time.Date(2026, 12, 12, 5, 7, 40, 0, time.UTC)

	var (
		inFlight    atomic.Int32
		maxInFlight atomic.Int32
		totalCalls  atomic.Int32
		perPaneMu   sync.Mutex
		paneActive  = map[string]int{}
		paneOverlap atomic.Bool
	)

	blockCh := make(chan struct{})
	w := NewChatStatsWorker(context.Background(), ChatStatsConfig{
		MaxConcurrency: 4,
		ChatStatsFn: func(ctx context.Context, ref string) (gigfacts.ChatStatsResult, error) {
			cur := inFlight.Add(1)
			for {
				prev := maxInFlight.Load()
				if cur <= prev || maxInFlight.CompareAndSwap(prev, cur) {
					break
				}
			}
			perPaneMu.Lock()
			paneActive[ref]++
			if paneActive[ref] > 1 {
				paneOverlap.Store(true)
			}
			perPaneMu.Unlock()

			defer func() {
				perPaneMu.Lock()
				paneActive[ref]--
				perPaneMu.Unlock()
				inFlight.Add(-1)
				totalCalls.Add(1)
			}()

			select {
			case <-blockCh:
			case <-ctx.Done():
				return gigfacts.ChatStatsResult{}, ctx.Err()
			}
			return gigfacts.ChatStatsResult{
				Chat:       ref,
				CLI:        "claude",
				ID:         strings.TrimPrefix(ref, "claude:"),
				UsedTokens: 1000,
				ObservedAt: "2026-12-12T05:07:45Z",
			}, nil
		},
		SetPaneOptionFn:   func(context.Context, string, string, string, string) error { return nil },
		UnsetPaneOptionFn: func(context.Context, string, string, string) error { return nil },
		NowFn:             func() time.Time { return t0.Add(5 * time.Second) },
	})

	// Enqueue 12 distinct panes + rapid coalesced updates on %0.
	panes := make([]tmux.PaneInfo, 12)
	for i := range panes {
		panes[i] = tmux.PaneInfo{
			PaneID:          fmt.Sprintf("%%%d", i),
			AgentPID:        1000 + i,
			AgentState:      tmux.AgentStateIdle,
			AgentStateEpoch: t0.Unix(),
			AgentProvider:   "claude",
			AgentSessionRef: fmt.Sprintf("%s-%d", uuid, i),
		}
	}
	w.ObserveWindows("srv", []*tmux.WindowInfo{{WindowID: "@1", Panes: panes}})

	// Burst 3 epoch updates on %0 while it is blocked in flight; they must coalesce.
	for step := int64(1); step <= 3; step++ {
		w.ObserveWindows("srv", []*tmux.WindowInfo{{
			WindowID: "@1",
			Panes: []tmux.PaneInfo{{
				PaneID:          "%0",
				AgentPID:        1000,
				AgentState:      tmux.AgentStateIdle,
				AgentStateEpoch: t0.Unix() + step,
				AgentProvider:   "claude",
				AgentSessionRef: uuid + "-0",
			}},
		}})
	}

	waitForCondition(t, 2*time.Second, func() bool {
		return inFlight.Load() == 4
	})
	close(blockCh)

	waitForCondition(t, 2*time.Second, func() bool {
		return totalCalls.Load() >= 13 && inFlight.Load() == 0
	})
	if got := maxInFlight.Load(); got > 4 {
		t.Errorf("max concurrent ChatStats = %d, want <= 4", got)
	}
	if paneOverlap.Load() {
		t.Errorf("overlapping concurrent ChatStats calls for the same pane")
	}

	// Retain prunes panes missing from polled servers while leaving unpolled servers intact.
	w.ObserveWindows("other", []*tmux.WindowInfo{{
		WindowID: "@9",
		Panes: []tmux.PaneInfo{{
			PaneID:          "%99",
			AgentPID:        999,
			AgentState:      tmux.AgentStateActive,
			AgentStateEpoch: t0.Unix(),
			AgentProvider:   "claude",
			AgentSessionRef: uuid,
		}},
	}})
	w.Retain(map[string]bool{ChatStatsPaneKey("srv", "%0"): true}, map[string]bool{"srv": true})
	w.mu.Lock()
	if _, ok := w.panes[chatStatsPaneKey{server: "srv", paneID: "%1"}]; ok {
		t.Errorf("Retain failed to prune gone pane %%1 on polled server srv")
	}
	if _, ok := w.panes[chatStatsPaneKey{server: "srv", paneID: "%0"}]; !ok {
		t.Errorf("Retain pruned live pane %%0")
	}
	if _, ok := w.panes[chatStatsPaneKey{server: "other", paneID: "%99"}]; !ok {
		t.Errorf("Retain pruned pane on unpolled server")
	}
	w.mu.Unlock()

	w.Close()
	// Close is idempotent and leaves zero errors on subsequent ObserveWindows.
	w.ObserveWindows("srv", []*tmux.WindowInfo{{WindowID: "@1", Panes: panes}})
	if err := w.ctx.Err(); !errors.Is(err, context.Canceled) {
		t.Errorf("ctx.Err() after Close = %v, want context.Canceled", err)
	}
}
