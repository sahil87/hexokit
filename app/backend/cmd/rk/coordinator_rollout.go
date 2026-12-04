package main

import (
	"bufio"
	"bytes"
	"crypto/sha256"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"syscall"

	"rk/internal/apphome"
	"rk/internal/config"
	"rk/internal/coordinator"

	"gopkg.in/yaml.v3"
)

//go:embed starters/*/coordinator.yaml
var coordinatorStarters embed.FS

type coordinatorStarter string

const (
	singleStarter coordinatorStarter = "single"
	pairedStarter coordinatorStarter = "paired"
)

func parseCoordinatorStarter(value string) (coordinatorStarter, error) {
	switch value {
	case string(singleStarter):
		return singleStarter, nil
	case string(pairedStarter):
		return pairedStarter, nil
	default:
		return "", usageError(errors.New("--coordinator must be single or paired"))
	}
}

type rolloutSeat struct {
	Name, Role string
	Areas      []string
	Machine    string
}

type rollout struct {
	project, configPath, stateHome, records string
	newConfig                               []byte
	missingRecords                          bool
	seats                                   []rolloutSeat
}

func prepareRollout(starter coordinatorStarter, confirmedRecords string) (rollout, error) {
	var plan rollout
	cwd, err := os.Getwd()
	if err != nil {
		return plan, err
	}
	plan.project, err = filepath.EvalSymlinks(cwd)
	if err != nil {
		return plan, err
	}
	if root := config.FindGitRoot(plan.project); root != "" {
		plan.project = root
	}
	plan.stateHome, err = apphome.NewStateDir()
	if err != nil {
		return plan, err
	}
	store := filepath.Join(plan.stateHome, "coordinator")
	plan.records = filepath.Join(store, "records", fmt.Sprintf("%x", sha256.Sum256([]byte(plan.project))))
	plan.configPath = filepath.Join(plan.project, "coordinator.yaml")
	data, err := readRolloutConfig(plan.configPath)
	if os.IsNotExist(err) {
		dir, err := apphome.NewConfigDir()
		if err != nil {
			return plan, err
		}
		fallback := filepath.Join(dir, "coordinator.yaml")
		data, err = readRolloutConfig(fallback)
		switch {
		case err == nil:
			plan.configPath = fallback
		case os.IsNotExist(err):
			data, err = coordinatorStarters.ReadFile("starters/" + string(starter) + "/coordinator.yaml")
			if err != nil {
				return plan, err
			}
			data = append(data, []byte(recordsConfigLine(plan.records)+"\n")...)
			plan.newConfig = data
		default:
			return plan, err
		}
	} else if err != nil {
		return plan, err
	}
	defaultRecords := plan.records
	if err := plan.load(data); err != nil {
		return plan, err
	}
	if confirmedRecords != "" && (!filepath.IsAbs(confirmedRecords) || filepath.Clean(confirmedRecords) != plan.records) {
		return plan, errors.New("--coordinator-records must match the absolute configured records_dir")
	}
	if plan.records != defaultRecords && confirmedRecords == "" {
		return plan, errors.New("custom records_dir requires the owner to supply its absolute path with --coordinator-records")
	}
	return plan, plan.privateFiles(false)
}

// JSON string literals are also valid YAML scalars.
func recordsConfigLine(path string) string {
	if home, err := os.UserHomeDir(); err == nil && strings.HasPrefix(path, home+string(os.PathSeparator)) {
		path = "~/" + strings.TrimPrefix(path, home+string(os.PathSeparator))
	}
	value, _ := json.Marshal(path)
	return "records_dir: " + string(value)
}

func readRolloutConfig(path string) ([]byte, error) {
	f, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return nil, err
	}
	const maxConfig = 1 << 20
	if !st.Mode().IsRegular() || st.Size() > maxConfig {
		return nil, errors.New("expected a regular coordinator config of at most 1 MiB")
	}
	b, err := io.ReadAll(io.LimitReader(f, maxConfig+1))
	if len(b) > maxConfig {
		return nil, errors.New("coordinator config exceeded 1 MiB")
	}
	return b, err
}

