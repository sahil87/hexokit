package api

import (
	"bytes"
	"crypto/rand"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
	"github.com/klauspost/compress/zstd"
)

func TestParseTerminalEncMode(t *testing.T) {
	cases := []struct {
		raw  string
		want TerminalEncMode
		ok   bool
	}{
		{"", TerminalEncZstd, true},
		{"   ", TerminalEncZstd, true},
		{"zstd", TerminalEncZstd, true},
		{"ZSTD", TerminalEncZstd, true},
		{"none", TerminalEncNone, true},
		{" NONE ", TerminalEncNone, true},
		{"gzip", TerminalEncZstd, false},
		{"brotli", TerminalEncZstd, false},
	}
	for _, tc := range cases {
		got, ok := ParseTerminalEncMode(tc.raw)
		if got != tc.want || ok != tc.ok {
			t.Errorf("ParseTerminalEncMode(%q) = (%q, %v), want (%q, %v)", tc.raw, got, ok, tc.want, tc.ok)
		}
	}
}

func TestNegotiateTerminalEnc(t *testing.T) {
	cases := []struct {
		query  string
		server TerminalEncMode
		want   TerminalEncMode
	}{
		{"zstd", TerminalEncZstd, TerminalEncZstd},
		{"ZSTD", TerminalEncZstd, TerminalEncZstd},
		{"", TerminalEncZstd, TerminalEncNone},
		{"none", TerminalEncZstd, TerminalEncNone},
		{"gzip", TerminalEncZstd, TerminalEncNone},
		{"zstd", TerminalEncNone, TerminalEncNone},
		{"", TerminalEncNone, TerminalEncNone},
	}
	for _, tc := range cases {
		if got := negotiateTerminalEnc(tc.query, tc.server); got != tc.want {
			t.Errorf("negotiateTerminalEnc(%q, %q) = %q, want %q", tc.query, tc.server, got, tc.want)
		}
	}
}

func buildRawBinaryFrame(streamID uint32, payload []byte) []byte {
	frame := make([]byte, 4+len(payload))
	binary.BigEndian.PutUint32(frame[:4], streamID)
	copy(frame[4:], payload)
	return frame
}

func decodeNegotiatedFrame(t *testing.T, dec *zstd.Decoder, frame []byte) (uint32, byte, []byte) {
	t.Helper()
	if len(frame) < 5 {
		t.Fatalf("negotiated frame too short: %d bytes", len(frame))
	}
	id := binary.BigEndian.Uint32(frame[:4])
	flag := frame[4]
	switch flag {
	case terminalEncFlagRaw:
		return id, flag, append([]byte(nil), frame[5:]...)
	case terminalEncFlagZstd:
		out, err := dec.DecodeAll(frame[5:], nil)
		if err != nil {
			t.Fatalf("zstd decode failed: %v", err)
		}
		return id, flag, out
	default:
		t.Fatalf("unexpected encoding flag: 0x%02x", flag)
		return 0, 0, nil
	}
}

func makeANSITUIPayload(frameIdx int, rows int) []byte {
	var b strings.Builder
	fmt.Fprintf(&b, "\x1b[?2026h\x1b[H\x1b[38;5;46mHexoKit TUI Frame %04d\x1b[0m\x1b[K\r\n", frameIdx)
	for r := 0; r < rows; r++ {
		fmt.Fprintf(&b, "\x1b[%d;1H\x1b[38;5;%dm[%02d]\x1b[0m worker-%02d | status: running | cpu: 12.4%% | mem: 148MiB | branch: hexokit-perf\x1b[K",
			r+2, 30+(r%8), r, r%8)
	}
	b.WriteString("\x1b[?2026l")
	return []byte(b.String())
}

