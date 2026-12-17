package validate

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"slices"
	"strconv"
	"strings"
	"testing"
	"unicode/utf8"
)

func TestValidateName(t *testing.T) {
	tests := []struct {
		name     string
		input    string
		label    string
		wantErr  bool
		contains string
	}{
		{"valid name", "my-session", "Session name", false, ""},
		{"alphanumeric with hyphens/underscores", "test_session-123", "Name", false, ""},
		{"empty string", "", "Session name", true, "cannot be empty"},
		{"whitespace only", "   ", "Session name", true, "cannot be empty"},
		{"forbidden semicolon", "my;session", "Name", true, "forbidden characters"},
		{"forbidden ampersand", "my&session", "Name", true, "forbidden characters"},
		{"forbidden pipe", "my|session", "Name", true, "forbidden characters"},
		{"forbidden backtick", "my`session", "Name", true, "forbidden characters"},
		{"forbidden dollar", "my$session", "Name", true, "forbidden characters"},
		{"exceeds max length", string(make([]byte, 129)), "Name", true, "maximum length"},
		{"at max length", string(make([]byte, 128)), "Name", false, ""},
		{"contains colon", "my:session", "Name", true, "colons or periods"},
		{"contains period", "my.session", "Name", true, "colons or periods"},
		{"label in error", "", "Window name", true, "Window name"},
	}

	// Fill the max/over-max names with 'a'
	for i := range tests {
		if tests[i].name == "exceeds max length" {
			b := make([]byte, 129)
			for j := range b {
				b[j] = 'a'
			}
			tests[i].input = string(b)
		}
		if tests[i].name == "at max length" {
			b := make([]byte, 128)
			for j := range b {
				b[j] = 'a'
			}
			tests[i].input = string(b)
		}
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := ValidateName(tt.input, tt.label)
			if tt.wantErr && result == "" {
				t.Error("expected error but got none")
			}
			if !tt.wantErr && result != "" {
				t.Errorf("expected no error but got: %s", result)
			}
			if tt.contains != "" && result == "" {
				t.Errorf("expected error containing %q but got none", tt.contains)
			}
			if tt.contains != "" && result != "" {
				if !contains(result, tt.contains) {
					t.Errorf("expected error containing %q but got: %s", tt.contains, result)
				}
			}
		})
	}
}

func TestValidateWindowID(t *testing.T) {
	tests := []struct {
		name     string
		input    string
		label    string
		wantErr  bool
		contains string
	}{
		{"valid single digit", "@5", "Window ID", false, ""},
		{"valid multi digit", "@123", "Window ID", false, ""},
		{"valid zero", "@0", "Window ID", false, ""},
		{"empty string", "", "Window ID", true, "cannot be empty"},
		{"missing at sign", "5", "Window ID", true, "@N"},
		{"at sign only", "@", "Window ID", true, "@N"},
		{"injection attempt", "@5;rm", "Window ID", true, "@N"},
		{"non-numeric suffix", "window-5", "Window ID", true, "@N"},
		{"trailing space", "@5 ", "Window ID", true, "@N"},
		{"label in error", "bogus", "Window ID", true, "Window ID"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := ValidateWindowID(tt.input, tt.label)
			if tt.wantErr && result == "" {
				t.Error("expected error but got none")
			}
			if !tt.wantErr && result != "" {
				t.Errorf("expected no error but got: %s", result)
			}
			if tt.contains != "" && result == "" {
				t.Errorf("expected error containing %q but got none", tt.contains)
			}
			if tt.contains != "" && result != "" {
				if !contains(result, tt.contains) {
					t.Errorf("expected error containing %q but got: %s", tt.contains, result)
				}
			}
		})
	}
}

func TestValidatePath(t *testing.T) {
	tests := []struct {
		name     string
		input    string
		label    string
		wantErr  bool
		contains string
	}{
		{"valid path", "/home/user/project", "Path", false, ""},
		{"empty string", "", "Path", true, "cannot be empty"},
		{"null bytes", "/home/\x00evil", "Path", true, "invalid characters"},
		{"newlines", "/home/\nevil", "Path", true, "invalid characters"},
		{"exceeds max length", "/" + string(make([]byte, 1024)), "Path", true, "maximum length"},
	}

	// Fill the over-max path with 'a'
	for i := range tests {
		if tests[i].name == "exceeds max length" {
			b := make([]byte, 1024)
			for j := range b {
				b[j] = 'a'
			}
			tests[i].input = "/" + string(b)
		}
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := ValidatePath(tt.input, tt.label)
			if tt.wantErr && result == "" {
				t.Error("expected error but got none")
			}
			if !tt.wantErr && result != "" {
				t.Errorf("expected no error but got: %s", result)
			}
		})
	}
}

func TestExpandTilde(t *testing.T) {
	home, _ := os.UserHomeDir()

	tests := []struct {
		name        string
		input       string
		wantPath    string
		wantErr     bool
		errContains string
	}{
		{"tilde alone", "~", home, false, ""},
		{"tilde path", "~/code/project", home + "/code/project", false, ""},
		{"bare relative", "code/project", home + "/code/project", false, ""},
		{"absolute under home", home + "/code/project", home + "/code/project", false, ""},
		{"dot-dot escape", "~/../../etc", "", true, "under home directory"},
		{"absolute outside home", "/etc/passwd", "", true, "under home directory"},
		{"tilde username", "~root", "", true, "~user expansion is not supported"},
		{"tilde other user path", "~otheruser/secret", "", true, "~user expansion is not supported"},
		{"home itself", home, home, false, ""},
		{"dot-dot within home", "~/code/../code/project", home + "/code/project", false, ""},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			path, errMsg := ExpandTilde(tt.input)
			if tt.wantErr {
				if errMsg == "" {
					t.Error("expected error but got none")
				}
				if tt.errContains != "" && !contains(errMsg, tt.errContains) {
					t.Errorf("expected error containing %q but got: %s", tt.errContains, errMsg)
				}
			} else {
				if errMsg != "" {
					t.Errorf("expected no error but got: %s", errMsg)
				}
				if path != tt.wantPath {
					t.Errorf("expected path %q but got %q", tt.wantPath, path)
				}
			}
		})
	}
}

