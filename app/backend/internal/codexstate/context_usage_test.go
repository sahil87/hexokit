package codexstate

import (
	"context"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"
)

func usageLine(at string, total, last, window int) string {
	return fmt.Sprintf(`{"timestamp":%q,"type":"event_msg","payload":{"type":"token_count","info":{"last_token_usage":{"total_tokens":%d},"total_token_usage":{"total_tokens":%d},"model_context_window":%d}}}`, at, last, total, window)
}

func TestContextUsageCodex(t *testing.T) {
	const at = "2026-01-02T03:04:05Z"
	const later = "2026-01-02T03:05:06Z"
	one := usageLine(at, 1500, 500, 1000)
	replay := usageLine(later, 1500, 500, 1000)
	fresh := usageLine(later, 1700, 200, 1000)
	for _, tc := range []struct {
		name  string
		lines []string
		want  int64
		at    string
	}{
		{"last request", []string{one}, 500, at},
		{"rate limit replay cannot refresh", []string{one, replay}, 500, at},
		{"new request", []string{one, fresh}, 200, later},
		{"compaction and replay", []string{one, `{"type":"compacted","payload":{}}`, replay}, 0, ""},
		{"compaction then fresh", []string{one, `{"type":"event_msg","payload":{"type":"context_compacted"}}`, replay, fresh}, 200, later},
		{"model changed", []string{planContext, one, strings.Replace(planContext, `"turn_id"`, `"model":"new","turn_id"`, 1), replay}, 0, ""},
		{"turn started", []string{one, `{"type":"event_msg","payload":{"type":"task_started"}}`, replay}, 0, ""},
		{"current capacity differs", []string{one, `{"type":"event_msg","payload":{"type":"task_started","model_context_window":800}}`, fresh}, 0, ""},
		{"rollback", []string{one, `{"type":"event_msg","payload":{"type":"thread_rolled_back"}}`}, 0, ""},
		{"damaged final event", []string{one, "{"}, 0, ""},
		{"empty payload", []string{one, `{"type":"event_msg","payload":null}`}, 0, ""},
		{"cumulative only", []string{one, strings.Replace(fresh, "last_token_usage", "other", 1)}, 0, ""},
		{"invalid count", []string{one, usageLine(later, 1700, 1100, 1000)}, 0, ""},
		{"no timestamp", []string{usageLine("", 100, 100, 500)}, 0, ""},
		{"changed root", []string{one, strings.Replace(metadata, session, "other", 1)}, 0, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := transcript(t, append([]string{metadata}, tc.lines...)...)
			u := CurrentWindow(t.Context(), path, session)
			if u.Used != tc.want || (tc.want > 0 && (u.Capacity != 1000 || u.At.Format(time.RFC3339) != tc.at)) {
				t.Errorf("got %+v", u)
			}
		})
	}
}

func TestContextUsageCodexBounds(t *testing.T) {
	const at = "2026-01-02T03:04:05Z"
	line := usageLine(at, 1500, 500, 1000)
	path := transcript(t, metadata, line, strings.Repeat("x", 2<<20), line)
	if got := CurrentWindow(t.Context(), path, session); got.Used != 0 {
		t.Fatal("truncated baseline became fresh")
	}
	f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	fmt.Fprintln(f, usageLine(at, 1700, 200, 1000))
	f.Close()
	if got := CurrentWindow(t.Context(), path, session); got.Used != 200 {
		t.Fatal("missing bounded-tail observation")
	}
	for _, owner := range []string{"other", ""} {
		if CurrentWindow(t.Context(), path, owner).Used != 0 {
			t.Fatal("accepted mismatched root")
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if CurrentWindow(ctx, path, session).Used != 0 {
		t.Fatal("accepted canceled read")
	}
	child := strings.Replace(metadata, `"cli"`, `{"subagent":{}}`, 1)
	if CurrentWindow(t.Context(), transcript(t, child, line), session).Used != 0 {
		t.Fatal("accepted subagent")
	}
	f, err = os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	fmt.Fprint(f, "{")
	f.Close()
	if CurrentWindow(t.Context(), path, session).Used != 0 {
		t.Fatal("accepted partial final line")
	}
}