func TestTerminalsZstdEncoder_RoundTripAndSmallFrameBypass(t *testing.T) {
	enc, err := newTerminalsZstdEncoder()
	if err != nil {
		t.Fatalf("newTerminalsZstdEncoder: %v", err)
	}
	defer enc.Close()

	dec, err := zstd.NewReader(nil)
	if err != nil {
		t.Fatalf("zstd.NewReader: %v", err)
	}
	defer dec.Close()

	sizes := []int{0, 1, 16, 63, 64, 65, 256, 4096, 16384, 65536}
	for i, sz := range sizes {
		payload := bytes.Repeat([]byte("A\x1b[32mB"), (sz/7)+1)[:sz]
		streamID := uint32(i + 1)
		encoded := enc.EncodeBinaryFrame(buildRawBinaryFrame(streamID, payload))
		gotID, flag, decoded := decodeNegotiatedFrame(t, dec, encoded)

		if gotID != streamID {
			t.Fatalf("size=%d: streamID=%d, want %d", sz, gotID, streamID)
		}
		if sz <= terminalZstdMinBytes {
			if flag != terminalEncFlagRaw {
				t.Fatalf("size=%d: flag=0x%02x, want raw bypass 0x%02x", sz, flag, terminalEncFlagRaw)
			}
			if len(encoded) != 5+sz {
				t.Fatalf("size=%d: encoded len=%d, want %d", sz, len(encoded), 5+sz)
			}
		} else {
			if flag != terminalEncFlagZstd {
				t.Fatalf("size=%d: flag=0x%02x, want zstd 0x%02x", sz, flag, terminalEncFlagZstd)
			}
			if len(encoded)-5 >= sz {
				t.Fatalf("size=%d: compressed len=%d did not shrink below %d", sz, len(encoded)-5, sz)
			}
		}
		if !bytes.Equal(decoded, payload) {
			t.Fatalf("size=%d: decoded payload mismatch", sz)
		}
	}
}

func TestTerminalsZstdEncoder_IncompressibleFallbackAndEdgeCases(t *testing.T) {
	enc, err := newTerminalsZstdEncoder()
	if err != nil {
		t.Fatalf("newTerminalsZstdEncoder: %v", err)
	}

	// High-entropy random bytes > 64 B should fall back to raw flag 0x00 when
	// zstd output is not smaller than raw input.
	randomPayload := make([]byte, 512)
	if _, err := rand.Read(randomPayload); err != nil {
		t.Fatalf("rand.Read: %v", err)
	}
	encoded := enc.EncodeBinaryFrame(buildRawBinaryFrame(9, randomPayload))
	if len(encoded) != 5+len(randomPayload) || encoded[4] != terminalEncFlagRaw {
		t.Fatalf("incompressible payload should fall back to raw: flag=0x%02x len=%d", encoded[4], len(encoded))
	}
	if !bytes.Equal(encoded[5:], randomPayload) {
		t.Fatal("incompressible raw fallback bytes mismatch")
	}

	// Short/malformed frames (< 4 bytes) must not panic.
	short := []byte{1, 2, 3}
	if got := enc.EncodeBinaryFrame(short); !bytes.Equal(got, short) {
		t.Fatalf("short frame altered: got %x, want %x", got, short)
	}

	// Nil receiver must not panic.
	var nilEnc *terminalsZstdEncoder
	raw := buildRawBinaryFrame(1, []byte("ok"))
	if got := nilEnc.EncodeBinaryFrame(raw); !bytes.Equal(got, raw) {
		t.Fatalf("nil encoder altered frame")
	}
	nilEnc.Close()

	// Double Close and post-Close encode must remain safe.
	enc.Close()
	enc.Close()
	postClose := enc.EncodeBinaryFrame(buildRawBinaryFrame(3, bytes.Repeat([]byte("z"), 128)))
	if len(postClose) != 5+128 || postClose[4] != terminalEncFlagRaw {
		t.Fatalf("post-Close encode should fall back to raw: flag=0x%02x len=%d", postClose[4], len(postClose))
	}
}

func TestTerminalsZstdEncoder_MultiStreamANSITUICompressionRatio(t *testing.T) {
	enc, err := newTerminalsZstdEncoder()
	if err != nil {
		t.Fatalf("newTerminalsZstdEncoder: %v", err)
	}
	defer enc.Close()

	dec, err := zstd.NewReader(nil)
	if err != nil {
		t.Fatalf("zstd.NewReader: %v", err)
	}
	defer dec.Close()

	var totalRaw, totalWire int
	for i := 0; i < 60; i++ {
		streamID := uint32((i % 4) + 1)
		payload := makeANSITUIPayload(i, 40)
		encoded := enc.EncodeBinaryFrame(buildRawBinaryFrame(streamID, payload))
		gotID, flag, decoded := decodeNegotiatedFrame(t, dec, encoded)
		if gotID != streamID || flag != terminalEncFlagZstd {
			t.Fatalf("frame %d: gotID=%d flag=0x%02x", i, gotID, flag)
		}
		if !bytes.Equal(decoded, payload) {
			t.Fatalf("frame %d: decoded mismatch", i)
		}
		totalRaw += len(payload)
		totalWire += len(encoded)
	}
	ratio := float64(totalRaw) / float64(totalWire)
	if ratio < 4.0 {
		t.Fatalf("multi-stream ANSI TUI compression ratio = %.2fx (raw=%d wire=%d), want >= 4.0x", ratio, totalRaw, totalWire)
	}
}

