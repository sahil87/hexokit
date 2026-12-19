package tmuxmux

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

type fakePeer struct {
	c2pR *io.PipeReader
	c2pW *io.PipeWriter
	p2cR *io.PipeReader
	p2cW *io.PipeWriter

	writeMu sync.Mutex
	closed  atomic.Bool
}

func newFakePeer() (*fakePeer, *Transport) {
	c2pR, c2pW := io.Pipe()
	p2cR, p2cW := io.Pipe()
	fp := &fakePeer{
		c2pR: c2pR,
		c2pW: c2pW,
		p2cR: p2cR,
		p2cW: p2cW,
	}
	tr := &Transport{
		Stdin:  c2pW,
		Stdout: p2cR,
		Close: func() error {
			fp.close()
			return nil
		},
	}
	return fp, tr
}

func (fp *fakePeer) close() {
	if fp.closed.Swap(true) {
		return
	}
	_ = fp.c2pW.Close()
	_ = fp.c2pR.Close()
	_ = fp.p2cW.Close()
	_ = fp.p2cR.Close()
}

func (fp *fakePeer) sendFrame(op uint8, sid uint32, payload []byte) error {
	fp.writeMu.Lock()
	defer fp.writeMu.Unlock()
	return writeFrame(fp.p2cW, op, sid, payload)
}

func (fp *fakePeer) sendJSON(op uint8, sid uint32, v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	return fp.sendFrame(op, sid, b)
}

func (fp *fakePeer) sendHello(v int) error {
	return fp.sendJSON(OpHello, 0, HelloInfo{
		V:        v,
		PID:      1001,
		MuxPID:   2002,
		Features: []string{"stream-mux", "isolate", "switch", "credit", "sync-init"},
	})
}

func (fp *fakePeer) readFrame() (uint8, uint32, []byte, error) {
	return readFrame(fp.c2pR)
}

func TestFrameEncodeDecode(t *testing.T) {
	t.Run("round-trips all opcodes and payloads", func(t *testing.T) {
		var buf bytes.Buffer
		cases := []struct {
			op      uint8
			sid     uint32
			payload []byte
		}{
			{OpOpen, 1, []byte(`{"window_id":"@1"}`)},
			{OpSwitch, 2, []byte(`{"window_id":"@2"}`)},
			{OpDataIn, 3, []byte("hello\r\n")},
			{OpResize, 4, func() []byte { p := encodeResizePayload(120, 40); return p[:] }()},
			{OpClose, 5, nil},
			{OpCredit, 6, func() []byte { p := encodeCreditPayload(16384); return p[:] }()},
			{OpPing, 0, []byte("12345678")},
			{OpHello, 0, []byte(`{"v":1}`)},
			{OpOpened, 7, []byte(`{"session":"work","window_id":"@7","client_name":"mux-1-7"}`)},
			{OpDataOut, 8, bytes.Repeat([]byte("A"), 4096)},
			{OpClosed, 9, []byte(`{"code":4004,"reason":"window not found"}`)},
			{OpPong, 0, []byte("12345678")},
		}

		for _, tc := range cases {
			if err := writeFrame(&buf, tc.op, tc.sid, tc.payload); err != nil {
				t.Fatalf("writeFrame(0x%02x): %v", tc.op, err)
			}
		}

		for _, tc := range cases {
			op, sid, payload, err := readFrame(&buf)
			if err != nil {
				t.Fatalf("readFrame(0x%02x): %v", tc.op, err)
			}
			if op != tc.op || sid != tc.sid || !bytes.Equal(payload, tc.payload) {
				t.Fatalf("got (0x%02x, %d, %q), want (0x%02x, %d, %q)", op, sid, payload, tc.op, tc.sid, tc.payload)
			}
		}
	})

	t.Run("accepts 1 MiB payload and rejects >1 MiB", func(t *testing.T) {
		var buf bytes.Buffer
		exact := make([]byte, MaxFramePayload)
		if err := writeFrame(&buf, OpDataOut, 1, exact); err != nil {
			t.Fatalf("writeFrame exact 1 MiB: %v", err)
		}
		op, sid, payload, err := readFrame(&buf)
		if err != nil || op != OpDataOut || sid != 1 || len(payload) != MaxFramePayload {
			t.Fatalf("readFrame exact 1 MiB = (0x%02x, %d, len=%d, %v)", op, sid, len(payload), err)
		}

		oversized := make([]byte, MaxFramePayload+1)
		if err := writeFrame(&buf, OpDataOut, 1, oversized); !errors.Is(err, ErrFrameTooLarge) {
			t.Fatalf("writeFrame oversized = %v, want ErrFrameTooLarge", err)
		}

		var hdr [FrameHeaderSize]byte
		encodeFrameHeader(hdr[:], OpDataOut, 1, MaxFramePayload+1)
		if _, _, _, err := readFrame(bytes.NewReader(hdr[:])); !errors.Is(err, ErrFrameTooLarge) {
			t.Fatalf("readFrame oversized = %v, want ErrFrameTooLarge", err)
		}
	})
}

