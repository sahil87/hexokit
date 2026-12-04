//go:build linux

package coordinator

import (
	"errors"
	"os"
	"strings"
	"time"

	"golang.org/x/sys/unix"
)

func systemClock() (time.Time, error) {
	var tx unix.Timex
	state, err := unix.Adjtimex(&tx)
	if err != nil || state == unix.TIME_ERROR || tx.Status&unix.STA_UNSYNC != 0 {
		return time.Now().UTC(), errors.New("kernel clock is unsynchronized")
	}
	return time.Now().UTC(), nil
}

func currentBoot() (bootObservation, error) {
	id, err := os.ReadFile("/proc/sys/kernel/random/boot_id")
	if err != nil {
		return bootObservation{}, err
	}
	var ts unix.Timespec
	if err := unix.ClockGettime(unix.CLOCK_BOOTTIME, &ts); err != nil {
		return bootObservation{}, err
	}
	return bootObservation{id: strings.TrimSpace(string(id)), ns: ts.Nano()}, nil
}
