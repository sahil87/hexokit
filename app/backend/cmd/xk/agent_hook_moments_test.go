package main

import (
	"context"
	"errors"
	"testing"

	"hexokit/internal/gigfacts"
)

func TestParseAgentHookMomentMapsGigVocabulary(t *testing.T) {
	cases := map[string]string{
		"active":        agentStateActive,
		"waiting":       agentStateWaiting,
		"idle":          agentStateIdle,
		"stamp":         agentHookStampToken,
		"session_start": agentHookStampToken,
		"turn_start":    agentStateActive,
		"tool_start":    agentStateActive,
		"tool_end":      agentStateActive,
		"session_end":   agentStateIdle,
	}
	for token, want := range cases {
		moment, ok := parseAgentHookMoment(token)
		if !ok {
			t.Errorf("parseAgentHookMoment(%q) rejected a known token", token)
			continue
		}
		if got := moment.token(); got != want {
			t.Errorf("%s token = %q, want %q", token, got, want)
		}
	}
	if _, ok := parseAgentHookMoment("busy"); ok {
		t.Error("an unknown token parsed")
	}
}

func TestRunAgentHookGigMomentsWrite(t *testing.T) {
	cases := map[string]string{
		"turn_start":  agentStateActive,
		"tool_start":  agentStateActive,
		"tool_end":    agentStateActive,
		"session_end": agentStateIdle,
	}
	for token, want := range cases {
		t.Run(token, func(t *testing.T) {
			t.Setenv("TMUX_PANE", "%9")
			rec := captureWrite(t)
			runAgentHook(context.Background(), "future-cli", token, hookFlagSet{})
			if !rec.called || rec.state != want {
				t.Errorf("%s wrote %+v, want state %q", token, rec, want)
			}
		})
	}
}

func TestRunAgentHookSessionStartBehavesAsStamp(t *testing.T) {
	t.Setenv("TMUX_PANE", "%9")
	stateRec := captureWrite(t)
	sessRec := captureAgentSession(t)
	setHookStdin(t, `{"session_id":"abc","source":"startup"}`)
	runAgentHook(context.Background(), "claude", "session_start", hookFlagSet{})
	if !stateRec.called || stateRec.state != agentStateIdle {
		t.Errorf("session_start boot write = %+v, want idle", stateRec)
	}
	if !sessRec.called || sessRec.provider != "claude" || sessRec.id != "abc" {
		t.Errorf("session stamp = %+v", sessRec)
	}
}

func TestRunAgentHookFlagsBeatTheCache(t *testing.T) {
	t.Setenv("TMUX_PANE", "%9")
	stateRec := captureWrite(t)
	sessRec := captureAgentSession(t)
	// claude's cached chat field is session_id; the flag asks for conversationId.
	setHookStdin(t, `{"session_id":"snake","conversationId":"camel","source":"compact"}`)
	runAgentHook(context.Background(), "claude", agentHookStampToken, hookFlagSet{
		chatField:         "conversationId",
		chatFieldSet:      true,
		midTurnSourcesSet: true, // --mid-turn-sources= (empty) is authoritative
	})
	if !sessRec.called || sessRec.id != "camel" {
		t.Errorf("session stamp = %+v, want the flag's field", sessRec)
	}
	// The empty flag list means no mid-turn source, so the boot write is not
	// withheld even for source=compact.
	if !stateRec.called {
		t.Error("an authoritative empty --mid-turn-sources must allow the boot write")
	}
}

func TestRunAgentHookAbsentFlagsReadTheCache(t *testing.T) {
	t.Setenv("TMUX_PANE", "%9")
	stateRec := captureWrite(t)
	sessRec := captureAgentSession(t)
	setHookStdin(t, `{"session_id":"legacy-id","source":"startup"}`)
	// The gen-3 line shape: only --agent and the state.
	runAgentHook(context.Background(), "claude", agentHookStampToken, hookFlagSet{})
	if !stateRec.called || stateRec.state != agentStateIdle {
		t.Errorf("boot write = %+v, want idle from the cache's facts", stateRec)
	}
	if !sessRec.called || sessRec.id != "legacy-id" {
		t.Errorf("session stamp = %+v, want the cache's chat field", sessRec)
	}
}

