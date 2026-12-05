package mcp

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
)

const InvocationStdinLimit = 1 << 20

var ErrInvocationServerRequired = errors.New("needs -L <server> over --host (another machine has no own server to infer)")

// Invocation holds the arguments from Cobra's single parse.
type Invocation struct {
	Cmd   *cobra.Command
	Args  []string
	Stdin io.Reader
}

// InvertArgv recovers the tool inputs from a parsed invocation. Integer and
// array values use the same types as ValidateArgs and BuildArgv.
func InvertArgv(row Row, inv Invocation) (map[string]any, error) {
	if flag := uncoveredFlag(row, inv.Cmd); flag != nil {
		return nil, unavailableFlag(row, flag)
	}
	return invertArgv(row, inv, func() (string, error) { return readInvocationStdin(inv.Stdin) })
}

func invertArgv(row Row, inv Invocation, stdin func() (string, error)) (map[string]any, error) {
	input := make(map[string]any)
	args := inv.Args
	readStdin := false
	for _, arg := range row.Args {
		switch {
		case arg.Flag != "":
			if err := invertFlag(inv.Cmd, arg, input); err != nil {
				return nil, err
			}
		case arg.Positional > 0 && len(args) > 0:
			// The web row shares one argv shape between add and mv. Only add takes target.
			if row.Tool == "tab_web" && arg.Name == "target" && input["action"] == "mv" {
				continue
			}
			var err error
			args, err = invertPositional(row, arg, args, input)
			if err != nil {
				return nil, err
			}
		case arg.Literal == "-" && row.Stdin != "" && len(args) > 0:
			readStdin = args[0] == "-"
			input[row.Stdin] = args[0]
			args = args[1:]
		}
	}
	if len(args) > 0 {
		return nil, fmt.Errorf("unexpected positional argument %q", args[0])
	}
	if err := checkInvocationLiterals(row, inv.Cmd, input); err != nil {
		return nil, err
	}
	if MissingInvocationServer(row, inv) {
		return nil, ErrInvocationServerRequired
	}
	if readStdin {
		message, err := stdin()
		if err != nil {
			return nil, err
		}
		input[row.Stdin] = message
	}
	return input, nil
}

func invertFlag(cmd *cobra.Command, arg Arg, input map[string]any) error {
	flag := lookupFlag(cmd, arg.Flag)
	if flag == nil || !flag.Changed {
		return nil
	}
	// BuildArgv emits booleans bare and value-taking flags as two tokens.
	if flag.NoOptDefVal != "" && arg.Type != ArgBoolean {
		return fmt.Errorf("the tool cannot carry %s over --host because the flag takes an optional value", arg.Flag)
	}
	raw := flag.Value.String()
	//exhaustive:enforce
	switch arg.Type {
	case ArgString:
		if value, ok := flag.Value.(pflag.SliceValue); ok {
			items := value.GetSlice()
			if len(items) != 1 {
				return fmt.Errorf("pass only one %s over --host", arg.Flag)
			}
			raw = items[0]
		}
		input[arg.Name] = raw
	case ArgStringArray:
		value, ok := flag.Value.(pflag.SliceValue)
		if !ok {
			return fmt.Errorf("cannot read values of %s over --host", arg.Flag)
		}
		input[arg.Name] = stringItems(value.GetSlice())
	case ArgInteger:
		return invertInteger(arg.Name, raw, input)
	case ArgBoolean:
		value, err := strconv.ParseBool(raw)
		if err != nil {
			return fmt.Errorf("argument %q must be a boolean", arg.Name)
		}
		input[arg.Name] = value
	}
	return nil
}

func invertPositional(row Row, arg Arg, args []string, input map[string]any) ([]string, error) {
	raw := args[0]
	if arg.Format != "" {
		return args[1:], invertFormat(row, arg.Format, raw, input)
	}
	//exhaustive:enforce
	switch arg.Type {
	case ArgString:
		input[arg.Name] = raw
	case ArgStringArray:
		input[arg.Name] = stringItems(args)
		return nil, nil
	case ArgInteger:
		return args[1:], invertInteger(arg.Name, raw, input)
	case ArgBoolean:
		return nil, fmt.Errorf("positional argument %q cannot be a boolean", arg.Name)
	}
	return args[1:], nil
}

func invertInteger(name, raw string, input map[string]any) error {
	n, err := strconv.Atoi(raw)
	if err != nil {
		return fmt.Errorf("argument %q must be an integer", name)
	}
	input[name] = float64(n)
	return nil
}

