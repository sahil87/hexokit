package main

import (
	"bytes"
	"encoding/json"
	"image"
	"image/png"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"hexokit/internal/mcp"
)

type mcpTestEnvelope struct {
	OK     bool
	Result json.RawMessage
	Error  *envelopeError
}

func readMCPEnvelope(t *testing.T, output string, code int) mcpTestEnvelope {
	t.Helper()
	var envelope mcpTestEnvelope
	decoder := json.NewDecoder(strings.NewReader(output))
	if err := decoder.Decode(&envelope); err != nil {
		t.Fatalf("decode envelope from %q: %v", output, err)
	}
	if err := decoder.Decode(new(json.RawMessage)); err != io.EOF {
		t.Fatalf("envelope has trailing data: %q", output)
	}
	switch code {
	case 0:
		if !envelope.OK || envelope.Error != nil || envelope.Result == nil {
			t.Fatalf("want success envelope, got %q", output)
		}
	case 1, 2:
		want := envelopeCodeOperational
		if code == 2 {
			want = envelopeCodeUsage
		}
		if envelope.OK || envelope.Error == nil || envelope.Error.Code != want {
			t.Fatalf("want %s envelope, got %q", want, output)
		}
	}
	return envelope
}

func TestMCPCallRoundTrip(t *testing.T) {
	_, host := serveMCPCommands(t, `
case "$*" in
	"status --json") echo '{"ok":true,"result":{"sessions":[]}}' ;;
	"mux panes -L work --json") echo '{"ok":true,"result":{"server":"work"}}' ;;
	"mux capture %3 --json") echo '{"ok":false,"error":{"code":"usage","message":"bad target","hint":"retry","reason":"bad_target"}}'; exit 2 ;;
	*) echo "unexpected argv: $*" >&2; exit 1 ;;
esac
`)
	tests := []struct {
		tool   string
		flags  []string
		stdin  string
		code   int
		result string
		doc    *envelopeError
	}{
		{tool: "status", result: `{"sessions":[]}`},
		{tool: "panes", flags: []string{"--input", "-"}, stdin: " \t\r\n{\"server\":\"work\"}\n", result: `{"server":"work"}`},
		{tool: "capture", flags: []string{"--input", `{"target":"%3"}`}, code: 2,
			doc: &envelopeError{Code: "usage", Message: "bad target", Hint: "retry", Reason: "bad_target"}},
		{tool: "capture", code: 2, doc: &envelopeError{Code: "usage", Message: `missing required argument "target"`}},
		{tool: "nope", code: 2, doc: &envelopeError{Code: "usage", Message: `unknown tool "nope"`, Hint: "xk mcp tools --host " + host}},
	}
	for _, tt := range tests {
		t.Run(tt.tool, func(t *testing.T) {
			out, _, err := runMCPCmd(t, tt.stdin, append([]string{"call", tt.tool, "--host", host}, tt.flags...)...)
			if got := exitCode(err); got != tt.code {
				t.Fatalf("exit = %d (%v), want %d. stdout=%q", got, err, tt.code, out)
			}
			envelope := readMCPEnvelope(t, out, tt.code)
			if tt.doc != nil && *envelope.Error != *tt.doc {
				t.Errorf("error = %+v, want %+v", envelope.Error, tt.doc)
			}
			if tt.result != "" {
				var compact bytes.Buffer
				if err := json.Compact(&compact, envelope.Result); err != nil || compact.String() != tt.result {
					t.Errorf("result = %s, want %s", envelope.Result, tt.result)
				}
			}
		})
	}
}

func TestMCPCallRejectsInputBeforeRequest(t *testing.T) {
	var hits atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		hits.Add(1)
	}))
	defer server.Close()
	for _, tt := range []struct{ name, input, stdin string }{
		{"array", "[1]", ""},
		{"null", "null", ""},
		{"empty", "", ""},
		{"malformed", "{", ""},
		{"form feed", "\f{}\f", ""},
		{"non-breaking space on stdin", "-", "\u00a0{}\u00a0"},
		{"oversized stdin", "-", "{}" + strings.Repeat(" ", mcpInputLimit-1)},
	} {
		t.Run(tt.name, func(t *testing.T) {
			out, _, err := runMCPCmd(t, tt.stdin, "call", "status", "--host", server.URL, "--input", tt.input)
			if exitCode(err) != exitUsage || hits.Load() != 0 {
				t.Fatalf("invalid input: exit=%d, requests=%d, err=%v", exitCode(err), hits.Load(), err)
			}
			if doc := readMCPEnvelope(t, out, 2).Error; !strings.Contains(doc.Message, "--input") {
				t.Errorf("error = %+v, want a message naming --input", doc)
			}
		})
	}
}

