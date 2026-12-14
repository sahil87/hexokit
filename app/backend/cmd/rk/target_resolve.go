package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"slices"
	"sort"
	"strings"
	"text/tabwriter"
	"time"

	"rk/internal/hosts"
	"rk/internal/mcp"
	"rk/internal/mcpclient"
	"rk/internal/remote"
	"rk/internal/settings"
	"rk/internal/tabaddr"
	"rk/internal/tmux"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
)

const selfHealthProbeTimeout = 1500 * time.Millisecond

// Package seams so CLI target resolution tests run without a live daemon,
// ~/.config files, or OS hostname lookups.
var (
	targetResolveOriginFn = resolveOrigin
	targetSettingsLoadFn  = settings.Load
	targetOSHostnameFn    = os.Hostname
	targetSelfHealthFn    = func(ctx context.Context, localOrigin string) (hosts.HealthInfo, bool) {
		return selfHealthFn(ctx, localOrigin)
	}
)

type localHostIdentity struct {
	localOrigin  string
	selfOrigins  []string
	canonicalURL string
	displayName  string
	selfNames    []string
}

type targetResolverCache struct {
	loaded bool
	id     localHostIdentity
}

func (c *targetResolverCache) get(ctx context.Context) localHostIdentity {
	if c != nil && c.loaded {
		return c.id
	}
	id := resolveLocalHostIdentity(ctx)
	if c != nil {
		c.loaded = true
		c.id = id
	}
	return id
}

func resolveLocalHostIdentity(ctx context.Context) localHostIdentity {
	if ctx == nil {
		ctx = context.Background()
	}
	localOrigin := targetResolveOriginFn(ctx)
	selfOrigins := selfOriginsForOrigin(localOrigin)
	storedName := strings.TrimSpace(targetSettingsLoadFn().InstanceName)
	osHost, _ := targetOSHostnameFn()
	osShort := shortHostLabel(osHost)

	probeCtx, cancel := context.WithTimeout(ctx, selfHealthProbeTimeout)
	defer cancel()
	health, healthOK := targetSelfHealthFn(probeCtx, localOrigin)

	var canonicalURL string
	if healthOK && health.CanonicalURL != "" {
		if norm, err := hosts.NormalizeOrigin(health.CanonicalURL); err == nil {
			canonicalURL = norm
		}
	}

	healthInst := strings.TrimSpace(health.InstanceName)
	healthShort := shortHostLabel(health.Hostname)

	displayName := storedName
	switch {
	case healthOK && healthInst != "":
		displayName = healthInst
	case displayName != "":
	case healthOK && healthShort != "":
		displayName = healthShort
	default:
		displayName = osShort
	}

	seen := make(map[string]bool)
	var selfNames []string
	addSelfName := func(raw string) {
		lower := strings.ToLower(strings.TrimSpace(raw))
		if lower == "" || seen[lower] {
			return
		}
		seen[lower] = true
		selfNames = append(selfNames, lower)
	}
	if healthOK {
		addSelfName(healthInst)
		addSelfName(healthShort)
		if derived, err := hosts.DeriveName(health); err == nil {
			addSelfName(derived)
		}
	}
	addSelfName(storedName)
	addSelfName(osShort)
	if canonicalURL != "" {
		if u, err := url.Parse(canonicalURL); err == nil {
			addSelfName(shortHostLabel(u.Hostname()))
		}
	}

	return localHostIdentity{
		localOrigin:  localOrigin,
		selfOrigins:  selfOrigins,
		canonicalURL: canonicalURL,
		displayName:  displayName,
		selfNames:    selfNames,
	}
}

func (id localHostIdentity) matchesName(name string) bool {
	return slices.Contains(id.selfNames, strings.ToLower(strings.TrimSpace(name)))
}

func shortHostLabel(host string) string {
	host = strings.TrimSpace(host)
	if dot := strings.IndexByte(host, '.'); dot >= 0 {
		return host[:dot]
	}
	return host
}

type resolvedCLITarget struct {
	Raw          string
	Ref          tabaddr.Ref
	IsSelf       bool
	IsExactTmux  bool
	HostKind     mcpHostKind
	HostLabel    string
	Origin       string
	CanonicalURL string
	Endpoint     string
	Server       string
}