func TestPoolDisabledByDefault(t *testing.T) {
	p := NewPool()
	if p.IsEnabled() {
		t.Fatal("new pool must start disabled")
	}
	if _, err := p.Open(context.Background(), "s", OpenReq{WindowID: "@1"}); !errors.Is(err, ErrPoolDisabled) {
		t.Fatalf("Open on disabled pool = %v, want ErrPoolDisabled", err)
	}
	if err := p.Ping(context.Background(), "s"); !errors.Is(err, ErrPoolDisabled) {
		t.Fatalf("Ping on disabled pool = %v, want ErrPoolDisabled", err)
	}
}

func TestHandshakeValidation(t *testing.T) {
	t.Run("rejects wrong OP_HELLO version", func(t *testing.T) {
		p := NewPool(WithDialer(func(ctx context.Context, server string) (*Transport, error) {
			fp, tr := newFakePeer()
			go func() { _ = fp.sendHello(2) }()
			return tr, nil
		}))
		p.Enable()
		defer p.CloseAll()

		_, err := p.Open(context.Background(), "srv", OpenReq{WindowID: "@1"})
		if !errors.Is(err, ErrInvalidHello) {
			t.Fatalf("Open error = %v, want ErrInvalidHello", err)
		}
	})

	t.Run("rejects unexpected initial opcode", func(t *testing.T) {
		p := NewPool(WithDialer(func(ctx context.Context, server string) (*Transport, error) {
			fp, tr := newFakePeer()
			go func() { _ = fp.sendFrame(OpPong, 0, nil) }()
			return tr, nil
		}))
		p.Enable()
		defer p.CloseAll()

		_, err := p.Open(context.Background(), "srv", OpenReq{WindowID: "@1"})
		if !errors.Is(err, ErrInvalidHello) {
			t.Fatalf("Open error = %v, want ErrInvalidHello", err)
		}
	})

	t.Run("times out silent peer within HelloTimeout", func(t *testing.T) {
		p := NewPool(
			WithHelloTimeout(50*time.Millisecond),
			WithDialer(func(ctx context.Context, server string) (*Transport, error) {
				_, tr := newFakePeer()
				return tr, nil
			}),
		)
		p.Enable()
		defer p.CloseAll()

		start := time.Now()
		_, err := p.Open(context.Background(), "srv", OpenReq{WindowID: "@1"})
		if !errors.Is(err, ErrInvalidHello) {
			t.Fatalf("Open error = %v, want ErrInvalidHello", err)
		}
		if elapsed := time.Since(start); elapsed > time.Second {
			t.Fatalf("handshake timeout took %v, expected ~50ms", elapsed)
		}
	})
}

