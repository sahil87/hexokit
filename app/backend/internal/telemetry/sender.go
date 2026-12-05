package telemetry

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"rk/internal/apphome"
	"rk/internal/clientkind"
	"rk/internal/settings"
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

	sendAt  time.Time
	sendDay string
	retry   retryTrigger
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
	today := s.recorder.snapshot(now)
	if !settings.Load().TelemetryEnabled {
		if err := Forget(); err != nil {
			slog.Debug("telemetry: forget install state", "error", err)
		}
		s.sendAt = time.Time{}
		s.retry = retryTrigger{}
		return
	}
	if s.cfg.offReason(true, now, "") != "" || len(today.clients) == 0 || s.retry.waiting(today, now) {
		s.sendAt = time.Time{}
		return
	}
	path, err := apphome.TelemetryPath()
	if err != nil {
		slog.Debug("telemetry: resolve state path", "error", err)
		s.sendAt = time.Time{}
		return
	}
	stored, err := readState(path)
	if err != nil {
		slog.Debug("telemetry: read install state", "error", err)
	}
	if err != nil || len(s.dueClients(now, today, stored)) == 0 {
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
	if err := s.attempt(ctx, now, path, today); err != nil {
		s.retry = retryTrigger{today.day, today.connections, now.Add(retryPeriod)}
		slog.Debug("telemetry: delivery failed", "error", err)
	}
}

func (r retryTrigger) waiting(today observation, now time.Time) bool {
	return today.day == r.day && today.connections == r.connections && (!today.active || now.Before(r.at))
}

func (s *Sender) dueClients(now time.Time, today observation, stored state) []clientkind.Kind {
	if s.cfg.offReason(true, now, stored.RetiredVersion) != "" {
		return nil
	}
	if stored.SentDay != today.day {
		return today.clients
	}
	if stored.SentCount >= maxDailyPings {
		return nil
	}
	clients := mergeKinds(stored.SentClients, today.clients)
	if len(clients) == len(stored.SentClients) {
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
	// A settings or CLI opt-out may have landed while the attempt was reserved.
	if !settings.Load().TelemetryEnabled {
		return Forget()
	}
	current, err := readState(path)
	if err != nil || current.InstallID != ping.InstallID {
		return err
	}
	code, err := s.post(ctx, ping)
	if err != nil {
		return err
	}
	s.retry = retryTrigger{}
	return acknowledge(path, today.day, ping, code)
}

// reserve persists the identity and counts the attempt before making the POST.
// A daemon crash or a retryable response still consumes one slot that day.
func (s *Sender) reserve(now time.Time, path string, today observation) (payload, error) {
	var ping payload
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return ping, err
	}
	err := withStateLock(path, func() error {
		if !settings.Load().TelemetryEnabled {
			return removeState(path)
		}
		current, err := readState(path)
		if err != nil {
			return err
		}
		clients := s.dueClients(now, today, current)
		if len(clients) == 0 {
			return nil
		}
		if current.InstallID == "" {
			current.InstallID = newInstallID()
			current.Schema = schemaVersion
		}
		if current.SentDay != today.day {
			current.SentDay = today.day
			current.SentCount = 0
			current.SentClients = nil
		}
		current.SentCount++
		ping = s.cfg.payload(current.InstallID, clients)
		return writeState(path, current)
	})
	return ping, err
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

func acknowledge(path, day string, ping payload, code int) error {
	return withStateLock(path, func() error {
		if !settings.Load().TelemetryEnabled {
			return removeState(path)
		}
		current, err := readState(path)
		if err != nil || current.InstallID != ping.InstallID {
			return err
		}
		if code == http.StatusGone {
			current.RetiredVersion = ping.Version
		} else if current.SentDay == day {
			current.SentClients = mergeKinds(current.SentClients, ping.Clients)
		} else {
			return nil
		}
		return writeState(path, current)
	})
}
