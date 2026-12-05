package telemetry

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"time"

	"rk/internal/apphome"
	"rk/internal/clientkind"
)

const (
	debounce    = time.Minute
	tickPeriod  = time.Minute
	retryPeriod = time.Hour
	pingTimeout = 10 * time.Second
)

type Sender struct {
	cfg      Config
	recorder *Recorder
	client   *http.Client

	// The immediate Settings opt-out shares this mutex with the sender loop's
	// filesystem operations and access to the last observed retirement.
	stateMu sync.Mutex

	sendAt            time.Time
	sendDay           string
	retry             retryTrigger
	cleanupPending    bool
	retiredVersion    string
	retirementPending bool
}

type retryTrigger struct {
	day         string
	connections uint64
	at          time.Time
}

func New(cfg Config) *Sender {
	return &Sender{
		cfg:      cfg,
		recorder: newRecorder(),
		client: &http.Client{
			CheckRedirect: func(*http.Request, []*http.Request) error {
				return http.ErrUseLastResponse
			},
		},
	}
}

func (s *Sender) Recorder() *Recorder { return s.recorder }

// OptOut applies a committed Settings opt-out and wakes the sender so it
// can retry if state cleanup fails. It never waits for the collector.
func (s *Sender) OptOut() error {
	s.recorder.markOptOut()
	defer s.recorder.signal()
	path, err := apphome.TelemetryPath()
	if err != nil {
		return err
	}
	return s.forgetState(path)
}

// Run processes connections, UTC rollover and retries in one sender goroutine.
func (s *Sender) Run(ctx context.Context) {
	ticker := time.NewTicker(tickPeriod)
	defer ticker.Stop()
	for ctx.Err() == nil {
		s.step(ctx, time.Now())
		var timer *time.Timer
		var due <-chan time.Time
		if !s.sendAt.IsZero() {
			timer = time.NewTimer(time.Until(s.sendAt))
			due = timer.C
		}
		select {
		case <-ctx.Done():
		case <-s.recorder.wake:
		case <-ticker.C:
		case <-due:
		}
		if timer != nil {
			timer.Stop()
		}
	}
}

func (s *Sender) step(ctx context.Context, now time.Time) {
	path, err := apphome.TelemetryPath()
	if err != nil {
		slog.Debug("telemetry: resolve state path", "error", err)
		s.sendAt = time.Time{}
		return
	}
	retirementErr := s.persistRetirement(path)
	if retirementErr != nil {
		slog.Debug("telemetry: record collector retirement", "error", retirementErr)
	}
	today, err := s.recorder.snapshot(now)
	s.cleanUp(path)
	if err != nil {
		slog.Debug("telemetry: read preference", "error", err)
		s.sendAt = time.Time{}
		return
	}
	if !today.enabled || s.cleanupPending || retirementErr != nil ||
		s.cfg.offReason(true, now, s.retiredVersion) != "" ||
		len(today.clients) == 0 || s.retry.waiting(today, now) {
		s.sendAt = time.Time{}
		return
	}
	stored, err := readState(path)
	if err != nil {
		slog.Debug("telemetry: read install state", "error", err)
	}
	if err != nil || len(s.eligibleClients(now, today, stored)) == 0 {
		s.sendAt = time.Time{}
		return
	}
	if s.sendAt.IsZero() || s.sendDay != today.day {
		s.sendAt, s.sendDay = now.Add(debounce), today.day
		return
	}
	if now.Before(s.sendAt) {
		return
	}
	s.sendAt = time.Time{}
	err = s.attempt(ctx, now, path, today)
	if s.cleanUp(path) {
		return
	}
	if err != nil {
		s.retry = retryTrigger{today.day, today.connections, now.Add(retryPeriod)}
		slog.Debug("telemetry: delivery failed", "error", err)
	}
}

func (r retryTrigger) waiting(today observation, now time.Time) bool {
	return today.day == r.day && today.connections == r.connections && (!today.active || now.Before(r.at))
}

func (s *Sender) cleanUp(path string) bool {
	if s.recorder.takeOptOut() {
		s.cleanupPending = true
	}
	if !s.cleanupPending {
		return false
	}
	s.sendAt = time.Time{}
	s.retry = retryTrigger{}
	if err := s.forgetState(path); err != nil {
		slog.Debug("telemetry: forget install state", "error", err)
	} else {
		s.cleanupPending = false
	}
	return true
}

func (s *Sender) forgetState(path string) error {
	s.stateMu.Lock()
	defer s.stateMu.Unlock()
	return forgetState(path, s.retiredVersion)
}