func TestSanitizeFilename(t *testing.T) {
	tests := []struct {
		name  string
		input string
		want  string
	}{
		{"simple filename", "screenshot.png", "screenshot.png"},
		{"forward slashes", "path/to/file.txt", "path-to-file.txt"},
		{"backslashes", "path\\to\\file.txt", "path-to-file.txt"},
		{"null bytes", "file\x00name.txt", "filename.txt"},
		{"leading dots", ".hidden", "hidden"},
		{"triple dots", "...triple", "triple"},
		{"path traversal", "../../../etc/passwd", "etc-passwd"},
		{"backslash traversal", "..\\..\\..\\etc\\passwd", "etc-passwd"},
		{"collapse dashes", "a---b", "a-b"},
		{"strip edges", "-file-", "file"},
		{"empty string", "", "upload"},
		{"dots only", "...", "upload"},
		{"slashes only", "///", "upload"},
		{"preserves extension", "my-document.pdf", "my-document.pdf"},
		{"spaces in name", "my file name.png", "my file name.png"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := SanitizeFilename(tt.input)
			if got != tt.want {
				t.Errorf("SanitizeFilename(%q) = %q, want %q", tt.input, got, tt.want)
			}
		})
	}
}

func contains(s, substr string) bool {
	return len(s) >= len(substr) && (s == substr || len(s) > 0 && containsStr(s, substr))
}

func containsStr(s, sub string) bool {
	for i := 0; i <= len(s)-len(sub); i++ {
		if s[i:i+len(sub)] == sub {
			return true
		}
	}
	return false
}

func TestValidateRole(t *testing.T) {
	tests := []struct {
		name     string
		input    string
		wantErr  bool
		contains string
	}{
		{"valid simple", "doing", false, ""},
		{"valid alphanumeric", "review2", false, ""},
		{"valid with hyphen", "my-role", false, ""},
		{"valid with underscore", "my_tier", false, ""},
		{"valid leading underscore", "_role", false, ""},
		{"valid single char", "d", false, ""},
		{"empty is rejected by the pattern", "", true, "alphanumeric"},
		{"leading hyphen rejected", "-doing", true, "must not start with a hyphen"},
		{"forbidden space", "a b", true, "alphanumeric"},
		{"forbidden slash", "a/b", true, "alphanumeric"},
		{"forbidden semicolon", "a;b", true, "alphanumeric"},
		{"forbidden dollar", "a$b", true, "alphanumeric"},
		{"at max length", "", false, ""},                   // filled below
		{"exceeds max length", "", true, "maximum length"}, // filled below
	}

	// Fill the max/over-max cases with 'a' (kept valid-charset so the length
	// bound, not the pattern, is the failing rule).
	for i := range tests {
		if tests[i].name == "at max length" {
			b := make([]byte, MaxIdentifierLength)
			for j := range b {
				b[j] = 'a'
			}
			tests[i].input = string(b)
		}
		if tests[i].name == "exceeds max length" {
			b := make([]byte, MaxIdentifierLength+1)
			for j := range b {
				b[j] = 'a'
			}
			tests[i].input = string(b)
		}
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := ValidateRole(tt.input)
			if tt.wantErr && result == "" {
				t.Errorf("ValidateRole(%q) = valid, want error", tt.input)
			}
			if !tt.wantErr && result != "" {
				t.Errorf("ValidateRole(%q) = %q, want valid", tt.input, result)
			}
			if tt.contains != "" && result != "" && !contains(result, tt.contains) {
				t.Errorf("ValidateRole(%q) = %q, want error containing %q", tt.input, result, tt.contains)
			}
		})
	}
}

func TestValidateToolName(t *testing.T) {
	tests := []struct {
		name     string
		input    string
		wantErr  bool
		contains string
	}{
		{"valid run-kit", "run-kit", false, ""},
		{"valid fab-kit", "fab-kit", false, ""},
		{"valid short tu", "tu", false, ""},
		{"valid wt", "wt", false, ""},
		{"valid alphanumeric", "tool2", false, ""},
		{"valid underscore", "my_tool", false, ""},
		{"valid leading underscore", "_tool", false, ""},
		{"empty rejected", "", true, "cannot be empty"},
		{"leading hyphen rejected (flag injection)", "-rf", true, "must not start with a hyphen"},
		{"leading double-hyphen rejected", "--force", true, "must not start with a hyphen"},
		{"forbidden space", "run kit", true, "alphanumeric"},
		{"forbidden tab", "run\tkit", true, "alphanumeric"},
		{"forbidden newline", "run\nkit", true, "alphanumeric"},
		{"forbidden semicolon", "a;b", true, "alphanumeric"},
		{"forbidden dollar", "a$b", true, "alphanumeric"},
		{"at max length", "", false, ""},                   // filled below
		{"exceeds max length", "", true, "maximum length"}, // filled below
	}

	for i := range tests {
		if tests[i].name == "at max length" {
			b := make([]byte, MaxToolNameLength)
			for j := range b {
				b[j] = 'a'
			}
			tests[i].input = string(b)
		}
		if tests[i].name == "exceeds max length" {
			b := make([]byte, MaxToolNameLength+1)
			for j := range b {
				b[j] = 'a'
			}
			tests[i].input = string(b)
		}
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := ValidateToolName(tt.input)
			if tt.wantErr && result == "" {
				t.Errorf("ValidateToolName(%q) = valid, want error", tt.input)
			}
			if !tt.wantErr && result != "" {
				t.Errorf("ValidateToolName(%q) = %q, want valid", tt.input, result)
			}
			if tt.contains != "" && result != "" && !contains(result, tt.contains) {
				t.Errorf("ValidateToolName(%q) = %q, want error containing %q", tt.input, result, tt.contains)
			}
		})
	}
}

