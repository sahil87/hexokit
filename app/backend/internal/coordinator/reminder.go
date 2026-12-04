package coordinator

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"rk/internal/cron"
)

const reminderName = "coordinator shift deadline"
const reminderText = "Check the current private coordinator shift status and hand back if due. This reminder confers no authority."

// The same stable name allows a retry after cron.Add succeeded but its receipt
// was lost. All coordinator cron writes run under the private assignment lock.
func (p Policy) reconcileReminder(shift Shift, present bool) error {
	dir := filepath.Join(p.StateHome, "cron")
	if err := securePath(dir, p.Service, true, true); err != nil {
		return err
	}
	path, err := cron.EntriesPath(dir, p.Server)
	if err != nil {
		return err
	}
	if err = securePath(path, p.Service, false, true); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return updateReminder(dir, p.Server, shift, present)
}

func updateReminder(dir, server string, shift Shift, present bool) error {
	var schedule cron.Schedule
	if shift.ID != "" {
		end, err := deadline(shift.Expires)
		if err != nil {
			return err
		}
		// The daemon and the sudo caller may have different local zones.
		at := end.Add(time.Minute - time.Nanosecond).Truncate(time.Minute).UTC()
		schedule = cron.Schedule{Kind: cron.ScheduleCron, Expr: fmt.Sprintf("CRON_TZ=UTC %d %d %d %d *", at.Minute(), at.Hour(), at.Day(), at.Month()), CatchUp: cron.CatchUpOnce}
	}
	entry := cron.Entry{Name: reminderName + " " + shift.ID, Target: cron.Target{Kind: cron.TargetRole, Role: "coordinator"}, Payload: reminderText, Schedule: schedule, Deliver: cron.DeliverSkipIfBusy, IfAbsent: cron.IfAbsentSkip, CreatedBy: cron.CreatedBy{At: time.Now().Unix()}}
	return cron.ReconcileEntry(dir, server, entry, present, func(e cron.Entry) bool { return strings.HasPrefix(e.Name, reminderName+" ") })
}
