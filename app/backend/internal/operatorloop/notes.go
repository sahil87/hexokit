package operatorloop

import (
	"context"
	"log/slog"
	"os"

	"hexokit/internal/operator"
)

// noteBy is the `by` of every note this package writes: a scheduled run.
const noteBy = "run"

// NoteFailure appends a `--by run` note `run failed: <detail>` to each listed
// item of the operator state file at statePath. An item removed since the
// check is skipped, and a failure on one item never stops the rest — the notes
// are best-effort breadcrumbs for a failure the check had already consumed.
func NoteFailure(statePath string, ids []string, detail string) {
	text := operator.FailureNotePrefix + detail
	for _, id := range ids {
		if err := operator.AddNote(statePath, id, noteBy, text); err != nil {
			slog.Debug("operator loop: failure note skipped", "item", id, "err", err)
		}
	}
}

// judgmentRecords is the judgment set as run-record entries.
func judgmentRecords(set []operator.ChangedItem) []ChangeRecord {
	out := make([]ChangeRecord, 0, len(set))
	for _, item := range set {
		out = append(out, ChangeRecord{ID: item.ID, Reasons: item.Reasons})
	}
	return out
}

// noteCleanRun records what a clean run (exit 0, outcome line) answered: for
// every item the run's brief was rendered for, the instructions it showed and
// the item's quiet streak. Best-effort — a ledger hiccup is logged and never
// changes the run's recorded outcome.
func noteCleanRun(ctx context.Context, opts ExecOptions, rec Record, logPath string) {
	if len(rec.Judgment) == 0 {
		return
	}
	statePath, err := statePathFn(ctx, opts.Server)
	if err != nil {
		slog.Warn("operator loop: no state path for run-end update", "server", opts.Server, "err", err)
		return
	}
	var signals runLogSignals
	if data, err := os.ReadFile(logPath); err == nil {
		signals = scanRunLog(string(data))
	}
	results := make([]operator.RunItemResult, 0, len(rec.Judgment))
	for _, change := range rec.Judgment {
		results = append(results, operator.RunItemResult{
			ID:     change.ID,
			Kinds:  distinctKinds(change.Reasons),
			Active: signals.touched(change.ID),
		})
	}
	if err := operator.RecordRunEnd(statePath, rec.StartedAt, results); err != nil {
		slog.Warn("operator loop: run-end update skipped", "server", opts.Server, "err", err)
	}
}

// distinctKinds is the reasons' kinds, first-seen order, each once.
func distinctKinds(reasons []string) []string {
	var kinds []string
	seen := map[string]bool{}
	for _, reason := range reasons {
		if kind := reasonKind(reason); !seen[kind] {
			seen[kind] = true
			kinds = append(kinds, kind)
		}
	}
	return kinds
}