func TestTerminalsWS_ZstdNegotiationAndFallback(t *testing.T) {
	server, _, win0ID, _ := withTerminalsTmux(t)
	ts := terminalsServerWithProdTmux(t)
	defer ts.Close()

	httpURL, err := url.Parse(ts.URL)
	if err != nil {
		t.Fatalf("parse URL: %v", err)
	}

	t.Run("?enc=zstd emits hello first and encodes binary output", func(t *testing.T) {
		t.Setenv("RK_TERMINAL_ENC", "zstd")
		wsURL := url.URL{Scheme: "ws", Host: httpURL.Host, Path: "/ws/terminals", RawQuery: "relay=legacy&enc=zstd"}
		conn, _, err := websocket.DefaultDialer.Dial(wsURL.String(), nil)
		if err != nil {
			t.Fatalf("dial ?enc=zstd: %v", err)
		}
		defer conn.Close()

		// First frame on the wire MUST be {"op":"hello","enc":"zstd"}.
		conn.SetReadDeadline(time.Now().Add(2 * time.Second))
		mt, msg, err := conn.ReadMessage()
		if err != nil {
			t.Fatalf("read hello: %v", err)
		}
		if mt != websocket.TextMessage {
			t.Fatalf("first frame type = %d, want text", mt)
		}
		var hello helloFrame
		if err := json.Unmarshal(msg, &hello); err != nil {
			t.Fatalf("unmarshal hello %q: %v", msg, err)
		}
		if hello.Op != "hello" || hello.Enc != TerminalEncZstd {
			t.Fatalf("hello = %+v, want {Op:hello Enc:zstd}", hello)
		}

		dec, err := zstd.NewReader(nil)
		if err != nil {
			t.Fatalf("zstd.NewReader: %v", err)
		}
		defer dec.Close()

		openStream(t, conn, 1, server, win0ID, 80, 24)
		var out bytes.Buffer
		sawOpened := false
		sawZstdFlag := false
		deadline := time.Now().Add(5 * time.Second)
		for time.Now().Before(deadline) && !bytes.Contains(out.Bytes(), []byte("WINDOW_ZERO")) {
			conn.SetReadDeadline(time.Now().Add(500 * time.Millisecond))
			mt, msg, err := conn.ReadMessage()
			if err != nil {
				continue
			}
			if mt == websocket.TextMessage {
				var f openedFrame
				if json.Unmarshal(msg, &f) == nil && f.Op == "opened" && f.ID == 1 {
					sawOpened = true
				}
			} else if mt == websocket.BinaryMessage {
				id, flag, decoded := decodeNegotiatedFrame(t, dec, msg)
				if id == 1 {
					if flag == terminalEncFlagZstd {
						sawZstdFlag = true
					}
					out.Write(decoded)
				}
			}
		}
		if !sawOpened || !bytes.Contains(out.Bytes(), []byte("WINDOW_ZERO")) {
			t.Fatalf("zstd stream open failed: sawOpened=%v sawZstd=%v out=%q", sawOpened, sawZstdFlag, out.String())
		}

		// Trigger a multi-kilobyte burst so at least one zstd-compressed frame is
		// guaranteed to cross the wire on this live connection.
		cmd := "printf 'ZSTD_BURST_%.0s' $(seq 1 80); echo ZSTD_DONE\r"
		if err := conn.WriteMessage(websocket.BinaryMessage, buildRawBinaryFrame(1, []byte(cmd))); err != nil {
			t.Fatalf("write input: %v", err)
		}
		burstDeadline := time.Now().Add(5 * time.Second)
		for time.Now().Before(burstDeadline) && !bytes.Contains(out.Bytes(), []byte("ZSTD_DONE")) {
			conn.SetReadDeadline(time.Now().Add(500 * time.Millisecond))
			mt, msg, err := conn.ReadMessage()
			if err != nil {
				continue
			}
			if mt == websocket.BinaryMessage {
				id, flag, decoded := decodeNegotiatedFrame(t, dec, msg)
				if id == 1 {
					if flag == terminalEncFlagZstd {
						sawZstdFlag = true
					}
					out.Write(decoded)
				}
			}
		}
		if !bytes.Contains(out.Bytes(), []byte("ZSTD_DONE")) || !sawZstdFlag {
			t.Fatalf("expected compressed burst frame: sawDone=%v sawZstdFlag=%v",
				bytes.Contains(out.Bytes(), []byte("ZSTD_DONE")), sawZstdFlag)
		}
	})

	t.Run("RK_TERMINAL_ENC=none disables negotiation even when client requests ?enc=zstd", func(t *testing.T) {
		t.Setenv("RK_TERMINAL_ENC", "none")
		wsURL := url.URL{Scheme: "ws", Host: httpURL.Host, Path: "/ws/terminals", RawQuery: "relay=legacy&enc=zstd"}
		conn, _, err := websocket.DefaultDialer.Dial(wsURL.String(), nil)
		if err != nil {
			t.Fatalf("dial with RK_TERMINAL_ENC=none: %v", err)
		}
		defer conn.Close()

		openStream(t, conn, 2, server, win0ID, 80, 24)
		var out bytes.Buffer
		sawOpened := false
		deadline := time.Now().Add(5 * time.Second)
		for time.Now().Before(deadline) && !bytes.Contains(out.Bytes(), []byte("WINDOW_ZERO")) {
			conn.SetReadDeadline(time.Now().Add(500 * time.Millisecond))
			mt, msg, err := conn.ReadMessage()
			if err != nil {
				continue
			}
			if mt == websocket.TextMessage {
				var ctl struct {
					Op string `json:"op"`
					ID uint32 `json:"id"`
				}
				if json.Unmarshal(msg, &ctl) == nil {
					if ctl.Op == "hello" {
						t.Fatalf("unexpected hello frame when RK_TERMINAL_ENC=none: %s", msg)
					}
					if ctl.Op == "opened" && ctl.ID == 2 {
						sawOpened = true
					}
				}
			} else if mt == websocket.BinaryMessage && len(msg) >= 4 && binary.BigEndian.Uint32(msg[:4]) == 2 {
				out.Write(msg[4:])
			}
		}
		if !sawOpened || !bytes.Contains(out.Bytes(), []byte("WINDOW_ZERO")) {
			t.Fatalf("uncompressed fallback failed: sawOpened=%v out=%q", sawOpened, out.String())
		}
	})
}

