//go:build !linux

package coordinator

import (
	"errors"
	"time"
)

func systemClock() (time.Time, error) {
	return time.Now().UTC(), errors.New("clock verification requires a Linux dispatch host")
}

func currentBoot() (bootObservation, error) {
	return bootObservation{}, errors.New("elapsed clock unavailable for timed decisions")
}
