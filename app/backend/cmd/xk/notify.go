package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"time"

	"hexokit/internal/operator"
	"hexokit/internal/operatorloop"

	"github.com/spf13/cobra"
)

// notifyTimeout bounds the POST so a hung server never blocks the caller. A
// notify failure must never stall the operator loop.
const notifyTimeout = 8 * time.Second

// notifyReceipt is the --json success document: delivered is the POST's 2xx
// verdict — the fail-silent contract is unchanged (exit 0 either way), so the
// receipt is where the truth goes.
type notifyReceipt struct {
	Delivered bool `json:"delivered"`
	// Suppressed marks a send the in-run dedupe held back.
	Suppressed bool `json:"suppressed,omitempty"`
}

// notifyNowFn and notifyDedupePathFn are the dedupe's clock and ledger-path
// seams; tests replace them.
var (
	notifyNowFn        = time.Now
	notifyDedupePathFn = func(ctx context.Context, server string) (string, error) {
		ledger, err := operator.StatePathForServer(ctx, server)
		if err != nil {
			return "", err
		}
		return operatorloop.NotifyDedupePath(ledger), nil
	}
)

func newNotifyCmd() *cobra.Command {
	var title string
	var asJSON bool
	cmd := &cobra.Command{
		Use:   "notify <message>",
		Short: "Send a Web Push notification to subscribed devices",
		Long: "Send a Web Push notification via the local HexoKit server to every " +
			"subscribed browser/device. Fail-silent: if the server is unreachable or " +
			"returns an error, the command exits 0 and prints nothing, so it never " +
			"stalls a calling process. --json prints the receipt " +
			"{\"delivered\":bool} — delivered:false is not an error.\n\n" +
			"Inside an operator run (RK_OPERATOR_RUN and RK_OPERATOR_SERVER set by the " +
			"run wrapper) a send with --title is deduped per server, title and message " +
			"(digits and durations ignored): a repeat is delivered only after 30 minutes, " +
			"then 1 hour, 2 hours, then every 4 hours since the last delivered send, and a " +
			"key unseen for 24 hours starts over. A suppressed send posts nothing, prints " +
			"nothing (--json: {\"delivered\":false,\"suppressed\":true}), exits 0 and is " +
			"noted in the run log. Outside a run nothing is deduped.",
		Args: cobra.ExactArgs(1),
		// SilenceErrors/SilenceUsage: the fail-silent contract means we never want
		// cobra to print an error or usage on a failed send. RunE always returns nil.
		SilenceErrors: true,
		SilenceUsage:  true,
		RunE: func(cmd *cobra.Command, args []string) error {
			gate := openNotifyDedupe(cmd.Context(), title, args[0])
			if suppressed, n := gate.suppressed(); suppressed {
				if path, ok := operatorloop.RunLogPath(); ok {
					operatorloop.AppendRunLogLine(path, fmt.Sprintf("%s%s (%d×)", operatorloop.NotifySuppressedPrefix, title, n))
				}
				if asJSON {
					newSink(cmd).JSONResult(notifyReceipt{Suppressed: true})
				}
				return nil
			}
			delivered := sendNotify(cmd.Context(), title, args[0])
			if delivered {
				gate.record()
			}
			if asJSON {
				newSink(cmd).JSONResult(notifyReceipt{Delivered: delivered})
			}
			return nil
		},
	}
	cmd.Flags().StringVar(&title, "title", "", "Optional notification title")
	cmd.Flags().BoolVar(&asJSON, "json", false, "Emit the machine-readable envelope (exactly one JSON document on stdout)")
	return cmd
}

// notifyGate is the in-run dedupe for one send; the zero value dedupes nothing.
type notifyGate struct {
	dedupe *operatorloop.NotifyDedupe
	key    string
	now    time.Time
}

// openNotifyDedupe arms the dedupe when the send is inside an operator run
// (both run env vars set) and carries a title. Anything that goes wrong
// resolving or reading the state leaves it disarmed: a notify is never blocked
// by its bookkeeping.
func openNotifyDedupe(ctx context.Context, title, message string) notifyGate {
	run, server := os.Getenv(operatorloop.RunEnv), os.Getenv(operatorloop.ServerEnv)
	if run == "" || server == "" || title == "" {
		return notifyGate{}
	}
	if ctx == nil {
		ctx = context.Background()
	}
	path, err := notifyDedupePathFn(ctx, server)
	if err != nil || path == "" {
		return notifyGate{}
	}
	return notifyGate{
		dedupe: operatorloop.LoadNotifyDedupe(path),
		key:    operatorloop.NotifyKey(server, title, message),
		now:    notifyNowFn(),
	}
}

// suppressed reports that the send is a repeat the ladder holds back, and how
// many sends of its key were delivered so far.
func (g notifyGate) suppressed() (bool, int) {
	if g.dedupe == nil {
		return false, 0
	}
	allowed, n := g.dedupe.Allow(g.key, g.now)
	return !allowed, n
}

// record notes a delivered send; a failed write only costs a later repeat.
func (g notifyGate) record() {
	if g.dedupe != nil {
		_ = g.dedupe.Record(g.key, g.now)
	}
}

// sendNotify POSTs {title, body} to the local server's /api/notify, targeting
// the origin resolveOrigin() derives for the caller (explicit RK_HOST/RK_PORT
// env → the covering tmux server's @rk_srv_origin → the portpolicy default).
// It is fail-silent by design: any error (unreachable server, non-2xx,
// timeout) is swallowed and produces no output. The return is the one fact
// the failure path hides: true iff the POST returned 2xx.
func sendNotify(parent context.Context, title, body string) bool {
	return sendNotifyWithURL(parent, title, body, "")
}

// sendNotifyWithURL POSTs {title, body, url?} to the local server's /api/notify,
// targeting the origin resolveOrigin() derives for the caller. Fail-silent by
// design: any error is swallowed and returns false.
func sendNotifyWithURL(parent context.Context, title, body, deepLinkURL string) bool {
	if parent == nil {
		parent = context.Background()
	}
	ctx, cancel := context.WithTimeout(parent, notifyTimeout)
	defer cancel()

	endpoint := resolveOrigin(ctx) + "/api/notify"

	fields := map[string]string{"title": title, "body": body}
	if deepLinkURL != "" {
		fields["url"] = deepLinkURL
	}
	payload, err := json.Marshal(fields)
	if err != nil {
		return false
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(payload))
	if err != nil {
		return false
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return false // server unreachable / timeout — fail silent
	}
	defer resp.Body.Close()
	// Non-2xx is also swallowed: nothing is surfaced, exit 0.
	return resp.StatusCode >= 200 && resp.StatusCode < 300
}
