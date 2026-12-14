// Package telemetry decides when the daemon reports the day's connected
// client kinds and when it uploads the uses the toolkit's command-line tools
// recorded. The shll toolkit's shared sender owns the payloads, the machine's
// install ID, the collector endpoint and the daily state.
package telemetry

import (
	"context"
	"log/slog"
	"os"
	"slices"
	"time"

	shared "github.com/sahil87/shll/src/telemetry"
	"github.com/sahil87/shll/src/telemetry/upload"

	"hexokit/internal/clientkind"
	"hexokit/internal/settings"
)

// tool is HexoKit's name in the shared contract's tool allowlist.
const tool = "hexokit"

const (
	// debounce groups clients that connect together into one ping.
	debounce = time.Minute
	// recheckPeriod is the wait after an attempt that reported nothing. It
	// matches the shared sender's own hold on an unanswered request.
	recheckPeriod = 15 * time.Minute
)

// Variables so tests need not wait them out.
var (
	// tickPeriod bounds how late the sender notices UTC rollover, a shown
	// notice, and an elapsed recheck, and is how often it uploads recorded
	// uses.
	tickPeriod = time.Minute
	// flushTimeout bounds how long one upload of recorded uses holds the
	// sender and the switch lock, however many tools have a use, however
	// slowly the collector answers, and whatever a state file does when read.
	// It is no longer than the shared sender's bound on a single request,
	// which switchLockWait outlasts.
	flushTimeout = 5 * time.Second
)

// NoticeGate reports when HexoKit's own in-app telemetry notice was first shown.
type NoticeGate interface {
	ShownAt() (time.Time, bool)
}

// GracePeriod is the time between the in-app notice first appearing and the first ping.
const GracePeriod = shared.NoticeGrace

type Config struct {
	Version string
	// Release is the release workflow's build stamp. A binary built anywhere
	// else never sends, whatever its version.
	Release bool
	Gate    NoticeGate
}

// sendingVersion is the version handed to the shared sender. Without the
// release stamp it is empty, which the shared sender takes for a development
// build: a version stamped by a local build cannot open that gate.
func (cfg Config) sendingVersion() string {
	if !cfg.Release {
		return ""
	}
	return cfg.Version
}

// noticeShown is the in-app mark, absent when there is no gate or no mark.
func (cfg Config) noticeShown() (time.Time, bool) {
	if cfg.Gate == nil {
		return time.Time{}, false
	}
	return cfg.Gate.ShownAt()
}

// releaseBuild reports whether this build ever sends: it carries the release
// stamp and the shared sender accepts its version. For such a build the
// answer reads the machine's shared files.
func (cfg Config) releaseBuild() bool {
	return cfg.Release && shared.Inspect(tool, cfg.sendingVersion(), "", nil).Version != ""
}

// Sender reads the shared library's files from its own goroutine and from the
// one upload it runs beside it. A shared file that cannot be read then stalls
// telemetry, never daemon start or a client connection, and a recorded use
// that cannot be read stalls only the uploads.
type Sender struct {
	cfg      Config
	recorder *Recorder
	// inspected records that the build has been checked on the first step,
	// and official is what that check found: a build that ever sends.
	inspected bool
	official  bool
	// stopped is set once nothing can change within this process: a
	// development build, the daemon's own environment, or a retired version.
	stopped bool

	day      string
	reported []clientkind.Kind
	sendAt   time.Time
	retry    retryTrigger
	// stamp identifies the machine's shared telemetry files as of the last
	// step, and wasOff is the switch as that step read it. Until the first
	// step has taken a stamp, nothing is vouched for.
	stamp   sharedStamp
	stamped bool
	wasOff  bool
	// noticeSynced is the in-app mark last handed to the shared sender.
	noticeSynced time.Time
	// requested is the step time of the daemon's last own request.
	requested time.Time
	// stalled is an upload that outlived flushTimeout, closed when it
	// returns. No other upload starts until then.
	stalled <-chan struct{}
}

// retryTrigger holds the next attempt off after one that reported nothing.
type retryTrigger struct {
	at          time.Time
	connections uint64
}