func TestPoolSingleConnAndStreamLifecycle(t *testing.T) {
	var dials atomic.Int32
	peerReady := make(chan *fakePeer, 1)

	p := NewPool(WithDialer(func(ctx context.Context, server string) (*Transport, error) {
		dials.Add(1)
		fp, tr := newFakePeer()
		go func() {
			if err := fp.sendHello(1); err != nil {
				return
			}
			for {
				op, sid, payload, err := fp.readFrame()
				if err != nil {
					return
				}
				switch op {
				case OpOpen:
					var req openPayloadJSON
					_ = json.Unmarshal(payload, &req)
					if req.WindowID == "@404" {
						_ = fp.sendJSON(OpClosed, sid, ClosedInfo{Code: 4004, Reason: "window not found"})
						continue
					}
					_ = fp.sendJSON(OpOpened, sid, OpenedInfo{
						Session:    "work",
						WindowID:   req.WindowID,
						ClientName: fmt.Sprintf("mux-2002-%d", sid),
					})
					_ = fp.sendFrame(OpDataOut, sid, []byte("init:"+req.WindowID))
				case OpSwitch:
					var req switchPayloadJSON
					_ = json.Unmarshal(payload, &req)
					if req.WindowID == "@404" {
						_ = fp.sendJSON(OpClosed, sid, ClosedInfo{Code: 4004, Reason: "window not found"})
						continue
					}
					_ = fp.sendJSON(OpOpened, sid, OpenedInfo{
						Session:    "other",
						WindowID:   req.WindowID,
						ClientName: fmt.Sprintf("mux-2002-%d", sid),
					})
					_ = fp.sendFrame(OpDataOut, sid, []byte("switched:"+req.WindowID))
				case OpDataIn:
					_ = fp.sendFrame(OpDataOut, sid, append([]byte("echo:"), payload...))
				case OpResize:
					cols := binary.BigEndian.Uint16(payload[0:2])
					rows := binary.BigEndian.Uint16(payload[2:4])
					_ = fp.sendFrame(OpDataOut, sid, []byte(fmt.Sprintf("size:%dx%d", cols, rows)))
				case OpPing:
					_ = fp.sendFrame(OpPong, 0, payload)
				case OpClose:
					_ = fp.sendJSON(OpClosed, sid, ClosedInfo{Code: 1000, Reason: "closed"})
				}
			}
		}()
		select {
		case peerReady <- fp:
		default:
		}
		return tr, nil
	}))
	p.Enable()
	defer p.CloseAll()

	// Two concurrent Opens targeting the same server dial once.
	var wg sync.WaitGroup
	handles := make([]*StreamHandle, 2)
	errs := make([]error, 2)
	for i := range 2 {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			handles[idx], errs[idx] = p.Open(context.Background(), "srv", OpenReq{
				WindowID: fmt.Sprintf("@%d", idx+1),
				Cols:     120,
				Rows:     32,
			})
		}(i)
	}
	wg.Wait()

	for i := range 2 {
		if errs[i] != nil {
			t.Fatalf("Open[%d] err = %v", i, errs[i])
		}
	}
	if dials.Load() != 1 {
		t.Fatalf("dial count = %d, want 1", dials.Load())
	}
	if handles[0].ID() == handles[1].ID() {
		t.Fatalf("streams got duplicate IDs: %d", handles[0].ID())
	}
	if handles[0].ClientName() == handles[1].ClientName() {
		t.Fatalf("streams got duplicate ClientNames: %q", handles[0].ClientName())
	}

	// Ping works on shared mux conn.
	if err := p.Ping(context.Background(), "srv"); err != nil {
		t.Fatalf("Ping: %v", err)
	}

	// Initial data arrives on stream 0.
	ev := <-handles[0].Events()
	if !bytes.Equal(ev.Data, []byte("init:"+handles[0].WindowID())) {
		t.Fatalf("initial event = %+v, want init:%s", ev, handles[0].WindowID())
	}

	// Write + Resize round-trip.
	if err := handles[0].Write([]byte("ls")); err != nil {
		t.Fatalf("Write: %v", err)
	}
	ev = <-handles[0].Events()
	if !bytes.Equal(ev.Data, []byte("echo:ls")) {
		t.Fatalf("echo event = %q, want echo:ls", ev.Data)
	}
	if err := handles[0].Resize(132, 45); err != nil {
		t.Fatalf("Resize: %v", err)
	}
	ev = <-handles[0].Events()
	if !bytes.Equal(ev.Data, []byte("size:132x45")) {
		t.Fatalf("resize event = %q, want size:132x45", ev.Data)
	}

	// In-place Switch delivers Opened strictly before new Data.
	swInfo, err := handles[0].Switch(context.Background(), SwitchReq{WindowID: "@99", Cols: 100, Rows: 30})
	if err != nil {
		t.Fatalf("Switch: %v", err)
	}
	if swInfo.Session != "other" || swInfo.WindowID != "@99" {
		t.Fatalf("Switch info = %+v", swInfo)
	}
	evOpened := <-handles[0].Events()
	if evOpened.Opened == nil || evOpened.Opened.WindowID != "@99" {
		t.Fatalf("expected Opened event after switch, got %+v", evOpened)
	}
	evData := <-handles[0].Events()
	if !bytes.Equal(evData.Data, []byte("switched:@99")) {
		t.Fatalf("expected post-switch data, got %+v", evData)
	}

	// OP_CLOSED during Open returns typed *ClosedError.
	_, err = p.Open(context.Background(), "srv", OpenReq{WindowID: "@404"})
	var closedErr *ClosedError
	if !errors.As(err, &closedErr) || closedErr.Code != 4004 {
		t.Fatalf("Open(@404) err = %v, want *ClosedError{Code:4004}", err)
	}

	// OP_CLOSED during Switch returns *ClosedError and emits Closed on Events.
	_, err = handles[1].Switch(context.Background(), SwitchReq{WindowID: "@404"})
	if !errors.As(err, &closedErr) || closedErr.Code != 4004 {
		t.Fatalf("Switch(@404) err = %v, want *ClosedError{Code:4004}", err)
	}
	// Drain initial data then expect Closed.
	for ev := range handles[1].Events() {
		if ev.Closed != nil {
			if ev.Closed.Code != 4004 {
				t.Fatalf("Closed code = %d, want 4004", ev.Closed.Code)
			}
			break
		}
	}

	// Idempotent Close.
	_ = handles[0].Close()
	_ = handles[0].Close()
}

