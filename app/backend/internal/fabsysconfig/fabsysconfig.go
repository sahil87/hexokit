// Package fabsysconfig surfaces the dispatch.* keys of fab-kit's machine-wide
// config (~/.fab-kit/config.yaml) to the settings UI by wrapping the `fab
// config` CLI (constitution §III). It never reads or rewrites the YAML itself —
// fab owns the file, its comment-preserving writes and its value validation —
// and it holds no cache: every Read re-runs fab, so external edits (the user's
// shell, `fab config upgrade`, another tool) always win (§II). Agent CLIs,
// roles and presets are gig's and live in internal/gigsettings; no other key is
// read or written here.
//
// Reads decode fab ≥ 2.28.11's JSON contract:
//
//	fab config show --origin --json        per-leaf {key, value, origin, origin_detail, status}
//	fab config show <key> --origin --json  one key's tier stack, winner first
//	fab config explain --json              per-key {key, default, description, scope, advertise}
//
// Writes validate the patch in full first (§I — fab itself rejects most bad
// values but the daemon must not rely on it for subprocess input), then run
// `fab config set|unset <key> [<value>] --system` sequentially.
//
// Every subprocess is an argv-slice exec.CommandContext with a timeout and
// Dir=$HOME, so the view is strictly machine-wide (env, system and default
// tiers): a daemon started inside a repo never leaks that repo's project tier.
package fabsysconfig

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// FabTimeout bounds each fab invocation (matches riff.FabTimeout).
const FabTimeout = 10 * time.Second

// Config key names the UI surfaces.
const (
	KeyDispatchMode     = "dispatch.mode"
	KeyDispatchColWidth = "dispatch.column_width"
	KeyDispatchMinCols  = "dispatch.min_cols"
	KeyDispatchMinRows  = "dispatch.min_rows"
	KeyDispatchReapDone = "dispatch.reap_done"
	systemConfigRelPath = ".fab-kit/config.yaml"
	originEnv           = "env"
	originSystem        = "system"
	maxColumnWidth      = 99
	warningMarker       = "warning"
)

// ScalarKeys are the surfaced keys, in display order.
var ScalarKeys = []string{
	KeyDispatchMode, KeyDispatchColWidth, KeyDispatchMinCols, KeyDispatchMinRows, KeyDispatchReapDone,
}

// DispatchModes is fab's closed dispatch.mode set.
var DispatchModes = []string{"pane", "native", "headless"}

// Runner executes one fab argv and returns its stdout and stderr separately.
// It is the test seam: unit tests inject a fake so the real binary — and the
// developer's real ~/.fab-kit/config.yaml — is never touched.
type Runner func(ctx context.Context, argv ...string) (stdout, stderr []byte, err error)

// ValidationError marks a patch rejected before any exec (HTTP 400).
type ValidationError struct{ Msg string }

func (e *ValidationError) Error() string { return e.Msg }

// CommandError marks a fab invocation that exited non-zero (HTTP 502); Stderr
// is fab's own message, surfaced verbatim to the row that triggered it.
type CommandError struct {
	Argv   []string
	Stderr string
}

func (e *CommandError) Error() string {
	if e.Stderr != "" {
		return e.Stderr
	}
	return "fab " + strings.Join(e.Argv, " ") + " failed"
}

// ErrNotInstalled is returned by Apply when fab is not on PATH.
var ErrNotInstalled = errors.New("fab is not installed")

// Client wraps the fab CLI. The zero value is not usable; use New or NewClient.
type Client struct {
	run      Runner
	lookPath func(string) (string, error)
	home     func() (string, error)
}

// NewClient returns a Client that runs the real fab binary from $HOME.
func NewClient() *Client {
	c := &Client{lookPath: exec.LookPath, home: os.UserHomeDir}
	c.run = c.execRunner
	return c
}

// New returns a Client over an injected runner, always "installed" — the test
// constructor.
func New(run Runner) *Client {
	return &Client{
		run:      run,
		lookPath: func(string) (string, error) { return "fab", nil },
		home:     func() (string, error) { return "/home/test", nil },
	}
}

// WithLookPath overrides fab detection (tests).
func (c *Client) WithLookPath(f func(string) (string, error)) *Client {
	c.lookPath = f
	return c
}

func (c *Client) execRunner(ctx context.Context, argv ...string) ([]byte, []byte, error) {
	ctx, cancel := context.WithTimeout(ctx, FabTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, "fab", argv...)
	if home, err := c.home(); err == nil {
		cmd.Dir = home
	}
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	return stdout.Bytes(), stderr.Bytes(), err
}