func New(cfg Config) *Sender {
	return &Sender{cfg: cfg, recorder: newRecorder()}
}

func (s *Sender) Recorder() *Recorder { return s.recorder }

// Run processes connections, UTC rollover, rechecks and, once a tick, the
// upload of recorded uses in one sender goroutine.
func (s *Sender) Run(ctx context.Context) {
	ticker := time.NewTicker(tickPeriod)
	defer ticker.Stop()
	ticked := false
	for ctx.Err() == nil {
		now := time.Now()
		s.step(ctx, now)
		if ticked {
			s.flush(ctx, now)
		}
		ticked = false
		var timer *time.Timer
		var due <-chan time.Time
		if s.sendAt.After(now) {
			timer = time.NewTimer(time.Until(s.sendAt))
			due = timer.C
		}
		select {
		case <-ctx.Done():
		case <-s.recorder.wake:
		case <-ticker.C:
			ticked = true
		case <-due:
		}
		if timer != nil {
			timer.Stop()
		}
	}
}

func (s *Sender) step(ctx context.Context, now time.Time) {
	if !s.inspected {
		s.inspected, s.official = true, s.cfg.releaseBuild()
		s.stopped = !s.official
	}
	if s.stopped {
		return
	}
	today, err := s.recorder.snapshot(now)
	if err != nil {
		slog.Debug("telemetry: read preference", "error", err)
		s.sendAt = time.Time{}
		return
	}
	if today.day != s.day {
		// A debounce armed before midnight belongs to the day that ended.
		s.day, s.reported, s.sendAt = today.day, nil, time.Time{}
	}
	switch s.machineSwitch(today) {
	case machineOff:
		s.sendAt = time.Time{}
		return
	case machineChanged:
		// The clients still connected go out one debounce from here, once a
		// later step has vouched for them. With none, the next connection
		// starts its own debounce.
		s.sendAt = time.Time{}
		if today.active && today.enabled {
			s.sendAt = now.Add(debounce)
		}
		return
	case machineOn:
	}
	pending := slices.ContainsFunc(today.clients, func(kind clientkind.Kind) bool {
		return !slices.Contains(s.reported, kind)
	})
	if !s.noticeElapsed(now, pending) || !today.enabled || !pending || s.retry.waiting(today, now) {
		s.sendAt = time.Time{}
		return
	}
	if s.sendAt.IsZero() {
		s.sendAt = now.Add(debounce)
		return
	}
	if now.Before(s.sendAt) {
		return
	}
	s.sendAt = time.Time{}
	s.send(ctx, now, today)
}

// machineState is what one step learned about the machine-wide switch.
type machineState int

const (
	// machineOn: every kind captured by this step was seen with the switch on.
	machineOn machineState = iota
	// machineOff: the switch is off and the day's kinds are discarded.
	machineOff
	// machineChanged: the switch may have been off since the previous step.
	machineChanged
)

// machineSwitch decides whether the kinds in today were all seen while the
// machine-wide switch allowed telemetry. The kinds are captured first, then
// the switch is read, then the shared files are identified: turning the
// switch off or on rewrites them, so files unchanged since the previous step
// mean the reading held for everything captured. On a change, or on the first
// reading that is on after one that was off, the step keeps only what is
// connected now and sends nothing; the next step starts from there.
func (s *Sender) machineSwitch(today observation) machineState {
	off := (today.active || len(today.clients) != 0) && shared.ReadMachine().Disabled
	stamp := readSharedStamp()
	changed := !s.stamped || !stamp.same(s.stamp) || (s.wasOff && !off)
	s.stamp, s.stamped, s.wasOff = stamp, true, off
	if changed {
		// Off also forgets the days sent, so nothing counts as answered.
		s.reported = nil
		s.recorder.resync()
	}
	if off {
		s.recorder.discard()
		return machineOff
	}
	if changed {
		return machineChanged
	}
	return machineOn
}

