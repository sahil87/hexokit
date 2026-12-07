package gigsettings

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"sync"
	"time"
)

// gig subcommands and flags the client issues.
const (
	cmdPreset       = "preset"
	cmdRole         = "role"
	cmdClis         = "clis"
	cmdModels       = "models"
	verbLs          = "ls"
	verbShow        = "show"
	verbPut         = "put"
	verbCp          = "cp"
	verbMv          = "mv"
	verbRm          = "rm"
	verbUse         = "use"
	flagJSON        = "--json"
	flagCached      = "--cached"
	flagRefresh     = "--refresh"
	flagClear       = "--clear"
	flagDescription = "--description"

	stderrWarningPrefix = "warning:"
	codeUsage           = "usage"
)

// writeMu serializes the mutating operations: a rename or delete reads the
// tmux bindings, runs gig, then repoints them, and two interleaved flows could
// each miss the other's bindings. The fresh read that ends each write runs
// outside it.
var writeMu sync.Mutex

// Client runs gig for the Settings surface. The zero value is not usable; use
// NewClient. Timeouts are fields so tests can shorten them.
type Client struct {
	Timeout        time.Duration
	RefreshTimeout time.Duration
	home           func() (string, error)
}

// NewClient returns a Client over the real gig binary, run from $HOME so the
// view is machine-wide: a daemon started inside a repo never sees that repo's
// gig.yaml.
func NewClient() *Client {
	return &Client{Timeout: Timeout, RefreshTimeout: RefreshTimeout, home: os.UserHomeDir}
}

// Envelope is the schema-1 document gig prints with --json.
type Envelope struct {
	Schema   int             `json:"schema"`
	Result   json.RawMessage `json:"result"`
	Warnings []string        `json:"warnings"`
	Error    *EnvelopeError  `json:"error"`
}

// EnvelopeError is gig's error object inside an Envelope.
type EnvelopeError struct {
	Code    string `json:"code"`
	Message string `json:"message"`
	Field   string `json:"field"`
}

// reply is a decoded successful gig answer.
type reply struct {
	result   json.RawMessage
	warnings []string
}

func (c *Client) dir() string {
	if c.home == nil {
		return ""
	}
	home, err := c.home()
	if err != nil {
		return ""
	}
	return home
}

func (c *Client) run(ctx context.Context, timeout time.Duration, stdin []byte, args ...string) (reply, error) {
	env, warnings, err := readEnvelope(ctx, Call{Dir: c.dir(), Timeout: timeout, Stdin: stdin, Args: args})
	if err != nil {
		return reply{}, err
	}
	return reply{result: env.Result, warnings: warnings}, nil
}

// readEnvelope runs one gig call through the shared runner and returns its
// decoded schema-1 envelope with its de-duplicated warnings. It is the one
// execution path for the settings client and for external readers
// (internal/gigfacts): the runner, the envelope rules and the error classes
// live here.
func readEnvelope(ctx context.Context, c Call) (Envelope, []string, error) {
	if c.Timeout <= 0 {
		c.Timeout = Timeout
	}
	out, err := Exec(ctx, c)
	if err != nil {
		return Envelope{}, nil, classify(err, c.Args, c.Timeout)
	}
	env, err := DecodeEnvelope(out.Stdout, c.Args)
	if err != nil {
		return Envelope{}, nil, err
	}
	if env.Error != nil {
		return Envelope{}, nil, &RefusedError{Message: env.Error.Message, Field: env.Error.Field}
	}
	// gig prints each warning in the envelope and again as a stderr line.
	warnings := dedupe(append(append([]string{}, env.Warnings...), stderrWarnings(out.Stderr)...))
	return env, warnings, nil
}

// DecodeEnvelope decodes raw stdout as a schema-1 envelope, refusing any other
// schema. args names the command in error messages.
func DecodeEnvelope(stdout []byte, args []string) (Envelope, error) {
	var env Envelope
	if err := json.Unmarshal(stdout, &env); err != nil {
		return env, &UnavailableError{Msg: fmt.Sprintf("gig %s: unreadable output: %v", subcommand(args), err)}
	}
	if env.Schema != Schema {
		return env, &UnavailableError{Msg: fmt.Sprintf("gig %s: unsupported schema %d", subcommand(args), env.Schema)}
	}
	return env, nil
}

// DecodeResult decodes an envelope's result into v.
func DecodeResult(env Envelope, args []string, v any) error {
	if err := json.Unmarshal(env.Result, v); err != nil {
		return &UnavailableError{Msg: fmt.Sprintf("gig %s: unreadable result: %v", subcommand(args), err)}
	}
	return nil
}

