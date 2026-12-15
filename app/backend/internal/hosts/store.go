package hosts

import (
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"gopkg.in/yaml.v3"

	"hexokit/internal/apphome"
	"hexokit/internal/fsatomic"
)

const (
	// StoreVersion is the hosts.yaml schema version this package reads/writes.
	StoreVersion = 1
	// FileName is the host-list store file name under the config root.
	FileName = "hosts.yaml"
	// ConfigDirEnv is the test-isolation env var that relocates the config
	// root verbatim (mirrors internal/settings.ConfigDirEnv).
	ConfigDirEnv = "RK_CONFIG_DIR"

	lockWait = 5 * time.Second
	lockPoll = 25 * time.Millisecond
)

var (
	// ErrHostNotFound indicates a named host entry does not exist in hosts.yaml.
	ErrHostNotFound = errors.New("host not found")
	// ErrURLCollision indicates another host entry already owns the target URL.
	ErrURLCollision = errors.New("host URL already registered")
	// ErrNameCollision indicates another host entry already owns the target name.
	ErrNameCollision = errors.New("host name already registered")
)

// Transport is the closed set of host transport classifications.
type Transport string

const (
	TransportTailnet Transport = "tailnet"
	TransportHTTPS   Transport = "https"
	TransportHTTP    Transport = "http"
)

var validTransports = map[Transport]bool{
	TransportTailnet: true,
	TransportHTTPS:   true,
	TransportHTTP:    true,
}

// ParseTransport parses a raw string into the closed Transport set.
func ParseTransport(s string) (Transport, error) {
	t := Transport(s)
	if !validTransports[t] {
		return "", fmt.Errorf("invalid transport %q", s)
	}
	return t, nil
}

// String returns the wire string value of Transport.
func (t Transport) String() string {
	return string(t)
}

// ClassifyTransport derives the Transport for a normalized HTTP(S) origin.
func ClassifyTransport(origin string) Transport {
	u, err := url.Parse(strings.TrimSpace(origin))
	if err != nil {
		return TransportHTTP
	}
	host := strings.ToLower(u.Hostname())
	if strings.HasSuffix(host, ".ts.net") {
		return TransportTailnet
	}
	if strings.EqualFold(u.Scheme, "https") {
		return TransportHTTPS
	}
	return TransportHTTP
}

// Host is one registered direct/tailnet peer host in hosts.yaml.
type Host struct {
	Name         string `yaml:"name" json:"name"`
	URL          string `yaml:"url" json:"url"`
	CanonicalURL string `yaml:"canonical_url,omitempty" json:"canonicalUrl,omitempty"`
}

// File is the hosts.yaml document (schema version 1).
type File struct {
	Version int    `yaml:"version"`
	Hosts   []Host `yaml:"hosts"`
}

func emptyFile() File {
	return File{Version: StoreVersion}
}

// DefaultPath resolves the canonical store path (~/.config/hexokit/hosts.yaml)
// via apphome.ConfigDir(), honoring RK_CONFIG_DIR when set to a non-whitespace
// value. It never honors $XDG_CONFIG_HOME or os.UserConfigDir().
func DefaultPath() (string, error) {
	if override := strings.TrimSpace(os.Getenv(ConfigDirEnv)); override != "" {
		return filepath.Join(override, FileName), nil
	}
	dir, err := apphome.ConfigDir()
	if err != nil {
		return "", fmt.Errorf("resolving config directory: %w", err)
	}
	return filepath.Join(dir, FileName), nil
}

// Load reads hosts.yaml from path. A missing file yields an empty version-1
// File; malformed YAML, unsupported versions, or invalid/duplicate entries
// fail without modifying the file.
func Load(path string) (File, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return emptyFile(), nil
	}
	if err != nil {
		return File{}, fmt.Errorf("reading %s: %w", path, err)
	}
	var f File
	if err := yaml.Unmarshal(data, &f); err != nil {
		return File{}, fmt.Errorf("parsing %s: %w", path, err)
	}
	if f.Version != StoreVersion {
		return File{}, fmt.Errorf("%s: unsupported version %d (this hexokit understands version %d)", path, f.Version, StoreVersion)
	}
	if err := validateEntries(path, f); err != nil {
		return File{}, err
	}
	return f, nil
}

// validateEntries enforces Constitution I on both write and read paths so
// hand-edited hosts.yaml files cannot inject invalid names, non-canonical
// origins, credentials, or duplicate names.
func validateEntries(path string, f File) error {
	seen := make(map[string]bool, len(f.Hosts))
	for _, h := range f.Hosts {
		if msg := ValidateName(h.Name); msg != "" {
			return fmt.Errorf("%s: host name %q is invalid (%s) — fix or remove the entry by hand", path, h.Name, msg)
		}
		if seen[h.Name] {
			return fmt.Errorf("%s: duplicate host name %q — fix or remove the duplicate entry by hand", path, h.Name)
		}
		seen[h.Name] = true
		if msg := ValidateOrigin(h.URL); msg != "" {
			return fmt.Errorf("%s: host %q has invalid url %q (%s) — fix or remove the entry by hand", path, h.Name, h.URL, msg)
		}
		if h.CanonicalURL != "" {
			if msg := ValidateOrigin(h.CanonicalURL); msg != "" {
				return fmt.Errorf("%s: host %q has invalid canonical_url %q (%s) — fix or remove the entry by hand", path, h.Name, h.CanonicalURL, msg)
			}
		}
	}
	return nil
}

