package main

import (
	"bufio"
	"context"
	"fmt"
	"strings"
	"time"

	"hexokit/internal/riff"
)

// gigHookLabel prefixes this artifact family's lines, like the other setup
// families' labels.
const gigHookLabel = "gig context hook"

// gigHookSetupTimeout bounds each gig call rk agent setup makes.
const gigHookSetupTimeout = 10 * time.Second

// Seams for tests.
var (
	gigInstalledFn  = riff.GigInstalled
	gigHookAddFn    = riff.GigHookAdd
	gigHookRemoveFn = riff.GigHookRemove
)

// gigHookCommandLine is the gig command the family runs, as the user would type
// it — the dry-run and consent text.
func gigHookCommandLine(uninstall bool) string {
	if uninstall {
		return "gig hook rm " + riff.GigHookName
	}
	return "gig hook add " + riff.GigHookName + " -- " + strings.Join(riff.GigHookArgv(), " ")
}

// applyGigContextHook registers (or, on uninstall, removes) the hexokit context
// hook with gig, so a `gig` lookup inside any hexokit pane answers with the
// pane's tab, group or workspace preset. `gig hook add` replaces a hook of the
// same name, so a re-run is idempotent. Only this command registers the hook —
// the daemon never writes gig's config. gig not being installed is a note, and a
// gig failure is reported without failing the other artifact families.
func applyGigContextHook(sink outputSink, reader *bufio.Reader, uninstall bool, cons consent) error {
	if !gigInstalledFn() {
		sink.Notef("gig not installed — skipped context hook registration\n")
		return nil
	}
	verb := "register"
	if uninstall {
		verb = "remove"
	}
	line := gigHookCommandLine(uninstall)
	fmt.Fprintf(cons.diffWriter(sink), "%s: will %s the hexokit context hook (%s).\n", gigHookLabel, verb, line)
	ok, err := cons.authorizeWrite(sink.data, reader, gigHookLabel+": dry run — gig not called.", fmt.Sprintf("\nRun `%s`? [y/N] ", line))
	if err != nil {
		return err
	}
	if !ok {
		if !cons.dryRun {
			sink.Notef("%s: skipped (gig not called).\n", gigHookLabel)
		}
		return nil
	}

	ctx, cancel := context.WithTimeout(context.Background(), gigHookSetupTimeout)
	defer cancel()
	run := gigHookAddFn
	if uninstall {
		run = gigHookRemoveFn
	}
	if err := run(ctx); err != nil {
		sink.Notef("%s: could not %s the hook (%v); the other setup steps are unaffected.\n", gigHookLabel, verb, err)
		return nil
	}
	if uninstall {
		sink.Notef("%s: removed.\n", gigHookLabel)
	} else {
		sink.Notef("%s: registered (gig hook %q).\n", gigHookLabel, riff.GigHookName)
	}
	return nil
}
