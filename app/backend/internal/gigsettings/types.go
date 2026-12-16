package gigsettings

import "encoding/json"

// Preset is one `gig preset ls --json` row.
type Preset struct {
	Name        string   `json:"name"`
	Source      string   `json:"source"`
	Description string   `json:"description,omitempty"`
	Extends     string   `json:"extends,omitempty"`
	Default     bool     `json:"default"`
	Builtin     bool     `json:"builtin"`
	Session     *Applied `json:"session,omitempty"`
}

// Role is one `gig role ls --json` row.
type Role struct {
	Name   string   `json:"name"`
	Source string   `json:"source"`
	By     []string `json:"by"`
	About  string   `json:"about"`
}

// CLICan is a CLI definition's capabilities; Effort is absent when the CLI
// takes no effort setting.
type CLICan struct {
	Run    bool     `json:"run"`
	Effort []string `json:"effort,omitempty"`
	Resume bool     `json:"resume"`
	Fork   bool     `json:"fork"`
	Export bool     `json:"export"`
	Import bool     `json:"import"`
	Native bool     `json:"native"`
}

// CLI is one `gig clis --json` row.
type CLI struct {
	Name        string `json:"name"`
	Source      string `json:"source"`
	Description string `json:"description,omitempty"`
	Can         CLICan `json:"can"`
}

// Document is the Settings list: gig's presets, roles and CLIs plus the
// machine default. A host without gig is Installed false and marshals as
// {"installed":false}.
type Document struct {
	Installed      bool     `json:"installed"`
	Presets        []Preset `json:"presets"`
	MachineDefault string   `json:"machine_default"`
	Roles          []Role   `json:"roles"`
	CLIs           []CLI    `json:"clis"`
	Warnings       []string `json:"warnings,omitempty"`
}

// MarshalJSON writes the not-installed document as just {"installed":false}.
func (d Document) MarshalJSON() ([]byte, error) {
	if !d.Installed {
		return []byte(`{"installed":false}`), nil
	}
	type plain Document
	return json.Marshal(plain(d))
}

// RoleSetting is one role's cli, model and effort in a preset; each is
// optional.
type RoleSetting struct {
	CLI    string `json:"cli,omitempty"`
	Model  string `json:"model,omitempty"`
	Effort string `json:"effort,omitempty"`
}

func (r RoleSetting) empty() bool { return r == RoleSetting{} }

// PresetBody is the whole preset `gig preset put` reads on stdin.
type PresetBody struct {
	Description string                 `json:"description,omitempty"`
	Extends     string                 `json:"extends,omitempty"`
	Roles       map[string]RoleSetting `json:"roles,omitempty"`
}

// Applied is what one role resolves to under a preset.
type Applied struct {
	CLI    string `json:"cli"`
	Model  string `json:"model"`
	Effort string `json:"effort"`
}

// RoleOptions describes the effort settings gig accepts for a resolved role.
type RoleOptions struct {
	Efforts []string `json:"efforts"`
}

// Definition is gig's document for a preset, including its stored values and
// what applies to each resolved role.
type Definition struct {
	Name        string                 `json:"name"`
	Source      string                 `json:"source"`
	Path        string                 `json:"path,omitempty"`
	Default     bool                   `json:"default"`
	Editable    bool                   `json:"editable"`
	Description string                 `json:"description,omitempty"`
	Extends     string                 `json:"extends,omitempty"`
	Roles       map[string]RoleSetting `json:"roles"`
	Applies     map[string]Applied     `json:"applies"`
	Options     map[string]RoleOptions `json:"options"`
	Warnings    []string               `json:"warnings,omitempty"`
}

// WriteResult carries the refreshed preset rows and the written preset, when
// the operation produces one. Roles and CLIs are independent of preset writes.
type WriteResult struct {
	Presets        []Preset    `json:"presets"`
	MachineDefault string      `json:"machine_default"`
	Preset         *Definition `json:"preset,omitempty"`
	Warnings       []string    `json:"warnings,omitempty"`
}

// Model is one model a CLI offers.
type Model struct {
	ID      string   `json:"id"`
	Label   string   `json:"label,omitempty"`
	Efforts []string `json:"efforts,omitempty"`
	Default bool     `json:"default,omitempty"`
	Source  string   `json:"source,omitempty"`
}

// CLIModels is one CLI's offering in `gig models --json`.
type CLIModels struct {
	CLI       string  `json:"cli"`
	Discovery string  `json:"discovery,omitempty"`
	From      string  `json:"from,omitempty"`
	FetchedAt string  `json:"fetched_at,omitempty"`
	Models    []Model `json:"models"`
}

// ModelsDocument is `gig models --json`.
type ModelsDocument struct {
	Models   []CLIModels `json:"models"`
	Warnings []string    `json:"warnings,omitempty"`
}