func TestAckBytesBatching(t *testing.T) {
	credits := make(chan uint32, 4)
	p := NewPool(WithDialer(func(ctx context.Context, server string) (*Transport, error) {
		fp, tr := newFakePeer()
		go func() {
			_ = fp.sendHello(1)
			for {
				op, sid, payload, err := fp.readFrame()
				if err != nil {
					return
				}
				switch op {
				case OpOpen:
					_ = fp.sendJSON(OpOpened, sid, OpenedInfo{Session: "s", WindowID: "@1", ClientName: "mux-1-1"})
				case OpCredit:
					credits <- binary.BigEndian.Uint32(payload)
				}
			}
		}()
		return tr, nil
	}))
	p.Enable()
	defer p.CloseAll()

	h, err := p.Open(context.Background(), "srv", OpenReq{WindowID: "@1"})
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer h.Close()

	// Below threshold -> no OP_CREDIT yet.
	h.AckBytes(8192)
	select {
	case c := <-credits:
		t.Fatalf("unexpected OP_CREDIT below threshold: %d", c)
	case <-time.After(30 * time.Millisecond):
	}

	// Crossing CreditBatchThreshold -> batched OP_CREDIT emitted.
	h.AckBytes(8192)
	select {
	case c := <-credits:
		if c != CreditBatchThreshold {
			t.Fatalf("OP_CREDIT = %d, want %d", c, CreditBatchThreshold)
		}
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for OP_CREDIT")
	}
}