// sharedStamp identifies the machine's shared telemetry file and the marker
// the shared sender leaves beside it when an opt-out could not take the
// file's lock (its README names both). Neither file is opened, so taking a
// stamp cannot block. A missing file is nil.
type sharedStamp struct {
	config, marker os.FileInfo
}

func readSharedStamp() sharedStamp {
	path, err := shared.ConfigPath()
	if err != nil {
		return sharedStamp{}
	}
	config, _ := os.Stat(path)
	marker, _ := os.Stat(path + ".disabled")
	return sharedStamp{config: config, marker: marker}
}

func (a sharedStamp) same(b sharedStamp) bool {
	return sameFile(a.config, b.config) && sameFile(a.marker, b.marker)
}

// sameFile reports whether a file was neither replaced nor rewritten.
func sameFile(a, b os.FileInfo) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return os.SameFile(a, b) && a.ModTime().Equal(b.ModTime()) && a.Size() == b.Size()
}

func (r retryTrigger) waiting(today observation, now time.Time) bool {
	if r.at.IsZero() {
		return false
	}
	return now.Before(r.at) || (!today.active && today.connections == r.connections)
}

// noticeElapsed reports whether HexoKit's own notice has been up for the
// grace period, and hands a new mark to the shared sender so its gate opens
// no later than this one. A notice another tool printed in a terminal never
// satisfies it. The mark is read only while it can change the outcome.
func (s *Sender) noticeElapsed(now time.Time, pending bool) bool {
	if !pending && !s.noticeSynced.IsZero() {
		return true
	}
	shown, ok := s.cfg.noticeShown()
	if !ok {
		return false
	}
	if !shown.Equal(s.noticeSynced) {
		if err := shared.MarkNoticeShown(shown); err != nil {
			slog.Debug("telemetry: record the notice", "error", err)
			return false
		}
		s.noticeSynced = shown
	}
	return !now.Before(shown.Add(GracePeriod))
}

func (s *Sender) send(ctx context.Context, now time.Time, today observation) {
	// Held until the collector has answered, so a switch-off written through
	// WhileNotSending lands before the recheck below or after the request.
	release, err := settings.LockTelemetrySwitch(0)
	if err != nil {
		slog.Debug("telemetry: switch lock", "error", err)
		return
	}
	defer release()
	s.requested = now
	if allowed, err := s.recorder.canSend(); err != nil || !allowed {
		return
	}
	// The shared files moved after this step vouched for today's kinds.
	if !readSharedStamp().same(s.stamp) {
		return
	}
	outcome, reason := upload.Send(ctx, tool, s.cfg.sendingVersion(), contractClients(today.clients))
	switch outcome {
	case shared.Sent, shared.Rejected:
		s.settle(today)
	case shared.Retired:
		s.stopped = true
	case shared.Failed:
		s.recheck(today, now)
	case shared.Skipped:
		s.skipped(reason, today, now)
	}
}

func (s *Sender) skipped(reason shared.Reason, today observation, now time.Time) {
	slog.Debug("telemetry: nothing sent", "reason", string(reason))
	switch reason {
	case shared.ReasonSentToday:
		s.settle(today)
	case shared.ReasonDevBuild, shared.ReasonUnknownTool, shared.ReasonDoNotTrack, shared.ReasonCI, shared.ReasonRetired:
		s.stopped = true
	case shared.ReasonDisabled:
		// The machine-wide switch went off after this step read it.
		s.recorder.discard()
		s.recheck(today, now)
	case shared.ReasonNoNotice, shared.ReasonGrace:
		// The shared record is missing or newer than the in-app mark.
		s.noticeSynced = time.Time{}
		s.recheck(today, now)
	default:
		s.recheck(today, now)
	}
}

func (s *Sender) settle(today observation) {
	s.reported = today.clients
	s.retry = retryTrigger{}
}

func (s *Sender) recheck(today observation, now time.Time) {
	s.retry = retryTrigger{at: now.Add(recheckPeriod), connections: today.connections}
}