func TestTerminalsZstd_DrainReadyCreditsUncompressedBytes(t *testing.T) {
	enc, err := newTerminalsZstdEncoder()
	if err != nil {
		t.Fatalf("newTerminalsZstdEncoder: %v", err)
	}
	defer enc.Close()

	payload := makeANSITUIPayload(1, 30)
	rawFrame := buildRawBinaryFrame(1, payload)

	var writtenWireLen int
	var gotCredit uint32
	st := &stream{
		id:     1,
		queue:  make(chan outFrame, 4),
		closed: make(chan struct{}),
	}
	tc := &terminalsConn{
		streams: map[uint32]*stream{1: st},
		wake:    make(chan struct{}, 1),
		done:    make(chan struct{}),
		writeFrame: func(f outFrame) error {
			encoded := enc.EncodeBinaryFrame(f.data)
			writtenWireLen = len(encoded)
			gotCredit = f.creditBytes
			return nil
		},
	}

	st.queue <- outFrame{data: rawFrame, creditBytes: uint32(len(payload))}
	wrote, err := tc.drainReady()
	if err != nil || !wrote {
		t.Fatalf("drainReady() = (%v, %v), want (true, nil)", wrote, err)
	}
	if int(gotCredit) != len(payload) {
		t.Fatalf("creditBytes = %d, want uncompressed payload len %d", gotCredit, len(payload))
	}
	if writtenWireLen >= len(payload) {
		t.Fatalf("expected compressed wire len (%d) < raw payload len (%d)", writtenWireLen, len(payload))
	}
}

