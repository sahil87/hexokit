package gigsettings

import (
	"context"
)

// PresetBinding is one tmux option naming an agent preset: a workspace's
// (@rk_srv_agent_preset) when Session and WindowID are empty, a group's
// (@rk_ses_agent_preset) when only Session is set, a tab's
// (@rk_win_agent_preset) when WindowID is set.
type PresetBinding struct {
	Server   string
	Session  string
	WindowID string
	Preset   string
}

// Label names the binding in step reports.
func (b PresetBinding) Label() string {
	switch {
	case b.WindowID != "":
		return "tab " + b.WindowID + " (" + b.Server + ")"
	case b.Session != "":
		return "group " + b.Session + " (" + b.Server + ")"
	}
	return "workspace " + b.Server
}

// PresetBindings is the tmux side of rename and delete: it lists every
// workspace, group and tab option naming a preset on the servers the daemon
// covers, and sets or clears one. The package stays tmux-agnostic behind it.
type PresetBindings interface {
	List(ctx context.Context) ([]PresetBinding, error)
	Set(ctx context.Context, b PresetBinding, name string) error
	Clear(ctx context.Context, b PresetBinding) error
}

// listBindings returns the options naming name, read before gig runs so a tmux
// failure leaves everything untouched.
func listBindings(ctx context.Context, bindings PresetBindings, name string) ([]PresetBinding, error) {
	if bindings == nil {
		return nil, nil
	}
	all, err := bindings.List(ctx)
	if err != nil {
		return nil, &BindingsError{Err: err}
	}
	var out []PresetBinding
	for _, b := range all {
		if b.Preset == name {
			out = append(out, b)
		}
	}
	return out, nil
}

// Rename renames a user preset: it lists the options naming it, has gig move
// it (gig repoints its own machine default), then repoints every listed option
// to the new name. A gig refusal stops before any option is touched; a tmux
// failure mid-repoint reports what landed.
func (c *Client) Rename(ctx context.Context, from, to string, bindings PresetBindings) (*WriteResult, error) {
	if err := checkPresetName(from, "Preset name"); err != nil {
		return nil, err
	}
	if err := checkPresetName(to, "Preset name"); err != nil {
		return nil, err
	}
	args := []string{cmdPreset, verbMv, from, to, flagJSON}
	r, err := c.moveBound(ctx, bindings, from, "rename preset "+from+" to "+to, args,
		func(b PresetBinding) (string, error) {
			return "repoint " + b.Label(), bindings.Set(ctx, b, to)
		})
	if err != nil {
		return nil, err
	}
	return c.refreshWrittenPreset(ctx, r, args)
}

// Delete removes a user preset: it lists the options naming it, has gig remove
// it (gig clears its own machine default), then clears every listed option.
func (c *Client) Delete(ctx context.Context, name string, bindings PresetBindings) (*WriteResult, error) {
	if err := checkPresetName(name, "Preset name"); err != nil {
		return nil, err
	}
	r, err := c.moveBound(ctx, bindings, name, "delete preset "+name,
		[]string{cmdPreset, verbRm, name, flagJSON},
		func(b PresetBinding) (string, error) {
			return "clear " + b.Label(), bindings.Clear(ctx, b)
		})
	if err != nil {
		return nil, err
	}
	return c.refreshPresets(ctx, nil, r.warnings)
}

// moveBound is the shared order of rename and delete: list, gig, then apply
// to each bound option, stopping at the first failure.
func (c *Client) moveBound(ctx context.Context, bindings PresetBindings, name, gigStep string, gigArgs []string, apply func(PresetBinding) (string, error)) (reply, error) {
	writeMu.Lock()
	defer writeMu.Unlock()
	bound, err := listBindings(ctx, bindings, name)
	if err != nil {
		return reply{}, err
	}
	r, err := c.run(ctx, c.Timeout, nil, gigArgs...)
	if err != nil {
		return reply{}, err
	}
	landed := []string{gigStep}
	for _, b := range bound {
		step, err := apply(b)
		if err != nil {
			return reply{}, &PartialWriteError{Landed: landed, Failed: step, Stderr: err.Error()}
		}
		landed = append(landed, step)
	}
	return r, nil
}