// flush uploads the uses the toolkit's command-line tools recorded today. A
// tool records and leaves the sending to shll; the daemon covers a machine
// that has no shll, or one too old to upload. The shared uploader applies the
// machine's rules to each use itself: the environment, the machine-wide
// switch, a retired version, the UTC day, and the shared notice gate a tool
// had to pass to record at all. So the upload waits for neither HexoKit's own
// notice nor a connected client, and a stop the collector asked of HexoKit's
// version does not stop it. The release stamp and HexoKit's switch do.
func (s *Sender) flush(ctx context.Context, now time.Time) {
	if !s.official || s.ownRequestNear(now) || s.uploadStalled() {
		return
	}
	// Held until the last request has been answered or given up, so a
	// switch-off written through WhileNotSending lands before the read below
	// or after the upload.
	release, err := settings.LockTelemetrySwitch(0)
	if err != nil {
		slog.Debug("telemetry: switch lock", "error", err)
		return
	}
	defer release()
	if enabled, err := settings.LoadTelemetryPreference(); err != nil || !enabled {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, flushTimeout)
	defer cancel()
	// The shared uploader reads the shared state with no deadline, and so
	// does the look at its directory, so both run beside the sender. Once ctx
	// has ended the uploader can start no request and write no file, which is
	// what lets the lock go while it is still reading.
	done := make(chan struct{})
	go func() {
		defer close(done)
		// A listing that outlived the bound starts no reads of its own.
		if !sharedStatePlain() || ctx.Err() != nil {
			return
		}
		for _, use := range upload.Flush(ctx) {
			slog.Debug("telemetry: recorded use", "tool", use.Tool, "outcome", outcomeName(use.Outcome), "reason", string(use.Reason))
		}
	}()
	select {
	case <-done:
	case <-ctx.Done():
		s.stalled = done
	}
}

// sharedStatePlain reports whether the shared state directory holds nothing
// but plain files and directories. The shared uploader rereads a tool's file
// while it holds the machine's telemetry lock, and a read that never returns
// would keep that lock, and with it every tool's telemetry, until the daemon
// exited. A pipe, a device or a link found there is therefore not handed to
// it. No file is opened, so the check cannot block on one. It does not cover
// a file swapped for a pipe while an upload runs: only the shared library can
// refuse to read that. A directory that cannot be listed holds nothing to
// upload.
func sharedStatePlain() bool {
	dir, err := shared.StateDir()
	if err != nil {
		return false
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return false
	}
	for _, entry := range entries {
		if kind := entry.Type(); !kind.IsRegular() && !kind.IsDir() {
			slog.Debug("telemetry: the shared state directory holds a pipe, a device or a link; nothing uploaded")
			return false
		}
	}
	return true
}

// uploadStalled reports whether an upload that outlived its bound has still
// not returned. At most one is ever left running: each holds a thread for as
// long as its read blocks.
func (s *Sender) uploadStalled() bool {
	if s.stalled == nil {
		return false
	}
	select {
	case <-s.stalled:
		s.stalled = nil
		return false
	default:
		return true
	}
}

// ownRequestNear reports whether the daemon's own request is armed or went
// out within the last tick. The upload stays clear of both, so the sender
// never takes the switch lock twice in a row and a switch write waits out one
// hold at most.
func (s *Sender) ownRequestNear(now time.Time) bool {
	return !s.sendAt.IsZero() || now.Sub(s.requested) < tickPeriod
}

func outcomeName(outcome shared.Outcome) string {
	switch outcome {
	case shared.Skipped:
		return "skipped"
	case shared.Sent:
		return "sent"
	case shared.Rejected:
		return "rejected"
	case shared.Retired:
		return "retired"
	case shared.Failed:
		return "failed"
	}
	return "unknown"
}

// contractClients hands the shared sender typed buckets only. The shared
// sender sends a value outside the contract's enums as "other".
func contractClients(kinds []clientkind.Kind) []shared.Client {
	clients := make([]shared.Client, 0, len(kinds))
	for _, kind := range kinds {
		clients = append(clients, shared.Client{
			Surface: string(kind.Surface), OS: string(kind.OS),
			Browser: string(kind.Browser), Form: string(kind.Form),
		})
	}
	return clients
}
