package operatorloop

import (
	"context"
	"time"

	"hexokit/internal/operator"
	"hexokit/internal/tmux"
)

// IdleRecheck is the live cron seam. A missing ledger or pane snapshot leaves
// the ladder in charge of the next check.
func IdleRecheck(ctx context.Context, server string, windows []tmux.WindowInfo) time.Time {
	if len(windows) == 0 {
		return time.Time{}
	}
	path, err := statePathFn(ctx, server)
	if err != nil {
		return time.Time{}
	}
	st, err := loadStateFn(path)
	if err != nil {
		return time.Time{}
	}
	return operator.PendingIdleRecheck(st, windows)
}
