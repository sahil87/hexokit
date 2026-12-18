package tmuxmux

import (
	"context"
	"encoding/json"
	"sync"
	"sync/atomic"
)

const streamEventChanCap = 64

type openResult struct {
	info OpenedInfo
	err  error
}

// StreamHandle represents one virtual client stream multiplexed over a
// persistent tmux stream-mux pipe connection.
type StreamHandle struct {
	conn *muxConn
	id   uint32

	infoMu     sync.RWMutex
	clientName string
	session    string
	windowID   string

	openOnce sync.Once
	openCh   chan openResult

	switchMu     sync.Mutex
	switchNotify chan openResult

	creditMu     sync.Mutex
	unackedBytes uint32

	// Unbounded per-stream queue drained by pumpLoop into events so the single
	// mux reader goroutine never blocks on a stalled or flooding stream even
	// when frames are small. Memory stays bounded by tmux's per-stream credit.
	pendingMu   sync.Mutex
	pending     []StreamEvent
	pendingEOF  bool
	pendingWake chan struct{}
	events      chan StreamEvent

	closedLocally atomic.Bool
	closeOnce     sync.Once
	stopPump      chan struct{}
}

func newStreamHandle(conn *muxConn) *StreamHandle {
	st := &StreamHandle{
		conn:        conn,
		openCh:      make(chan openResult, 1),
		pendingWake: make(chan struct{}, 1),
		events:      make(chan StreamEvent, streamEventChanCap),
		stopPump:    make(chan struct{}),
	}
	go st.pumpLoop()
	return st
}

func (h *StreamHandle) pumpLoop() {
	defer close(h.events)
	for {
		h.pendingMu.Lock()
		if len(h.pending) == 0 {
			eof := h.pendingEOF
			h.pendingMu.Unlock()
			if eof {
				return
			}
			select {
			case <-h.pendingWake:
				continue
			case <-h.stopPump:
				return
			}
		}
		batch := h.pending
		h.pending = nil
		eof := h.pendingEOF
		h.pendingMu.Unlock()

		for _, ev := range batch {
			select {
			case h.events <- ev:
			case <-h.stopPump:
				return
			}
		}
		if eof {
			return
		}
	}
}

func (h *StreamHandle) signalPump() {
	select {
	case h.pendingWake <- struct{}{}:
	default:
	}
}

func (h *StreamHandle) deliverOpened(info OpenedInfo) {
	h.infoMu.Lock()
	h.clientName = info.ClientName
	h.session = info.Session
	h.windowID = info.WindowID
	h.infoMu.Unlock()

	isInitial := false
	h.openOnce.Do(func() {
		isInitial = true
		h.openCh <- openResult{info: info}
	})
	if isInitial {
		return
	}

	h.pendingMu.Lock()
	if !h.pendingEOF {
		copied := info
		h.pending = append(h.pending, StreamEvent{Opened: &copied})
	}
	h.pendingMu.Unlock()
	h.signalPump()

	h.notifySwitchWaiter(openResult{info: info})
}

func (h *StreamHandle) deliverData(data []byte) {
	buf := make([]byte, len(data))
	copy(buf, data)

	h.pendingMu.Lock()
	if !h.pendingEOF {
		h.pending = append(h.pending, StreamEvent{Data: buf})
	}
	h.pendingMu.Unlock()
	h.signalPump()
}

func (h *StreamHandle) deliverClosed(info ClosedInfo) {
	closedErr := &ClosedError{Code: info.Code, Reason: info.Reason}
	h.openOnce.Do(func() {
		h.openCh <- openResult{err: closedErr}
	})

	h.pendingMu.Lock()
	if !h.pendingEOF {
		h.pendingEOF = true
		copied := info
		h.pending = append(h.pending, StreamEvent{Closed: &copied})
	}
	h.pendingMu.Unlock()
	h.signalPump()

	h.notifySwitchWaiter(openResult{err: closedErr})
}

func (h *StreamHandle) notifySwitchWaiter(res openResult) {
	h.switchMu.Lock()
	ch := h.switchNotify
	h.switchNotify = nil
	h.switchMu.Unlock()
	if ch != nil {
		select {
		case ch <- res:
		default:
		}
	}
}

// ID returns the mux-scoped stream identifier (>= 1).
func (h *StreamHandle) ID() uint32 {
	return h.id
}

// ClientName returns tmux's virtual client name (e.g. "mux-1234-7") from OP_OPENED.
func (h *StreamHandle) ClientName() string {
	h.infoMu.RLock()
	defer h.infoMu.RUnlock()
	return h.clientName
}

