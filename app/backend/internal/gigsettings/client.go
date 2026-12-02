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
	cmdPreset  = "preset"
	cmdRole    = "role"
	cmdClis    = "clis"
	cmdModels  = "models"
	cmdWho     = "who"
	verbLs     = "ls"
	verbShow   = "show"
	verbPut    = "put"
	verbCp     = "cp"
	verbMv     = "mv"
	verbRm     = "rm"
	verbUse    = "use"
	flagJSON   = "--json"
	flagClear  = "--clear"
	flagPreset = "--preset"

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
	Timeout       time.Duration
	ModelsTimeout time.Duration
	home          func() (string, error)
}

// NewClient returns a Client over the real gig binary, run from $HOME so the
// view is machine-wide: a daemon started inside a repo never sees that repo's
// gig.yaml.
func NewClient() *Client {
	return &Client{Timeout: Timeout, ModelsTimeout: ModelsTimeout, home: os.UserHomeDir}
}

// envelope is the schema-1 document gig prints with --json.
type envelope struct {
	Schema   int             `json:"schema"`
	Result   json.RawMessage `json:"result"`
	Warnings []string        `json:"warnings"`
	Error    *struct {
		Code    string `json:"code"`
		Message string `json:"message"`
	} `json:"error"`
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
	if timeout <= 0 {
		timeout = Timeout
	}
	out, err := Exec(ctx, Call{Dir: c.dir(), Timeout: timeout, Stdin: stdin, Args: args})
	if err != nil {
		return reply{}, classify(err, args, timeout)
	}
	env, err := decodeEnvelope(out.Stdout, args)
	if err != nil {
		return reply{}, err
	}
	if env.Error != nil {
		return reply{}, &RefusedError{Message: env.Error.Message}
	}
	// gig prints each warning in the envelope and again as a stderr line.
	warnings := append([]string{}, env.Warnings...)
	return reply{result: env.Result, warnings: dedupe(append(warnings, stderrWarnings(out.Stderr)...))}, nil
}