func (r resolvedCLITarget) localMuxTarget() string {
	if r.IsExactTmux {
		return r.Raw
	}
	if r.Ref.PaneID != "" {
		return r.Ref.PaneID
	}
	return r.Ref.WindowID
}

func (r resolvedCLITarget) localTabAddr() (tabaddr.Addr, error) {
	if r.IsExactTmux {
		return tabaddr.Addr{WindowID: r.Raw}, nil
	}
	if r.Ref.PaneID != "" && r.Ref.WindowID == "" {
		return tabaddr.Addr{}, usageError(fmt.Errorf("tab target %q requires a window ID (@N)", r.Raw))
	}
	return tabaddr.Addr{
		WindowID: r.Ref.WindowID,
		Surface:  r.Ref.Surface,
		Index:    r.Ref.Index,
	}, nil
}

func (r resolvedCLITarget) localTabTargetString() (string, error) {
	addr, err := r.localTabAddr()
	if err != nil {
		return "", err
	}
	return addr.String(), nil
}

func resolveCLITarget(ctx context.Context, rawTarget, explicitServer string, serverFlagChanged bool) (resolvedCLITarget, error) {
	var cache targetResolverCache
	return resolveCLITargetWithCache(ctx, rawTarget, explicitServer, serverFlagChanged, &cache)
}

func resolveMuxTarget(ctx context.Context, rawTarget, explicitServer string, serverFlagChanged bool, cache *targetResolverCache) (resolvedCLITarget, error) {
	if !strings.HasPrefix(rawTarget, "=") && !tabaddr.LooksLikeRef(rawTarget) {
		if strings.Contains(rawTarget, "://") {
			if _, err := tabaddr.ParseRef(rawTarget); err != nil {
				return resolvedCLITarget{}, usageError(err)
			}
		}
		if _, err := tmux.ParsePaneTarget(rawTarget); err != nil {
			return resolvedCLITarget{}, usageError(err)
		}
	}
	res, err := resolveCLITargetWithCache(ctx, rawTarget, explicitServer, serverFlagChanged, cache)
	if err != nil {
		return resolvedCLITarget{}, err
	}
	if res.Ref.Surface != "" || (res.IsSelf && res.localMuxTarget() == "") {
		return resolvedCLITarget{}, usageError(fmt.Errorf("invalid target %q: want a pane ID (%%N), a window ID (@N), or an exact session:window (=session:window)", rawTarget))
	}
	return res, nil
}

func resolveCLITargetWithCache(
	ctx context.Context,
	rawTarget, explicitServer string,
	serverFlagChanged bool,
	cache *targetResolverCache,
) (resolvedCLITarget, error) {
	if strings.HasPrefix(rawTarget, "=") {
		return resolvedCLITarget{
			Raw:         rawTarget,
			Ref:         tabaddr.Ref{Kind: tabaddr.RefBare, WindowID: rawTarget},
			IsSelf:      true,
			IsExactTmux: true,
			Server:      explicitServer,
		}, nil
	}

	ref, err := tabaddr.ParseRef(rawTarget)
	if err != nil {
		return resolvedCLITarget{}, usageError(err)
	}
	if ref.Server != "" && serverFlagChanged && explicitServer != ref.Server {
		return resolvedCLITarget{}, usageError(fmt.Errorf("target workspace %q conflicts with -L/--server %q", ref.Server, explicitServer))
	}

	server := explicitServer
	if ref.Server != "" {
		server = ref.Server
	}

	out := resolvedCLITarget{
		Raw:    rawTarget,
		Ref:    ref,
		Server: server,
	}

	//exhaustive:enforce
	switch ref.Kind {
	case tabaddr.RefBare, tabaddr.RefWorkspaceShort:
		out.IsSelf = true
		return out, nil
	case tabaddr.RefURL:
		self := cache.get(ctx)
		if hosts.IsSelf(ref.Origin, "", self.canonicalURL, self.selfOrigins) {
			out.IsSelf = true
			out.HostLabel = self.displayName
			out.Origin = ref.Origin
			out.CanonicalURL = self.canonicalURL
			return out, nil
		}
		if startedAsMCPToolChild {
			return resolvedCLITarget{}, usageError(errors.New("cross-host tab targets are not available inside an MCP tool call"))
		}
		out.HostKind = mcpHostURL
		out.Origin = ref.Origin
		out.Endpoint = ref.Origin + mcp.HTTPRoutePath
		if strings.HasPrefix(ref.Origin, "https://") {
			out.CanonicalURL = ref.Origin
		}
		out.HostLabel = lookupHostLabelForURL(ref.Origin, ref.Host)
		return out, nil
	case tabaddr.RefHostShort:
		return resolveHostShortTarget(ctx, out, cache)
	}
	return out, nil
}

