package proctree

import (
	"bytes"
	"context"
	"encoding/binary"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

// kernProcArgs2Fixture renders the native kern.procargs2 layout: a
// little-endian 32-bit argc, the NUL-terminated saved executable path, NUL
// padding, then the NUL-terminated arguments, then the environment.
func kernProcArgs2Fixture(execPath string, argv []string) []byte {
	var raw bytes.Buffer
	if err := binary.Write(&raw, binary.LittleEndian, uint32(len(argv))); err != nil {
		panic(err)
	}
	raw.WriteString(execPath)
	raw.WriteByte(0)
	raw.Write([]byte{0, 0}) // padding between the saved path and argv
	for _, arg := range argv {
		raw.WriteString(arg)
		raw.WriteByte(0)
	}
	raw.WriteString("PATH=/bin")
	return raw.Bytes()
}

// TestParseKernProcArgs2KeepsBoundaries covers the macOS argv parse on the
// native layout — the saved path and padding are skipped, and a script path
// with spaces stays one argument, the property gig's host rule matches on.
func TestParseKernProcArgs2KeepsBoundaries(t *testing.T) {
	argv := []string{"node", "/opt/Agent Tools/gemini", "--yolo"}
	args := parseKernProcArgs2(kernProcArgs2Fixture("/usr/local/bin/node", argv))
	if !reflect.DeepEqual(args, argv) {
		t.Fatalf("parseKernProcArgs2 = %q, want %q", args, argv)
	}
	if base := filepath.Base(args[1]); base != "gemini" {
		t.Errorf("basename of the script = %q, want gemini", base)
	}

	// A single-argument process: no script argument, no crash.
	if args := parseKernProcArgs2(kernProcArgs2Fixture("/usr/local/bin/node", []string{"node"})); !reflect.DeepEqual(args, []string{"node"}) {
		t.Errorf("parseKernProcArgs2 one-arg = %q, want [node]", args)
	}

	// No fixed cap on argc: a vector well above 4,096 short arguments still
	// decodes, spaced script intact (Darwin budgets argument bytes, not a
	// fixed argument count).
	many := make([]string, 5000)
	many[0], many[1] = "node", "/opt/Agent Tools/gemini"
	for i := 2; i < len(many); i++ {
		many[i] = "-short"
	}
	args = parseKernProcArgs2(kernProcArgs2Fixture("/usr/local/bin/node", many))
	if len(args) != len(many) {
		t.Fatalf("parseKernProcArgs2 above the old cap = %d args, want %d", len(args), len(many))
	}
	if args[1] != many[1] || args[len(args)-1] != many[len(many)-1] {
		t.Errorf("script argument above the old cap = %q, want %q intact", args[1], many[1])
	}

	for name, bad := range map[string][]byte{
		"empty":         nil,
		"argc only":     {3, 0, 0, 0},
		"truncated":     append([]byte{2, 0, 0, 0}, '/'),
		"zero argc":     {0, 0, 0, 0},
		"huge argc":     {0, 0, 1, 0},
		"argv past end": append([]byte{3, 0, 0, 0, 'x', 0, 0, 0}, []byte("only-one")...),
		// argc claiming more arguments than the buffer holds.
		"argc overruns": func() []byte {
			b := kernProcArgs2Fixture("/usr/local/bin/node", []string{"node", "script"})
			b[0] = 4 // argc 4, two arguments present
			return b
		}(),
		// A buffer ending mid-argument is truncated, not a complete argv: the
		// final argument must be NUL-terminated, or a cut-off script basename
		// could select a pid.
		"unterminated final": func() []byte {
			var raw bytes.Buffer
			if err := binary.Write(&raw, binary.LittleEndian, uint32(2)); err != nil {
				panic(err)
			}
			raw.WriteString("/usr/local/bin/node")
			raw.WriteByte(0)
			raw.Write([]byte{0, 0})
			raw.WriteString("node")
			raw.WriteByte(0)
			raw.WriteString("/opt/Agent Tools/gemini") // no trailing NUL
			return raw.Bytes()
		}(),
	} {
		if got := parseKernProcArgs2(bad); got != nil {
			t.Errorf("parseKernProcArgs2(%s) = %q, want nil", name, got)
		}
	}
}

// TestProcessArgsImplReadsCmdline exercises the real reader on this process: a
// non-empty argument list whose argv[0] is the running binary.
func TestProcessArgsImplReadsCmdline(t *testing.T) {
	args := Args(context.Background(), os.Getpid())
	if len(args) == 0 || args[0] == "" {
		t.Fatalf("Args(self) = %v, want at least argv[0]", args)
	}
}