func decodeEnvelope(stdout []byte, args []string) (envelope, error) {
	var env envelope
	if err := json.Unmarshal(stdout, &env); err != nil {
		return env, &UnavailableError{Msg: fmt.Sprintf("gig %s: unreadable output: %v", subcommand(args), err)}
	}
	if env.Schema != Schema {
		return env, &UnavailableError{Msg: fmt.Sprintf("gig %s: unsupported schema %d", subcommand(args), env.Schema)}
	}
	return env, nil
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
		message, hasEnvelope := envelopeMessage(exitErr.Stdout)
		if message == "" {
			message = strings.TrimSpace(string(exitErr.Stderr))
		}
		switch {
		case exitErr.Code == 2:
			return &UsageError{Message: orDefault(message, exitErr.Error())}
		case exitErr.Code == 1 && hasEnvelope:
			return &RefusedError{Message: message}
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

// envelopeMessage reads the error message of an error envelope on stdout.
func envelopeMessage(stdout []byte) (message string, ok bool) {
	var env envelope
	if json.Unmarshal(stdout, &env) != nil || env.Error == nil {
		return "", false
	}
	return env.Error.Message, true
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

func decodeResult(r reply, args []string, v any) error {
	if err := json.Unmarshal(r.result, v); err != nil {
		return &UnavailableError{Msg: fmt.Sprintf("gig %s: unreadable result: %v", strings.Join(args[:min(len(args), 2)], " "), err)}
	}
	return nil
}

func (c *Client) read(ctx context.Context, v any, args ...string) (reply, error) {
	r, err := c.run(ctx, c.Timeout, nil, args...)
	if err != nil {
		return r, err
	}
	return r, decodeResult(r, args, v)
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
	for _, p := range doc.Presets {
		if p.Default {
			doc.MachineDefault = p.Name
		}
	}
	doc.Warnings = presetWarn
	return doc, nil
}

// withFresh ends a write: the response is a fresh list read carrying the
// write's warnings first.
func (c *Client) withFresh(ctx context.Context, warnings []string) (*Document, error) {
	doc, err := c.List(ctx)
	if err != nil {
		return nil, err
	}
	if !doc.Installed {
		return nil, ErrNotInstalled
	}
	doc.Warnings = dedupe(append(append([]string{}, warnings...), doc.Warnings...))
	return doc, nil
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

type showResult struct {
	Name        string                 `json:"name"`
	Source      string                 `json:"source"`
	Path        string                 `json:"path"`
	Default     bool                   `json:"default"`
	Description string                 `json:"description"`
	Extends     string                 `json:"extends"`
	Roles       map[string]RoleSetting `json:"roles"`
}

func (c *Client) showPreset(ctx context.Context, name string) (*Definition, error) {
	var res showResult
	r, err := c.read(ctx, &res, cmdPreset, verbShow, name, flagJSON)
	if err != nil {
		return nil, err
	}
	if res.Roles == nil {
		res.Roles = map[string]RoleSetting{}
	}
	return &Definition{
		Name: res.Name, Source: res.Source, Path: res.Path, Default: res.Default,
		Description: res.Description, Extends: res.Extends, Roles: res.Roles,
		Applies: map[string]Applied{}, Warnings: r.warnings,
	}, nil
}

// Show reads one preset's definition and, for every listed role, what applies
// under it (one `gig who <role> --preset <name>` each, concurrently). A role
// gig cannot resolve is left out of Applies rather than failing the read.
func (c *Client) Show(ctx context.Context, name string) (*Definition, error) {
	if err := checkPresetName(name, "Preset name"); err != nil {
		return nil, err
	}
	def, err := c.showPreset(ctx, name)
	if err != nil {
		return nil, err
	}
	var roles []Role
	if _, err := c.read(ctx, &roles, cmdRole, verbLs, flagJSON); err != nil {
		return nil, err
	}
	var mu sync.Mutex
	var wg sync.WaitGroup
	for _, role := range roles {
		if validateRoleName(role.Name) != nil {
			continue
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			var applied Applied
			if _, err := c.read(ctx, &applied, cmdWho, role.Name, flagPreset, name, flagJSON); err != nil {
				return
			}
			mu.Lock()
			def.Applies[role.Name] = applied
			mu.Unlock()
		}()
	}
	wg.Wait()
	return def, nil
}

// Models reads `gig models --json` (its cache; never --refresh from here).
func (c *Client) Models(ctx context.Context) (*ModelsDocument, error) {
	doc := &ModelsDocument{Models: []CLIModels{}}
	args := []string{cmdModels, flagJSON}
	r, err := c.run(ctx, c.ModelsTimeout, nil, args...)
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
// whole and writes nothing when it refuses) and returns the fresh list.
func (c *Client) Put(ctx context.Context, name string, body PresetBody) (*Document, error) {
	if err := checkPresetName(name, "Preset name"); err != nil {
		return nil, err
	}
	body, err := normalizeBody(body)
	if err != nil {
		return nil, err
	}
	warnings, err := c.put(ctx, name, body)
	if err != nil {
		return nil, err
	}
	return c.withFresh(ctx, warnings)
}

func (c *Client) put(ctx context.Context, name string, body PresetBody) ([]string, error) {
	stdin, err := json.Marshal(body)
	if err != nil {
		return nil, err
	}
	writeMu.Lock()
	defer writeMu.Unlock()
	r, err := c.run(ctx, c.Timeout, stdin, cmdPreset, verbPut, name, flagJSON)
	return r.warnings, err
}

// Duplicate copies any preset to a new user preset, then writes the new
// description when it differs from the copied one.
func (c *Client) Duplicate(ctx context.Context, from, to, description string) (*Document, error) {
	if err := checkPresetName(from, "Preset name"); err != nil {
		return nil, err
	}
	if err := checkPresetName(to, "Preset name"); err != nil {
		return nil, err
	}
	if err := checkDescription(description); err != nil {
		return nil, err
	}
	warnings, err := c.duplicate(ctx, from, to, strings.TrimSpace(description))
	if err != nil {
		return nil, err
	}
	return c.withFresh(ctx, warnings)
}

func (c *Client) duplicate(ctx context.Context, from, to, description string) ([]string, error) {
	writeMu.Lock()
	defer writeMu.Unlock()
	cp, err := c.run(ctx, c.Timeout, nil, cmdPreset, verbCp, from, to, flagJSON)
	if err != nil {
		return nil, err
	}
	warnings := cp.warnings
	copied, err := c.showPreset(ctx, to)
	if err != nil {
		return warnings, &PartialWriteError{Landed: []string{"copy preset " + from + " to " + to}, Failed: "read the copy " + to, Stderr: err.Error()}
	}
	if copied.Description == description {
		return warnings, nil
	}
	body := PresetBody{Description: description, Extends: copied.Extends, Roles: copied.Roles}
	stdin, err := json.Marshal(body)
	if err != nil {
		return warnings, err
	}
	if _, err := c.run(ctx, c.Timeout, stdin, cmdPreset, verbPut, to, flagJSON); err != nil {
		return warnings, &PartialWriteError{Landed: []string{"copy preset " + from + " to " + to}, Failed: "set the description of " + to, Stderr: err.Error()}
	}
	return warnings, nil
}

// Use sets the machine default; an empty name clears it.
func (c *Client) Use(ctx context.Context, name string) (*Document, error) {
	args := []string{cmdPreset, verbUse, flagClear, flagJSON}
	if name != "" {
		if err := checkPresetName(name, "Preset name"); err != nil {
			return nil, err
		}
		args = []string{cmdPreset, verbUse, name, flagJSON}
	}
	writeMu.Lock()
	r, err := c.run(ctx, c.Timeout, nil, args...)
	writeMu.Unlock()
	if err != nil {
		return nil, err
	}
	return c.withFresh(ctx, r.warnings)
}