func (c *Client) installed() bool {
	_, err := c.lookPath("fab")
	return err == nil
}

// ---- document ----

// Field is one scalar key's effective value and provenance.
type Field struct {
	Value        any    `json:"value"`
	Origin       string `json:"origin"`
	OriginDetail string `json:"originDetail,omitempty"`
	// SystemValue is the system-tier value shadowed by an env winner.
	SystemValue any    `json:"systemValue,omitempty"`
	Description string `json:"description,omitempty"`
}

// Document is the GET /api/fab-config payload.
type Document struct {
	Installed  bool             `json:"installed"`
	SystemPath string           `json:"systemPath,omitempty"`
	Fields     map[string]Field `json:"fields,omitempty"`
	// Warnings are fab's stderr warning lines from an Apply's write calls.
	Warnings []string `json:"warnings,omitempty"`
}

type showRow struct {
	Key          string          `json:"key"`
	Value        json.RawMessage `json:"value"`
	Origin       string          `json:"origin"`
	OriginDetail string          `json:"origin_detail"`
}

type explainRow struct {
	Key         string `json:"key"`
	Description string `json:"description"`
}

func decodeValue(raw json.RawMessage) any {
	var v any
	if json.Unmarshal(raw, &v) != nil {
		return nil
	}
	return v
}

func (c *Client) fab(ctx context.Context, argv ...string) ([]byte, error) {
	stdout, stderr, err := c.run(ctx, argv...)
	if err != nil {
		return nil, &CommandError{Argv: argv, Stderr: strings.TrimSpace(string(stderr))}
	}
	return stdout, nil
}

func (c *Client) loadRows(ctx context.Context) ([]showRow, error) {
	out, err := c.fab(ctx, "config", "show", "--origin", "--json")
	if err != nil {
		return nil, err
	}
	var rows []showRow
	if err := json.Unmarshal(out, &rows); err != nil {
		return nil, fmt.Errorf("decode fab config show: %w", err)
	}
	return rows, nil
}

// Read builds the document from fresh fab output. A missing fab is
// {Installed:false} with no error.
func (c *Client) Read(ctx context.Context) (*Document, error) {
	if !c.installed() {
		return &Document{Installed: false}, nil
	}
	rows, err := c.loadRows(ctx)
	if err != nil {
		return nil, err
	}
	byKey := make(map[string]showRow, len(rows))
	for _, r := range rows {
		byKey[r.Key] = r
	}
	descriptions := c.descriptions(ctx)

	doc := &Document{Installed: true, SystemPath: c.systemPath(rows), Fields: map[string]Field{}}
	for _, key := range ScalarKeys {
		row, ok := byKey[key]
		if !ok {
			continue
		}
		f := Field{
			Value:        decodeValue(row.Value),
			Origin:       row.Origin,
			OriginDetail: row.OriginDetail,
			Description:  descriptions[key],
		}
		if row.Origin == originEnv {
			f.SystemValue = c.systemValue(ctx, key)
		}
		doc.Fields[key] = f
	}
	return doc, nil
}

func (c *Client) systemPath(rows []showRow) string {
	for _, r := range rows {
		if r.Origin == originSystem && r.OriginDetail != "" {
			return r.OriginDetail
		}
	}
	if home, err := c.home(); err == nil {
		return filepath.Join(home, systemConfigRelPath)
	}
	return "~/" + systemConfigRelPath
}

// descriptions is best-effort: a failing `explain` only costs the sublabels.
func (c *Client) descriptions(ctx context.Context) map[string]string {
	out, err := c.fab(ctx, "config", "explain", "--json")
	if err != nil {
		return nil
	}
	var rows []explainRow
	if json.Unmarshal(out, &rows) != nil {
		return nil
	}
	m := make(map[string]string, len(rows))
	for _, r := range rows {
		m[r.Key] = r.Description
	}
	return m
}

// systemValue returns the system-tier value hidden behind an env winner, or
// nil when none exists (or the stack read fails — it is display-only).
func (c *Client) systemValue(ctx context.Context, key string) any {
	out, err := c.fab(ctx, "config", "show", key, "--origin", "--json")
	if err != nil {
		return nil
	}
	var stack []showRow
	if json.Unmarshal(out, &stack) != nil {
		return nil
	}
	for _, r := range stack {
		if r.Origin == originSystem {
			return decodeValue(r.Value)
		}
	}
	return nil
}

// ---- writes ----

func isScalarKey(key string) bool {
	for _, k := range ScalarKeys {
		if k == key {
			return true
		}
	}
	return false
}

// op is one validated write: unset when value is nil.
type op struct {
	key   string
	value *string
}