func lookupHostLabelForURL(origin, hostname string) string {
	if hPath, err := hostsPathFn(); err == nil {
		if hStore, err := hosts.Load(hPath); err == nil {
			if h := hStore.FindByURL(origin); h != nil {
				return h.Name
			}
		}
	}
	return shortHostLabel(hostname)
}

func resolveHostShortTarget(ctx context.Context, out resolvedCLITarget, cache *targetResolverCache) (resolvedCLITarget, error) {
	self := cache.get(ctx)
	hostToken := out.Ref.Host

	hPath, err := hostsPathFn()
	if err != nil {
		return resolvedCLITarget{}, err
	}
	hStore, err := hosts.Load(hPath)
	if err != nil {
		return resolvedCLITarget{}, err
	}
	if h := hStore.FindByName(hostToken); h != nil {
		if hosts.IsSelf(h.URL, h.CanonicalURL, self.canonicalURL, self.selfOrigins) {
			out.IsSelf = true
			out.HostLabel = h.Name
			out.Origin = h.URL
			out.CanonicalURL = h.CanonicalURL
			return out, nil
		}
		if startedAsMCPToolChild {
			return resolvedCLITarget{}, usageError(errors.New("cross-host tab targets are not available inside an MCP tool call"))
		}
		out.HostKind = mcpHostDirect
		out.HostLabel = h.Name
		out.Origin = h.URL
		out.CanonicalURL = h.CanonicalURL
		out.Endpoint = h.URL + mcp.HTTPRoutePath
		return out, nil
	}

	rPath, err := remotesPathFn()
	if err != nil {
		return resolvedCLITarget{}, err
	}
	rStore, err := remote.Load(rPath)
	if err != nil {
		return resolvedCLITarget{}, err
	}
	if r := rStore.Find(hostToken); r != nil {
		if startedAsMCPToolChild {
			return resolvedCLITarget{}, usageError(errors.New("cross-host tab targets are not available inside an MCP tool call"))
		}
		orig := r.Origin()
		out.HostKind = mcpHostRemote
		out.HostLabel = r.Name
		out.Origin = orig
		out.CanonicalURL = orig
		out.Endpoint = orig + mcp.HTTPRoutePath
		return out, nil
	}

	if self.matchesName(hostToken) {
		out.IsSelf = true
		out.HostLabel = hostToken
		out.Origin = self.localOrigin
		out.CanonicalURL = self.canonicalURL
		return out, nil
	}

	return resolvedCLITarget{}, unknownHostAliasErr(hostToken, hStore, rStore)
}

func unknownHostAliasErr(raw string, hStore hosts.File, rStore remote.File) error {
	seen := make(map[string]bool, len(hStore.Hosts)+len(rStore.Remotes))
	names := make([]string, 0, len(hStore.Hosts)+len(rStore.Remotes))
	for _, h := range hStore.Hosts {
		if !seen[h.Name] {
			seen[h.Name] = true
			names = append(names, h.Name)
		}
	}
	for _, r := range rStore.Remotes {
		if !seen[r.Name] {
			seen[r.Name] = true
			names = append(names, r.Name)
		}
	}
	slices.Sort(names)
	registered := "no hosts or remotes are registered"
	if len(names) > 0 {
		registered = "registered hosts: " + strings.Join(names, ", ")
	}
	return usageError(fmt.Errorf("unknown host %q — %s (run 'rk hosts list' to inspect)", raw, registered))
}

