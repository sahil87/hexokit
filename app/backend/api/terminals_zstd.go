package api

import (
	"encoding/json"
	"log/slog"
	"os"
	"strings"

	"github.com/klauspost/compress/zstd"
)

// TerminalEncMode selects the server → client binary payload encoding on
// `/ws/terminals`.
type TerminalEncMode string

const (
	// TerminalEncZstd enables per-connection zstd compression when requested by
	// the client via `?enc=zstd` and acknowledged with `{"op":"hello","enc":"zstd"}`.
	TerminalEncZstd TerminalEncMode = "zstd"
	// TerminalEncNone disables compression even when the client requests
	// `?enc=zstd`, keeping raw `[u32 BE streamId][payload]` binary frames.
	TerminalEncNone TerminalEncMode = "none"
)

const (
	// terminalEncFlagRaw marks an uncompressed binary frame payload after
	// `enc=zstd` negotiation (`[u32 BE streamId][0x00][raw payload]`).
	terminalEncFlagRaw byte = 0x00
	// terminalEncFlagZstd marks a zstd-compressed binary frame payload after
	// `enc=zstd` negotiation (`[u32 BE streamId][0x01][zstd payload]`).
	terminalEncFlagZstd byte = 0x01

	// terminalZstdMinBytes skips compression on tiny interactive payloads
	// (single-keystroke echoes, cursor nudges) so echo latency incurs zero
	// compression overhead.
	terminalZstdMinBytes = 64

	// terminalZstdWindowSize caps per-connection encoder memory at 128 KiB.
	terminalZstdWindowSize = 128 << 10
)

type helloFrame struct {
	Op  string          `json:"op"`
	Enc TerminalEncMode `json:"enc"`
}

// ParseTerminalEncMode parses RK_TERMINAL_ENC into a TerminalEncMode.
// Empty string defaults to TerminalEncZstd (negotiated per socket via `?enc=zstd`).
func ParseTerminalEncMode(raw string) (TerminalEncMode, bool) {
	switch strings.TrimSpace(strings.ToLower(raw)) {
	case "", string(TerminalEncZstd):
		return TerminalEncZstd, true
	case string(TerminalEncNone):
		return TerminalEncNone, true
	default:
		return TerminalEncZstd, false
	}
}

func terminalEncModeFromEnv() TerminalEncMode {
	raw := os.Getenv("RK_TERMINAL_ENC")
	mode, ok := ParseTerminalEncMode(raw)
	if !ok {
		slog.Warn("invalid RK_TERMINAL_ENC value; defaulting to zstd", "value", raw)
		return TerminalEncZstd
	}
	return mode
}

// negotiateTerminalEnc resolves the effective per-connection binary encoding
// from the client's `?enc=` query parameter and the server's TerminalEncMode.
func negotiateTerminalEnc(queryEnc string, serverMode TerminalEncMode) TerminalEncMode {
	switch serverMode {
	case TerminalEncNone:
		return TerminalEncNone
	case TerminalEncZstd:
		if strings.EqualFold(strings.TrimSpace(queryEnc), string(TerminalEncZstd)) {
			return TerminalEncZstd
		}
		return TerminalEncNone
	default:
		return TerminalEncNone
	}
}

func mustMarshalHello(enc TerminalEncMode) []byte {
	b, _ := json.Marshal(helloFrame{Op: "hello", Enc: enc})
	return b
}

// terminalsZstdEncoder encodes server → client `/ws/terminals` binary frames
// on a single connection's writer goroutine. Not safe for concurrent use.
type terminalsZstdEncoder struct {
	enc     *zstd.Encoder
	scratch []byte
}

func newTerminalsZstdEncoder() (*terminalsZstdEncoder, error) {
	enc, err := zstd.NewWriter(
		nil,
		zstd.WithEncoderLevel(zstd.SpeedFastest),
		zstd.WithWindowSize(terminalZstdWindowSize),
		zstd.WithEncoderConcurrency(1),
	)
	if err != nil {
		return nil, err
	}
	return &terminalsZstdEncoder{enc: enc}, nil
}

// EncodeBinaryFrame wraps a raw `[u32 BE streamId][payload]` frame into the
// negotiated `[u32 BE streamId][u8 flag][payload]` wire envelope. Payloads
// `<= terminalZstdMinBytes` bypass compression (`flag = 0x00`), and chunks that
// do not shrink under zstd fall back to `flag = 0x00`.
//
// The returned slice aliases the encoder's internal scratch buffer and remains
// valid until the next EncodeBinaryFrame or Close call.
func (e *terminalsZstdEncoder) EncodeBinaryFrame(rawFrame []byte) []byte {
	if e == nil || len(rawFrame) < 4 {
		return rawFrame
	}
	payload := rawFrame[4:]
	if len(payload) <= terminalZstdMinBytes || e.enc == nil {
		return e.encodeRaw(rawFrame[:4], payload)
	}

	e.ensureHeader(rawFrame[:4], terminalEncFlagZstd)
	e.scratch = e.enc.EncodeAll(payload, e.scratch[:5])
	if len(e.scratch)-5 >= len(payload) {
		return e.encodeRaw(rawFrame[:4], payload)
	}
	return e.scratch
}

func (e *terminalsZstdEncoder) encodeRaw(streamHeader, payload []byte) []byte {
	need := 5 + len(payload)
	if cap(e.scratch) < need {
		e.scratch = make([]byte, need)
	} else {
		e.scratch = e.scratch[:need]
	}
	copy(e.scratch[:4], streamHeader)
	e.scratch[4] = terminalEncFlagRaw
	copy(e.scratch[5:], payload)
	return e.scratch
}

func (e *terminalsZstdEncoder) ensureHeader(streamHeader []byte, flag byte) {
	if cap(e.scratch) < 5 {
		e.scratch = make([]byte, 5)
	} else {
		e.scratch = e.scratch[:5]
	}
	copy(e.scratch[:4], streamHeader)
	e.scratch[4] = flag
}

// Close releases the underlying zstd encoder resources. Safe to call repeatedly.
func (e *terminalsZstdEncoder) Close() {
	if e == nil {
		return
	}
	if e.enc != nil {
		_ = e.enc.Close()
		e.enc = nil
	}
	e.scratch = nil
}