func stringItems(items []string) []any {
	values := make([]any, len(items))
	for i, item := range items {
		values[i] = item
	}
	return values
}

func checkInvocationLiterals(row Row, cmd *cobra.Command, input map[string]any) error {
	for _, arg := range row.Args {
		if !isFlagLiteral(arg.Literal) {
			continue
		}
		flag := lookupFlag(cmd, arg.Literal)
		passed := flag != nil && flag.Changed
		if passed && flag.Value.Type() == "bool" && flag.Value.String() == "false" {
			return fmt.Errorf("%s cannot be false over --host", arg.Literal)
		}
		if arg.When != "" {
			_, needed := input[arg.When]
			if needed && !passed {
				return fmt.Errorf("add %s when supplying %q over --host", arg.Literal, arg.When)
			}
			if passed && !needed {
				return fmt.Errorf("%s needs %q over --host", arg.Literal, arg.When)
			}
			continue
		}
		if !passed {
			return missingFlagLiteral(row, arg.Literal)
		}
	}
	return nil
}

func missingFlagLiteral(row Row, literal string) error {
	switch literal {
	case "--json":
		return fmt.Errorf("%s prints JSON only over --host; add --json", row.Path)
	case "--detach":
		return fmt.Errorf("%s over --host always starts the program detached; add --detach", row.Path)
	default:
		return fmt.Errorf("%s requires %s over --host; add %s", row.Path, literal, literal)
	}
}

func isFlagLiteral(literal string) bool {
	return len(literal) > 1 && literal[0] == '-' && literal != "--"
}

func uncoveredFlag(row Row, cmd *cobra.Command) *pflag.Flag {
	var leftover *pflag.Flag
	rootFlags := cmd.Root().PersistentFlags()
	cmd.InheritedFlags()
	cmd.Flags().VisitAll(func(flag *pflag.Flag) {
		if leftover == nil && flag.Changed && rootFlags.Lookup(flag.Name) != flag && !rowExposesFlag(row, cmd, flag) {
			leftover = flag
		}
	})
	return leftover
}

func rowExposesFlag(row Row, cmd *cobra.Command, flag *pflag.Flag) bool {
	for _, arg := range row.Args {
		token := arg.Flag
		if isFlagLiteral(arg.Literal) {
			token = arg.Literal
		}
		if token != "" && lookupFlag(cmd, token) == flag {
			return true
		}
	}
	return false
}

func unavailableFlag(row Row, flag *pflag.Flag) error {
	return fmt.Errorf("--%s is not available over --host (the %s tool does not expose it)", flag.Name, row.Tool)
}

func readInvocationStdin(stdin io.Reader) (string, error) {
	if stdin == nil {
		return "", fmt.Errorf("stdin is unavailable")
	}
	raw, err := io.ReadAll(io.LimitReader(stdin, InvocationStdinLimit+1))
	if err != nil {
		return "", fmt.Errorf("read stdin: %w", err)
	}
	if len(raw) > InvocationStdinLimit {
		return "", fmt.Errorf("stdin exceeds the 1 MiB limit")
	}
	return string(raw), nil
}

var formatToken = regexp.MustCompile(`\{([^{}]+)\}|\[|\]`)

func invertFormat(row Row, template, token string, input map[string]any) error {
	pattern := formatPattern(template)
	re, err := regexp.Compile(pattern)
	if err != nil {
		return fmt.Errorf("invalid positional template %q: %w", template, err)
	}
	match := re.FindStringSubmatchIndex(token)
	if match == nil {
		return fmt.Errorf("positional %q does not match %s", token, template)
	}
	for i, name := range formatRefs(template) {
		start, end := match[2*i+2], match[2*i+3]
		if start < 0 {
			continue
		}
		arg, ok := inputArg(row, name)
		if !ok {
			return fmt.Errorf("positional template %q names unknown input %q", template, name)
		}
		if _, err := invertPositional(row, arg, []string{token[start:end]}, input); err != nil {
			return err
		}
		if err := validateArg(arg, input[name]); err != nil {
			return fmt.Errorf("positional %q does not match %s: %w", token, template, err)
		}
	}
	return nil
}

func inputArg(row Row, name string) (Arg, bool) {
	for _, arg := range row.Args {
		if arg.Name == name {
			return arg, true
		}
	}
	return Arg{}, false
}

