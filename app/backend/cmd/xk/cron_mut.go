package main

import (
	"fmt"
	"time"

	"hexokit/internal/cron"

	"github.com/spf13/cobra"
)

// rk cron rm / mute / pin — the single-entry mutation verbs: thin wrappers
// over cron.Remove / cron.SetMuted / cron.SetMuteLease / cron.SetPinned (atomic
// read-modify-write; a corrupt file refuses to mutate and the error surfaces
// via RunE). The bare verb sets the flag; --off unsets it. An unknown id exits
// non-zero with `no entry <id>` on stderr. Confirmations are one line on
// stdout.

func newCronRmCmd() *cobra.Command {
	var asJSON bool
	cmd := &cobra.Command{
		Use:   "rm <id>",
		Short: "Remove a cron entry by id",
		Long: "Remove the cron entry with the given id from the resolved server's " +
			"intent file. Exits non-zero with `no entry <id>` when the id is unknown.",
		Example: `  xk cron rm a3f9`,
		Args:    usageArgs(cobra.ExactArgs(1)),
		RunE: func(cmd *cobra.Command, args []string) error {
			slug, dir, err := cronMutTarget(cmd)
			if err != nil {
				return err
			}
			ok, err := cron.Remove(dir, slug, args[0])
			if err != nil {
				return err
			}
			if !ok {
				return fmt.Errorf("no entry %s", args[0])
			}
			sink := newSink(cmd)
			if asJSON {
				sink.JSONResult(cronRmReceipt{ID: args[0], Removed: true})
				return nil
			}
			sink.Dataf("removed %s\n", args[0])
			return nil
		},
	}
	cmd.Flags().BoolVar(&asJSON, "json", false, "Emit the machine-readable envelope (exactly one JSON document on stdout)")
	return cmd
}

// cronRmReceipt is the `cron rm` --json success document.
type cronRmReceipt struct {
	ID      string `json:"id"`
	Removed bool   `json:"removed"`
}

// cronMuteReceipt is the `cron mute` --json success document: until is
// present only on the --for lease (the same RFC3339 string the human line
// prints); --off reports muted:false.
type cronMuteReceipt struct {
	ID    string `json:"id"`
	Muted bool   `json:"muted"`
	Until string `json:"until,omitempty"`
}

type cronMuteOpts struct {
	off    bool
	forDur time.Duration
	asJSON bool
}

func newCronMuteCmd() *cobra.Command {
	var opts cronMuteOpts
	cmd := &cobra.Command{
		Use:   "mute <id> [--for <dur>] [--off]",
		Short: "Mute a cron entry (skip its fires) — --for leases the mute, --off unmutes",
		Long: "Mute the cron entry with the given id: a muted entry never fires (the " +
			"evaluator skips it). --off unmutes. --for <dur> mutes until now+<dur> — " +
			"a lease, not a flag: an in-session loop that renews the lease each tick " +
			"holds the entry back while it is alive; when the loop dies the lease " +
			"lapses and the entry resumes on its own. Exits non-zero with " +
			"`no entry <id>` when the id is unknown.",
		Example: `  xk cron mute a3f9
  xk cron mute a3f9 --for 30m
  xk cron mute a3f9 --off`,
		Args: usageArgs(cobra.ExactArgs(1)),
		RunE: func(cmd *cobra.Command, args []string) error {
			if cmd.Flags().Changed("for") {
				return runCronMuteLease(cmd, args[0], opts)
			}
			return runCronMuteFlag(cmd, args[0], opts)
		},
	}
	cmd.Flags().BoolVar(&opts.off, "off", false, "Unmute instead of mute")
	cmd.Flags().DurationVar(&opts.forDur, "for", 0, "Mute until now+<dur> (a self-expiring lease; positive Go duration; mutually exclusive with --off)")
	cmd.Flags().BoolVar(&opts.asJSON, "json", false, "Emit the machine-readable envelope (exactly one JSON document on stdout)")
	return cmd
}

