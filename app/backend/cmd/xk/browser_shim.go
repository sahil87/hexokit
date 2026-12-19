package main

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"hexokit/internal/tmux"
)

const browserShimTemplate = `#!/bin/sh
# %[1]s

_rk_scrub() {
	unset _rk_path _rk_n _rk_a _rk_scheme _rk_scan _rk_ch _rk_np _rk_shims _rk_real _rk_d _rk_c _rk_ifs _rk_ifs_set
}

_rk_path="%[2]s"
_rk_n=0
while [ ! -x "$_rk_path" ] && [ "$_rk_n" -lt %[3]d ]; do
	sleep %[4]s 2>/dev/null || break
	_rk_n=$((_rk_n + 1))
done

# Doctor reads the first exec line's literal path.
if [ -x "$_rk_path" ]; then
	_rk_scrub
	exec "%[2]s" browse "$@"
fi

# The fallback must enforce the same scheme refusal while rk is unavailable.
for _rk_a do
	case "$_rk_a" in
	*:*)
		_rk_scan="${_rk_a%%%%:*}"
		_rk_scheme=
		while [ -n "$_rk_scan" ]; do
			_rk_ch="${_rk_scan%%"${_rk_scan#?}"}"
			_rk_scan="${_rk_scan#?}"
			case "$_rk_ch" in
			[[:space:][:cntrl:]]) ;;
			*) _rk_scheme="$_rk_scheme$_rk_ch" ;;
			esac
		done
		case "$_rk_scheme" in
		[Jj][Aa][Vv][Aa][Ss][Cc][Rr][Ii][Pp][Tt]|[Dd][Aa][Tt][Aa])
			echo "xk browse: javascript and data URLs are refused." >&2
			exit 1
			;;
		esac
		;;
	esac
done

%[5]s

if [ -n "$_rk_real" ]; then
	set -- "$_rk_real" "$@"
	echo "xk browse: $_rk_path is not executable (HexoKit may be mid-upgrade) — using the platform opener." >&2
	# xdg-open may itself consult BROWSER.
	if [ "${BROWSER-}" = "%[6]s" ] || [ "${BROWSER-}" = "rk-browser" ]; then
		unset BROWSER
	fi
	_rk_scrub
	exec "$@"
fi
echo "xk browse: no platform opener found — install xdg-utils or fix PATH ordering." >&2
exit 1
`

const browserShimPathWalk = `%[1]s
_rk_normpath "$HOME/%[2]s"
_rk_shims="$_rk_np"
_rk_real=
_rk_ifs_set=${IFS+x}
_rk_ifs=${IFS-}
IFS=:
set -f
for _rk_d in $PATH; do
	[ -n "$_rk_d" ] || continue
	_rk_normpath "$_rk_d"
	[ "$_rk_np" != "$_rk_shims" ] || continue
	_rk_c="$_rk_d/%[3]s"
	[ -f "$_rk_c" ] && [ -x "$_rk_c" ] || continue
	# Only a clean miss excludes a relocated shim.
	grep -qF -e "%[4]s" -e "%[5]s" "$_rk_c" 2>/dev/null
	[ "$?" -eq 1 ] || continue
	_rk_real="$_rk_c"
	break
done
if [ -n "$_rk_ifs_set" ]; then
	IFS="$_rk_ifs"
else
	unset IFS
fi
set +f`

func browserShimScript(rkPath, marker string, darwin bool) string {
	fallback := fmt.Sprintf(browserShimPathWalk, tmuxShimNormPathFunc, rkShimsRelDir, xdgOpenName, browserMarker, xdgOpenMarker)
	if darwin {
		fallback = fmt.Sprintf("_rk_real=\nif [ -x %q ]; then _rk_real=%q; fi", macOpener, macOpener)
	}
	return fmt.Sprintf(browserShimTemplate, marker, rkPath, tmuxShimProbeAttempts, tmuxShimProbeInterval, fallback, browserShimName)
}

// probeRealTmuxVersionFn probes the resolved real tmux binary (skipping the rk
// shims dir) so `xk agent setup` can retire ~/.local/share/rk/shims/tmux when
// the host runs a guarded sahil87/tmux (>= 3.8a-hk4). Injectable for unit
// tests.
var probeRealTmuxVersionFn = defaultProbeRealTmuxVersion

func defaultProbeRealTmuxVersion(home string) (tmux.Version, bool) {
	realBin, err := findRealTmux(os.Getenv("PATH"), rkShimsDir(home))
	if err != nil {
		return tmux.Version{}, false
	}
	ctx, cancel := context.WithTimeout(context.Background(), tmux.TmuxTimeout)
	defer cancel()
	return tmux.VersionOfBinary(ctx, realBin)
}

type managedShim struct {
	name, label, marker, script string
}