func TestValidateNewName(t *testing.T) {
	tests := []struct {
		name     string
		input    string
		label    string
		wantErr  bool
		contains string
	}{
		// The tightened rule: spaces rejected on NEW names.
		{"space rejected", "My problem", "Session name", true, "cannot contain spaces"},
		{"leading space rejected", " name", "Session name", true, "cannot contain spaces"},
		{"trailing space rejected", "name ", "Session name", true, "cannot contain spaces"},
		{"label in space error", "a b", "Window name", true, "Window name"},
		// Inherited from the permissive ValidateName rule.
		{"empty rejected", "", "Session name", true, "cannot be empty"},
		{"forbidden semicolon", "my;session", "Session name", true, "forbidden characters"},
		{"contains colon", "my:session", "Session name", true, "colons or periods"},
		{"contains period", "my.session", "Session name", true, "colons or periods"},
		// Hyphens stay legal on the backend (UI-only steering): internal
		// sessions (_rk-pin-*, rk-test-e2e, group names) rely on them.
		{"hyphens allowed", "my-session", "Session name", false, ""},
		{"underscores allowed", "My_problem", "Session name", false, ""},
		{"alphanumeric allowed", "session123", "Session name", false, ""},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := ValidateNewName(tt.input, tt.label)
			if tt.wantErr && result == "" {
				t.Errorf("ValidateNewName(%q) = valid, want error", tt.input)
			}
			if !tt.wantErr && result != "" {
				t.Errorf("ValidateNewName(%q) = %q, want valid", tt.input, result)
			}
			if tt.contains != "" && result != "" && !contains(result, tt.contains) {
				t.Errorf("ValidateNewName(%q) = %q, want error containing %q", tt.input, result, tt.contains)
			}
		})
	}
}

// TestValidateNewNameMaxLength pins that the length bound is inherited from
// ValidateName (128), not redefined.
func TestValidateNewNameMaxLength(t *testing.T) {
	long := make([]byte, 129)
	for i := range long {
		long[i] = 'a'
	}
	if result := ValidateNewName(string(long), "Session name"); result == "" {
		t.Error("expected max-length error, got valid")
	}
	if result := ValidateNewName(string(long[:128]), "Session name"); result != "" {
		t.Errorf("128-char name should be valid, got %q", result)
	}
}

func TestValidateWorktreeName(t *testing.T) {
	tests := []struct {
		name     string
		input    string
		wantErr  bool
		contains string
	}{
		{"valid simple", "swift-fox", false, ""},
		{"valid with underscore", "my_agent", false, ""},
		{"valid alphanumeric", "agent123", false, ""},
		// Inherited from the shared ValidateName rule (deliberately unchanged).
		{"empty rejected", "", true, "cannot be empty"},
		{"forbidden semicolon", "bad;name", true, "forbidden characters"},
		{"forbidden dollar", "bad$name", true, "forbidden characters"},
		{"contains colon", "bad:name", true, "colons or periods"},
		{"contains period", "bad.name", true, "colons or periods"},
		// riff-seam-only hardening (NOT applied by the shared ValidateName).
		{"leading hyphen rejected", "-agent", true, "must not start with a hyphen"},
		{"slash rejected", "a/b", true, "must not contain a slash"},
		{"space rejected", "a b", true, "must not contain spaces"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := ValidateWorktreeName(tt.input)
			if tt.wantErr && result == "" {
				t.Errorf("ValidateWorktreeName(%q) = valid, want error", tt.input)
			}
			if !tt.wantErr && result != "" {
				t.Errorf("ValidateWorktreeName(%q) = %q, want valid", tt.input, result)
			}
			if tt.contains != "" && result != "" && !contains(result, tt.contains) {
				t.Errorf("ValidateWorktreeName(%q) = %q, want error containing %q", tt.input, result, tt.contains)
			}
		})
	}
}

