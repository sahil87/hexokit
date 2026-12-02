package gigsettings

import (
	"fmt"
	"strings"
	"unicode"

	"rk/internal/validate"
)

const (
	maxTextLen = 128
	// reservedPresetNone is the choosers' "no preset" pick; it names no gig
	// preset, so it can never be created, renamed to or made the default.
	reservedPresetNone = "none"
)

func refuse(msg string) error { return &ValidationError{Msg: msg} }

// checkPresetName admits gig's identifier rule and refuses the reserved name.
func checkPresetName(name, label string) error {
	if msg := validate.ValidateIdentifier(name, label); msg != "" {
		return refuse(msg)
	}
	if name == reservedPresetNone {
		return refuse(fmt.Sprintf("%s %q is reserved; it means no preset", label, reservedPresetNone))
	}
	return nil
}

// checkLine admits a single line of at most maxTextLen characters with no
// control characters.
func checkLine(s, label string) error {
	if len(s) > maxTextLen {
		return refuse(fmt.Sprintf("%s must be at most %d characters", label, maxTextLen))
	}
	for _, r := range s {
		if unicode.IsControl(r) {
			return refuse(label + " must be a single line")
		}
	}
	return nil
}

// checkValue is checkLine plus the rule for a model or effort: a leading dash
// would read as a flag once gig substitutes it into a command.
func checkValue(s, label string) error {
	if err := checkLine(s, label); err != nil {
		return err
	}
	if strings.HasPrefix(s, "-") {
		return refuse(label + " must not start with '-'")
	}
	return nil
}

// normalizeBody validates every field of a preset body and returns it with
// the roles that set nothing dropped. Nothing here reaches gig's argv: the
// body travels as marshalled JSON on stdin.
func normalizeBody(body PresetBody) (PresetBody, error) {
	if err := checkLine(body.Description, "Description"); err != nil {
		return body, err
	}
	if body.Extends != "" {
		if msg := validate.ValidateIdentifier(body.Extends, "Extends"); msg != "" {
			return body, refuse(msg)
		}
	}
	roles := map[string]RoleSetting{}
	for role, s := range body.Roles {
		if msg := validate.ValidateRole(role); msg != "" {
			return body, refuse(msg)
		}
		if s.CLI != "" {
			if msg := validate.ValidateIdentifier(s.CLI, "CLI name"); msg != "" {
				return body, refuse(msg)
			}
		}
		if err := checkValue(s.Model, "Model"); err != nil {
			return body, err
		}
		if err := checkValue(s.Effort, "Effort"); err != nil {
			return body, err
		}
		if !s.empty() {
			roles[role] = s
		}
	}
	body.Roles = nil
	if len(roles) > 0 {
		body.Roles = roles
	}
	return body, nil
}

// checkDescription is the rule for a description that must be present
// (duplicate): non-blank, one line.
func checkDescription(s string) error {
	if strings.TrimSpace(s) == "" {
		return refuse("Add a one-line description; it is shown wherever the preset is picked.")
	}
	return checkLine(s, "Description")
}

func validateRoleName(name string) error {
	if msg := validate.ValidateRole(name); msg != "" {
		return refuse(msg)
	}
	return nil
}
