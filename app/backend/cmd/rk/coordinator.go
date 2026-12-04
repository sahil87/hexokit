package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/google/jsonschema-go/jsonschema"
	"github.com/spf13/cobra"

	"rk/internal/config"
	"rk/internal/coordinator"
	"rk/internal/cron"
	"rk/internal/filelock"
	"rk/internal/inject"
	"rk/internal/riff"
	"rk/internal/tmux"
	"rk/internal/validate"
)

const coordinatorRole = string(validate.RoleCoordinator)

var coordinatorCmd = &cobra.Command{
	Use:   "coordinator [-L server] [--dir /project] [--json]",
	Short: "Open the server's coordinator or return to its existing seat",
	Args:  usageArgs(cobra.NoArgs),
	RunE:  runCoordinator,
}

func init() {
	f := coordinatorCmd.Flags()
	f.StringP("server", "L", "", "Address a named tmux server")
	f.String("dir", "", "Absolute project directory for a new coordinator")
	f.Bool("json", false, "Emit the launch receipt as JSON")
	coordinatorCmd.AddCommand(&cobra.Command{
		Use: "act", Short: "Apply one authenticated host-local coordinator JSON request from stdin",
		Args: usageArgs(cobra.NoArgs), RunE: func(cmd *cobra.Command, _ []string) error {
			ctx, cancel := context.WithTimeout(cmd.Context(), operatorCmdTimeout)
			defer cancel()
			schema, err := coordinatorSchema()
			if err != nil {
				return err
			}
			value, err := coordinator.Execute(ctx, cmd.InOrStdin(), schema)
			if err != nil {
				return err
			}
			newSink(cmd).JSONResult(value)
			return nil
		},
	})
	rootCmd.AddCommand(coordinatorCmd)
}

func runCoordinator(cmd *cobra.Command, _ []string) error {
	server, _ := cmd.Flags().GetString("server")
	dir, _ := cmd.Flags().GetString("dir")
	jsonOutput, _ := cmd.Flags().GetBool("json")
	interactive := !cmd.Flags().Changed("server")
	original := operatorOriginalTMUXFn()
	if interactive {
		if original == "" {
			return errors.New("run inside tmux or address a server with -L")
		}
		server = cliServerLabel(original)
	}
	if !cron.ValidSlug(server) {
		return usageError(errors.New("invalid tmux server name"))
	}
	if cmd.Flags().Changed("dir") {
		if err := validateOperatorDir(dir); err != nil {
			return usageError(err)
		}
	} else {
		var err error
		dir, err = os.Getwd()
		if err != nil {
			return err
		}
	}
	prefix := operatorServerPrefix(server)
	var env []string
	if interactive {
		prefix = nil
		env = tmux.ChildEnv(original)
	}
	run := func(ctx context.Context, args, _ []string) ([]byte, error) {
		return operatorRunOutputFn(ctx, append(prefix, args...), env)
	}
	ctx, cancel := context.WithTimeout(cmd.Context(), operatorSetupTimeout)
	defer cancel()
	receipt, pane, kickoff, err := ensureCoordinator(ctx, server, dir, original, interactive, run)
	if err != nil {
		return err
	}
	if jsonOutput {
		newSink(cmd).JSONResult(receipt)
	} else {
		fmt.Fprintf(cmd.OutOrStdout(), "Coordinator %s on %s (created=%t).\n", receipt.Window, server, receipt.Created)
	}
	if !receipt.Created {
		return nil
	}
	opts := inject.ReadyOpts{Deadline: operatorDeliverDeadline, IsGone: isPaneGoneErr}
	if !interactive {
		opts.Deadline = operatorServerDeliverDeadline
	}
	if err := deliverAgentKickoff(cmd.Context(), operatorDeliverFn, server, pane, kickoff, opts, operatorCmdTimeout); err != nil {
		fmt.Fprintf(cmd.ErrOrStderr(), "Coordinator kickoff undelivered (%s). After verifying the agent, enter:\n%s\n", kickoffReason(err), kickoff)
	}
	return nil
}