// Session returns the resolved tmux session name from the latest OP_OPENED.
func (h *StreamHandle) Session() string {
	h.infoMu.RLock()
	defer h.infoMu.RUnlock()
	return h.session
}

// WindowID returns the resolved window ID from the latest OP_OPENED.
func (h *StreamHandle) WindowID() string {
	h.infoMu.RLock()
	defer h.infoMu.RUnlock()
	return h.windowID
}

// Events returns an ordered stream of post-open events (Opened for in-place
// switches, Data, and Closed). The channel is closed when the stream terminates.
func (h *StreamHandle) Events() <-chan StreamEvent {
	return h.events
}

// Write sends raw terminal input bytes as OP_DATA frames, chunking at MaxFramePayload.
func (h *StreamHandle) Write(data []byte) error {
	if len(data) == 0 {
		return nil
	}
	if h.closedLocally.Load() {
		return ErrConnClosed
	}
	for len(data) > 0 {
		n := len(data)
		if n > MaxFramePayload {
			n = MaxFramePayload
		}
		if err := h.conn.writeFrame(OpDataIn, h.id, data[:n]); err != nil {
			return err
		}
		data = data[n:]
	}
	return nil
}

// Resize sends OP_RESIZE with [u16 BE cols][u16 BE rows].
func (h *StreamHandle) Resize(cols, rows uint16) error {
	if cols == 0 || rows == 0 {
		return nil
	}
	if h.closedLocally.Load() {
		return ErrConnClosed
	}
	payload := encodeResizePayload(cols, rows)
	return h.conn.writeFrame(OpResize, h.id, payload[:])
}

// AckBytes records n drained output bytes and sends a batched OP_CREDIT frame
// once unacknowledged drained bytes reach CreditBatchThreshold (16 KiB).
func (h *StreamHandle) AckBytes(n uint32) {
	if n == 0 || h.closedLocally.Load() {
		return
	}
	h.creditMu.Lock()
	if h.closedLocally.Load() {
		h.creditMu.Unlock()
		return
	}
	h.unackedBytes += n
	if h.unackedBytes < CreditBatchThreshold {
		h.creditMu.Unlock()
		return
	}
	add := h.unackedBytes
	h.unackedBytes = 0
	h.creditMu.Unlock()

	payload := encodeCreditPayload(add)
	_ = h.conn.writeFrame(OpCredit, h.id, payload[:])
}

// SwitchAsync sends OP_SWITCH without waiting for OP_OPENED; the resulting
// OP_OPENED (or OP_CLOSED) flows strictly in wire order through Events().
func (h *StreamHandle) SwitchAsync(req SwitchReq) error {
	if h.closedLocally.Load() {
		return ErrConnClosed
	}
	payload, err := json.Marshal(switchPayloadJSON(req))
	if err != nil {
		return err
	}
	return h.conn.writeFrame(OpSwitch, h.id, payload)
}

// Switch sends OP_SWITCH and waits for the acknowledging OP_OPENED (or OP_CLOSED).
func (h *StreamHandle) Switch(ctx context.Context, req SwitchReq) (OpenedInfo, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if h.closedLocally.Load() {
		return OpenedInfo{}, ErrConnClosed
	}
	payload, err := json.Marshal(switchPayloadJSON(req))
	if err != nil {
		return OpenedInfo{}, err
	}

	ch := make(chan openResult, 1)
	h.switchMu.Lock()
	h.switchNotify = ch
	h.switchMu.Unlock()

	if err := h.conn.writeFrame(OpSwitch, h.id, payload); err != nil {
		h.switchMu.Lock()
		if h.switchNotify == ch {
			h.switchNotify = nil
		}
		h.switchMu.Unlock()
		return OpenedInfo{}, err
	}

	select {
	case res := <-ch:
		return res.info, res.err
	case <-h.stopPump:
		return OpenedInfo{}, ErrConnClosed
	case <-ctx.Done():
		h.switchMu.Lock()
		if h.switchNotify == ch {
			h.switchNotify = nil
		}
		h.switchMu.Unlock()
		return OpenedInfo{}, ctx.Err()
	}
}

// Close idempotently unregisters the stream, sends OP_CLOSE, and stops its event pump.
func (h *StreamHandle) Close() error {
	var err error
	h.closeOnce.Do(func() {
		h.closedLocally.Store(true)
		close(h.stopPump)
		h.notifySwitchWaiter(openResult{err: ErrConnClosed})
		h.conn.removeStream(h.id, h)
		if !h.conn.isDead() {
			err = h.conn.writeFrame(OpClose, h.id, nil)
		}
	})
	return err
}