func TestValidateColorValue(t *testing.T) {
	// Canonical and whitespace-tolerant numeric forms (parts are trimmed,
	// matching the frontend parseColorValue), plus leading-zero indices. The
	// legacy numeric vocabulary remains valid forever (read + write).
	valid := []string{"0", "4", "15", "1+3", "0+15", "1+2", " 4 ", " 1 + 3 ", "01"}
	// The owned-palette family-name vocabulary: all 11 names + their -dark and
	// -light shade variants (surrounding whitespace tolerated, matching the
	// frontend resolveFamily trim rule).
	families := []string{"red", "orange", "amber", "olive", "green", "teal", "blue", "violet", "purple", "magenta", "slate"}
	for _, f := range families {
		valid = append(valid, f, f+"-dark", f+"-light")
	}
	valid = append(valid, " blue-dark ", " blue-light ")
	for _, v := range valid {
		if msg := ValidateColorValue(v); msg != "" {
			t.Errorf("ValidateColorValue(%q) = %q, want valid", v, msg)
		}
	}
	// Empty parts are rejected explicitly; "1 3" (space, no '+') is one part and
	// fails strconv after trimming. Family near-misses (unknown names, wrong
	// shade suffix, case variants — the frontend only writes canonical names)
	// are rejected.
	invalid := []string{
		"", "99", "-1", "16", "x", "1+", "+3", "1+2+3", "1.5", "1 3", "  +  ", "1 + ",
		"bluish", "bluish-light", "blue-lite", "Blue", "BLUE-DARK", "blue+red", "-dark", "dark", "-light", "light", "1+3-light",
	}
	for _, v := range invalid {
		if msg := ValidateColorValue(v); msg == "" {
			t.Errorf("ValidateColorValue(%q) = valid, want error", v)
		}
	}
}

func TestParseMarker(t *testing.T) {
	// The empty string is valid — it means "unset" (no marker). The closed set
	// is the twelve `<mode>[:<stage>]` tokens (display order manual/auto/blocked
	// × bare/1/2/3).
	valid := []Marker{
		MarkerNone,
		MarkerManual, MarkerManual1, MarkerManual2, MarkerManual3,
		MarkerAuto, MarkerAuto1, MarkerAuto2, MarkerAuto3,
		MarkerBlocked, MarkerBlocked1, MarkerBlocked2, MarkerBlocked3,
	}
	for _, v := range valid {
		got, err := ParseMarker(string(v))
		if err != nil || got != v {
			t.Errorf("ParseMarker(%q) = (%q, %v), want (%q, nil)", v, got, err, v)
		}
	}
	// Anything outside the closed set is rejected (case-sensitive, no whitespace
	// tolerance — the frontend only ever writes the canonical tokens). Flat
	// legacy tokens and mode:stage near-misses all reject, and flair tokens are
	// not markers.
	invalid := []string{
		"pipe", "dotted", "dashed", "solid", "double", "thick", "hatch", "block",
		"Dotted", "Dashed", "DASHED", "THICK", "Hatch", "dot", "dash", " solid ", " thick ",
		"4", "1+3", "none", "true", "rain", "scan", "nyan",
		"manual:0", "manual:4", "manual:", "manual:1:2", "MANUAL", " manual ", "auto:01", "mode:stage",
	}
	for _, v := range invalid {
		got, err := ParseMarker(v)
		if err == nil || got != MarkerNone {
			t.Errorf("ParseMarker(%q) = (%q, %v), want (MarkerNone, error)", v, got, err)
		}
	}
	_, err := ParseMarker("bogus")
	want := "Marker must be one of: manual, manual:1, manual:2, manual:3, auto, auto:1, auto:2, auto:3, blocked, blocked:1, blocked:2, blocked:3 (or empty to clear)"
	if err == nil || err.Error() != want {
		t.Errorf("ParseMarker(bogus) error = %v, want %q", err, want)
	}
}

func TestParseRole(t *testing.T) {
	// The empty string is valid — it means "unset" (no role). The user-settable
	// closed set is the single "operator" role.
	for _, v := range []Role{RoleNone, RoleOperator} {
		got, err := ParseRole(string(v))
		if err != nil || got != v {
			t.Errorf("ParseRole(%q) = (%q, %v), want (%q, nil)", v, got, err, v)
		}
	}
	// Anything outside the closed set is rejected (case-sensitive, no whitespace
	// tolerance).
	invalid := []string{string(RoleOperatorRun), "Operator", "OPERATOR", " operator ", "op", "manager", "worker", "4", "none", "true"}
	for _, v := range invalid {
		got, err := ParseRole(v)
		if err == nil || got != RoleNone {
			t.Errorf("ParseRole(%q) = (%q, %v), want (RoleNone, error)", v, got, err)
		}
	}
	_, err := ParseRole("bogus")
	if want := "Role must be one of: operator (or empty to clear)"; err == nil || err.Error() != want {
		t.Errorf("ParseRole(bogus) error = %v, want %q", err, want)
	}
}

func TestParseStoredRole(t *testing.T) {
	const wantMessage = "Role must be one of: operator (or empty to clear)"
	for _, role := range []Role{RoleOperatorRun, RoleConductor} {
		if got, err := ParseStoredRole(role.String()); err != nil || got != role {
			t.Errorf("ParseStoredRole(%q) = (%q, %v), want (%q, nil)", role, got, err, role)
		}
		if got, err := ParseRole(role.String()); got != RoleNone || err == nil || err.Error() != wantMessage {
			t.Errorf("ParseRole(%q) = (%q, %v), want (RoleNone, %q)", role, got, err, wantMessage)
		}
	}
}

