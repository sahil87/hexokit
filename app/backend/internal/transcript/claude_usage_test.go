package transcript

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestContextUsageClaude(t *testing.T) {
	const msg = `{"timestamp":"2026-01-02T03:04:05Z","type":"assistant","sessionId":"session","isSidechain":false,"message":{"model":"model-a","usage":{"input_tokens":20,"cache_read_input_tokens":30,"cache_creation_input_tokens":5,"output_tokens":9000}}}`
	var callback ClaudeInput
	if err := json.Unmarshal([]byte(`{"input_tokens":20,"cache_read_input_tokens":30,"cache_creation_input_tokens":5,"output_tokens":9000}`), &callback); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name  string
		lines []string
		want  int64
	}{
		{"includes each input once", []string{msg}, 55},
		{"sidechain ignored", []string{msg, strings.Replace(strings.Replace(msg, "false", "true", 1), "model-a", "model-b", 1)}, 55},
		{"foreign primary", []string{msg, strings.Replace(msg, `"session"`, `"other"`, 1)}, 0},
		{"model switch", []string{msg, strings.Replace(msg, "model-a", "model-b", 1)}, 0},
		{"model command without a response", []string{msg, `{"type":"system","subtype":"local_command","message":"command"}`}, 0},
		{"compacted", []string{msg, `{"type":"system","subtype":"compact_boundary"}`}, 0},
		{"after compaction", []string{msg, `{"type":"user","isCompactSummary":true}`, msg}, 55},
		{"bad latest line", []string{msg, "{"}, 0},
		{"missing field", []string{strings.Replace(msg, "cache_read_input_tokens", "other", 1)}, 0},
		{"different output count", []string{strings.Replace(msg, ":9000", ":9001", 1)}, 0},
		{"different input, same sum", []string{strings.Replace(strings.Replace(msg, ":20", ":19", 1), ":30,", ":31,", 1)}, 0},
		{"negative component", []string{strings.Replace(msg, ":30", ":-1", 1)}, 0},
		{"overflow", []string{strings.Replace(msg, ":30", ":9223372036854775807", 1)}, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "session.jsonl")
			if err := os.WriteFile(path, []byte(strings.Join(tc.lines, "\n")+"\n"), 0600); err != nil {
				t.Fatal(err)
			}
			used, at := ClaudeCurrentInput(t.Context(), path, "session", "model-a", 100, callback.MatchKey(100))
			if used != tc.want || used > 0 && at.IsZero() {
				t.Fatalf("got used=%d at=%v", used, at)
			}
		})
	}
}