func TestTerminalsWS_DrainReadyCoalescesSub4KiBBulkAndPreservesOrderAndCredits(t *testing.T) {
	enc, err := newTerminalsZstdEncoder()
	if err != nil {
		t.Fatalf("newTerminalsZstdEncoder: %v", err)
	}
	defer enc.Close()

	var written []outFrame
	st := &stream{
		id:     7,
		queue:  make(chan outFrame, 8),
		closed: make(chan struct{}),
	}
	tc := &terminalsConn{
		streams: map[uint32]*stream{7: st},
		wake:    make(chan struct{}, 1),
		done:    make(chan struct{}),
		writeFrame: func(f outFrame) error {
			written = append(written, f)
			return nil
		},
	}

	// 1. Enqueue three ~2 KiB ANSI TUI frames followed by a short 12 B echo
	//    and a control frame: the three bulk frames coalesce into one <= 8 KiB
	//    frame with summed creditBytes, while the short echo and control frame
	//    remain strictly ordered after them (parked via st.peeked).
	p1 := makeANSITUIPayload(1, 20)
	p2 := makeANSITUIPayload(2, 20)
	p3 := makeANSITUIPayload(3, 20)
	shortEcho := []byte("echo-reply!\n")
	ctrlClose := []byte(`{"op":"closed","id":7,"code":1000}`)

	st.queue <- outFrame{data: buildRawBinaryFrame(7, p1), creditBytes: uint32(len(p1))}
	st.queue <- outFrame{data: buildRawBinaryFrame(7, p2), creditBytes: uint32(len(p2))}
	st.queue <- outFrame{data: buildRawBinaryFrame(7, p3), creditBytes: uint32(len(p3))}
	st.queue <- outFrame{data: buildRawBinaryFrame(7, shortEcho), creditBytes: uint32(len(shortEcho))}
	st.queue <- outFrame{control: ctrlClose}

	wrote, err := tc.drainReady()
	if err != nil || !wrote {
		t.Fatalf("first drainReady() = (%v, %v), want (true, nil)", wrote, err)
	}
	if len(written) != 1 {
		t.Fatalf("first drainReady wrote %d frames, want 1 coalesced bulk frame", len(written))
	}
	wantBulk := append(append(append([]byte{}, p1...), p2...), p3...)
	if !bytes.Equal(written[0].data[4:], wantBulk) {
		t.Fatalf("coalesced payload mismatch: got %d bytes, want %d", len(written[0].data)-4, len(wantBulk))
	}
	if int(written[0].creditBytes) != len(wantBulk) {
		t.Fatalf("coalesced creditBytes = %d, want %d", written[0].creditBytes, len(wantBulk))
	}
	// Coalesced bulk compresses with zstd (flag 0x01) and shrinks substantially.
	encodedBulk := enc.EncodeBinaryFrame(written[0].data)
	if encodedBulk[4] != terminalEncFlagZstd || len(encodedBulk) >= len(wantBulk)/5 {
		t.Fatalf("coalesced bulk encoding: flag=0x%02x wire=%d raw=%d", encodedBulk[4], len(encodedBulk), len(wantBulk))
	}

	// Second pass drains the peeked short echo (bypasses zstd <= 64 B) and control frame in FIFO order.
	wrote, err = tc.drainReady()
	if err != nil || !wrote {
		t.Fatalf("second drainReady() = (%v, %v), want (true, nil)", wrote, err)
	}
	if len(written) != 3 {
		t.Fatalf("after second drainReady wrote %d frames, want 3", len(written))
	}
	if !bytes.Equal(written[1].data[4:], shortEcho) {
		t.Fatalf("frame[1] = %q, want short echo %q", written[1].data[4:], shortEcho)
	}
	encodedShort := enc.EncodeBinaryFrame(written[1].data)
	if encodedShort[4] != terminalEncFlagRaw || !bytes.Equal(encodedShort[5:], shortEcho) {
		t.Fatalf("small-frame bypass failed on trailing echo: flag=0x%02x", encodedShort[4])
	}
	if !bytes.Equal(written[2].control, ctrlClose) {
		t.Fatalf("frame[2] control = %q, want %q", written[2].control, ctrlClose)
	}

	// 2. Full 4096 B bulk frames are NOT merged so round-robin quantum stays bounded.
	written = nil
	fullA := bytes.Repeat([]byte("A"), streamFrameSize)
	fullB := bytes.Repeat([]byte("B"), streamFrameSize)
	st.queue <- outFrame{data: buildRawBinaryFrame(7, fullA), creditBytes: uint32(len(fullA))}
	st.queue <- outFrame{data: buildRawBinaryFrame(7, fullB), creditBytes: uint32(len(fullB))}
	wrote, err = tc.drainReady()
	if err != nil || !wrote {
		t.Fatalf("full-frame drainReady() = (%v, %v), want (true, nil)", wrote, err)
	}
	if len(written) != 1 || !bytes.Equal(written[0].data[4:], fullA) {
		t.Fatalf("full 4KiB frame should not coalesce: got %d frames len=%d", len(written), len(written[0].data)-4)
	}
}
