package gigfacts

import "fmt"

// installHintFormat is the one error sentence a gig-dependent feature stops
// with when gig is missing: no silent fallback to a private copy of the facts
// (the slimming plan's Rule 3).
const installHintFormat = "gig is required for %s: install it with shll install (brew install sahil87/tap/gig)"

// InstallHint renders the install-hint sentence for a gig-dependent feature.
// riff and cmd/rk both route through it so the surface never grows a second
// copy of the sentence.
func InstallHint(what string) string {
	return fmt.Sprintf(installHintFormat, what)
}