func TestAntiHOLIsolation(t *testing.T) {
	var peer *fakePeer
	ready := make(chan struct{})

	p := NewPool(WithDialer(func(ctx context.Context, server string) (*Transport, error) {
		fp, tr := newFakePeer()
		peer = fp
		close(ready)
		go func() {
			_ = fp.sendHello(1)
			for {
				op, sid, payload, err := fp.readFrame()
				if err != nil {
					return
				}
				if op == OpOpen {
					var req openPayloadJSON
					_ = json.Unmarshal(payload, &req)
					_ = fp.sendJSON(OpOpened, sid, OpenedInfo{
						Session:    "s",
						WindowID:   req.WindowID,
						ClientName: fmt.Sprintf("mux-1-%d", sid),
					})
				}
			}
		}()
		return tr, nil
	}))
	p.Enable()
	defer p.CloseAll()

	s1, err := p.Open(context.Background(), "srv", OpenReq{WindowID: "@1"})
	if err != nil {
		t.Fatalf("Open s1: %v", err)
	}
	defer s1.Close()
	s2, err := p.Open(context.Background(), "srv", OpenReq{WindowID: "@2"})
	if err != nil {
		t.Fatalf("Open s2: %v", err)
	}
	defer s2.Close()

	<-ready

	// Flood stream 1 with > streamEventChanCap frames WITHOUT reading s1.Events().
	chunk := bytes.Repeat([]byte("X"), 256)
	for range 200 {
		if err := peer.sendFrame(OpDataOut, s1.ID(), chunk); err != nil {
			t.Fatalf("send flood frame: %v", err)
		}
	}

	// Now send one interactive frame on stream 2. Even though stream 1's events
	// channel is unread and exceeded streamEventChanCap, the mux reader must
	// not block and stream 2 must receive its frame promptly.
	if err := peer.sendFrame(OpDataOut, s2.ID(), []byte("interactive-ok")); err != nil {
		t.Fatalf("send s2 frame: %v", err)
	}

	select {
	case ev := <-s2.Events():
		if !bytes.Equal(ev.Data, []byte("interactive-ok")) {
			t.Fatalf("s2 event = %+v, want interactive-ok", ev)
		}
	case <-time.After(time.Second):
		t.Fatal("stream 2 head-of-line blocked by stalled stream 1")
	}
}

func TestDeadMuxAndOversizedFrameRecovery(t *testing.T) {
	var dials atomic.Int32
	peers := make(chan *fakePeer, 4)

	p := NewPool(WithDialer(func(ctx context.Context, server string) (*Transport, error) {
		dials.Add(1)
		fp, tr := newFakePeer()
		peers <- fp
		go func() {
			_ = fp.sendHello(1)
			for {
				op, sid, _, err := fp.readFrame()
				if err != nil {
					return
				}
				if op == OpOpen {
					_ = fp.sendJSON(OpOpened, sid, OpenedInfo{Session: "s", WindowID: "@1", ClientName: fmt.Sprintf("mux-1-%d", sid)})
				}
			}
		}()
		return tr, nil
	}))
	p.Enable()
	defer p.CloseAll()

	h1, err := p.Open(context.Background(), "srv", OpenReq{WindowID: "@1"})
	if err != nil {
		t.Fatalf("first Open: %v", err)
	}
	fp1 := <-peers

	// Peer EOF tears down active stream with Closed{Code: 1000}.
	fp1.close()
	select {
	case ev, ok := <-h1.Events():
		if !ok || ev.Closed == nil || ev.Closed.Code != 1000 {
			t.Fatalf("expected Closed{Code:1000}, got (%+v, ok=%v)", ev, ok)
		}
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for Closed after peer EOF")
	}

	// Next Open dials a fresh mux connection.
	h2, err := p.Open(context.Background(), "srv", OpenReq{WindowID: "@1"})
	if err != nil {
		t.Fatalf("second Open after dead mux: %v", err)
	}
	if dials.Load() != 2 {
		t.Fatalf("dial count = %d, want 2", dials.Load())
	}
	fp2 := <-peers

	// Oversized inbound frame tears down the mux cleanly as well.
	var badHdr [FrameHeaderSize]byte
	encodeFrameHeader(badHdr[:], OpDataOut, h2.ID(), MaxFramePayload+1)
	fp2.writeMu.Lock()
	_, _ = fp2.p2cW.Write(badHdr[:])
	fp2.writeMu.Unlock()

	select {
	case ev, ok := <-h2.Events():
		if !ok || ev.Closed == nil || ev.Closed.Code != 1000 {
			t.Fatalf("expected Closed{Code:1000} on oversized frame, got (%+v, ok=%v)", ev, ok)
		}
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for Closed after oversized frame")
	}
}