func TestParseFlair(t *testing.T) {
	// The empty string is valid — it means "unset" (no flair). The closed set
	// is the 16 named states (the frontend's FLAIR_STATES minus "").
	valid := []Flair{FlairNone, FlairRain, FlairScan, FlairNyan, FlairNaruto, FlairOnepiece, FlairPacman, FlairMatrix, FlairAquarium, FlairNemo, FlairRoadrunner, FlairInvaders, FlairCube, FlairWarp, FlairSpidey, FlairIronman, FlairNoon}
	for _, v := range valid {
		got, err := ParseFlair(string(v))
		if err != nil || got != v {
			t.Errorf("ParseFlair(%q) = (%q, %v), want (%q, nil)", v, got, err, v)
		}
	}
	// Anything outside the closed set is rejected (case-sensitive, no whitespace
	// tolerance). The rejected-in-review train/dvd/tetris tokens stay OUT, and
	// marker tokens are NOT flairs — the axes are independent closed sets.
	invalid := []string{"Nyan", "NYAN", "Naruto", "ONEPIECE", "Nemo", "NEMO", "Spidey", "SPIDEY", "Ironman", "IRONMAN", "IronMan", "Noon", "NOON", " spidey ", " ironman ", " nyan ", " onepiece ", " noon ", "pikachu", "one-piece", "iron-man", "midday", "4", "1+3", "none", "true", "train", "dvd", "tetris", "hatch", "pipe", "block", "dashed"}
	for _, v := range invalid {
		got, err := ParseFlair(v)
		if err == nil || got != FlairNone {
			t.Errorf("ParseFlair(%q) = (%q, %v), want (FlairNone, error)", v, got, err)
		}
	}
	_, err := ParseFlair("bogus")
	want := "Flair must be one of: rain, scan, nyan, naruto, onepiece, pacman, matrix, aquarium, nemo, roadrunner, invaders, cube, warp, spidey, ironman, noon (or empty to clear)"
	if err == nil || err.Error() != want {
		t.Errorf("ParseFlair(bogus) error = %v, want %q", err, want)
	}
}

func TestParseOwner(t *testing.T) {
	// The empty string is valid — it means "unset" (no owner). The closed set
	// is the single "operator" token.
	for _, v := range []Owner{OwnerNone, OwnerOperator} {
		got, err := ParseOwner(string(v))
		if err != nil || got != v {
			t.Errorf("ParseOwner(%q) = (%q, %v), want (%q, nil)", v, got, err, v)
		}
	}
	// Anything outside the closed set is rejected (case-sensitive, no
	// whitespace tolerance); the message lists the accepted token.
	invalid := []string{"Operator", "OPERATOR", " operator ", "done", "op", "none", "true"}
	for _, v := range invalid {
		got, err := ParseOwner(v)
		if err == nil || got != OwnerNone {
			t.Errorf("ParseOwner(%q) = (%q, %v), want (OwnerNone, error)", v, got, err)
		} else if !strings.Contains(err.Error(), "operator") {
			t.Errorf("ParseOwner(%q) error = %q, want the closed set named", v, err)
		}
	}
	_, err := ParseOwner("bogus")
	if want := "Owner must be one of: operator (or empty to clear)"; err == nil || err.Error() != want {
		t.Errorf("ParseOwner(bogus) error = %v, want %q", err, want)
	}
}

