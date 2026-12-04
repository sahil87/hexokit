package transcript

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"time"
)

// ClaudeInput tracks the three additive input components reported by both
// Claude Code's status line and a primary assistant transcript message.
type ClaudeInput struct {
	Input   *int64 `json:"input_tokens"`
	Created *int64 `json:"cache_creation_input_tokens"`
	Read    *int64 `json:"cache_read_input_tokens"`
	Output  *int64 `json:"output_tokens"`
}

func (c ClaudeInput) within(capacity int64) int64 {
	var sum int64
	for _, part := range []*int64{c.Input, c.Created, c.Read} {
		if part == nil || *part < 0 || *part > capacity-sum {
			return 0
		}
		sum += *part
	}
	return sum
}

// MatchKey binds a status-line callback to the latest response's reported
// input, cache and output counts without copying usage fields into tmux.
func (c ClaudeInput) MatchKey(capacity int64) string {
	if c.within(capacity) == 0 || c.Output == nil || *c.Output < 0 {
		return ""
	}
	sum := sha256.Sum256([]byte(fmt.Sprintf("%d,%d,%d,%d", *c.Input, *c.Created, *c.Read, *c.Output)))
	return hex.EncodeToString(sum[:])
}

// ClaudeCurrentInput returns the timestamped response matching the status
// line's current model. Only primary assistant messages own a measurement.
func ClaudeCurrentInput(ctx context.Context, path, ref, model string, capacity int64, key string) (int64, time.Time) {
	_, tail, _ := UsageTail(ctx, path, 0)
	var used int64
	var observed time.Time
	for line := range bytes.SplitSeq(tail, []byte{'\n'}) {
		if len(line) == 0 {
			continue
		}
		var r struct {
			Type      string `json:"type"`
			Subtype   string `json:"subtype"`
			Sidechain bool   `json:"isSidechain"`
			Compact   bool   `json:"isCompactSummary"`
			Session   string `json:"sessionId"`
			At        string `json:"timestamp"`
		}
		if ctx.Err() != nil || json.Unmarshal(line, &r) != nil || r.Type == "" {
			return 0, time.Time{}
		}
		if r.Sidechain {
			continue
		}
		if r.Compact || r.Subtype == "compact_boundary" || (r.Type == "system" && r.Subtype == "local_command") {
			used, observed = 0, time.Time{}
		}
		if r.Type == "assistant" {
			used, observed = 0, time.Time{}
			var assistant struct {
				Message struct {
					Model string      `json:"model"`
					Usage ClaudeInput `json:"usage"`
				} `json:"message"`
			}
			if r.Session == ref && json.Unmarshal(line, &assistant) == nil && assistant.Message.Model == model && key != "" && assistant.Message.Usage.MatchKey(capacity) == key {
				used = assistant.Message.Usage.within(capacity)
				observed, _ = time.Parse(time.RFC3339Nano, r.At)
			}
		}
	}
	return used, observed
}