func closedMCPHost(t *testing.T) string {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	endpoint := "http://" + listener.Addr().String()
	listener.Close()
	return endpoint
}

func TestMCPCallUnreachable(t *testing.T) {
	host := closedMCPHost(t)
	pointConfigAt(t, host)
	for _, tt := range []struct {
		name string
		args []string
		hint string
	}{
		{"URL", []string{"--host", host}, "check the address, and that xk serve is running there (xk url --mcp on that machine prints its endpoint)"},
		{"local", nil, "is xk serve running? (xk daemon status)"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			out, _, err := runMCPCmd(t, "", append([]string{"call", "status"}, tt.args...)...)
			if exitCode(err) != 1 {
				t.Fatalf("exit = %d (%v), want 1", exitCode(err), err)
			}
			doc := readMCPEnvelope(t, out, 1).Error
			if doc.Reason != "unreachable" || !strings.HasPrefix(doc.Message, "mcp: no answer from "+host+mcp.HTTPRoutePath+" (") || doc.Hint != tt.hint {
				t.Errorf("unreachable error = %+v", doc)
			}
		})
	}
}

func TestMCPCallImageNote(t *testing.T) {
	var data bytes.Buffer
	if err := png.Encode(&data, image.NewRGBA(image.Rect(0, 0, 1, 1))); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "test.png")
	if err := os.WriteFile(path, data.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("RK_TEST_MCP_IMAGE", path)
	_, host := serveMCPCommands(t, `printf '%s\n' "$RK_TEST_MCP_IMAGE"`)
	out, stderr, err := runMCPCmd(t, "", "call", "gui_shot", "--host", host)
	if err != nil {
		t.Fatal(err)
	}
	envelope := readMCPEnvelope(t, out, 0)
	var result struct{ Path string }
	if err := json.Unmarshal(envelope.Result, &result); err != nil || result.Path != path {
		t.Errorf("image result = %s, want path %s", envelope.Result, path)
	}
	if want := "note: 1 image block not shown (xk mcp call prints text content only)\n"; stderr != want {
		t.Errorf("stderr = %q, want %q", stderr, want)
	}
}

func TestMCPExplicitEmptyHost(t *testing.T) {
	var hits atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		hits.Add(1)
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer server.Close()
	pointConfigAt(t, server.URL)
	for _, args := range [][]string{
		{"call", "status", "--host", ""},
		{"tools", "--host=", "--json"},
		{"tools", "--host="},
	} {
		t.Run(strings.Join(args, " "), func(t *testing.T) {
			out, stderr, err := runMCPCmd(t, "", args...)
			if exitCode(err) != exitUsage || hits.Load() != 0 {
				t.Fatalf("empty host: exit=%d, requests=%d, err=%v", exitCode(err), hits.Load(), err)
			}
			const message = "mcp: --host cannot be empty"
			if args[0] == "tools" && len(args) == 2 {
				if out != "" || !strings.Contains(stderr, message) {
					t.Errorf("human diagnostic: stdout=%q stderr=%q", out, stderr)
				}
				return
			}
			if doc := readMCPEnvelope(t, out, 2).Error; doc.Message != message {
				t.Errorf("empty host diagnostic = %+v", doc)
			}
		})
	}
}

func TestMCPUnreachableAfterDiscovery(t *testing.T) {
	for _, args := range [][]string{{"call", "status"}, {"tools", "--json"}} {
		t.Run(args[0], func(t *testing.T) {
			_, handler := newMCPCommandHandler(t, "exit 99")
			var hits atomic.Int32
			server := httptest.NewUnstartedServer(nil)
			server.Config.SetKeepAlivesEnabled(false)
			server.Config.Handler = http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
				hits.Add(1)
				// Finish discovery on this connection, then refuse the verb's next dial.
				server.Listener.Close()
				handler.ServeHTTP(w, req)
			})
			server.Start()
			defer server.Close()

			out, _, err := runMCPCmd(t, "", append(args, "--host", server.URL)...)
			if exitCode(err) != 1 || hits.Load() != 1 {
				t.Fatalf("exit=%d, requests=%d, err=%v", exitCode(err), hits.Load(), err)
			}
			doc := readMCPEnvelope(t, out, 1).Error
			if doc.Reason != "unreachable" || !strings.HasPrefix(doc.Message, "mcp: no answer from "+server.URL+mcp.HTTPRoutePath+" (") ||
				!strings.HasPrefix(doc.Hint, "check the address") {
				t.Errorf("unreachable after discovery = %+v", doc)
			}
		})
	}
}