// classify maps an Exec failure to the error class the API reports: a missing
// binary stays ErrNotInstalled, exit 1 with an error envelope is a refusal,
// exit 2 a usage error, anything else is gig failing to answer.
func classify(err error, args []string, timeout time.Duration) error {
	if errors.Is(err, ErrNotInstalled) {
		return err
	}
	var exitErr *ExitError
	if errors.As(err, &exitErr) {
		message, field, hasEnvelope := envelopeMessage(exitErr.Stdout)
		switch {
		case exitErr.Code == 2:
			message = orDefault(message, strings.TrimSpace(string(exitErr.Stderr)))
			return &UsageError{Message: orDefault(message, exitErr.Error())}
		case exitErr.Code == 1 && hasEnvelope:
			return &RefusedError{Message: message, Field: field}
		}
		return &UnavailableError{Msg: exitErr.Error()}
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return &UnavailableError{Msg: fmt.Sprintf("gig %s timed out after %s", subcommand(args), timeout)}
	}
	return &UnavailableError{Msg: err.Error()}
}

func orDefault(s, fallback string) string {
	if s != "" {
		return s
	}
	return fallback
}

// envelopeMessage reads the message and field of an error envelope on stdout.
func envelopeMessage(stdout []byte) (message, field string, ok bool) {
	var env Envelope
	if json.Unmarshal(stdout, &env) != nil || env.Error == nil {
		return "", "", false
	}
	return env.Error.Message, env.Error.Field, true
}

func stderrWarnings(stderr []byte) []string {
	var out []string
	for _, line := range strings.Split(string(stderr), "\n") {
		line = strings.TrimSpace(line)
		if rest, ok := strings.CutPrefix(line, stderrWarningPrefix); ok {
			if rest = strings.TrimSpace(rest); rest != "" {
				out = append(out, rest)
			}
		}
	}
	return out
}

// ReadJSON runs one read-only gig command through the shared read path and
// decodes its schema-1 envelope's result into v. It is the entry for callers
// outside the settings client (internal/gigfacts). The returned warnings are
// gig's own, deduplicated.
func ReadJSON(ctx context.Context, timeout time.Duration, v any, args ...string) ([]string, error) {
	return ReadCall(ctx, Call{Timeout: timeout, Args: args}, v)
}

// ReadCall is ReadJSON for a fully specified call (working directory, stdin).
func ReadCall(ctx context.Context, c Call, v any) ([]string, error) {
	env, warnings, err := readEnvelope(ctx, c)
	if err != nil {
		return nil, err
	}
	if err := DecodeResult(env, c.Args, v); err != nil {
		return nil, err
	}
	return warnings, nil
}

// decodeResult decodes a write reply's stored result.
func decodeResult(r reply, args []string, v any) error {
	return DecodeResult(Envelope{Result: r.result}, args, v)
}

func (c *Client) read(ctx context.Context, v any, args ...string) (reply, error) {
	warnings, err := ReadCall(ctx, Call{Dir: c.dir(), Timeout: c.Timeout, Args: args}, v)
	if err != nil {
		return reply{}, err
	}
	return reply{warnings: warnings}, nil
}

// List reads gig's presets, roles and CLIs afresh (concurrently: they are
// independent). A host without gig is the not-installed document, not an error.
func (c *Client) List(ctx context.Context) (*Document, error) {
	doc := &Document{Installed: true, Presets: []Preset{}, Roles: []Role{}, CLIs: []CLI{}}
	var presetWarn []string
	reads := []func() error{
		func() error {
			r, err := c.read(ctx, &doc.Presets, cmdPreset, verbLs, flagJSON)
			presetWarn = r.warnings
			return err
		},
		func() error { _, err := c.read(ctx, &doc.Roles, cmdRole, verbLs, flagJSON); return err },
		func() error { _, err := c.read(ctx, &doc.CLIs, cmdClis, flagJSON); return err },
	}
	errs := make([]error, len(reads))
	var wg sync.WaitGroup
	for i, read := range reads {
		wg.Add(1)
		go func() {
			defer wg.Done()
			errs[i] = read()
		}()
	}
	wg.Wait()
	for _, err := range errs {
		if errors.Is(err, ErrNotInstalled) {
			return &Document{Installed: false}, nil
		}
	}
	for _, err := range errs {
		if err != nil {
			return nil, err
		}
	}
	doc.MachineDefault = machineDefault(doc.Presets)
	doc.Warnings = presetWarn
	return doc, nil
}

// machineDefault selects the row gig marks as the machine default.
func machineDefault(presets []Preset) string {
	var name string
	for _, preset := range presets {
		if preset.Default {
			name = preset.Name
		}
	}
	return name
}

// refreshPresets reads just the preset rows because writes leave roles and CLIs unchanged.
func (c *Client) refreshPresets(ctx context.Context, preset *Definition, warnings []string) (*WriteResult, error) {
	rows := []Preset{}
	r, err := c.read(ctx, &rows, cmdPreset, verbLs, flagJSON)
	if err != nil {
		return nil, err
	}
	if rows == nil {
		rows = []Preset{}
	}
	return &WriteResult{
		Presets: rows, MachineDefault: machineDefault(rows), Preset: preset,
		Warnings: dedupe(append(append([]string(nil), warnings...), r.warnings...)),
	}, nil
}

