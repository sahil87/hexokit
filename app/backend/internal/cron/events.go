package cron

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"time"

	"hexokit/internal/fsatomic"
)

const (
	maxEventLines = 200
	eventLockWait = 2 * time.Second
	eventLockPoll = 20 * time.Millisecond
)

// EventKind identifies a durable cron event.
type EventKind string

const EventPlanDone EventKind = "plan-done"

func ParseEventKind(value string) (EventKind, error) {
	if value == string(EventPlanDone) {
		return EventPlanDone, nil
	}
	return "", fmt.Errorf("unknown cron event kind %q", value)
}

// Event is a server-local record. TS is the append time in unix seconds.
type Event struct {
	ID    string    `json:"id"`
	TS    int64     `json:"ts"`
	Kind  EventKind `json:"kind"`
	Group string    `json:"group"`
	Items int       `json:"items"`
	PRs   []string  `json:"prs"`
}

// AppendEvent publishes an event once while its ID is in the retained tail.
func AppendEvent(dir, slug string, ev Event) error {
	path, err := EventsPath(dir, slug)
	if err != nil {
		return err
	}
	if err := EnsureDir(dir); err != nil {
		return err
	}
	// The stable lock inode spans appends and atomic replacements of the data.
	release, err := fsatomic.AcquireLock(path+".lock", eventLockWait, eventLockPoll)
	if err != nil {
		return err
	}
	defer release()

	data, err := readEventFile(path)
	if err != nil {
		return err
	}
	found := false
	for _, existing := range parseEvents(data) {
		if existing.ID == ev.ID {
			found = true
			break
		}
	}
	if !found {
		if ev.TS == 0 {
			ev.TS = time.Now().Unix()
		}
		line, err := json.Marshal(ev)
		if err != nil {
			return err
		}
		// Isolate an unterminated line left by an interrupted writer.
		if len(data) > 0 && data[len(data)-1] != '\n' {
			line = append([]byte{'\n'}, line...)
		}
		line = append(line, '\n')
		if err := appendEventLine(path, line); err != nil {
			return err
		}
		data = append(data, line...)
	}
	lines := bytes.Split(bytes.TrimSuffix(data, []byte{'\n'}), []byte{'\n'})
	if len(lines) > maxEventLines {
		tail := bytes.Join(lines[len(lines)-maxEventLines:], []byte{'\n'})
		return fsatomic.WriteFile(path, append(tail, '\n'), fileMode)
	}
	return nil
}

func appendEventLine(path string, line []byte) error {
	f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, fileMode)
	if err != nil {
		return err
	}
	_, err = f.Write(line)
	return errors.Join(err, f.Close())
}

// ReadEvents reads a server's events without a lock. A missing file is empty.
func ReadEvents(path string) ([]Event, error) {
	data, err := readEventFile(path)
	if err != nil {
		return nil, err
	}
	return parseEvents(data), nil
}

func readEventFile(path string) ([]byte, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	return data, err
}

func parseEvents(data []byte) []Event {
	var events []Event
	for _, line := range bytes.Split(data, []byte{'\n'}) {
		var ev Event
		if json.Unmarshal(line, &ev) == nil && ev.ID != "" {
			if _, err := ParseEventKind(string(ev.Kind)); err == nil {
				events = append(events, ev)
			}
		}
	}
	return events
}