func applyManagedShimsFiles(sink outputSink, reader *bufio.Reader, home, rkPath string, uninstall bool, cons consent, goos string) (bool, error) {
	var shims []managedShim
	retired := false
	if !uninstall {
		if ver, ok := probeRealTmuxVersionFn(home); ok && ver.HasBuiltinKillServerGuard() {
			if err := retireRedundantTmuxShim(sink, reader, tmuxShimPath(home), ver.Raw, cons); err != nil {
				return false, err
			}
			// Also retire any legacy ~/.local/share/rk/shims/tmux if present.
			legacyTmux := filepath.Join(home, filepath.FromSlash(tmux.LegacyShimsRelDir), "tmux")
			if _, info, err := readShimEntry(legacyTmux); err == nil && info != nil {
				if err := retireRedundantTmuxShim(sink, reader, legacyTmux, ver.Raw, cons); err != nil {
					return false, err
				}
			}
			retired = true
		}
	}
	if !retired {
		shims = append(shims, managedShim{"tmux", "tmux guard", tmuxShimMarker, tmuxShimScript(rkPath)})
	}
	shims = append(shims, managedShim{
		browserShimName, "browser opener", browserMarker, browserShimScript(rkPath, browserMarker, goos == "darwin"),
	})
	if goos == "linux" || uninstall {
		shims = append(shims, managedShim{
			xdgOpenName, "browser opener", xdgOpenMarker, browserShimScript(rkPath, xdgOpenMarker, false),
		})
	}
	inPlace := true
	for _, shim := range shims {
		path := filepath.Join(rkShimsDir(home), shim.name)
		if uninstall {
			if err := removeManagedShim(sink, reader, path, shim.marker, shim.label, shim.name, cons); err != nil {
				return false, err
			}
			continue
		}
		installed, err := installManagedShim(sink, reader, path, shim.marker, shim.label, shim.name, shim.script, cons)
		if err != nil {
			return false, err
		}
		inPlace = inPlace && installed
	}
	return inPlace, nil
}

func applyManagedShims(sink outputSink, reader *bufio.Reader, home, zdotdir, rkPath string, uninstall bool, cons consent, goos string) error {
	inPlace, err := applyManagedShimsFiles(sink, reader, home, rkPath, uninstall, cons, goos)
	if err != nil {
		return err
	}
	if !inPlace {
		sink.Notef("xk agent setup: skipping the PATH block (a managed shim is not in place).\n")
		return nil
	}
	return applyTmuxGuardPathBlocks(sink, reader, home, zdotdir, uninstall, cons)
}

// retireRedundantTmuxShim handles ~/.local/share/rk/shims/tmux when the host's
// resolved real tmux already ships the built-in bare-kill-server guard
// (sahil87/tmux >= 3.8a-hk4): skip installing the shim, and if an rk-owned
// regular-file shim already exists at shimPath, remove it through the standard
// consent flow while leaving browser shims and the shared PATH block intact.
func retireRedundantTmuxShim(sink outputSink, reader *bufio.Reader, shimPath, ver string, cons consent) error {
	current, info, err := readShimEntry(shimPath)
	if err != nil {
		sink.Notef("tmux guard: built into tmux %s — cannot read %s (%v); leaving it untouched.\n", ver, shimPath, err)
		return nil
	}
	if info == nil {
		sink.Notef("tmux guard: built into tmux %s — redundant shim already absent.\n", ver)
		return nil
	}
	isOwned := info.Mode().IsRegular() && (hasShimOwnership(current, tmuxShimMarker) || tmux.SniffsAsShim(shimPath))
	if !isOwned {
		sink.Notef("tmux guard: built into tmux %s — leaving non-HexoKit file at %s untouched.\n", ver, shimPath)
		return nil
	}
	dryMsg := fmt.Sprintf("tmux guard: built into tmux %s — dry run — would remove redundant shim at %s.", ver, shimPath)
	prompt := fmt.Sprintf("Remove redundant tmux shim at %s? [y/N] ", shimPath)
	ok, err := cons.authorizeWrite(sink.data, reader, dryMsg, prompt)
	if err != nil {
		return err
	}
	if !ok {
		if !cons.dryRun {
			sink.Notef("tmux guard: built into tmux %s — redundant shim left in place at %s.\n", ver, shimPath)
		}
		return nil
	}
	if err := os.Remove(shimPath); err != nil {
		return fmt.Errorf("tmux guard: remove %s: %w", shimPath, err)
	}
	sink.Notef("tmux guard: built into tmux %s — removed redundant shim at %s.\n", ver, shimPath)
	return nil
}

// readShimEntry inspects the directory entry before reading. A symlink
// belongs to the user even when it points at a marked shim or a missing file.
func readShimEntry(path string) (string, os.FileInfo, error) {
	info, err := os.Lstat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return "", nil, nil
	}
	if err != nil || !info.Mode().IsRegular() {
		return "", info, err
	}
	data, err := os.ReadFile(path)
	return string(data), info, err
}

func hasShimOwnership(content, marker string) bool {
	_, rest, _ := strings.Cut(content, "\n")
	header, _, _ := strings.Cut(rest, "\n")
	return header == "# "+marker
}