func formatPattern(template string) string {
	var pattern strings.Builder
	pattern.WriteString(`(?s)\A`)
	end := 0
	for _, token := range formatToken.FindAllStringIndex(template, -1) {
		start := token[0]
		pattern.WriteString(regexp.QuoteMeta(template[end:start]))
		switch template[start] {
		case '[':
			pattern.WriteString("(?:")
		case ']':
			pattern.WriteString(")?")
		case '{':
			pattern.WriteString("(.*?)")
		}
		end = token[1]
	}
	pattern.WriteString(regexp.QuoteMeta(template[end:]))
	pattern.WriteString(`\z`)
	return pattern.String()
}

// InvocationRows gives exact paths priority over action-enum parent rows.
func InvocationRows(table []Row, inv Invocation) ([]Row, Invocation) {
	path := strings.TrimPrefix(inv.Cmd.CommandPath(), inv.Cmd.Root().Name()+" ")
	if inv.Cmd == inv.Cmd.Root() {
		return nil, inv
	}
	var rows []Row
	for _, row := range table {
		if row.Path == path {
			rows = append(rows, row)
		}
	}
	if len(rows) != 0 {
		return rows, inv
	}

	cut := strings.LastIndexByte(path, ' ')
	if cut < 0 {
		return nil, inv
	}
	parent, action := path[:cut], path[cut+1:]
	for _, row := range table {
		if row.Path == parent && rowAcceptsAction(row, action) {
			rows = append(rows, row)
		}
	}
	if len(rows) != 0 {
		inv.Args = append([]string{action}, inv.Args...)
	}
	return rows, inv
}

func rowAcceptsAction(row Row, action string) bool {
	for _, arg := range row.Args {
		if arg.Positional == 1 {
			return slices.Contains(arg.Enum, action)
		}
	}
	return false
}

// CallOnlyTools need representations the ordinary verb dispatcher cannot
// preserve. They remain available through rk mcp call.
var CallOnlyTools = map[string]string{
	"gui_shot": "it returns an image that this client does not save",
	"riff":     "the shared --skill and --cmd parser cannot recover each flag's values",
}

// SelectInvocation returns the first covering row with valid input. On
// failure it returns the row associated with the diagnostic, if any.
func SelectInvocation(rows []Row, inv Invocation) (Row, json.RawMessage, error) {
	var firstRow Row
	var firstError error
	stdin := sync.OnceValues(func() (string, error) { return readInvocationStdin(inv.Stdin) })
	for _, row := range rows {
		if uncoveredFlag(row, inv.Cmd) != nil {
			continue
		}
		raw, err := validatedInvocation(row, inv, stdin)
		if err == nil {
			return row, raw, nil
		}
		if firstError == nil {
			firstRow, firstError = row, err
		}
	}
	if firstError != nil {
		return firstRow, nil, firstError
	}
	row, err := invocationCoverageError(rows, inv.Cmd)
	return row, nil, err
}

func validatedInvocation(row Row, inv Invocation, stdin func() (string, error)) (json.RawMessage, error) {
	input, err := invertArgv(row, inv, stdin)
	if err != nil {
		return nil, err
	}
	raw, err := json.Marshal(input)
	if err != nil {
		return nil, err
	}
	_, err = ValidateArgs(row, raw)
	return raw, err
}

func invocationCoverageError(rows []Row, cmd *cobra.Command) (Row, error) {
	if len(rows) == 0 {
		return Row{}, fmt.Errorf("no MCP tool runs %q", cmd.CommandPath())
	}
	rootFlags := cmd.Root().PersistentFlags()
	var missing *pflag.Flag
	cmd.Flags().VisitAll(func(flag *pflag.Flag) {
		if missing != nil || !flag.Changed || rootFlags.Lookup(flag.Name) == flag {
			return
		}
		if !slices.ContainsFunc(rows, func(row Row) bool { return rowExposesFlag(row, cmd, flag) }) {
			missing = flag
		}
	})
	if missing != nil {
		return rows[0], unavailableFlag(rows[0], missing)
	}
	return rows[0], fmt.Errorf("no MCP tool for %s accepts this combination of flags", rows[0].Path)
}

// MissingInvocationServer detects an optional -L input whose local default
// cannot carry over to another machine.
func MissingInvocationServer(row Row, inv Invocation) bool {
	if row.Tool == "inventory" { // An omitted server discovers all live servers.
		return false
	}
	if row.Tool == "board" && len(inv.Args) > 0 && inv.Args[0] == "show" { // Listing boards needs no tmux server.
		return false
	}
	for _, arg := range row.Args {
		if arg.Flag == "-L" && !arg.Required {
			flag := lookupFlag(inv.Cmd, arg.Flag)
			return flag == nil || !flag.Changed || flag.Value.String() == ""
		}
	}
	return false
}