func targetArgSpec(cmd *cobra.Command, args []string) (idx int, tabOnly bool, ok bool) {
	path := strings.TrimPrefix(cmd.CommandPath(), rootCmd.Name()+" ")
	switch path {
	case "mux send", "mux await", "mux capture", "mux kill", "mux process":
		if len(args) >= 1 {
			return 0, false, true
		}
	case "tab show", "tab web ls":
		if len(args) == 1 {
			return 0, true, true
		}
	case "tab layout":
		if len(args) == 2 || (len(args) == 1 && tabaddr.LooksLikeRef(args[0])) {
			return 0, true, true
		}
	case "tab web add", "tab code set":
		if len(args) == 2 {
			return 0, true, true
		}
	case "tab web rm", "tab web select", "tab web mv":
		if len(args) >= 1 {
			return 0, true, true
		}
	case "board pin", "board unpin", "board reorder":
		if len(args) >= 2 {
			return 1, true, true
		}
	}
	return 0, false, false
}

// prepareHostDispatchTarget runs before mcp.SelectInvocation when --host is
// active: it validates target refs, rejects -L/--host conflicts, and rewrites
// the target positional and server flag to local form for MCP inversion.
func prepareHostDispatchTarget(cmd *cobra.Command, args []string, host mcpHost, rawHost string) ([]string, func(), error) {
	noop := func() {}
	idx, tabOnly, ok := targetArgSpec(cmd, args)
	if !ok {
		return args, noop, nil
	}

	rawTarget := args[idx]
	if strings.HasPrefix(rawTarget, "=") {
		return args, noop, nil
	}

	ref, err := tabaddr.ParseRef(rawTarget)
	if err != nil {
		return nil, noop, usageError(err)
	}
	if tabOnly && ref.PaneID != "" && ref.WindowID == "" {
		return nil, noop, usageError(fmt.Errorf("tab target %q requires a window ID (@N)", rawTarget))
	}

	srvFlag := cmd.Flags().Lookup("server")
	if ref.Server != "" && srvFlag != nil && srvFlag.Changed && srvFlag.Value.String() != ref.Server {
		return nil, noop, usageError(fmt.Errorf("target workspace %q conflicts with -L/--server %q", ref.Server, srvFlag.Value.String()))
	}

	if ref.Kind == tabaddr.RefURL || ref.Kind == tabaddr.RefHostShort {
		if err := checkHostDispatchConflict(cmd.Context(), host, rawHost, ref); err != nil {
			return nil, noop, err
		}
	}
	isMuxAwait := strings.TrimPrefix(cmd.CommandPath(), rootCmd.Name()+" ") == "mux await"
	if isMuxAwait && len(args) > 1 {
		for _, extra := range args[1:] {
			if strings.HasPrefix(extra, "=") {
				continue
			}
			extraRef, err := tabaddr.ParseRef(extra)
			if err != nil {
				return nil, noop, usageError(err)
			}
			if extraRef.Server != "" && srvFlag != nil && srvFlag.Changed && srvFlag.Value.String() != extraRef.Server {
				return nil, noop, usageError(fmt.Errorf("target workspace %q conflicts with -L/--server %q", extraRef.Server, srvFlag.Value.String()))
			}
			if extraRef.Kind == tabaddr.RefURL || extraRef.Kind == tabaddr.RefHostShort {
				if err := checkHostDispatchConflict(cmd.Context(), host, rawHost, extraRef); err != nil {
					return nil, noop, err
				}
			}
		}
	}

	rewritten := slices.Clone(args)
	if tabOnly {
		rewritten[idx] = tabaddr.Addr{
			WindowID: ref.WindowID,
			Surface:  ref.Surface,
			Index:    ref.Index,
		}.String()
	} else if ref.PaneID != "" {
		rewritten[idx] = ref.PaneID
	} else {
		rewritten[idx] = ref.WindowID
	}

	restore := noop
	if ref.Server != "" && srvFlag != nil && !srvFlag.Changed {
		restore = setTempFlag(srvFlag, ref.Server, true)
	}
	return rewritten, restore, nil
}

