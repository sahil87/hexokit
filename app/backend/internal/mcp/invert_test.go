package mcp

import (
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/spf13/cobra"
)

func parsedInvocation(t *testing.T, stdin string, args ...string) Invocation {
	t.Helper()
	root := &cobra.Command{Use: "rk"}
	root.PersistentFlags().String("host", "", "")
	root.PersistentFlags().Bool("quiet", false, "")
	cmd := &cobra.Command{Use: "verb"}
	root.AddCommand(cmd)
	cmd.Flags().Bool("toggle", false, "")
	cmd.Flags().IntP("count", "n", 0, "")
	cmd.Flags().StringP("server", "L", "", "")
	cmd.Flags().String("name", "", "")
	cmd.Flags().String("tab", "", "")
	cmd.Flags().Lookup("tab").NoOptDefVal = "auto"
	cmd.Flags().StringArray("items", nil, "")
	cmd.Flags().StringArray("key", nil, "")
	cmd.Flags().Bool("json", false, "")
	cmd.Flags().Bool("answer", false, "")
	cmd.Flags().Bool("extra", false, "")
	if err := cmd.ParseFlags(args); err != nil {
		t.Fatal(err)
	}
	return Invocation{Cmd: cmd, Args: cmd.Flags().Args(), Stdin: strings.NewReader(stdin)}
}

func checkInverse(t *testing.T, row Row, inv Invocation, want map[string]any, wantError string) {
	t.Helper()
	got, err := InvertArgv(row, inv)
	if wantError != "" {
		if err == nil || !strings.Contains(err.Error(), wantError) {
			t.Fatalf("InvertArgv = %v, %v, want error containing %q", got, err, wantError)
		}
		return
	}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("InvertArgv = %v, %v, want %v", got, err, want)
	}
}

func TestInvertFlagsAndPositionals(t *testing.T) {
	row := Row{Tool: "verb", Args: []Arg{
		{Name: "toggle", Flag: "--toggle", Type: ArgBoolean},
		{Name: "count", Flag: "-n", Type: ArgInteger, Default: "40"},
		{Name: "key", Flag: "--key", Type: ArgString},
		{Name: "items", Flag: "--items", Type: ArgStringArray},
		{Name: "name", Flag: "--name", Type: ArgString},
		{Name: "first", Positional: 1, Type: ArgString},
		{Name: "second", Positional: 2, Type: ArgInteger},
		{Literal: "--"},
		{Name: "rest", Positional: 3, Type: ArgStringArray},
	}}
	inv := parsedInvocation(t, "", "--host=b", "--quiet", "--toggle=false", "-n", "42",
		"--name", "alice", "--key", "Enter", "--items", "a,b", "--items", "c", "hi", "2", "--", "--extra")
	checkInverse(t, row, inv, map[string]any{
		"toggle": false, "count": float64(42), "name": "alice", "key": "Enter",
		"items": []any{"a,b", "c"}, "first": "hi", "second": float64(2), "rest": []any{"--extra"},
	}, "")
	checkInverse(t, row, parsedInvocation(t, ""), map[string]any{}, "")
	checkInverse(t, row, parsedInvocation(t, "", "hi", "no"), nil, "second")
	checkInverse(t, row, parsedInvocation(t, "", "--key", "a", "--key", "b"), nil, "only one --key")
	checkInverse(t, row, parsedInvocation(t, "", "--extra"), nil, "--extra is not available over --host")
}