// refreshWrittenPreset preserves the write reply as the editor document even when the list is newer.
func (c *Client) refreshWrittenPreset(ctx context.Context, r reply, args []string) (*WriteResult, error) {
	preset, err := decodeDefinition(r, args)
	if err != nil {
		return nil, err
	}
	return c.refreshPresets(ctx, preset, r.warnings)
}

func dedupe(in []string) []string {
	var out []string
	seen := map[string]bool{}
	for _, s := range in {
		if !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	return out
}

// decodeDefinition keeps an empty effort list distinct from an unresolved role.
func decodeDefinition(r reply, args []string) (*Definition, error) {
	def := new(Definition)
	if err := decodeResult(r, args, def); err != nil {
		return nil, err
	}
	if def.Roles == nil {
		def.Roles = map[string]RoleSetting{}
	}
	if def.Applies == nil {
		def.Applies = map[string]Applied{}
	}
	if def.Options == nil {
		def.Options = map[string]RoleOptions{}
	}
	for role, option := range def.Options {
		if option.Efforts == nil {
			option.Efforts = []string{}
			def.Options[role] = option
		}
	}
	return def, nil
}

// Show reads gig's preset document, including resolution and effort choices, in one call.
func (c *Client) Show(ctx context.Context, name string) (*Definition, error) {
	if err := checkPresetName(name, "Preset name"); err != nil {
		return nil, err
	}
	args := []string{cmdPreset, verbShow, name, flagJSON}
	r, err := c.run(ctx, c.Timeout, nil, args...)
	if err != nil {
		return nil, err
	}
	def, err := decodeDefinition(r, args)
	if err != nil {
		return nil, err
	}
	def.Warnings = r.warnings
	return def, nil
}

// Models reads the cached and definition model lists without running discovery.
func (c *Client) Models(ctx context.Context) (*ModelsDocument, error) {
	return c.readModels(ctx, c.Timeout, flagCached)
}

// RefreshModels runs discovery and returns the updated model lists and warnings.
func (c *Client) RefreshModels(ctx context.Context) (*ModelsDocument, error) {
	return c.readModels(ctx, c.RefreshTimeout, flagRefresh)
}

func (c *Client) readModels(ctx context.Context, timeout time.Duration, mode string) (*ModelsDocument, error) {
	doc := &ModelsDocument{Models: []CLIModels{}}
	args := []string{cmdModels, flagJSON, mode}
	r, err := c.run(ctx, timeout, nil, args...)
	if err != nil {
		return nil, err
	}
	if err := decodeResult(r, args, &doc.Models); err != nil {
		return nil, err
	}
	doc.Warnings = r.warnings
	return doc, nil
}

// Put replaces one user preset with the whole body (gig validates it as a
// whole and writes nothing when it refuses).
func (c *Client) Put(ctx context.Context, name string, body PresetBody) (*WriteResult, error) {
	if err := checkPresetName(name, "Preset name"); err != nil {
		return nil, err
	}
	body, err := normalizeBody(body)
	if err != nil {
		return nil, err
	}
	stdin, err := json.Marshal(body)
	if err != nil {
		return nil, err
	}
	args := []string{cmdPreset, verbPut, name, flagJSON}
	r, err := c.runWrite(ctx, stdin, args)
	if err != nil {
		return nil, err
	}
	return c.refreshWrittenPreset(ctx, r, args)
}

// runWrite serializes the mutation while allowing the subsequent list read to run outside writeMu.
func (c *Client) runWrite(ctx context.Context, stdin []byte, args []string) (reply, error) {
	writeMu.Lock()
	defer writeMu.Unlock()
	return c.run(ctx, c.Timeout, stdin, args...)
}

// Duplicate copies a preset to a new user preset with the given description.
func (c *Client) Duplicate(ctx context.Context, from, to, description string) (*WriteResult, error) {
	if err := checkPresetName(from, "Preset name"); err != nil {
		return nil, err
	}
	if err := checkPresetName(to, "Preset name"); err != nil {
		return nil, err
	}
	if err := checkDescription(description); err != nil {
		return nil, err
	}
	args := []string{cmdPreset, verbCp, from, to, flagDescription, strings.TrimSpace(description), flagJSON}
	r, err := c.runWrite(ctx, nil, args)
	if err != nil {
		return nil, err
	}
	return c.refreshWrittenPreset(ctx, r, args)
}

// Use sets the machine default; an empty name clears it.
func (c *Client) Use(ctx context.Context, name string) (*WriteResult, error) {
	args := []string{cmdPreset, verbUse, flagClear, flagJSON}
	if name != "" {
		if err := checkPresetName(name, "Preset name"); err != nil {
			return nil, err
		}
		args = []string{cmdPreset, verbUse, name, flagJSON}
	}
	r, err := c.runWrite(ctx, nil, args)
	if err != nil {
		return nil, err
	}
	return c.refreshPresets(ctx, nil, r.warnings)
}
