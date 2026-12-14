package tmux

import "hexokit/build"

// DefaultConfigBytes returns the embedded tmux.conf content.
func DefaultConfigBytes() []byte {
	return build.TmuxConfig
}