func ensureCoordinator(ctx context.Context, server, dir, original string, interactive bool, run operatorRunOutputFunc) (operatorReceipt, string, string, error) {
	r := operatorReceipt{Server: server}
	socket, err := run(ctx, []string{"display-message", "-p", "#{socket_path}"}, nil)
	if err != nil {
		return r, "", "", err
	}
	path := strings.TrimSpace(string(socket))
	if !filepath.IsAbs(path) {
		return r, "", "", errors.New("tmux did not identify its socket")
	}
	if interactive {
		// Kickoff delivery addresses tmux by -L. A custom -S socket may share
		// its basename with an unrelated server (and reuse the same pane IDs).
		actual, actualErr := os.Stat(path)
		named, namedErr := os.Stat(filepath.Join(tmux.SocketDir(), server))
		if actualErr != nil || namedErr != nil || !tmux.IsSocketMode(actual.Mode()) || !os.SameFile(actual, named) {
			return r, "", "", errors.New("coordinator requires a named tmux socket for kickoff; the current socket cannot be addressed by its server label")
		}
	}
	// Both -L and interactive clients resolve this directory through the server.
	// Closing our fd releases the lock even if the launcher dies mid-creation.
	lock, err := os.Open(filepath.Dir(path))
	if err != nil {
		return r, "", "", err
	}
	defer lock.Close()
	if err := filelock.Exclusive(ctx, lock); err != nil {
		return r, "", "", err
	}
	out, err := run(ctx, []string{"list-windows", "-a", "-F", operatorListFormat}, nil)
	if err != nil {
		return r, "", "", err
	}
	r.Window, err = coordinatorWindow(string(out))
	if err != nil {
		return r, "", "", err
	}
	if r.Window != "" {
		if interactive {
			_, err = run(ctx, []string{"switch-client", "-t", r.Window}, nil)
		}
		return r, "", "", err
	}
	root := config.FindGitRoot(dir)
	if root == "" {
		root = dir
	}
	lookup, cancel := context.WithTimeout(ctx, operatorCmdTimeout)
	defer cancel()
	preset := operatorResolvePresetFn(lookup, "", server, "", original)
	agent := resolveOperatorAgent(lookup, root, preset)
	args := []string{"new-window", "-P", "-F", "#{window_id}\t#{pane_id}", "-c", dir, "-n", coordinatorRole}
	if !interactive {
		args = append(args, "-d")
	}
	out, err = run(ctx, append(args, riff.SkillPaneCommand(agent.Launcher, "")), nil)
	if err != nil {
		return r, "", "", err
	}
	win, pane, ok := strings.Cut(strings.TrimSpace(string(out)), "\t")
	if !ok || validate.ValidateWindowID(win, "window") != "" || !tmux.ValidPaneID(pane) {
		return r, "", "", errors.New("unexpected coordinator window receipt; inspect the named window")
	}
	if _, err = run(ctx, []string{"set-option", "-w", "-t", win, tmux.RoleOption, coordinatorRole}, nil); err != nil {
		return r, "", "", fmt.Errorf("coordinator window %s exists but role marking failed: %w", win, err)
	}
	r.Window, r.Created, r.Dir = win, true, dir
	return r, pane, coordinatorKickoff(root, agent), nil
}

func coordinatorWindow(rows string) (string, error) {
	marked := ""
	for _, row := range strings.Split(rows, "\n") {
		if row == "" {
			continue
		}
		f := strings.SplitN(row, "\t", 3)
		if len(f) != 3 || validate.ValidateWindowID(f[0], "window") != "" {
			return "", errors.New("incomplete tmux window inventory")
		}
		if f[1] == coordinatorRole {
			if marked != "" && marked != f[0] {
				return "", errors.New("multiple coordinator seats; reconcile the server")
			}
			marked = f[0]
		} else if f[2] == coordinatorRole {
			return "", errors.New("unmarked window named coordinator; inspect it before launching")
		}
	}
	return marked, nil
}

func coordinatorKickoff(root string, agent riff.ResolvedAgent) string {
	ref := "Run `rk skill coordinator` and follow its coordinator procedure."
	if home, err := os.UserHomeDir(); err == nil {
		claude := agent.Provider == "claude"
		path := coordinatorPointer.path(home, claude)
		if linked, err := linkedSkillPlacement(path); err == nil && !linked {
			if contents, exists, err := readFileIfExists(path); err == nil && exists && contents == coordinatorPointer.content(claude) {
				ref = riff.RenderSkillRef(agent.SkillPrefix, "/coordinator")
			}
		}
	}
	if st, err := os.Stat(filepath.Join(root, "fab", "project", "config.yaml")); err == nil && st.Mode().IsRegular() {
		return "First run " + riff.RenderSkillRef(agent.SkillPrefix, "/fab-discuss") + ". Then follow the coordinator role: " + ref
	}
	return ref
}

func coordinatorSchema() (*jsonschema.Resolved, error) {
	_, rest, ok := bytes.Cut(skillCoordinatorConfigTopic, []byte("```json\n"))
	body, _, end := bytes.Cut(rest, []byte("\n```"))
	if !ok || !end {
		return nil, errors.New("missing installed coordinator schema")
	}
	var schema jsonschema.Schema
	if err := json.Unmarshal(body, &schema); err != nil {
		return nil, err
	}
	return schema.Resolve(nil)
}
