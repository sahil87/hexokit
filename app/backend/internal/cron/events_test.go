package cron

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

func TestAppendEvent(t *testing.T) {
	dir := t.TempDir()
	path, err := EventsPath(dir, "work")
	if err != nil {
		t.Fatal(err)
	}
	if events, err := ReadEvents(path); events != nil || err != nil {
		t.Fatalf("absent file: %v, %v", events, err)
	}
	for i := 0; i <= maxEventLines; i++ {
		ev := Event{ID: fmt.Sprint(i), Kind: EventPlanDone, Group: "auth", Items: 2}
		if err := AppendEvent(dir, "work", ev); err != nil {
			t.Fatal(err)
		}
		if err := AppendEvent(dir, "work", ev); err != nil {
			t.Fatal(err)
		}
	}
	events, err := ReadEvents(path)
	if err != nil || len(events) != maxEventLines {
		t.Fatalf("retained %d events, error %v", len(events), err)
	}
	for i, ev := range events {
		if ev.ID != fmt.Sprint(i+1) || ev.TS <= 0 || ev.Group != "auth" || ev.Items != 2 {
			t.Fatalf("event %d = %+v", i, ev)
		}
	}
}

func TestConcurrentEventAppends(t *testing.T) {
	dir := t.TempDir()
	ev := Event{ID: "same", TS: 42, Kind: EventPlanDone, Group: "auth", Items: 1}
	errs := make(chan error, 8)
	for range cap(errs) {
		go func() { errs <- AppendEvent(dir, "work", ev) }()
	}
	for range cap(errs) {
		if err := <-errs; err != nil {
			t.Fatal(err)
		}
	}
	events, err := ReadEvents(filepath.Join(dir, "work.events"))
	if err != nil || len(events) != 1 || events[0].ID != ev.ID {
		t.Fatalf("events = %v, %v", events, err)
	}
}

func TestReadEventsToleratesBrokenLines(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "work.events")
	if err := os.WriteFile(path, []byte("junk\n"+`{"id":"broken`), 0600); err != nil {
		t.Fatal(err)
	}
	ev := Event{ID: "done", TS: 42, Kind: EventPlanDone, Group: "auth", Items: 1}
	if err := AppendEvent(dir, "work", ev); err != nil {
		t.Fatal(err)
	}
	events, err := ReadEvents(path)
	if err != nil || len(events) != 1 || events[0].ID != ev.ID {
		t.Fatalf("events = %v, %v", events, err)
	}
	if _, err := ReadEvents(dir); err == nil {
		t.Fatal("directory in place of events file was treated as empty")
	}
}

func TestParseEventKind(t *testing.T) {
	if kind, err := ParseEventKind("plan-done"); err != nil || kind != EventPlanDone {
		t.Fatalf("kind = %q, %v", kind, err)
	}
	if _, err := ParseEventKind("agent-state-change"); err == nil {
		t.Fatal("cursor wake accepted as a durable event")
	}
}