// constValuesByType scans validate.go's const declarations and returns, per
// declared type name, the string values of its constants — so the integrity test
// reads the real const blocks instead of restating them.
func constValuesByType(t *testing.T) map[string][]string {
	t.Helper()
	file, err := parser.ParseFile(token.NewFileSet(), "validate.go", nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	out := map[string][]string{}
	for _, decl := range file.Decls {
		gen, ok := decl.(*ast.GenDecl)
		if !ok || gen.Tok != token.CONST {
			continue
		}
		for _, spec := range gen.Specs {
			vs := spec.(*ast.ValueSpec)
			typ, ok := vs.Type.(*ast.Ident)
			if !ok || len(vs.Values) != 1 {
				continue
			}
			lit, ok := vs.Values[0].(*ast.BasicLit)
			if !ok {
				continue
			}
			val, err := strconv.Unquote(lit.Value)
			if err != nil {
				t.Fatal(err)
			}
			out[typ.Name] = append(out[typ.Name], val)
		}
	}
	return out
}

// TestClosedSetConstantsMatchTokens pins each type's declared constants to its
// ordered token slice by reading the const blocks themselves: a constant added
// without a token (or a token without a constant) fails. The empty None value is
// implied and stored-only values are named explicitly.
func TestClosedSetConstantsMatchTokens(t *testing.T) {
	consts := constValuesByType(t)
	check := func(typ string, tokens []string, storedOnly ...string) {
		t.Helper()
		var declared []string
		for _, v := range consts[typ] {
			if v == "" || slices.Contains(storedOnly, v) {
				continue
			}
			declared = append(declared, v)
		}
		if len(declared) == 0 {
			t.Fatalf("%s: no constants found in validate.go", typ)
		}
		if !slices.Equal(declared, tokens) {
			t.Errorf("%s: declared constants %v != token slice %v", typ, declared, tokens)
		}
	}
	check("Marker", asStrings(markerTokens))
	check("Role", asStrings(roleTokens), RoleOperatorRun.String(), RoleConductor.String())
	check("Owner", asStrings(ownerTokens))
	check("Flair", asStrings(flairTokens))
}

func asStrings[T ~string](vs []T) []string {
	out := make([]string, len(vs))
	for i, v := range vs {
		out[i] = string(v)
	}
	return out
}

func TestValidateNoteText(t *testing.T) {
	// Trim: surrounding whitespace collapses and the trimmed form is returned.
	if trimmed, msg := ValidateNoteText("  tests green  "); msg != "" || trimmed != "tests green" {
		t.Errorf("ValidateNoteText(trim) = (%q, %q), want (\"tests green\", \"\")", trimmed, msg)
	}
	// Empty-after-trim is NOT an error here — callers decide what empty means.
	if trimmed, msg := ValidateNoteText("   "); msg != "" || trimmed != "" {
		t.Errorf("ValidateNoteText(blank) = (%q, %q), want (\"\", \"\")", trimmed, msg)
	}
	// Exactly at the bound is valid; one over is rejected with the bound named.
	max := strings.Repeat("a", NoteTextMaxLength)
	if _, msg := ValidateNoteText(max); msg != "" {
		t.Errorf("ValidateNoteText(120 chars) = %q, want valid", msg)
	}
	if _, msg := ValidateNoteText(max + "a"); msg != "note exceeds 120 characters" {
		t.Errorf("ValidateNoteText(121 chars) = %q, want the length message", msg)
	}
	// Control runes (tab/newline/NUL) are rejected even inside the length bound.
	for _, v := range []string{"a\tb", "a\nb", "a\x00b"} {
		if _, msg := ValidateNoteText(v); msg != "note cannot contain control characters" {
			t.Errorf("ValidateNoteText(%q) = %q, want the control-character message", v, msg)
		}
	}
}

func TestNormalizeColorValue(t *testing.T) {
	cases := map[string]struct {
		want string
		ok   bool
	}{
		"4":       {"4", true},
		" 4 ":     {"4", true},
		"1+3":     {"1+3", true},
		" 1 + 3 ": {"1+3", true}, // internal whitespace collapses to canonical form
		"01":      {"1", true},   // leading zeros re-serialized
		"0+15":    {"0+15", true},
		// Family-name vocabulary: canonical form is the trimmed verbatim name
		// (all three shades); near-misses are rejected like any malformed value.
		"blue":          {"blue", true},
		"blue-dark":     {"blue-dark", true},
		"blue-light":    {"blue-light", true},
		" slate-dark ":  {"slate-dark", true},
		" slate-light ": {"slate-light", true},
		"orange":        {"orange", true},
		"bluish":        {"", false},
		"bluish-light":  {"", false},
		"blue-lite":     {"", false},
		"Blue":          {"", false},
		"":              {"", false},
		"  ":            {"", false},
		"99":            {"", false},
		"1+2+3":         {"", false},
		"x":             {"", false},
	}
	for in, exp := range cases {
		got, ok := NormalizeColorValue(in)
		if got != exp.want || ok != exp.ok {
			t.Errorf("NormalizeColorValue(%q) = (%q, %v), want (%q, %v)", in, got, ok, exp.want, exp.ok)
		}
	}
}

func TestHostColorValue(t *testing.T) {
	families := []string{"red", "orange", "amber", "lime", "green", "teal", "cyan", "blue", "violet", "purple", "magenta", "rose", "slate"}
	for _, family := range families {
		if msg := ValidateHostColorValue(family); msg != "" {
			t.Errorf("ValidateHostColorValue(%q) = %q, want valid bare hue", family, msg)
		}
		for step := 1; step <= 4; step++ {
			value := fmt.Sprintf("%s-%d", family, step)
			if msg := ValidateHostColorValue(value); msg != "" {
				t.Errorf("ValidateHostColorValue(%q) = %q, want valid", value, msg)
			}
			normalized, ok := NormalizeHostColorValue(" " + value + " ")
			if !ok || normalized != value {
				t.Errorf("NormalizeHostColorValue(%q) = (%q, %v), want (%q, true)", value, normalized, ok, value)
			}
			if msg := ValidateColorValue(value); msg == "" {
				t.Errorf("ValidateColorValue(%q) accepted a host-only cell", value)
			}
		}
	}
	for _, value := range []string{"blue-0", "blue-5", "blue-light-2", "cyan-light", "rose-dark", "bluish-2", "Blue-2"} {
		if msg := ValidateHostColorValue(value); msg == "" {
			t.Errorf("ValidateHostColorValue(%q) = valid, want error", value)
		}
		if _, ok := NormalizeHostColorValue(value); ok {
			t.Errorf("NormalizeHostColorValue(%q) = valid, want false", value)
		}
	}
	for _, value := range []string{"4", "1+3", "olive-light", "slate-dark"} {
		if msg := ValidateHostColorValue(value); msg != "" {
			t.Errorf("ValidateHostColorValue(%q) rejected legacy alias: %q", value, msg)
		}
	}
}

// --- ValidateSSHHost / ValidateInstanceName (260723-o7q8) ---

func TestValidateSSHHost(t *testing.T) {
	valid := []string{"devbox", "user@host.example.com", "192.168.1.10", "my-alias_1"}
	for _, v := range valid {
		if msg := ValidateSSHHost(v); msg != "" {
			t.Errorf("ValidateSSHHost(%q) = %q, want valid", v, msg)
		}
	}

	invalid := []string{
		"dev box",    // space
		"dev\tbox",   // tab
		"dev\nbox",   // newline
		"dev\x07box", // control char
		strings.Repeat("a", MaxSettingValueLength+1), // over cap
	}
	for _, v := range invalid {
		if msg := ValidateSSHHost(v); msg == "" {
			t.Errorf("ValidateSSHHost(%q) accepted, want rejection", v)
		}
	}

	// Exactly at the cap is legal.
	if msg := ValidateSSHHost(strings.Repeat("a", MaxSettingValueLength)); msg != "" {
		t.Errorf("ValidateSSHHost(cap-length) = %q, want valid", msg)
	}
}

func TestValidateInstanceName(t *testing.T) {
	valid := []string{"my-box", "dev mini", "Mac Studio (office)"}
	for _, v := range valid {
		if msg := ValidateInstanceName(v); msg != "" {
			t.Errorf("ValidateInstanceName(%q) = %q, want valid", v, msg)
		}
	}

	invalid := []string{
		"my\nbox",    // newline
		"my\x07box",  // control char
		"my \"box\"", // double quote (quoted round-trip guard)
		strings.Repeat("a", MaxSettingValueLength+1), // over cap
	}
	for _, v := range invalid {
		if msg := ValidateInstanceName(v); msg == "" {
			t.Errorf("ValidateInstanceName(%q) accepted, want rejection", v)
		}
	}
}

func TestValidateRemoteName(t *testing.T) {
	tests := []struct {
		name     string
		input    string
		wantErr  bool
		contains string
	}{
		{"valid simple", "buildbox", false, ""},
		{"valid hyphenated", "build-box-2", false, ""},
		{"valid underscore", "build_box", false, ""},
		// Inherited from the shared ValidateNewName rule.
		{"empty rejected", "", true, "cannot be empty"},
		{"forbidden semicolon", "bad;name", true, "forbidden characters"},
		{"forbidden dollar", "bad$name", true, "forbidden characters"},
		{"contains period", "build.example.com", true, "colons or periods"},
		{"contains colon", "bad:name", true, "colons or periods"},
		{"space rejected", "bad name", true, "cannot contain spaces"},
		// Remote-seam hardening.
		{"leading hyphen rejected", "-buildbox", true, "must not start with a hyphen"},
		{"slash rejected", "a/b", true, "must not contain a slash"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := ValidateRemoteName(tt.input)
			if tt.wantErr && result == "" {
				t.Errorf("ValidateRemoteName(%q) = valid, want error", tt.input)
			}
			if !tt.wantErr && result != "" {
				t.Errorf("ValidateRemoteName(%q) = %q, want valid", tt.input, result)
			}
			if tt.contains != "" && result != "" && !contains(result, tt.contains) {
				t.Errorf("ValidateRemoteName(%q) = %q, want error containing %q", tt.input, result, tt.contains)
			}
		})
	}
}

