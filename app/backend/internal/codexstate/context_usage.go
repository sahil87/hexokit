package codexstate

import (
	"bytes"
	"context"
	"encoding/json"
	"time"

	providerlog "rk/internal/transcript"
)

// WindowUsage describes one model request. The cumulative counter stays local
// to the projection so repeated rate-limit events cannot refresh its timestamp.
type WindowUsage struct {
	Used     int64
	Capacity int64
	At       time.Time
}

type usageEvent struct {
	Type   string `json:"type"`
	Model  string `json:"model"`
	TurnID string `json:"turn_id"`
	Window int64  `json:"model_context_window"`
	Info   *struct {
		Window int64 `json:"model_context_window"`
		Last   struct {
			Total int64 `json:"total_tokens"`
		} `json:"last_token_usage"`
		Cumulative struct {
			Total int64 `json:"total_tokens"`
		} `json:"total_token_usage"`
	} `json:"info"`
}

type usageProjection struct {
	sample      WindowUsage
	model, turn string
	window      int64
	total       int64
	baseline    bool
}

// CurrentWindow binds the rollout to the reconciled root session ID. A tail
// starting mid-file needs two advancing counters to distinguish a measurement
// from a replay of a request outside the read budget.
func CurrentWindow(ctx context.Context, path, sessionID string) WindowUsage {
	head, tail, fromStart := providerlog.UsageTail(ctx, path, codexHookHeadLimit)
	if valid, reject := codexTranscriptOwner(head, sessionID); !valid || reject {
		return WindowUsage{}
	}
	p := usageProjection{baseline: fromStart}
	for line := range bytes.SplitSeq(tail, []byte{'\n'}) {
		if len(line) == 0 {
			continue
		}
		var r struct {
			Type  string     `json:"type"`
			At    string     `json:"timestamp"`
			Event usageEvent `json:"payload"`
		}
		if ctx.Err() != nil || json.Unmarshal(line, &r) != nil || r.Type == "" {
			return WindowUsage{}
		}
		switch r.Type {
		case "session_meta":
			if valid, reject := codexRecordOwner(line, sessionID); !valid || reject {
				return WindowUsage{}
			}
		case "compacted":
			p.sample = WindowUsage{}
		case "turn_context":
			if p.turn != r.Event.TurnID || p.model != r.Event.Model {
				p.sample = WindowUsage{}
			}
			p.turn, p.model = r.Event.TurnID, r.Event.Model
		case "event_msg":
			if r.Event.Type == "" {
				return WindowUsage{}
			}
			p.consume(r.Event, r.At)
		}
	}
	return p.sample
}

func (p *usageProjection) consume(e usageEvent, timestamp string) {
	switch e.Type {
	case "task_started", "turn_started":
		p.sample = WindowUsage{}
		p.window = e.Window
	case "context_compacted", "thread_rolled_back", "model_reroute", "model_rerouted":
		p.sample = WindowUsage{}
	case "token_count":
		info := e.Info
		if info == nil || info.Cumulative.Total <= 0 {
			p.sample = WindowUsage{}
			return
		}
		total := info.Cumulative.Total
		if p.baseline && total == p.total {
			if p.sample.Used != info.Last.Total || p.sample.Capacity != info.Window {
				p.sample = WindowUsage{}
			}
			return
		}
		advanced := p.baseline && total > p.total
		p.total, p.baseline = total, true
		p.sample = WindowUsage{}
		if !advanced || info.Last.Total > total || info.Last.Total <= 0 || info.Last.Total > info.Window || (p.window > 0 && p.window != info.Window) {
			return
		}
		if at, err := time.Parse(time.RFC3339Nano, timestamp); err == nil {
			p.sample = WindowUsage{Used: info.Last.Total, Capacity: info.Window, At: at}
		}
	}
}
