package tmux

import (
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"

	"hexokit/internal/proctree"
)

// Claude Code exposes interactive status in its per-PID session registry.
// A local, bounded read avoids launching an agent on every sessions poll.
// Only accept an exact match to the foreground process, pane and hook session.
// Missing or unfamiliar records leave the hook in control.
func reconcileInteractiveStatus(p *PaneInfo) {
	if p.AgentSessionRef == "" || p.PanePID <= 0 || p.PaneID == "" {
		return
	}
	pid := proctree.ForegroundPID(p.PanePID)
	readInteractiveStatus(p, pid)
}

func readInteractiveStatus(p *PaneInfo, pid int) {
	if pid <= 0 || (p.AgentPID > 0 && pid != p.AgentPID) {
		return
	}
	root := os.Getenv("CLAUDE_CONFIG_DIR")
	if root == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return
		}
		root = filepath.Join(home, ".claude")
	}
	path := filepath.Join(root, "sessions", strconv.Itoa(pid)+".json")
	f, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NONBLOCK, 0)
	if err != nil {
		return
	}
	defer f.Close()
	info, err := f.Stat()
	const limit = 64 << 10
	if err != nil || !info.Mode().IsRegular() || info.Size() > limit {
		return
	}
	var record struct {
		PID     int    `json:"pid"`
		Session string `json:"sessionId"`
		Kind    string `json:"kind"`
		Tmux    string `json:"tmux"`
		Status  string `json:"status"`
		Updated int64  `json:"statusUpdatedAt"`
	}
	data, err := io.ReadAll(io.LimitReader(f, limit))
	if err != nil || json.Unmarshal(data, &record) != nil || record.Kind != "interactive" || record.PID != pid || record.Session != p.AgentSessionRef || !strings.HasSuffix(record.Tmux, "."+p.PaneID) {
		return
	}
	var state AgentState
	switch record.Status {
	case "busy", "working", "running":
		state = AgentStateActive
	case "waiting":
		state = AgentStateWaiting
	case "idle":
		state = AgentStateIdle
	default:
		return
	}
	p.AgentState, p.AgentStateEpoch, p.AgentPID = state, record.Updated/1000, pid
}