func TestRunAgentHookMidTurnSourceWithholdsBootWrite(t *testing.T) {
	t.Setenv("TMUX_PANE", "%9")
	stateRec := captureWrite(t)
	sessRec := captureAgentSession(t)
	setHookStdin(t, `{"session_id":"abc","source":"compact"}`)
	runAgentHook(context.Background(), "claude", agentHookStampToken, hookFlagSet{})
	if stateRec.called {
		t.Error("a cached mid-turn source must withhold the boot idle write")
	}
	if !sessRec.called {
		t.Error("the session stamp still lands on a mid-turn source")
	}
}

func TestRunAgentHookIdleFieldGatesIdle(t *testing.T) {
	t.Setenv("TMUX_PANE", "%9")
	setHookStdin(t, `{"conversationId":"abc","fullyIdle":false}`)
	rec := captureWrite(t)
	captureAgentSession(t)
	runAgentHook(context.Background(), "agy", agentStateIdle, hookFlagSet{})
	if rec.called {
		t.Error("idle landed without fullyIdle=true")
	}
	setHookStdin(t, `{"conversationId":"abc","fullyIdle":true}`)
	runAgentHook(context.Background(), "agy", agentStateIdle, hookFlagSet{})
	if !rec.called || rec.state != agentStateIdle {
		t.Errorf("idle with fullyIdle = %+v, want the write", rec)
	}
}

func TestRunAgentHookNoFlagsNoCacheIsFailSafe(t *testing.T) {
	t.Setenv("TMUX_PANE", "%9")
	orig := gigFactsCacheFn
	gigFactsCacheFn = func() (gigfacts.Facts, error) { return gigfacts.Facts{}, errors.New("no cache") }
	t.Cleanup(func() { gigFactsCacheFn = orig })

	rec := captureWrite(t)
	runAgentHook(context.Background(), "future-cli", agentStateActive, hookFlagSet{})
	if !rec.called || rec.state != agentStateActive {
		t.Errorf("state write = %+v, want active even with no facts", rec)
	}

	rec.called = false
	sessRec := captureAgentSession(t)
	setHookStdin(t, `{"session_id":"abc","source":"startup"}`)
	runAgentHook(context.Background(), "future-cli", agentHookStampToken, hookFlagSet{})
	if rec.called {
		t.Error("the boot idle write must be withheld when the mid-turn facts are unknown")
	}
	if sessRec.called {
		t.Error("no chat field means no session stamp")
	}
}

func TestRunAgentHookCanonicalizesProcessName(t *testing.T) {
	t.Setenv("TMUX_PANE", "%9")
	captureWrite(t)
	sessRec := captureAgentSession(t)
	setHookStdin(t, `{"session_id":"abc"}`)
	runAgentHook(context.Background(), "kimi-code", agentStateActive, hookFlagSet{})
	if !sessRec.called || sessRec.provider != "kimi" {
		t.Errorf("session stamp = %+v, want the canonical CLI name kimi", sessRec)
	}
}

func TestRunAgentHookIdleFieldFlagOverridesCache(t *testing.T) {
	t.Setenv("TMUX_PANE", "%9")
	rec := captureWrite(t)
	captureAgentSession(t)
	// A non-agy CLI with an idle gate supplied by the flag.
	setHookStdin(t, `{"session_id":"abc","customIdle":false}`)
	runAgentHook(context.Background(), "claude", agentStateIdle, hookFlagSet{
		idleField:    "customIdle",
		idleFieldSet: true,
	})
	if rec.called {
		t.Error("the flag's idle gate must withhold the write when false")
	}
}

// A payload value the Codex-shaped projection cannot hold (an object-valued
// prompt) must not drop the whole decode: the flag's chat field still stamps,
// and the boot write still lands.
func TestRunAgentHookCodexShapedFieldFailureDoesNotDropCommonFields(t *testing.T) {
	t.Setenv("TMUX_PANE", "%9")
	stateRec := captureWrite(t)
	sessRec := captureAgentSession(t)
	setHookStdin(t, `{"chat":"abc","prompt":{"unexpected":"object"},"hook_event_name":"session_start","source":"startup"}`)
	runAgentHook(context.Background(), "future-cli", "session_start", hookFlagSet{
		chatField:         "chat",
		chatFieldSet:      true,
		midTurnSourcesSet: true,
		idleFieldSet:      true,
	})
	if !sessRec.called || sessRec.id != "abc" {
		t.Errorf("session stamp = %+v, want the flag's chat field", sessRec)
	}
	if !stateRec.called || stateRec.state != agentStateIdle {
		t.Errorf("boot write = %+v, want idle", stateRec)
	}
}