func TestConcurrentStreamsRace(t *testing.T) {
	p := NewPool(WithDialer(func(ctx context.Context, server string) (*Transport, error) {
		fp, tr := newFakePeer()
		go func() {
			_ = fp.sendHello(1)
			for {
				op, sid, payload, err := fp.readFrame()
				if err != nil {
					return
				}
				switch op {
				case OpOpen:
					_ = fp.sendJSON(OpOpened, sid, OpenedInfo{Session: "s", WindowID: "@1", ClientName: fmt.Sprintf("mux-1-%d", sid)})
				case OpDataIn:
					_ = fp.sendFrame(OpDataOut, sid, payload)
				case OpPing:
					_ = fp.sendFrame(OpPong, 0, payload)
				case OpClose:
					_ = fp.sendJSON(OpClosed, sid, ClosedInfo{Code: 1000, Reason: "closed"})
				}
			}
		}()
		return tr, nil
	}))
	p.Enable()
	defer p.CloseAll()

	const workers = 12
	var wg sync.WaitGroup
	for w := range workers {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			h, err := p.Open(context.Background(), "srv", OpenReq{WindowID: "@1", Cols: 80, Rows: 24})
			if err != nil {
				t.Errorf("worker %d Open: %v", id, err)
				return
			}
			defer h.Close()
			msg := []byte(fmt.Sprintf("msg-%d", id))
			if err := h.Write(msg); err != nil {
				t.Errorf("worker %d Write: %v", id, err)
				return
			}
			_ = h.Resize(100, 30)
			h.AckBytes(CreditBatchThreshold)
			_ = p.Ping(context.Background(), "srv")

			select {
			case ev := <-h.Events():
				if !bytes.Equal(ev.Data, msg) {
					t.Errorf("worker %d got %q, want %q", id, ev.Data, msg)
				}
			case <-time.After(2 * time.Second):
				t.Errorf("worker %d timed out waiting for echo", id)
			}
		}(w)
	}
	wg.Wait()
}

func TestConcurrentHomeAndIsolatedOpenAndRapidSwitchUnderLatency(t *testing.T) {
	p := NewPool(WithDialer(func(ctx context.Context, server string) (*Transport, error) {
		fp, tr := newFakePeer()
		go func() {
			_ = fp.sendHello(1)
			for {
				op, sid, payload, err := fp.readFrame()
				if err != nil {
					return
				}
				switch op {
				case OpOpen:
					var req openPayloadJSON
					_ = json.Unmarshal(payload, &req)
					// Simulate WAN/server scheduling jitter between concurrent opens.
					if req.Isolate {
						time.Sleep(15 * time.Millisecond)
					} else {
						time.Sleep(5 * time.Millisecond)
					}
					_ = fp.sendJSON(OpOpened, sid, OpenedInfo{
						Session:    "home",
						WindowID:   req.WindowID,
						ClientName: fmt.Sprintf("mux-lat-%d", sid),
					})
					_ = fp.sendFrame(OpDataOut, sid, []byte("PAINT:"+req.WindowID))
				case OpSwitch:
					var req switchPayloadJSON
					_ = json.Unmarshal(payload, &req)
					time.Sleep(10 * time.Millisecond)
					_ = fp.sendJSON(OpOpened, sid, OpenedInfo{
						Session:    "home",
						WindowID:   req.WindowID,
						ClientName: fmt.Sprintf("mux-lat-%d", sid),
					})
					_ = fp.sendFrame(OpDataOut, sid, []byte("PAINT:"+req.WindowID))
				case OpClose:
					_ = fp.sendJSON(OpClosed, sid, ClosedInfo{Code: 1000, Reason: "closed"})
				}
			}
		}()
		return tr, nil
	}))
	p.Enable()
	defer p.CloseAll()

	// Concurrently open a home stream and an isolated foreign stream, then drive
	// rapid switches on the home stream alongside repeated isolated open/close cycles.
	var wg sync.WaitGroup
	wg.Add(2)

	// Home stream: open + 10 rapid SwitchAsync calls.
	go func() {
		defer wg.Done()
		h, err := p.Open(context.Background(), "wan-srv", OpenReq{WindowID: "@1", Cols: 120, Rows: 32, Isolate: false})
		if err != nil {
			t.Errorf("home Open: %v", err)
			return
		}
		defer h.Close()

		// Drain initial paint.
		select {
		case ev := <-h.Events():
			if string(ev.Data) != "PAINT:@1" {
				t.Errorf("home initial paint = %q, want PAINT:@1", ev.Data)
			}
		case <-time.After(2 * time.Second):
			t.Errorf("home initial paint timeout")
			return
		}

		const switches = 10
		for i := range switches {
			win := fmt.Sprintf("@%d", 10+i)
			if err := h.SwitchAsync(SwitchReq{WindowID: win, Cols: 120, Rows: 32}); err != nil {
				t.Errorf("SwitchAsync(%s): %v", win, err)
				return
			}
		}

		// Collect every Opened -> Data pair in strict wire order.
		for i := range switches {
			wantWin := fmt.Sprintf("@%d", 10+i)
			select {
			case ev := <-h.Events():
				if ev.Opened == nil || ev.Opened.WindowID != wantWin {
					t.Errorf("switch %d: got %+v, want Opened(%s)", i, ev, wantWin)
					return
				}
			case <-time.After(3 * time.Second):
				t.Errorf("switch %d: timeout waiting for Opened(%s)", i, wantWin)
				return
			}
			select {
			case ev := <-h.Events():
				if string(ev.Data) != "PAINT:"+wantWin {
					t.Errorf("switch %d: data = %q, want PAINT:%s", i, ev.Data, wantWin)
					return
				}
			case <-time.After(3 * time.Second):
				t.Errorf("switch %d: timeout waiting for data(%s)", i, wantWin)
				return
			}
		}
	}()

	// Isolated stream: 10 open -> read initial paint -> close cycles concurrently.
	go func() {
		defer wg.Done()
		for i := range 10 {
			win := fmt.Sprintf("@%d", 50+(i%2))
			h, err := p.Open(context.Background(), "wan-srv", OpenReq{WindowID: win, Cols: 60, Rows: 32, Isolate: true})
			if err != nil {
				t.Errorf("iso iter %d Open(%s): %v", i, win, err)
				return
			}
			select {
			case ev := <-h.Events():
				if string(ev.Data) != "PAINT:"+win {
					t.Errorf("iso iter %d paint = %q, want PAINT:%s", i, ev.Data, win)
					_ = h.Close()
					return
				}
			case <-time.After(3 * time.Second):
				t.Errorf("iso iter %d timeout waiting for initial paint(%s)", i, win)
				_ = h.Close()
				return
			}
			_ = h.Close()
		}
	}()

	wg.Wait()
}

