package telemetry

import (
	"context"
	"errors"
	"fmt"
	"time"

	"hexokit/internal/settings"
)

// switchLockWait outlasts one hold of the lock by the sender: its own
// request, which the shared sender bounds at five seconds, or one upload of
// recorded uses, which flushTimeout bounds. A variable so tests need not wait
// it out.
var switchLockWait = 6 * time.Second

// WhileNotSending runs save, which writes HexoKit's telemetry switch, while
// the daemon has no request in flight and cannot start one. A switch-off
// saved this way is never followed by a ping, the daemon's own or one it
// uploads for another tool: the sender rereads the switch under the same lock
// before its request and before each upload, and holds the lock until the
// collector has answered. The daemon and the CLI both write the switch
// through here. When the lock cannot be had, nothing is saved and the caller
// is told, so a reported switch-off always holds. An edit to config.yaml by
// hand takes no lock and is seen at the sender's next read.
func WhileNotSending(save func() error) error {
	release, err := settings.LockTelemetrySwitch(switchLockWait)
	if errors.Is(err, context.DeadlineExceeded) {
		return errors.New("a usage ping is being sent, so the telemetry switch was not changed; try again")
	}
	if err != nil {
		return fmt.Errorf("the telemetry switch could not be locked and was not changed: %w", err)
	}
	defer release()
	return save()
}
