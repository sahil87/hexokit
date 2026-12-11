// Package loginshell owns the parsing of an operating-system account record
// into the user's login shell. Both the OS autostart backends and the
// daemon's fresh-environment capture read the shell from the directory
// service rather than $SHELL, which names whatever shell happened to run rk.
// Pure — no I/O.
package loginshell

import (
	"bufio"
	"bytes"
	"path/filepath"
	"strings"
)

// ParseDscl returns the absolute shell path from `dscl . -read /Users/<name>
// UserShell` output (macOS). ok is false when no usable `UserShell:` line is
// present.
func ParseDscl(out []byte) (shell string, ok bool) {
	sc := bufio.NewScanner(bytes.NewReader(out))
	for sc.Scan() {
		if v, found := strings.CutPrefix(sc.Text(), "UserShell:"); found {
			if v = strings.TrimSpace(v); filepath.IsAbs(v) {
				return v, true
			}
		}
	}
	return "", false
}

// ParsePasswd returns field 7 of the first passwd(5) line (`getent passwd
// <user>` output); found is false when the output holds no passwd entry at
// all. An entry with an empty shell field yields ("", true).
func ParsePasswd(out []byte) (shell string, found bool) {
	line, _, _ := strings.Cut(strings.TrimSpace(string(out)), "\n")
	fields := strings.Split(line, ":")
	if len(fields) < 7 {
		return "", false
	}
	return strings.TrimSpace(fields[6]), true
}
