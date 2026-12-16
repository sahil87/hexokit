package tmux

// shllInstallScript is the official Brew-free HexoKit/shll installer URL used
// in remediation hints when `shll` is not yet on PATH.
const shllInstallScript = "curl -fsSL https://hexokit.com/install | sh"

// genericInstallHint is the fallback when no platform-specific instruction
// applies — the historical doctor hint text, preserved byte-identically.
const genericInstallHint = "install tmux and ensure it is on PATH"

// InstallHint returns a platform-appropriate tmux install instruction for
// remediation messages (the doctor tmux check, the daemon-start precheck).
// Because stock Linux distros and macOS do not ship tmux >= 3.8, `shll install`
// (which provisions a managed static tmux >= 3.8 binary) is the primary fix.
// goos is runtime.GOOS; lookPath is exec.LookPath, injected so tests can
// exercise every branch without depending on the host PATH. The helper only
// probes — it never executes anything.
func InstallHint(goos string, lookPath func(string) (string, error)) string {
	switch goos {
	case "darwin", "linux":
		if _, err := lookPath("shll"); err == nil {
			return "install with: shll install"
		}
		return "install with: " + shllInstallScript
	}
	return genericInstallHint
}

// UpgradeHint composes the full below-floor message shared by every consumer
// (the daemon-start warning, the `xk serve` startup warning, and the doctor
// tmux note) so all render byte-identical text. Stock distro package managers
// (including apt) and older Homebrew installs cannot be relied on to deliver
// tmux >= 3.8, so `shll install` (managed static tmux >= 3.8) is the primary
// remediation on both macOS and Linux. goos is runtime.GOOS; lookPath is
// exec.LookPath, injected so tests exercise every branch without depending on
// the host PATH. The helper only probes — it never executes anything.
func UpgradeHint(goos string, lookPath func(string) (string, error), raw string) string {
	fix := "upgrade tmux to " + FloorString + " or newer"
	switch goos {
	case "darwin", "linux":
		if _, err := lookPath("shll"); err == nil {
			fix = "upgrade with: shll install"
		} else {
			fix = "install shll (" + shllInstallScript + ") then run: shll install"
		}
	}
	return "tmux " + raw + " is below the supported " + FloorString + " — " + fix
}