func (o op) argv() []string {
	if o.value == nil {
		return []string{"config", "unset", o.key, "--system"}
	}
	return []string{"config", "set", o.key, *o.value, "--system"}
}

// validate turns a raw patch into ops sorted by key, or a ValidationError.
// Nothing is exec'd here, and any key outside ScalarKeys is refused.
func validate(patch map[string]json.RawMessage) ([]op, error) {
	keys := make([]string, 0, len(patch))
	for k := range patch {
		keys = append(keys, k)
	}
	sort.Strings(keys)

	ops := make([]op, 0, len(keys))
	for _, key := range keys {
		if !isScalarKey(key) {
			return nil, &ValidationError{Msg: "unknown key: " + key}
		}
		raw := patch[key]
		if string(bytes.TrimSpace(raw)) == "null" {
			ops = append(ops, op{key: key})
			continue
		}
		val, err := validateValue(key, raw)
		if err != nil {
			return nil, &ValidationError{Msg: key + ": " + err.Error()}
		}
		ops = append(ops, op{key: key, value: val})
	}
	return ops, nil
}

func validateValue(key string, raw json.RawMessage) (*string, error) {
	switch key {
	case KeyDispatchReapDone:
		var b bool
		if err := json.Unmarshal(raw, &b); err != nil {
			return nil, errors.New("must be a boolean")
		}
		return ptr(strconv.FormatBool(b)), nil
	case KeyDispatchColWidth:
		n, err := intValue(raw)
		if err != nil || n < 1 || n > maxColumnWidth {
			return nil, fmt.Errorf("must be an integer from 1 to %d", maxColumnWidth)
		}
		return ptr(strconv.Itoa(n)), nil
	case KeyDispatchMinCols, KeyDispatchMinRows:
		n, err := intValue(raw)
		if err != nil || n < 1 {
			return nil, errors.New("must be a positive integer")
		}
		return ptr(strconv.Itoa(n)), nil
	}

	var s string
	if err := json.Unmarshal(raw, &s); err != nil {
		return nil, errors.New("must be a string")
	}
	s = strings.TrimSpace(s)
	if !contains(DispatchModes, s) {
		return nil, fmt.Errorf("must be one of %s", strings.Join(DispatchModes, ", "))
	}
	return &s, nil
}

func intValue(raw json.RawMessage) (int, error) {
	var f float64
	if err := json.Unmarshal(raw, &f); err != nil {
		return 0, err
	}
	if f != float64(int(f)) {
		return 0, errors.New("not an integer")
	}
	return int(f), nil
}

func contains(list []string, s string) bool {
	for _, v := range list {
		if v == s {
			return true
		}
	}
	return false
}

func ptr(s string) *string { return &s }

// applyMu serializes Apply across requests (the API builds a Client per
// request): fab's set/unset rewrite the whole system file without a lock, so
// two overlapping patches could each succeed and lose the other's keys.
var applyMu sync.Mutex

// Apply validates the whole patch, then runs the set/unset calls sequentially
// (sorted by key) and returns a freshly read document whose Warnings carry the
// write calls' stderr warning lines. It stops at the first failing fab call —
// earlier writes in the same patch are already durable (fab has no multi-key
// transaction).
func (c *Client) Apply(ctx context.Context, patch map[string]json.RawMessage) (*Document, error) {
	if !c.installed() {
		return nil, ErrNotInstalled
	}
	warnings, err := c.write(ctx, patch)
	if err != nil {
		return nil, err
	}
	doc, err := c.Read(ctx)
	if err != nil {
		return nil, err
	}
	doc.Warnings = append(warnings, doc.Warnings...)
	return doc, nil
}

// write validates the patch and runs its set/unset calls under applyMu,
// returning their warning lines.
func (c *Client) write(ctx context.Context, patch map[string]json.RawMessage) ([]string, error) {
	applyMu.Lock()
	defer applyMu.Unlock()
	ops, err := validate(patch)
	if err != nil {
		return nil, err
	}
	var warnings []string
	for _, o := range ops {
		argv := o.argv()
		_, stderr, runErr := c.run(ctx, argv...)
		if runErr != nil {
			return nil, &CommandError{Argv: argv, Stderr: strings.TrimSpace(string(stderr))}
		}
		warnings = append(warnings, warningLines(stderr)...)
	}
	return warnings, nil
}

func warningLines(stderr []byte) []string {
	var out []string
	for _, line := range strings.Split(string(stderr), "\n") {
		line = strings.TrimSpace(line)
		if line != "" && strings.Contains(strings.ToLower(line), warningMarker) {
			out = append(out, line)
		}
	}
	return out
}
