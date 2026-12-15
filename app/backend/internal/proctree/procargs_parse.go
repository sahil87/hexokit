package proctree

import (
	"bytes"
	"encoding/binary"
)

// parseKernProcArgs2 decodes macOS's kern.procargs2 buffer (Apple's ps reader
// is the reference): a native-endian — little-endian on every supported Mac —
// uint32 argc, then the NUL-terminated saved executable path, then NUL padding,
// then argc NUL-terminated arguments starting with argv[0], with the
// environment behind them. The saved path and its padding are skipped; the
// arguments come back with their boundaries intact, so a script path containing
// spaces stays one argument — the property gig's host rule matches on.
//
// The count is validated against the bytes actually present rather than a
// fixed cap: there is no limit on argc, arguments are collected one
// NUL-terminated field at a time and never preallocated from the count, and a
// buffer that runs out before argc arguments is rejected whole (nil — a miss,
// never a wrong pid). Untagged so the parse is unit-testable on every platform
// (the parsePSCmdlines precedent in internal/proctree).
func parseKernProcArgs2(raw []byte) []string {
	if len(raw) < 4 {
		return nil
	}
	argc := binary.LittleEndian.Uint32(raw[:4])
	rest := raw[4:]
	// Saved executable path, NUL-terminated.
	end := bytes.IndexByte(rest, 0)
	if end < 0 {
		return nil
	}
	rest = rest[end+1:]
	// NUL padding between the saved path and argv.
	for len(rest) > 0 && rest[0] == 0 {
		rest = rest[1:]
	}
	var args []string
	for uint32(len(args)) < argc {
		if len(rest) == 0 {
			// The buffer ended before argc arguments: unusable.
			return nil
		}
		end := bytes.IndexByte(rest, 0)
		if end < 0 {
			// The buffer ends mid-argument: the final argument is not
			// NUL-terminated, so the buffer is truncated — unusable, never a
			// cut-off script basename.
			return nil
		}
		args = append(args, string(rest[:end]))
		rest = rest[end+1:]
	}
	return args
}