func checkHostDispatchConflict(ctx context.Context, host mcpHost, rawHost string, ref tabaddr.Ref) error {
	hostOrigin := strings.TrimSuffix(host.endpoint, mcp.HTTPRoutePath)
	normHostOrigin, _ := hosts.NormalizeOrigin(hostOrigin)
	normHostCanonical, _ := hosts.NormalizeOrigin(host.canonicalURL)

	matchesOrigin := func(orig string) bool {
		norm, err := hosts.NormalizeOrigin(orig)
		if err != nil {
			return false
		}
		return norm == normHostOrigin || (normHostCanonical != "" && norm == normHostCanonical)
	}

	//exhaustive:enforce
	switch ref.Kind {
	case tabaddr.RefURL:
		if !matchesOrigin(ref.Origin) {
			return usageError(fmt.Errorf("target host %q conflicts with --host %q", ref.Origin, rawHost))
		}
		return nil
	case tabaddr.RefHostShort:
		if strings.EqualFold(ref.Host, rawHost) ||
			(host.hostName != "" && strings.EqualFold(ref.Host, host.hostName)) ||
			(host.remoteName != "" && strings.EqualFold(ref.Host, host.remoteName)) {
			return nil
		}
		res, err := resolveCLITarget(ctx, ref.Host+"/"+ref.Server+"/@0", "", false)
		if err != nil {
			return err
		}
		if res.IsSelf {
			self := resolveLocalHostIdentity(ctx)
			if hosts.IsSelf(normHostOrigin, normHostCanonical, self.canonicalURL, self.selfOrigins) {
				return nil
			}
			return usageError(fmt.Errorf("target host %q conflicts with --host %q", ref.Host, rawHost))
		}
		if matchesOrigin(res.Origin) || (res.CanonicalURL != "" && matchesOrigin(res.CanonicalURL)) {
			return nil
		}
		return usageError(fmt.Errorf("target host %q conflicts with --host %q", ref.Host, rawHost))
	case tabaddr.RefBare, tabaddr.RefWorkspaceShort:
		return nil
	}
	return nil
}

func setTempFlag(flag *pflag.Flag, value string, changed bool) func() {
	if flag == nil {
		return func() {}
	}
	prevVal := flag.Value.String()
	prevChanged := flag.Changed
	_ = flag.Value.Set(value)
	flag.Changed = changed
	return func() {
		_ = flag.Value.Set(prevVal)
		flag.Changed = prevChanged
	}
}

func dispatchRemoteTarget(cmd *cobra.Command, args []string, targetIdx int, tabOnly bool, res resolvedCLITarget) error {
	sink := newSink(cmd)
	userJSON, _ := cmd.Flags().GetBool("json")

	localTarget := res.localMuxTarget()
	if tabOnly {
		var err error
		localTarget, err = res.localTabTargetString()
		if err != nil {
			if userJSON {
				sink.JSONError(envelopeError{Code: envelopeCodeForErr(err), Message: err.Error()})
			}
			return err
		}
	}

	host := mcpHost{
		endpoint:     res.Endpoint,
		canonicalURL: res.CanonicalURL,
		kind:         res.HostKind,
	}
	if res.HostKind == mcpHostRemote {
		host.remoteName = res.HostLabel
	} else if res.HostKind == mcpHostDirect {
		host.hostName = res.HostLabel
	}

	rewritten := slices.Clone(args)
	rewritten[targetIdx] = localTarget

	rows, inv := mcp.InvocationRows(mcp.Table, mcp.Invocation{Cmd: cmd, Args: rewritten, Stdin: cmd.InOrStdin()})
	if len(rows) == 0 {
		return writeMCPError(sink, userJSON, noRemoteTargetTool(cmd))
	}
	if len(rows) == 1 {
		if reason := mcp.CallOnlyTools[rows[0].Tool]; reason != "" {
			return writeMCPError(sink, userJSON, envelopeError{
				Code:    envelopeCodeUsage,
				Message: fmt.Sprintf("%s is not available on another machine (%s)", rows[0].Path, reason),
			})
		}
	}

	var restores []func()
	defer func() {
		for i := len(restores) - 1; i >= 0; i-- {
			restores[i]()
		}
	}()

	if res.Server != "" {
		if srvFlag := cmd.Flags().Lookup("server"); srvFlag != nil {
			restores = append(restores, setTempFlag(srvFlag, res.Server, true))
		}
	}

	wasRaw := false
	isMuxCapture := strings.TrimPrefix(cmd.CommandPath(), rootCmd.Name()+" ") == "mux capture"
	if isMuxCapture && !userJSON {
		if rawFlag := cmd.Flags().Lookup("raw"); rawFlag != nil && rawFlag.Changed {
			wasRaw = true
			restores = append(restores, setTempFlag(rawFlag, "false", false))
		}
	}

	if !userJSON {
		if jsonFlag := cmd.Flags().Lookup("json"); jsonFlag != nil && !jsonFlag.Changed {
			restores = append(restores, setTempFlag(jsonFlag, "true", true))
		}
	}

	row, input, err := mcp.SelectInvocation(rows, inv)
	if err != nil {
		return writeMCPError(sink, userJSON, remoteTargetInvocationError(row, res.HostLabel, err))
	}

	client := mcpclient.Client{Endpoint: res.Endpoint, Version: displayVersion()}
	reply, err := client.CallTool(cmdContext(cmd), row.Tool, input)
	if err != nil {
		return writeMCPError(sink, userJSON, mcpClientError(host, res.HostLabel, err))
	}

	ok, value, doc := reply.Envelope()
	if !ok {
		if row.Result == mcp.ResultText && strings.HasPrefix(reply.Text, "exit 2: ") {
			doc.Code = envelopeCodeUsage
		}
		return writeMCPError(sink, userJSON, envelopeError(*doc))
	}
	if userJSON {
		return sink.Envelope(value, nil)
	}
	return renderRemoteHumanResult(sink, cmd, row.Tool, inv.Args, wasRaw, value)
}