func TestValidateGUIID(t *testing.T) {
	tests := []struct {
		name  string
		input string
		valid bool
	}{
		{"host", "host", true},
		{"case-sensitive", "Host", false},
		{"suffix rejected", "host2", false},
		{"empty rejected", "", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := ValidateGUIID(tt.input)
			if tt.valid && got != "" {
				t.Errorf("ValidateGUIID(%q) = %q, want valid", tt.input, got)
			}
			if !tt.valid && got != `gui id must be "host"` {
				t.Errorf("ValidateGUIID(%q) = %q, want %q", tt.input, got, `gui id must be "host"`)
			}
		})
	}
}

func TestValidateWebTabURL(t *testing.T) {
	accepted := []string{
		"/",
		"/proxy/3000/",
		"/proxy/80/app",
		"/present/@320/2/file.html?server=runKit&v=1",
		"/present/@7/mock.html?server=dev&v=1",
		"/tutorial/ch1-orientation.html",
		"/app/index.html?q=1#section",
		"https://example.com",
		"https://example.com/path?q=1",
		"http://localhost:3000/x",
		"http://192.168.1.20:8080/lan",
	}
	for _, v := range accepted {
		if got := ValidateWebTabURL(v); got != "" {
			t.Errorf("accept %q: got %q, want valid", v, got)
		}
	}

	rejected := []string{
		"javascript:alert(1)",
		"data:text/html,<script>alert(1)</script>",
		"file:///etc/passwd",
		"//evil.com/x",
		"ftp://example.com/x",
		"example.com",
		"localhost:3000",
		"https://",
		`/\evil.com/x`,     // browser-normalized host escape
		`/\\evil.com/x`,    // scheme-relative after normalization
		" /proxy/3000/",    // leading whitespace
		"/tutorial/\npage", // control character
	}
	for _, v := range rejected {
		if got := ValidateWebTabURL(v); got == "" {
			t.Errorf("reject %q: got valid, want error", v)
		}
	}
}

func TestSessionNameFromPath(t *testing.T) {
	tests := []struct {
		name  string
		input string
		want  string
	}{
		{"plain folder", "~/code/hexokit", "hexokit"},
		{"dots and hyphens", "~/code/my-app.v2", "my_app_v2"},
		{"spaces", "~/code/my app", "my_app"},
		{"trailing slash", "~/code/hexokit/", "hexokit"},
		{"multiple trailing slashes", "/home/u/code/x//", "x"},
		{"home tilde", "~", ""},
		{"home tilde slash", "~/", ""},
		{"empty", "", ""},
		{"root", "/", ""},
		{"dotfile folder", "~/.config", "config"},
		{"only unsafe chars", "~/code/...", ""},
		{"runs collapse", "~/code/a--b__c", "a_b_c"},
		{"edges trimmed", "~/code/-x-", "x"},
		{"colon and metachar", "~/code/a:b;c", "a_b_c"},
		{"bare name", "hexokit", "hexokit"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := SessionNameFromPath(tt.input)
			if got != tt.want {
				t.Fatalf("SessionNameFromPath(%q) = %q, want %q", tt.input, got, tt.want)
			}
			if got != "" {
				if msg := ValidateNewName(got, "Session name"); msg != "" {
					t.Fatalf("derived %q fails ValidateNewName: %s", got, msg)
				}
			}
		})
	}
}

func TestSessionNameFromPathMaxLength(t *testing.T) {
	long := "~/code/" + strings.Repeat("a", 300)
	got := SessionNameFromPath(long)
	if len(got) != MaxNameLength {
		t.Fatalf("len = %d, want %d", len(got), MaxNameLength)
	}
	multi := "~/code/" + strings.Repeat("é", 100)
	got = SessionNameFromPath(multi)
	if len(got) > MaxNameLength || !utf8.ValidString(got) {
		t.Fatalf("multibyte cap broke: len=%d valid=%v", len(got), utf8.ValidString(got))
	}
	if msg := ValidateNewName(got, "Session name"); msg != "" {
		t.Fatalf("capped name fails ValidateNewName: %s", msg)
	}
}