func newCronPinCmd() *cobra.Command {
	var off bool
	cmd := &cobra.Command{
		Use:   "pin <id> [--off]",
		Short: "Pin a cron entry (exempt from orphan expiry) — --off unpins",
		Long: "Pin the cron entry with the given id: a pinned entry is exempt from " +
			"orphan expiry. --off unpins. Exits non-zero with `no entry <id>` when " +
			"the id is unknown.",
		Example: `  xk cron pin a3f9
  xk cron pin a3f9 --off`,
		Args: usageArgs(cobra.ExactArgs(1)),
		RunE: func(cmd *cobra.Command, args []string) error {
			return runCronSetFlag(cmd, args[0], "pinned", !off, cron.SetPinned)
		},
	}
	cmd.Flags().BoolVar(&off, "off", false, "Unpin instead of pin")
	return cmd
}

// runCronMuteFlag implements the bare/--off mute forms; the --json receipt
// replaces the human confirmation line.
func runCronMuteFlag(cmd *cobra.Command, id string, opts cronMuteOpts) error {
	on := !opts.off
	if err := cronSetEntryFlag(cmd, id, on, cron.SetMuted); err != nil {
		return err
	}
	sink := newSink(cmd)
	if opts.asJSON {
		sink.JSONResult(cronMuteReceipt{ID: id, Muted: on})
		return nil
	}
	if on {
		sink.Dataf("muted %s\n", id)
	} else {
		sink.Dataf("unmuted %s\n", id)
	}
	return nil
}

// runCronMuteLease implements `mute --for <dur>`: SetMuteLease(now+dur) via
// the cronNowFn seam, then the `muted <id> until <RFC3339 local>` confirmation.
func runCronMuteLease(cmd *cobra.Command, id string, opts cronMuteOpts) error {
	if opts.off {
		return usageError(fmt.Errorf("--for and --off are mutually exclusive"))
	}
	if opts.forDur <= 0 {
		return usageError(fmt.Errorf("--for must be a positive duration, got %s", opts.forDur))
	}
	slug, dir, err := cronMutTarget(cmd)
	if err != nil {
		return err
	}
	until := cronNowFn().Add(opts.forDur)
	ok, err := cron.SetMuteLease(dir, slug, id, until.Unix())
	if err != nil {
		return err
	}
	if !ok {
		return fmt.Errorf("no entry %s", id)
	}
	sink := newSink(cmd)
	if opts.asJSON {
		sink.JSONResult(cronMuteReceipt{ID: id, Muted: true, Until: until.Format(time.RFC3339)})
		return nil
	}
	sink.Dataf("muted %s until %s\n", id, until.Format(time.RFC3339))
	return nil
}

// cronMutTarget resolves the validated slug and state dir shared by the
// mutation verbs.
func cronMutTarget(cmd *cobra.Command) (slug, dir string, err error) {
	slug, err = cronSlug(cmd)
	if err != nil {
		return "", "", err
	}
	dir, err = cronDir()
	if err != nil {
		return "", "", err
	}
	return slug, dir, nil
}

// cronSetEntryFlag performs the atomic flag set on one entry, erroring
// `no entry <id>` when absent. The caller prints the confirmation.
func cronSetEntryFlag(cmd *cobra.Command, id string, on bool, set func(dir, slug, id string, v bool) (bool, error)) error {
	slug, dir, err := cronMutTarget(cmd)
	if err != nil {
		return err
	}
	ok, err := set(dir, slug, id, on)
	if err != nil {
		return err
	}
	if !ok {
		return fmt.Errorf("no entry %s", id)
	}
	return nil
}

// runCronSetFlag is the shared pin core: set the named bool flag on one
// entry via the cron helper, then print the human confirmation.
func runCronSetFlag(cmd *cobra.Command, id, flagName string, on bool, set func(dir, slug, id string, v bool) (bool, error)) error {
	if err := cronSetEntryFlag(cmd, id, on, set); err != nil {
		return err
	}
	if on {
		newSink(cmd).Dataf("%s %s\n", flagName, id)
	} else {
		newSink(cmd).Dataf("un%s %s\n", flagName, id)
	}
	return nil
}
