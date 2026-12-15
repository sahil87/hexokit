package tmux

import (
	"bytes"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// AgentTurnOption binds cancellation evidence to the pane's own invocation.
// Only a relative session file name and a start time are stored, never text.
const AgentTurnOption = "@rk_pane_agent_turn"

// CancellationSource selects how a turn reports a user interruption.
type CancellationSource uint8

const (
	CancellationNone CancellationSource = iota
	CancellationHook
	cancellationGeminiLog
	cancellationCopilotLog
)

func transcriptRoot(source CancellationSource) string {
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	switch source {
	case cancellationGeminiLog:
		if dir := os.Getenv("GEMINI_CLI_HOME"); dir != "" {
			home = dir
		}
		return filepath.Join(home, ".gemini", "tmp")
	case cancellationCopilotLog:
		root := os.Getenv("COPILOT_HOME")
		if root == "" {
			root = filepath.Join(home, ".copilot")
		}
		return filepath.Join(root, "session-state")
	default:
		return ""
	}
}

// TurnEvidence is recorded by the submit hook. In particular, a previous
// abort cannot settle a second prompt submitted in the same second.
func TurnEvidence(provider, id, path string, now time.Time) string {
	source := CancellationSourceFor(provider)
	if source == cancellationGeminiLog {
		var err error
		path, err = filepath.Rel(transcriptRoot(source), path)
		if err != nil || !validGeminiPath(path) {
			return ""
		}
	} else if source == cancellationCopilotLog {
		path = ""
	} else {
		return ""
	}
	return provider + ":" + id + "|" + strconv.FormatInt(now.UnixMilli(), 10) + "|" + path
}

func validGeminiPath(name string) bool {
	return filepath.IsLocal(name) && filepath.Base(filepath.Dir(name)) == "chats" &&
		strings.HasPrefix(filepath.Base(name), "session-") && strings.HasSuffix(name, ".jsonl") &&
		!strings.ContainsAny(name, "\r\n\t|")
}

func reconcileCancellation(p *PaneInfo) {
	if p.AgentSessionRef == "" || p.turnEvidence == "" {
		return
	}
	source := CancellationSourceFor(p.AgentProvider)
	if source == CancellationHook {
		p.AgentInterrupted = p.AgentState == AgentStateIdle && p.turnEvidence == "cancelled|"+p.AgentProvider+":"+p.AgentSessionRef
		return
	}
	if p.AgentState != AgentStateActive && p.AgentState != AgentStateWaiting {
		return
	}
	fields := strings.SplitN(p.turnEvidence, "|", 3)
	if len(fields) != 3 || fields[0] != p.AgentProvider+":"+p.AgentSessionRef {
		return
	}
	start, err := strconv.ParseInt(fields[1], 10, 64)
	if err != nil || start <= 0 {
		return
	}
	path := fields[2]
	switch source {
	case cancellationCopilotLog:
		if !filepath.IsLocal(p.AgentSessionRef) || filepath.Base(p.AgentSessionRef) != p.AgentSessionRef {
			return
		}
		path = filepath.Join(p.AgentSessionRef, "events.jsonl")
	case cancellationGeminiLog:
		if !validGeminiPath(path) {
			return
		}
	default:
		return
	}
	at := cancelledAt(source, p.AgentSessionRef, path, start)
	if !at.IsZero() && at.Unix() >= p.AgentStateEpoch {
		p.AgentState, p.AgentStateEpoch, p.AgentInterrupted = AgentStateIdle, at.Unix(), true
	}
}

// Both logs are JSONL. Validate the session header and inspect only complete
// records in a bounded suffix. Missing or malformed data keeps the hook state.
func cancelledAt(source CancellationSource, id, path string, start int64) time.Time {
	root, err := os.OpenRoot(transcriptRoot(source))
	if err != nil {
		return time.Time{}
	}
	defer root.Close()
	f, err := root.OpenFile(path, os.O_RDONLY|syscall.O_NONBLOCK, 0)
	if err != nil {
		return time.Time{}
	}
	defer f.Close()
	stat, err := f.Stat()
	if err != nil || !stat.Mode().IsRegular() || stat.ModTime().UnixMilli() < start {
		return time.Time{}
	}
	var header struct {
		SessionID string `json:"sessionId"`
		Type      string `json:"type"`
		Data      struct {
			SessionID string `json:"sessionId"`
		} `json:"data"`
	}
	if json.NewDecoder(io.LimitReader(f, 32<<10)).Decode(&header) != nil {
		return time.Time{}
	}
	if source == cancellationCopilotLog {
		if header.Type != "session.start" || header.Data.SessionID != id {
			return time.Time{}
		}
	} else if header.SessionID != id {
		return time.Time{}
	}
	const limit = 64 << 10
	n := min(int64(limit), stat.Size())
	tail := make([]byte, n)
	if _, err := f.ReadAt(tail, stat.Size()-n); err != nil {
		return time.Time{}
	}
	if n < stat.Size() {
		_, tail, _ = bytes.Cut(tail, []byte{'\n'})
	}
	return lastCancellation(source, tail, start)
}

func lastCancellation(source CancellationSource, tail []byte, start int64) time.Time {
	for len(tail) > 0 {
		tail = bytes.TrimSpace(tail)
		i := bytes.LastIndexByte(tail, '\n')
		line := tail[i+1:]
		tail = tail[:max(i, 0)]
		var event struct {
			Type    string          `json:"type"`
			Time    time.Time       `json:"timestamp"`
			Content json.RawMessage `json:"content"`
		}
		if json.Unmarshal(line, &event) != nil {
			break
		}
		// Skip Gemini metadata and rewind records.
		if event.Type == "" {
			continue
		}
		if event.Time.UnixMilli() < start {
			break
		}
		if source == cancellationGeminiLog {
			var text string
			if event.Type == "info" && json.Unmarshal(event.Content, &text) == nil && text == "Request cancelled." {
				return event.Time
			}
			break
		}
		switch event.Type {
		case "abort":
			return event.Time
		case "assistant.turn_end", "session.usage_checkpoint", "hook.start", "hook.end":
			continue
		default:
			return time.Time{}
		}
	}
	return time.Time{}
}