func (s *Sender) eligibleClients(now time.Time, today observation, stored state) []clientkind.Kind {
	if s.cfg.offReason(true, now, stored.RetiredVersion) != "" {
		return nil
	}
	if stored.AttemptDay != today.day {
		return today.clients
	}
	if stored.SentCount >= maxDailyPings {
		return nil
	}
	clients := mergeKinds(stored.Acknowledged, stored.Attempted)
	clients = mergeKinds(clients, today.clients)
	if len(clients) == len(stored.Acknowledged) {
		return nil
	}
	return clients
}

func (s *Sender) attempt(ctx context.Context, now time.Time, path string, today observation) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	ping, err := s.reserve(now, path, today)
	if err != nil || len(ping.Clients) == 0 {
		return err
	}
	// Check for an opt-out that landed while reserving the attempt.
	if enabled, err := s.recorder.canSend(); err != nil || !enabled {
		return err
	}
	current, err := readState(path)
	if err != nil || current.InstallID != ping.InstallID {
		return err
	}
	code, err := s.post(ctx, ping)
	if code == http.StatusGone {
		s.stateMu.Lock()
		s.retiredVersion = ping.Version
		s.stateMu.Unlock()
		s.retirementPending = true
		err = s.persistRetirement(path)
	}
	if err != nil || code == http.StatusGone {
		_, preferenceErr := s.recorder.canSend()
		return errors.Join(err, preferenceErr)
	}
	s.retry = retryTrigger{}
	return s.acknowledge(path, today.day, ping, code)
}

func (s *Sender) persistRetirement(path string) error {
	if !s.retirementPending {
		return nil
	}
	s.stateMu.Lock()
	defer s.stateMu.Unlock()
	current, err := readState(path)
	if err != nil {
		return err
	}
	// If the CLI erased the reservation while the request was in flight,
	// persist the retirement without restoring the deleted identity.
	if current.RetiredVersion != s.retiredVersion {
		current.RetiredVersion = s.retiredVersion
		if err := writeState(path, current); err != nil {
			return err
		}
	}
	s.retirementPending = false
	return nil
}

// reserve persists the identity and counts the attempt before making the POST.
// A daemon crash or a retryable response still consumes one slot that day.
func (s *Sender) reserve(now time.Time, path string, today observation) (payload, error) {
	s.stateMu.Lock()
	defer s.stateMu.Unlock()
	if enabled, err := s.recorder.canSend(); err != nil || !enabled {
		return payload{}, err
	}
	current, err := readState(path)
	if err != nil {
		return payload{}, err
	}
	clients := s.eligibleClients(now, today, current)
	if len(clients) == 0 {
		return payload{}, nil
	}
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return payload{}, err
	}
	if current.InstallID == "" {
		current.Schema = schemaVersion
		current.InstallID = newInstallID()
	}
	if current.AttemptDay != today.day {
		current.AttemptDay = today.day
		current.SentCount = 0
		current.Acknowledged = nil
	}
	current.SentCount++
	current.Attempted = clients
	if err := writeState(path, current); err != nil {
		return payload{}, err
	}
	return s.cfg.payload(current.InstallID, clients), nil
}

func (s *Sender) post(ctx context.Context, ping payload) (int, error) {
	body, err := json.Marshal(ping)
	if err != nil {
		return 0, err
	}
	ctx, cancel := context.WithTimeout(ctx, pingTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, s.cfg.URL, bytes.NewReader(body))
	if err != nil {
		return 0, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", ping.Tool+"/"+ping.Version)
	resp, err := s.client.Do(req)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()
	switch resp.StatusCode {
	case http.StatusNoContent, http.StatusGone:
		return resp.StatusCode, nil
	case http.StatusBadRequest, http.StatusNotFound, http.StatusMethodNotAllowed, http.StatusRequestEntityTooLarge:
		slog.Debug("telemetry: collector rejected payload", "status", resp.StatusCode)
		return resp.StatusCode, nil
	default:
		return 0, fmt.Errorf("collector returned HTTP %d", resp.StatusCode)
	}
}

func (s *Sender) acknowledge(path, day string, ping payload, code int) error {
	s.stateMu.Lock()
	defer s.stateMu.Unlock()
	if enabled, err := s.recorder.canSend(); err != nil || !enabled {
		return err
	}
	current, err := readState(path)
	if err != nil || current.InstallID != ping.InstallID || current.AttemptDay != day {
		return err
	}
	current.Acknowledged = mergeKinds(current.Acknowledged, ping.Clients)
	if code == http.StatusNoContent {
		if current.SentDay != day {
			current.SentClients = nil
		}
		current.SentDay = day
		current.SentClients = mergeKinds(current.SentClients, ping.Clients)
	}
	return writeState(path, current)
}
