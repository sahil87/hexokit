package tmuxmux

import (
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"time"
)

const (
	// FrameHeaderSize is the 9-byte big-endian wire header:
	// [u8 op][u32 BE stream_id][u32 BE payload_len].
	FrameHeaderSize = 9

	// DefaultInitialCredit is the per-stream flow-control budget sent on OP_OPEN
	// (matches STREAM_MUX_DEFAULT_CREDIT in shllai/tmux stream-mux.c).
	DefaultInitialCredit uint32 = 65536

	// CreditBatchThreshold is the drained-byte threshold before emitting OP_CREDIT.
	CreditBatchThreshold uint32 = 16384

	// MaxFramePayload is the 1 MiB wire payload bound in both directions.
	MaxFramePayload = 1 << 20

	// MaxPingPayload caps OP_PING / OP_PONG opaque payloads (stream-mux.c bound).
	MaxPingPayload = 64

	// HelloTimeout bounds the initial OP_HELLO handshake after spawning stream-mux.
	HelloTimeout = 2 * time.Second
)

// Wire opcodes (Frozen Contract A v1).
const (
	OpOpen   uint8 = 0x01
	OpSwitch uint8 = 0x02
	OpDataIn uint8 = 0x03
	OpResize uint8 = 0x04
	OpClose  uint8 = 0x05
	OpCredit uint8 = 0x06
	OpPing   uint8 = 0x07

	OpHello   uint8 = 0x80
	OpOpened  uint8 = 0x81
	OpDataOut uint8 = 0x82
	OpClosed  uint8 = 0x83
	OpPong    uint8 = 0x84
)

var (
	// ErrFrameTooLarge is returned when an inbound or outbound frame exceeds MaxFramePayload.
	ErrFrameTooLarge = errors.New("tmuxmux: frame payload exceeds 1 MiB limit")
	// ErrInvalidHello is returned when OP_HELLO is missing, malformed, or uses an unsupported version.
	ErrInvalidHello = errors.New("tmuxmux: invalid OP_HELLO handshake")
	// ErrPoolDisabled is returned when Open is called on a disabled Pool.
	ErrPoolDisabled = errors.New("tmuxmux: pool is disabled")
	// ErrConnClosed is returned when operating on a closed mux connection or stream.
	ErrConnClosed = errors.New("tmuxmux: connection closed")
)

// OpenReq configures an OP_OPEN virtual client attach on a tmux window.
type OpenReq struct {
	WindowID      string
	Cols          uint16
	Rows          uint16
	Isolate       bool
	NoSelect      bool
	Term          string
	InitialCredit uint32
}

// SwitchReq retargets an existing virtual client in place via OP_SWITCH.
type SwitchReq struct {
	WindowID string
	Cols     uint16
	Rows     uint16
	Isolate  bool
	NoSelect bool
}

// HelloInfo records the server handshake metadata from OP_HELLO.
type HelloInfo struct {
	V        int      `json:"v"`
	PID      int      `json:"pid"`
	MuxPID   int      `json:"mux_pid"`
	Features []string `json:"features"`
}

// OpenedInfo carries the JSON payload of OP_OPENED.
type OpenedInfo struct {
	Session    string `json:"session"`
	WindowID   string `json:"window_id"`
	ClientName string `json:"client_name"`
}

// ClosedInfo carries the JSON payload of OP_CLOSED.
type ClosedInfo struct {
	Code   int    `json:"code"`
	Reason string `json:"reason"`
}

// ClosedError is returned by Pool.Open when the mux peer rejects or closes the
// stream before OP_OPENED arrives.
type ClosedError struct {
	Code   int
	Reason string
}

func (e *ClosedError) Error() string {
	if e.Reason == "" {
		return fmt.Sprintf("tmuxmux: stream closed (%d)", e.Code)
	}
	return fmt.Sprintf("tmuxmux: stream closed (%d): %s", e.Code, e.Reason)
}

// StreamEvent is delivered in strict wire order on (*StreamHandle).Events().
// Exactly one field is populated per event.
type StreamEvent struct {
	Opened *OpenedInfo
	Data   []byte
	Closed *ClosedInfo
}

type openPayloadJSON struct {
	WindowID      string `json:"window_id"`
	Cols          uint16 `json:"cols,omitempty"`
	Rows          uint16 `json:"rows,omitempty"`
	Isolate       bool   `json:"isolate,omitempty"`
	NoSelect      bool   `json:"no_select,omitempty"`
	Term          string `json:"term,omitempty"`
	InitialCredit uint32 `json:"initial_credit"`
}

type switchPayloadJSON struct {
	WindowID string `json:"window_id"`
	Cols     uint16 `json:"cols,omitempty"`
	Rows     uint16 `json:"rows,omitempty"`
	Isolate  bool   `json:"isolate,omitempty"`
	NoSelect bool   `json:"no_select,omitempty"`
}

func encodeFrameHeader(dst []byte, op uint8, streamID, payloadLen uint32) {
	dst[0] = op
	binary.BigEndian.PutUint32(dst[1:5], streamID)
	binary.BigEndian.PutUint32(dst[5:9], payloadLen)
}

func writeFrame(w io.Writer, op uint8, streamID uint32, payload []byte) error {
	if len(payload) > MaxFramePayload {
		return ErrFrameTooLarge
	}
	buf := make([]byte, FrameHeaderSize+len(payload))
	encodeFrameHeader(buf[:FrameHeaderSize], op, streamID, uint32(len(payload)))
	if len(payload) > 0 {
		copy(buf[FrameHeaderSize:], payload)
	}
	return writeFull(w, buf)
}

func writeFull(w io.Writer, buf []byte) error {
	for len(buf) > 0 {
		n, err := w.Write(buf)
		if n > 0 {
			buf = buf[n:]
		}
		if err != nil {
			return err
		}
		if n == 0 {
			return io.ErrShortWrite
		}
	}
	return nil
}

func readFrame(r io.Reader) (op uint8, streamID uint32, payload []byte, err error) {
	var hdr [FrameHeaderSize]byte
	if _, err := io.ReadFull(r, hdr[:]); err != nil {
		return 0, 0, nil, err
	}
	op = hdr[0]
	streamID = binary.BigEndian.Uint32(hdr[1:5])
	payloadLen := binary.BigEndian.Uint32(hdr[5:9])
	if payloadLen > MaxFramePayload {
		return 0, 0, nil, ErrFrameTooLarge
	}
	if payloadLen == 0 {
		return op, streamID, nil, nil
	}
	payload = make([]byte, payloadLen)
	if _, err := io.ReadFull(r, payload); err != nil {
		return 0, 0, nil, err
	}
	return op, streamID, payload, nil
}

func encodeResizePayload(cols, rows uint16) [4]byte {
	var buf [4]byte
	binary.BigEndian.PutUint16(buf[0:2], cols)
	binary.BigEndian.PutUint16(buf[2:4], rows)
	return buf
}

func encodeCreditPayload(addBytes uint32) [4]byte {
	var buf [4]byte
	binary.BigEndian.PutUint32(buf[:], addBytes)
	return buf
}