func TestValidRunID(t *testing.T) {
	for _, id := range []string{"20261112T101500-ab12", "20261112T101500-0000"} {
		if !ValidRunID(id) {
			t.Errorf("ValidRunID(%q) = false, want true", id)
		}
	}
	for _, id := range []string{"", "../x", "20261112T101500-AB12", "20261112T101500-abc", "20261112T101500-ab12\n", "2026-11-12"} {
		if ValidRunID(id) {
			t.Errorf("ValidRunID(%q) = true, want false", id)
		}
	}
}

func TestValidateGitHubRepo(t *testing.T) {
	cases := []struct {
		nwo   string
		valid bool
	}{
		{"sahil87/hexokit", true},
		{"sahil-noon/conductor-playground", true},
		{"o/r.x_y-z", true},
		{"", false},
		{"no-slash", false},
		{"bad repo/x", false},
		{"-lead/x", false},
		{"a/b/c", false},
		{"a/", false},
		{"/b", false},
		{"a/b;rm", false},
	}
	for _, tc := range cases {
		if got := ValidateGitHubRepo(tc.nwo) == ""; got != tc.valid {
			t.Errorf("ValidateGitHubRepo(%q) valid = %v, want %v", tc.nwo, got, tc.valid)
		}
	}
}

func TestValidateAgentPresetName(t *testing.T) {
	tests := []struct {
		name     string
		input    string
		wantErr  bool
		contains string
	}{
		{"built-in", "codex-review", false, ""},
		{"underscore", "my_preset", false, ""},
		{"reserved none", "none", false, ""},
		{"empty", "", true, "Agent preset name"},
		{"leading hyphen is a flag", "--x", true, "must not start with a hyphen"},
		{"semicolon", "a;b", true, "alphanumeric"},
		{"space", "a b", true, "alphanumeric"},
		{"equals would split an env entry", "a=b", true, "alphanumeric"},
		{"over max length", strings.Repeat("a", MaxIdentifierLength+1), true, "maximum length"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := ValidateAgentPresetName(tt.input)
			if tt.wantErr != (got != "") {
				t.Fatalf("ValidateAgentPresetName(%q) = %q, wantErr %v", tt.input, got, tt.wantErr)
			}
			if tt.contains != "" && !contains(got, tt.contains) {
				t.Errorf("ValidateAgentPresetName(%q) = %q, want it to contain %q", tt.input, got, tt.contains)
			}
		})
	}
}

func TestValidateGitRef(t *testing.T) {
	tests := []struct {
		name    string
		ref     string
		wantErr bool
	}{
		{"head", "HEAD", false},
		{"head tilde", "HEAD~5", false},
		{"head caret", "HEAD^2", false},
		{"remote ref", "origin/main", false},
		{"nested slash", "origin/fix/pty-resize", false},
		{"semver tag", "v3.26.0", false},
		{"feature branch", "feat/foo-bar_baz", false},
		{"short sha", "a91c4e2", false},
		{"full sha", strings.Repeat("a", 40), false},
		{"at max len", strings.Repeat("a", MaxGitRefLength), false},
		{"empty", "", true},
		{"whitespace only", "   ", true},
		{"over max len", strings.Repeat("a", MaxGitRefLength+1), true},
		{"leading dash flag injection", "--exec=evil", true},
		{"single dash", "-", true},
		{"inner space", "feat foo", true},
		{"tab", "feat\tfoo", true},
		{"newline", "feat\nfoo", true},
		{"nul byte", "feat\x00foo", true},
		{"control byte", "feat\x1bfoo", true},
		{"double dot", "a..b", true},
		{"reflog syntax", "main@{1}", true},
		{"backslash", `feat\foo`, true},
		{"colon", "a:b", true},
		{"question", "feat?", true},
		{"asterisk", "feat/*", true},
		{"bracket", "feat[0]", true},
		{"trailing dot", "feat.", true},
		{"trailing slash", "feat/", true},
		{"leading dot", ".hidden", true},
		{"leading slash", "/main", true},
		{"double slash", "a//b", true},
		{"dot after slash", "a/.b", true},
		{"lock suffix", "main.lock", true},
		{"lock component", "a.lock/b", true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := ValidateGitRef(tc.ref, "Base ref")
			if (got != "") != tc.wantErr {
				t.Errorf("ValidateGitRef(%q) = %q, wantErr=%v", tc.ref, got, tc.wantErr)
			}
			if tc.wantErr && !strings.Contains(got, "Base ref") {
				t.Errorf("ValidateGitRef(%q) = %q, want label in error", tc.ref, got)
			}
		})
	}
}

func TestValidatePRNumber(t *testing.T) {
	tests := []struct {
		raw   string
		valid bool
	}{
		{"1", true},
		{"1421", true},
		{"99999999", true},
		{"", false},
		{"0", false},
		{"0123", false},
		{"-12", false},
		{"#1421", false},
		{"123456789", false},
		{"12;rm -rf /", false},
		{"12a", false},
		{" 12 ", false},
	}
	for _, tc := range tests {
		if got := ValidatePRNumber(tc.raw) == ""; got != tc.valid {
			t.Errorf("ValidatePRNumber(%q) valid = %v, want %v", tc.raw, got, tc.valid)
		}
	}
}