func noRemoteTargetTool(cmd *cobra.Command) envelopeError {
	path := strings.TrimPrefix(cmd.CommandPath(), rootCmd.Name()+" ")
	return envelopeError{
		Code:    envelopeCodeUsage,
		Message: fmt.Sprintf("%q cannot run on another machine (no MCP tool runs it)", path),
	}
}

func remoteTargetInvocationError(row mcp.Row, hostLabel string, err error) envelopeError {
	doc := hostInvocationError(row, err)
	doc.Message = strings.TrimPrefix(doc.Message, "--host: ")
	if hostLabel == "" {
		doc.Hint = ""
	}
	return doc
}

func renderRemoteHumanResult(sink outputSink, cmd *cobra.Command, tool string, invArgs []string, wasRaw bool, payload json.RawMessage) error {
	switch tool {
	case "send", "answer":
		var rec sendReceipt
		if err := json.Unmarshal(payload, &rec); err != nil {
			return fmt.Errorf("decode remote %s response: %w", tool, err)
		}
		sink.Dataf("%s %s\n", rec.Report, rec.Target)
	case "await":
		var rec awaitReceipt
		if err := json.Unmarshal(payload, &rec); err != nil {
			return fmt.Errorf("decode remote await response: %w", err)
		}
		readyMode, _ := cmd.Flags().GetBool("ready")
		if readyMode {
			switch {
			case rec.Report == "running":
				sink.Dataf("running\n")
			case rec.Detail != "":
				sink.Dataf("%s %s (%s)\n", rec.Report, rec.Target, rec.Detail)
			default:
				sink.Dataf("%s %s\n", rec.Report, rec.Target)
			}
		} else {
			sink.Dataf("%s\n", rec.Report)
		}
	case "capture":
		var rec muxCaptureJSON
		if err := json.Unmarshal(payload, &rec); err != nil {
			return fmt.Errorf("decode remote capture response: %w", err)
		}
		if wasRaw {
			sink.Dataf("%s", rec.Content)
			return nil
		}
		sink.Dataf("--- pane %s ---\n", rec.Pane)
		var parts []string
		if rec.CWD != "" {
			parts = append(parts, "cwd: "+rec.CWD)
		}
		if rec.AgentState != nil && *rec.AgentState != "" {
			state := *rec.AgentState
			if rec.AgentStateDuration != nil && *rec.AgentStateDuration != "" {
				state += " (" + *rec.AgentStateDuration + ")"
			}
			parts = append(parts, "agent: "+state)
		}
		if len(parts) > 0 {
			sink.Dataf("%s\n", strings.Join(parts, " | "))
		}
		sink.Dataf("---\n")
		sink.Dataf("%s", rec.Content)
	case "kill":
		var rec muxKillReceipt
		if err := json.Unmarshal(payload, &rec); err != nil {
			return fmt.Errorf("decode remote kill response: %w", err)
		}
		sink.Dataf("%s %s\n", rec.Report, rec.Target)
	case "process":
		var rec muxProcessJSON
		if err := json.Unmarshal(payload, &rec); err != nil {
			return fmt.Errorf("decode remote process response: %w", err)
		}
		printProcessTree(sink.data, rec.Pane, rec.PanePID, rec.Processes, rec.HasAgent)
	case "tab_show":
		var opts map[string]string
		if err := json.Unmarshal(payload, &opts); err != nil {
			return fmt.Errorf("decode remote tab show response: %w", err)
		}
		if len(opts) == 0 {
			return nil
		}
		keys := make([]string, 0, len(opts))
		for k := range opts {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		var buf strings.Builder
		tw := tabwriter.NewWriter(&buf, 0, 0, 2, ' ', 0)
		for _, k := range keys {
			fmt.Fprintf(tw, "%s\t%s\n", k, opts[k])
		}
		if err := tw.Flush(); err != nil {
			return err
		}
		sink.Dataf("%s", buf.String())
	case "tab_layout":
		var rec tabLayoutReceipt
		if err := json.Unmarshal(payload, &rec); err != nil {
			return fmt.Errorf("decode remote tab layout response: %w", err)
		}
		sink.Dataf("%s\n", rec.Layout)
	case "tab_web":
		var rec tabWebReceipt
		if err := json.Unmarshal(payload, &rec); err != nil {
			return fmt.Errorf("decode remote tab web response: %w", err)
		}
		action := ""
		if len(invArgs) > 0 {
			action = invArgs[0]
		}
		switch action {
		case "add":
			if rec.URL != "" {
				sink.Notef("url: %s\n", rec.URL)
			}
			sink.Dataf("%s/web/%d\n", rec.Window, rec.Index)
		case "mv":
			sink.Dataf("%s/web/%d\n", rec.Window, rec.Index)
		case "rm", "select":
			// No stdout datum on rm/select, matching local behavior.
		}
	case "tab_web_ls":
		var doc struct {
			WindowID string              `json:"windowId"`
			Active   int                 `json:"active"`
			Tabs     []tabWebLsJSONEntry `json:"tabs"`
		}
		if err := json.Unmarshal(payload, &doc); err != nil {
			return fmt.Errorf("decode remote tab web ls response: %w", err)
		}
		if len(doc.Tabs) == 0 {
			return nil
		}
		var buf strings.Builder
		tw := tabwriter.NewWriter(&buf, 0, 0, 2, ' ', 0)
		for _, entry := range doc.Tabs {
			marker := ""
			if entry.Index == doc.Active {
				marker = "*"
			}
			fmt.Fprintf(tw, "%d\t%s\t%s\n", entry.Index, marker, entry.URL)
		}
		if err := tw.Flush(); err != nil {
			return err
		}
		sink.Dataf("%s", buf.String())
	case "tab_code":
		var rec tabCodeSetReceipt
		if err := json.Unmarshal(payload, &rec); err != nil {
			return fmt.Errorf("decode remote tab code response: %w", err)
		}
		sink.Dataf("%s\n", rec.CodeRoot)
	case "board":
		action := ""
		if len(invArgs) > 0 {
			action = invArgs[0]
		}
		switch action {
		case "pin":
			var rec boardReceipt
			if err := json.Unmarshal(payload, &rec); err != nil {
				return fmt.Errorf("decode remote board pin response: %w", err)
			}
			sink.Dataf("pinned %s to %s\n", rec.Window, rec.Board)
		case "unpin":
			var rec boardReceipt
			if err := json.Unmarshal(payload, &rec); err != nil {
				return fmt.Errorf("decode remote board unpin response: %w", err)
			}
			sink.Dataf("unpinned %s from %s\n", rec.Window, rec.Board)
		case "reorder":
			var rec struct {
				Board    string `json:"board"`
				Window   string `json:"window"`
				OrderKey string `json:"orderKey"`
			}
			if err := json.Unmarshal(payload, &rec); err != nil {
				return fmt.Errorf("decode remote board reorder response: %w", err)
			}
			sink.Dataf("reordered %s on %s → %s\n", rec.Window, rec.Board, rec.OrderKey)
		}
	}
	return nil
}
