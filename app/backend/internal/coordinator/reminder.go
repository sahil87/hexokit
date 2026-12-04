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
func (p Policy) reconcileReminder(shift *Shift, closedID string) error {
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
	return updateReminder(dir, p.Server, shift, closedID)
}

func updateReminder(dir, server string, shift *Shift, closedID string) error {
	path, err := cron.EntriesPath(dir, server)
	if err != nil {
		return err
	}
	entries, diags := cron.LoadEntries(path)
	if len(diags) > 0 {
		return errors.New("cron inventory incomplete; reconcile local cron file")
	}
	name := reminderName + " " + closedID
	var expected cron.Schedule
	if shift != nil {
		name = reminderName + " " + shift.ID
		end, err := deadline(shift.Expires)
		if err != nil {
			return err
		}
		// Express this occurrence explicitly in UTC so the sudo caller and the
		// daemon can have different local zones. Handback removes the entry.
		at := end.Add(time.Minute - time.Nanosecond).Truncate(time.Minute).UTC()
		expected = cron.Schedule{Kind: cron.ScheduleCron, Expr: fmt.Sprintf("CRON_TZ=UTC %d %d %d %d *", at.Minute(), at.Hour(), at.Day(), at.Month()), CatchUp: cron.CatchUpOnce}
	}
	var found string
	for _, e := range entries {
		if !strings.HasPrefix(e.Name, reminderName+" ") {
			continue
		}
		if found != "" || e.Name != name || e.Payload != reminderText || e.Target != (cron.Target{Kind: cron.TargetRole, Role: "coordinator"}) || e.Run != "" || len(e.Respawn) > 0 || e.Muted || e.MutedUntil != 0 || e.WakeOn != nil || e.Deliver != cron.DeliverSkipIfBusy || e.IfAbsent != cron.IfAbsentSkip || shift != nil && e.Schedule != expected {
			return errors.New("ambiguous or edited coordinator reminder")
		}
		found = e.ID
	}
	if shift == nil {
		if found != "" {
			_, err = cron.Remove(dir, server, found)
		}
		return err
	}
	if found != "" {
		return nil
	}
	_, err = cron.Add(dir, server, cron.Entry{Name: name, Target: cron.Target{Kind: cron.TargetRole, Role: "coordinator"}, Payload: reminderText, Schedule: expected, Deliver: cron.DeliverSkipIfBusy, IfAbsent: cron.IfAbsentSkip, CreatedBy: cron.CreatedBy{At: time.Now().Unix()}})
	return err
}
