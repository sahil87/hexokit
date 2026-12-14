package api

import (
	"testing"
	"time"

	"hexokit/internal/inject"
)

// Shared seams for the tests of the chat-infrastructure consumers (operator
// actuation, auto-name, the /send route): the standard test ref plus the
// fast-probe helpers that keep injection tests quick. Conversation files come
// from the chat rig (chat_rig_test.go), never from disk.

const testTranscriptRef = "5d80479e-8f25-46cd-a0d4-e51435508a37"

// fastAgentSendProbe shrinks the probe settle/gap so the retry loop runs quickly
// under test, restoring the production values after.
func fastAgentSendProbe(t *testing.T) {
	t.Helper()
	ps, pg := inject.ProbeSettle, inject.ProbeGap
	submitBackoff := append([]time.Duration(nil), inject.SubmitBackoff...)
	inject.ProbeSettle = time.Millisecond
	inject.ProbeGap = time.Millisecond
	inject.SubmitBackoff = []time.Duration{time.Millisecond, time.Millisecond, time.Millisecond, time.Millisecond, time.Millisecond}
	t.Cleanup(func() {
		inject.ProbeSettle, inject.ProbeGap = ps, pg
		inject.SubmitBackoff = submitBackoff
	})
}

func unverifiedSubmitOps(t *testing.T, baseline, preFrame string) *mockTmuxOps {
	t.Helper()
	captures := []string{baseline, preFrame}
	for range inject.SubmitBackoff {
		captures = append(captures, "spinner\n"+preFrame)
	}
	return &mockTmuxOps{capturePaneResults: captures}
}