// Save validates all entries, stamps Version=1, ensures the parent directory,
// and writes the file atomically via fsatomic.WriteFile.
func Save(path string, f File) error {
	f.Version = StoreVersion
	if err := validateEntries(path, f); err != nil {
		return err
	}
	data, err := yaml.Marshal(f)
	if err != nil {
		return fmt.Errorf("serializing hosts: %w", err)
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("creating %s: %w", dir, err)
	}
	if err := fsatomic.WriteFile(path, data, 0o644); err != nil {
		return fmt.Errorf("writing %s: %w", path, err)
	}
	return nil
}

// Update serializes a read-modify-save cycle under a sidecar flock so
// concurrent CLI and daemon writers see each other's latest state.
func Update(path string, fn func(*File) (bool, error)) (File, error) {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return File{}, fmt.Errorf("creating %s: %w", dir, err)
	}
	unlock, err := fsatomic.AcquireLock(path+".lock", lockWait, lockPoll)
	if err != nil {
		return File{}, err
	}
	defer unlock()

	f, err := Load(path)
	if err != nil {
		return File{}, err
	}
	changed, err := fn(&f)
	if err != nil {
		return File{}, err
	}
	if !changed {
		return f, nil
	}
	if err := Save(path, f); err != nil {
		return File{}, err
	}
	return f, nil
}

// FindByName returns the entry with the exact given name, or nil.
func (f File) FindByName(name string) *Host {
	for i := range f.Hosts {
		if f.Hosts[i].Name == name {
			return &f.Hosts[i]
		}
	}
	return nil
}

// FindByURL returns the entry whose URL or CanonicalURL matches origin after
// normalization, or nil.
func (f File) FindByURL(origin string) *Host {
	norm, err := NormalizeOrigin(origin)
	if err != nil {
		return nil
	}
	for i := range f.Hosts {
		if hNorm, err := NormalizeOrigin(f.Hosts[i].URL); err == nil && hNorm == norm {
			return &f.Hosts[i]
		}
		if f.Hosts[i].CanonicalURL != "" {
			if cNorm, err := NormalizeOrigin(f.Hosts[i].CanonicalURL); err == nil && cNorm == norm {
				return &f.Hosts[i]
			}
		}
	}
	return nil
}

// Find resolves a name-or-URL reference: exact name match wins, then URL match.
func (f File) Find(nameOrURL string) *Host {
	if h := f.FindByName(nameOrURL); h != nil {
		return h
	}
	return f.FindByURL(nameOrURL)
}

// Remove drops the named entry, returning the updated file and whether an
// entry was removed.
func (f File) Remove(name string) (File, bool) {
	out := File{Version: f.Version}
	removed := false
	for _, h := range f.Hosts {
		if h.Name == name {
			removed = true
			continue
		}
		out.Hosts = append(out.Hosts, h)
	}
	return out, removed
}

// UpdateURL atomically updates the named host's URL (and CanonicalURL,
// defaulting to newOrigin when canonicalOrigin is empty) in place under the
// sidecar flock, preserving entry name and order. Returns ErrHostNotFound if
// name is absent, or ErrURLCollision if another entry owns newOrigin.
func UpdateURL(path, name, newOrigin, canonicalOrigin string) (Host, error) {
	if msg := ValidateName(name); msg != "" {
		return Host{}, errors.New(msg)
	}
	normNew, err := NormalizeOrigin(newOrigin)
	if err != nil {
		return Host{}, err
	}
	normCanon := normNew
	if strings.TrimSpace(canonicalOrigin) != "" {
		normCanon, err = NormalizeOrigin(canonicalOrigin)
		if err != nil {
			return Host{}, err
		}
	}

	var updated Host
	_, err = Update(path, func(f *File) (bool, error) {
		idx := -1
		for i := range f.Hosts {
			if f.Hosts[i].Name == name {
				idx = i
				break
			}
		}
		if idx < 0 {
			return false, fmt.Errorf("%w: %s", ErrHostNotFound, name)
		}
		for i, other := range f.Hosts {
			if i == idx {
				continue
			}
			if other.URL == normNew || (other.CanonicalURL != "" && other.CanonicalURL == normNew) {
				return false, fmt.Errorf("%w: %s is already registered as %q", ErrURLCollision, normNew, other.Name)
			}
		}
		if f.Hosts[idx].URL == normNew && f.Hosts[idx].CanonicalURL == normCanon {
			updated = f.Hosts[idx]
			return false, nil
		}
		f.Hosts[idx].URL = normNew
		f.Hosts[idx].CanonicalURL = normCanon
		updated = f.Hosts[idx]
		return true, nil
	})
	if err != nil {
		return Host{}, err
	}
	return updated, nil
}

// UpdateName atomically renames the host entry from currentName to newName in
// place under the sidecar flock, preserving URL, CanonicalURL, and entry order.
// Returns ErrHostNotFound if currentName is absent, or ErrNameCollision if
// another entry already owns newName.
func UpdateName(path, currentName, newName string) (Host, error) {
	if msg := ValidateName(currentName); msg != "" {
		return Host{}, errors.New(msg)
	}
	if msg := ValidateName(newName); msg != "" {
		return Host{}, errors.New(msg)
	}

	var updated Host
	_, err := Update(path, func(f *File) (bool, error) {
		idx := -1
		for i := range f.Hosts {
			if f.Hosts[i].Name == currentName {
				idx = i
				break
			}
		}
		if idx < 0 {
			return false, fmt.Errorf("%w: %s", ErrHostNotFound, currentName)
		}
		if f.Hosts[idx].Name == newName {
			updated = f.Hosts[idx]
			return false, nil
		}
		for i, other := range f.Hosts {
			if i == idx {
				continue
			}
			if other.Name == newName {
				return false, fmt.Errorf("%w: %s", ErrNameCollision, newName)
			}
		}
		f.Hosts[idx].Name = newName
		updated = f.Hosts[idx]
		return true, nil
	})
	if err != nil {
		return Host{}, err
	}
	return updated, nil
}