func TestInvertLiteralsAndStdin(t *testing.T) {
	row := Row{Tool: "reply", Path: "verb", Stdin: "message", Args: []Arg{
		{Name: "target", Positional: 1, Type: ArgString},
		{Name: "message", Type: ArgString},
		{Literal: "--answer", When: "message"},
		{Literal: "-", When: "message"},
		{Literal: "--json"},
	}}
	for _, tt := range []struct {
		name      string
		args      []string
		stdin     string
		want      map[string]any
		wantError string
	}{
		{name: "literal text", args: []string{"%1", "hello", "--answer", "--json"}, want: map[string]any{"target": "%1", "message": "hello"}},
		{name: "stdin", args: []string{"%1", "-", "--answer", "--json"}, stdin: "hello\n", want: map[string]any{"target": "%1", "message": "hello\n"}},
		{name: "absent", args: []string{"%1", "--json"}, want: map[string]any{"target": "%1"}},
		{name: "too large", args: []string{"%1", "-", "--answer", "--json"}, stdin: strings.Repeat("x", InvocationStdinLimit+1), wantError: "1 MiB"},
		{name: "missing json", args: []string{"%1"}, wantError: "add --json"},
		{name: "missing conditional flag", args: []string{"%1", "hello", "--json"}, wantError: "add --answer"},
		{name: "flag without input", args: []string{"%1", "--answer", "--json"}, wantError: "--answer needs"},
		{name: "false literal", args: []string{"%1", "--json=false"}, wantError: "cannot be false"},
		{name: "surplus positional", args: []string{"%1", "one", "two", "--answer", "--json"}, wantError: "unexpected positional argument \"two\""},
	} {
		t.Run(tt.name, func(t *testing.T) {
			checkInverse(t, row, parsedInvocation(t, tt.stdin, tt.args...), tt.want, tt.wantError)
		})
	}
}

func TestInvertFormat(t *testing.T) {
	row := Row{Tool: "web", Args: []Arg{
		{Name: "window", Type: ArgString, Pattern: `^@\d+$`},
		{Name: "slot", Type: ArgInteger},
		{Positional: 1, Format: "{window}[/web/{slot}]"},
	}}
	checkInverse(t, row, parsedInvocation(t, "", "@3"), map[string]any{"window": "@3"}, "")
	checkInverse(t, row, parsedInvocation(t, "", "@3/web/2"), map[string]any{"window": "@3", "slot": float64(2)}, "")
	checkInverse(t, row, parsedInvocation(t, "", "@3/wrong/2"), nil, "does not match")
	checkInverse(t, row, parsedInvocation(t, "", "@3/web/no"), nil, "slot")
}

func TestInvertTabWebMove(t *testing.T) {
	row := Row{Tool: "tab_web", Args: []Arg{
		{Name: "action", Positional: 1, Type: ArgString},
		{Name: "window", Type: ArgString},
		{Name: "slot", Type: ArgInteger},
		{Positional: 2, Format: "{window}[/web/{slot}]"},
		{Name: "target", Positional: 3, Type: ArgString},
		{Name: "to", Positional: 4, Type: ArgInteger},
	}}
	checkInverse(t, row, parsedInvocation(t, "", "mv", "@3/web/2", "1"),
		map[string]any{"action": "mv", "window": "@3", "slot": float64(2), "to": float64(1)}, "")
	checkInverse(t, row, parsedInvocation(t, "", "mv", "@3/web/2", "nope"), nil, `argument "to" must be an integer`)
	checkInverse(t, row, parsedInvocation(t, "", "add", "@3", "https://example.test"),
		map[string]any{"action": "add", "window": "@3", "target": "https://example.test"}, "")
}

func TestInvertRefusesFlagWithOptionalValue(t *testing.T) {
	row := Row{Tool: "verb", Args: []Arg{{Name: "tab", Flag: "--tab", Type: ArgString}}}
	for _, flag := range []string{"--tab", "--tab=@3"} {
		checkInverse(t, row, parsedInvocation(t, "", flag), nil, "the tool cannot carry --tab")
	}
}

func TestInvocationRows(t *testing.T) {
	root := &cobra.Command{Use: "rk"}
	parent := &cobra.Command{Use: "parent"}
	pin := &cobra.Command{Use: "pin"}
	show := &cobra.Command{Use: "show"}
	unknown := &cobra.Command{Use: "unknown"}
	nested := &cobra.Command{Use: "nested"}
	root.AddCommand(parent)
	parent.AddCommand(pin, show, unknown)
	pin.AddCommand(nested)
	table := []Row{
		{Tool: "parent", Path: "parent", Args: []Arg{{Name: "action", Positional: 1, Enum: []string{"pin", "show"}}}},
		{Tool: "show", Path: "parent show"},
	}
	for _, tt := range []struct {
		cmd  *cobra.Command
		tool string
		args []string
	}{
		{pin, "parent", []string{"pin", "main"}},
		{show, "show", []string{"main"}},
		{unknown, "", []string{"main"}},
		{nested, "", []string{"main"}},
		{root, "", []string{"main"}},
	} {
		t.Run(tt.cmd.Name(), func(t *testing.T) {
			rows, inv := InvocationRows(table, Invocation{Cmd: tt.cmd, Args: []string{"main"}})
			if tt.tool == "" && len(rows) != 0 || tt.tool != "" && (len(rows) != 1 || rows[0].Tool != tt.tool) {
				t.Fatalf("rows = %v, want %q", rows, tt.tool)
			}
			if !reflect.DeepEqual(inv.Args, tt.args) {
				t.Fatalf("args = %v, want %v", inv.Args, tt.args)
			}
		})
	}
}