func BenchmarkFrameEncodeDecode(b *testing.B) {
	payload := bytes.Repeat([]byte("a"), 4096)
	var buf bytes.Buffer
	buf.Grow(FrameHeaderSize + len(payload))

	b.ReportAllocs()
	b.SetBytes(int64(FrameHeaderSize + len(payload)))
	b.ResetTimer()

	for b.Loop() {
		buf.Reset()
		if err := writeFrame(&buf, OpDataOut, 1, payload); err != nil {
			b.Fatal(err)
		}
		if _, _, _, err := readFrame(&buf); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkMuxDataThroughput(b *testing.B) {
	p := NewPool(WithDialer(func(ctx context.Context, server string) (*Transport, error) {
		fp, tr := newFakePeer()
		go func() {
			_ = fp.sendHello(1)
			for {
				op, sid, payload, err := fp.readFrame()
				if err != nil {
					return
				}
				switch op {
				case OpOpen:
					_ = fp.sendJSON(OpOpened, sid, OpenedInfo{Session: "s", WindowID: "@1", ClientName: "mux-1-1"})
				case OpDataIn:
					_ = fp.sendFrame(OpDataOut, sid, payload)
				}
			}
		}()
		return tr, nil
	}))
	p.Enable()
	defer p.CloseAll()

	h, err := p.Open(context.Background(), "bench", OpenReq{WindowID: "@1", Cols: 120, Rows: 32})
	if err != nil {
		b.Fatal(err)
	}
	defer h.Close()

	chunk := bytes.Repeat([]byte("z"), 4096)
	b.ReportAllocs()
	b.SetBytes(int64(len(chunk)))
	b.ResetTimer()

	for b.Loop() {
		if err := h.Write(chunk); err != nil {
			b.Fatal(err)
		}
		ev := <-h.Events()
		if len(ev.Data) != len(chunk) {
			b.Fatalf("unexpected data len %d", len(ev.Data))
		}
	}
}