func (p *rollout) load(data []byte) error {
	schema, err := coordinatorSchema()
	if err != nil {
		return err
	}
	d := yaml.NewDecoder(bytes.NewReader(data))
	var doc yaml.Node
	if err := d.Decode(&doc); err != nil {
		return errors.New("invalid coordinator YAML; check the syntax of coordinator.yaml")
	}
	var fields map[string]any
	if err := doc.Decode(&fields); err != nil {
		return errors.New("invalid coordinator YAML; expected one mapping with unique keys")
	}
	if err := schema.Validate(fields); err != nil {
		return errors.New("coordinator config does not match the schema; check its fields against rk skill coordinator-config")
	}
	if err := d.Decode(new(any)); !errors.Is(err, io.EOF) {
		return errors.New("expected one coordinator config")
	}
	var cfg struct {
		Records  string `yaml:"records_dir"`
		Workers  []rolloutSeat
		Machines map[string]any
	}
	if err := doc.Decode(&cfg); err != nil {
		return errors.New("invalid coordinator config; check the records, workers and machines fields")
	}
	names := map[string]bool{}
	for _, s := range cfg.Workers {
		if names[s.Name] || strings.TrimSpace(s.Name) == "" {
			return errors.New("duplicate or empty seat name")
		}
		if _, ok := cfg.Machines[s.Machine]; !ok {
			return errors.New("worker references an undeclared machine")
		}
		names[s.Name] = true
	}
	p.seats = cfg.Workers
	p.missingRecords = cfg.Records == ""
	if cfg.Records != "" {
		switch {
		case strings.HasPrefix(cfg.Records, "~/"):
			home, err := os.UserHomeDir()
			if err != nil {
				return err
			}
			p.records = filepath.Join(home, cfg.Records[2:])
		case filepath.IsAbs(cfg.Records):
			p.records = filepath.Clean(cfg.Records)
		default:
			p.records = filepath.Join(p.project, cfg.Records)
		}
	}
	store := filepath.Join(p.stateHome, "coordinator")
	// Inside the state home only dedicated record trees may contain seat data.
	if p.records == p.stateHome || strings.HasPrefix(p.stateHome, p.records+string(os.PathSeparator)) ||
		(strings.HasPrefix(p.records, p.stateHome+string(os.PathSeparator)) && !strings.HasPrefix(p.records, filepath.Join(store, "records")+string(os.PathSeparator))) {
		return errors.New("records_dir overlaps reserved HexoKit storage")
	}
	if p.records == p.project || strings.HasPrefix(p.records, p.project+string(os.PathSeparator)) {
		return errors.New("records_dir must be outside the project")
	}
	return nil
}

func (p rollout) privateFiles(apply bool) error {
	if err := coordinator.BootstrapStore(p.stateHome, apply); err != nil {
		return err
	}
	for _, dir := range []string{p.records, filepath.Join(p.records, "handovers"), filepath.Join(p.records, "seats")} {
		if err := coordinator.BootstrapDirectory(dir, apply); err != nil {
			return err
		}
	}
	for _, name := range []string{"LEDGER", "DECISIONS", "WAITING", "BUGS", "DRIFT", "REVIEWS", "STANDING-OKS"} {
		if err := coordinator.BootstrapFile(filepath.Join(p.records, name+".md"), []byte("# "+name+"\n"), apply); err != nil {
			return err
		}
	}
	for _, seat := range p.seats {
		id := fmt.Sprintf("%x", sha256.Sum256([]byte(seat.Name)))
		card := fmt.Sprintf("# Seat card\n\nSeat name: %q\nPrivate card ID: %s\nRole: %q\nAreas owned: %q\n\n## Standing rules (grant references only)\n\n## Lessons learned\n\n## Known pitfalls\n\n## Session history (oldest first)\n\n| Session | Handover ID | Handover path | Archived transcript path |\n|---|---|---|---|\n", seat.Name, id, seat.Role, seat.Areas)
		if err := coordinator.BootstrapFile(filepath.Join(p.records, "seats", id+".md"), []byte(card), apply); err != nil {
			return err
		}
	}
	return nil
}

func runCoordinatorRollout(sink outputSink, in io.Reader, starter, confirmedRecords string, cons consent) error {
	selection, err := parseCoordinatorStarter(starter)
	if err != nil {
		return err
	}
	plan, err := prepareRollout(selection, confirmedRecords)
	if err != nil {
		return err
	}
	fmt.Fprintf(cons.diffWriter(sink), "Coordinator %s setup\n  config: %s\n  store: %s\n  records: %s (%d seat cards)\n", starter, plan.configPath, filepath.Join(plan.stateHome, "coordinator"), plan.records, len(plan.seats))
	if plan.missingRecords {
		fmt.Fprintf(cons.diffWriter(sink), "Add this line to the existing coordinator config:\n%s\n", recordsConfigLine(plan.records))
	}
	if plan.newConfig != nil {
		fmt.Fprintln(cons.diffWriter(sink), "Edit the starter owner timezone, working hours, machine targets, worker harnesses and model families before dispatch.")
	}
	reader := bufio.NewReader(in)
	ok, err := cons.authorizeWrite(sink.data, reader, "Coordinator preview only.", "Initialize missing coordinator files? [y/N] ")
	if err != nil || (!ok && !cons.dryRun) {
		return err
	}
	if ok {
		if plan.newConfig != nil {
			err := coordinator.CreateInitialFile(plan.configPath, plan.newConfig)
			if os.IsExist(err) {
				return errors.New("coordinator config appeared during setup; rerun to use it")
			}
			if err != nil {
				return err
			}
		}
		if err := plan.privateFiles(true); err != nil {
			return err
		}
	}
	if cons.dryRun {
		// Keep all harness, shell, skill and subprocess output private. Their
		// ordinary preview may render entire files or echo local error details.
		preview := coordinatorSetupPreview{out: sink.data}
		cons.preview = &preview
		if err := runAgentSetup(newSinkWriters(io.Discard, io.Discard), reader, false, cons); err != nil {
			return errors.New("could not preview agent setup; check the installed harness settings and local setup paths")
		}
		fmt.Fprintf(sink.data, "Hook and skill setup checked, %d pending artifact updates. No changes written.\n", preview.updates)
		return nil
	}
	return runAgentSetup(sink, reader, false, cons)
}