type countedInvocationReader struct {
	text  *strings.Reader
	reads int
}

func (r *countedInvocationReader) Read(p []byte) (int, error) {
	r.reads++
	if r.reads > 2 {
		return 0, errors.New("stdin was read again")
	}
	return r.text.Read(p)
}

func TestSelectInvocation(t *testing.T) {
	rows := []Row{
		{Tool: "first", Stdin: "text", Args: []Arg{{Name: "text", Pattern: "^first$"}, {Literal: "-"}}},
		{Tool: "second", Stdin: "text", Args: []Arg{{Name: "text", Pattern: "^second$"}, {Literal: "-"}, {Literal: "--answer", When: "key"}, {Name: "key", Flag: "--key"}}},
	}
	inv := parsedInvocation(t, "", "-")
	inv.Stdin = &countedInvocationReader{text: strings.NewReader("second")}
	row, raw, err := SelectInvocation(rows, inv)
	if err != nil || row.Tool != "second" || string(raw) != `{"text":"second"}` {
		t.Fatalf("SelectInvocation = %q, %s, %v", row.Tool, raw, err)
	}
	row, _, err = SelectInvocation(rows, parsedInvocation(t, "", "neither"))
	if err == nil || row.Tool != "first" || !strings.Contains(err.Error(), "^first$") {
		t.Fatalf("first validation failure = %q, %v", row.Tool, err)
	}
	row, _, err = SelectInvocation(rows, parsedInvocation(t, "", "--answer", "--key", "Enter"))
	if err != nil || row.Tool != "second" {
		t.Fatalf("covering row = %q, %v", row.Tool, err)
	}
	_, _, err = SelectInvocation(rows, parsedInvocation(t, "", "--key", "Enter", "--extra"))
	if err == nil || !strings.Contains(err.Error(), "--extra") {
		t.Fatalf("missing coverage = %v", err)
	}
}

func TestInvocationServerAndCallOnly(t *testing.T) {
	optionalServer := []Arg{{Name: "server", Flag: "-L"}}
	for _, tt := range []struct {
		tool string
		args []string
		want bool
	}{
		{"panes", nil, true},
		{"panes", []string{"-L", "work"}, false},
		{"panes", []string{"-L", ""}, true},
		{"inventory", nil, false},
		{"board", []string{"show"}, false},
		{"board", []string{"pin"}, true},
	} {
		inv := parsedInvocation(t, "", tt.args...)
		if got := MissingInvocationServer(Row{Tool: tt.tool, Args: optionalServer}, inv); got != tt.want {
			t.Errorf("%s %v missing server = %v, want %v", tt.tool, tt.args, got, tt.want)
		}
	}
	if len(CallOnlyTools) != 2 || CallOnlyTools["gui_shot"] == "" || CallOnlyTools["riff"] == "" {
		t.Errorf("call-only tools = %v", CallOnlyTools)
	}
}

func TestInvocationChecksServerBeforeReadingStdin(t *testing.T) {
	row := Row{Tool: "send", Stdin: "message", Args: []Arg{
		{Name: "server", Flag: "-L", Type: ArgString},
		{Name: "target", Positional: 1, Type: ArgString},
		{Name: "message", Type: ArgString},
		{Literal: "-"},
		{Literal: "--json"},
	}}
	inv := parsedInvocation(t, "", "%3", "-", "--json")
	reader := &countedInvocationReader{text: strings.NewReader("hello")}
	inv.Stdin = reader
	_, _, err := SelectInvocation([]Row{row}, inv)
	if !errors.Is(err, ErrInvocationServerRequired) || reader.reads != 0 {
		t.Fatalf("selection = %v after %d stdin reads, want missing server without reading", err, reader.reads)
	}
}
