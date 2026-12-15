package hosts

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

func TestDefaultPath_IgnoresXDGAndHonorsOverride(t *testing.T) {
	t.Run("uses $HOME/.config/hexokit/hosts.yaml and ignores $XDG_CONFIG_HOME", func(t *testing.T) {
		home := t.TempDir()
		t.Setenv("HOME", home)
		t.Setenv("XDG_CONFIG_HOME", t.TempDir())
		t.Setenv(ConfigDirEnv, "   ")

		got, err := DefaultPath()
		if err != nil {
			t.Fatalf("DefaultPath() error = %v", err)
		}
		want := filepath.Join(home, ".config", "hexokit", FileName)
		if got != want {
			t.Errorf("DefaultPath() = %q, want %q", got, want)
		}
	})

	t.Run("honors RK_CONFIG_DIR override", func(t *testing.T) {
		override := t.TempDir()
		t.Setenv(ConfigDirEnv, override)

		got, err := DefaultPath()
		if err != nil {
			t.Fatalf("DefaultPath() error = %v", err)
		}
		want := filepath.Join(override, FileName)
		if got != want {
			t.Errorf("DefaultPath() = %q, want %q", got, want)
		}
	})

	t.Run("errors when $HOME and RK_CONFIG_DIR are unset", func(t *testing.T) {
		t.Setenv("HOME", "")
		t.Setenv(ConfigDirEnv, "")

		if _, err := DefaultPath(); err == nil {
			t.Error("DefaultPath() = nil error when HOME is unset, want error")
		}
	})
}

func TestParseAndClassifyTransport(t *testing.T) {
	for _, tc := range []struct {
		raw  string
		want Transport
	}{
		{"tailnet", TransportTailnet},
		{"https", TransportHTTPS},
		{"http", TransportHTTP},
	} {
		got, err := ParseTransport(tc.raw)
		if err != nil || got != tc.want {
			t.Errorf("ParseTransport(%q) = (%q, %v), want %q", tc.raw, got, err, tc.want)
		}
	}
	if _, err := ParseTransport("ssh"); err == nil {
		t.Error("ParseTransport(ssh) = nil error, want error")
	}
	if _, err := ParseTransport("ftp"); err == nil {
		t.Error("ParseTransport(ftp) = nil error, want error")
	}

	for _, tc := range []struct {
		origin string
		want   Transport
	}{
		{"https://hk-loom2.tail1234.ts.net", TransportTailnet},
		{"https://box.ts.net", TransportTailnet},
		{"https://box.example.com:8443", TransportHTTPS},
		{"http://127.0.0.1:6123", TransportHTTP},
	} {
		if got := ClassifyTransport(tc.origin); got != tc.want {
			t.Errorf("ClassifyTransport(%q) = %q, want %q", tc.origin, got, tc.want)
		}
	}
}

func TestLoad_MissingFileIsEmptyV1(t *testing.T) {
	f, err := Load(filepath.Join(t.TempDir(), "hosts.yaml"))
	if err != nil {
		t.Fatalf("Load(missing) error = %v, want nil", err)
	}
	if f.Version != StoreVersion {
		t.Errorf("Version = %d, want %d", f.Version, StoreVersion)
	}
	if len(f.Hosts) != 0 {
		t.Errorf("Hosts = %v, want empty", f.Hosts)
	}
}

func TestSaveLoad_RoundTripAndAtomicCleanup(t *testing.T) {
	path := filepath.Join(t.TempDir(), "nested", FileName)
	in := File{
		Hosts: []Host{
			{Name: "loom2", URL: "https://hk-loom2.tail1234.ts.net", CanonicalURL: "https://hk-loom2.tail1234.ts.net"},
			{Name: "lan", URL: "http://192.168.1.50:6123"},
		},
	}
	if err := Save(path, in); err != nil {
		t.Fatalf("Save() error = %v", err)
	}
	got, err := Load(path)
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	if got.Version != StoreVersion || len(got.Hosts) != 2 || got.Hosts[0] != in.Hosts[0] || got.Hosts[1] != in.Hosts[1] {
		t.Errorf("round-trip = %+v, want %+v", got, in)
	}
	entries, err := os.ReadDir(filepath.Dir(path))
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || entries[0].Name() != FileName {
		t.Errorf("dir entries = %v, want only %s", entries, FileName)
	}
}

func TestLoad_RejectsMalformedWrongVersionAndHostileEntries(t *testing.T) {
	cases := []struct {
		name string
		yaml string
		want string
	}{
		{"malformed yaml", ":\n\t- broken", "parsing"},
		{"unsupported version", "version: 2\nhosts: []\n", "unsupported version"},
		{"embedded credentials", "version: 1\nhosts:\n  - name: bad\n    url: https://u:p@box.ts.net\n", "invalid url"},
		{"non-canonical url", "version: 1\nhosts:\n  - name: bad\n    url: https://BOX.ts.net/\n", "invalid url"},
		{"invalid canonical_url", "version: 1\nhosts:\n  - name: bad\n    url: https://box.ts.net\n    canonical_url: ftp://box\n", "invalid canonical_url"},
		{"leading hyphen name", "version: 1\nhosts:\n  - name: -bad\n    url: https://box.ts.net\n", "invalid"},
		{"duplicate names", "version: 1\nhosts:\n  - name: dup\n    url: https://a.ts.net\n  - name: dup\n    url: https://b.ts.net\n", "duplicate"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), FileName)
			if err := os.WriteFile(path, []byte(tc.yaml), 0o644); err != nil {
				t.Fatal(err)
			}
			_, err := Load(path)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Errorf("Load error = %v, want substring %q", err, tc.want)
			}
			// Must never rewrite the rejected file.
			raw, readErr := os.ReadFile(path)
			if readErr != nil || string(raw) != tc.yaml {
				t.Errorf("rejected file was modified: %q", string(raw))
			}
		})
	}
}

func TestFile_LookupsAndRemove(t *testing.T) {
	f := File{
		Version: StoreVersion,
		Hosts: []Host{
			{Name: "loom2", URL: "https://hk-loom2.tail1234.ts.net", CanonicalURL: "https://hk-loom2.tail1234.ts.net"},
			{Name: "lan", URL: "http://192.168.1.50:6123", CanonicalURL: "https://hk-lan.tail1234.ts.net"},
		},
	}

	if h := f.FindByName("loom2"); h == nil || h.URL != "https://hk-loom2.tail1234.ts.net" {
		t.Errorf("FindByName(loom2) = %+v", h)
	}
	if h := f.FindByURL("HTTPS://HK-LOOM2.tail1234.ts.net:443/api/health"); h == nil || h.Name != "loom2" {
		t.Errorf("FindByURL(normalized) = %+v, want loom2", h)
	}
	if h := f.FindByURL("https://hk-lan.tail1234.ts.net"); h == nil || h.Name != "lan" {
		t.Errorf("FindByURL(canonical) = %+v, want lan", h)
	}
	if h := f.Find("lan"); h == nil || h.Name != "lan" {
		t.Errorf("Find(name) = %+v", h)
	}
	if h := f.Find("http://192.168.1.50:6123/"); h == nil || h.Name != "lan" {
		t.Errorf("Find(url) = %+v", h)
	}
	if h := f.Find("missing"); h != nil {
		t.Errorf("Find(missing) = %+v, want nil", h)
	}

	out, removed := f.Remove("loom2")
	if !removed || len(out.Hosts) != 1 || out.Hosts[0].Name != "lan" {
		t.Errorf("Remove(loom2) = (%+v, %v)", out.Hosts, removed)
	}
	out, removed = f.Remove("missing")
	if removed || len(out.Hosts) != 2 {
		t.Errorf("Remove(missing) = (%+v, %v)", out.Hosts, removed)
	}
}

func TestUpdate_NoChangeAndConcurrency(t *testing.T) {
	path := filepath.Join(t.TempDir(), "nested", FileName)

	// changed=false does not create hosts.yaml.
	f, err := Update(path, func(f *File) (bool, error) {
		return false, nil
	})
	if err != nil || f.Version != StoreVersion {
		t.Fatalf("Update(no-op) = (%+v, %v)", f, err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Errorf("Update(no-op) created %s unexpectedly", path)
	}

	const workers = 12
	var wg sync.WaitGroup
	errs := make(chan error, workers)
	for i := range workers {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			_, err := Update(path, func(f *File) (bool, error) {
				f.Hosts = append(f.Hosts, Host{
					Name: fmt.Sprintf("host-%02d", idx),
					URL:  fmt.Sprintf("https://hk-%02d.tail1234.ts.net", idx),
				})
				return true, nil
			})
			errs <- err
		}(i)
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatalf("concurrent Update error = %v", err)
		}
	}

	loaded, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(loaded.Hosts) != workers {
		t.Errorf("concurrent updates persisted %d hosts, want %d", len(loaded.Hosts), workers)
	}
}

func TestUpdateURL_InPlaceOrderAndCollisionGuards(t *testing.T) {
	path := filepath.Join(t.TempDir(), FileName)
	initial := File{
		Hosts: []Host{
			{Name: "alpha", URL: "https://alpha.tail1234.ts.net", CanonicalURL: "https://alpha.tail1234.ts.net"},
			{Name: "loom2", URL: "https://loom2.tail1234.ts.net", CanonicalURL: "https://loom2.tail1234.ts.net"},
			{Name: "corp", URL: "https://rk.company.com"},
		},
	}
	if err := Save(path, initial); err != nil {
		t.Fatal(err)
	}

	updated, err := UpdateURL(path, "loom2", "HTTPS://HK-LOOM2.tail1234.ts.net:443/api", "")
	if err != nil {
		t.Fatalf("UpdateURL() error = %v", err)
	}
	if updated.Name != "loom2" || updated.URL != "https://hk-loom2.tail1234.ts.net" || updated.CanonicalURL != "https://hk-loom2.tail1234.ts.net" {
		t.Errorf("updated = %+v", updated)
	}

	loaded, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(loaded.Hosts) != 3 || loaded.Hosts[0].Name != "alpha" || loaded.Hosts[1].Name != "loom2" || loaded.Hosts[2].Name != "corp" {
		t.Errorf("order changed: %+v", loaded.Hosts)
	}
	if loaded.Hosts[1].URL != "https://hk-loom2.tail1234.ts.net" {
		t.Errorf("persisted URL = %q", loaded.Hosts[1].URL)
	}

	// Unknown host returns ErrHostNotFound.
	if _, err := UpdateURL(path, "ghost", "https://ghost.tail1234.ts.net", ""); !errors.Is(err, ErrHostNotFound) {
		t.Errorf("UpdateURL(unknown) err = %v, want ErrHostNotFound", err)
	}

	// Collision with another entry returns ErrURLCollision and does not mutate.
	if _, err := UpdateURL(path, "corp", "https://alpha.tail1234.ts.net", ""); !errors.Is(err, ErrURLCollision) {
		t.Errorf("UpdateURL(collision) err = %v, want ErrURLCollision", err)
	}
	loaded2, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if loaded2.Hosts[2].URL != "https://rk.company.com" {
		t.Errorf("corp URL mutated on collision: %+v", loaded2.Hosts[2])
	}
}

func TestUpdateName_InPlaceOrderAndCollisionGuards(t *testing.T) {
	path := filepath.Join(t.TempDir(), FileName)
	initial := File{
		Hosts: []Host{
			{Name: "alpha", URL: "https://alpha.tail1234.ts.net", CanonicalURL: "https://alpha.tail1234.ts.net"},
			{Name: "old-name", URL: "https://loom2.tail1234.ts.net", CanonicalURL: "https://loom2.tail1234.ts.net"},
			{Name: "corp", URL: "https://rk.company.com"},
		},
	}
	if err := Save(path, initial); err != nil {
		t.Fatal(err)
	}

	updated, err := UpdateName(path, "old-name", "new-name")
	if err != nil {
		t.Fatalf("UpdateName() error = %v", err)
	}
	if updated.Name != "new-name" || updated.URL != "https://loom2.tail1234.ts.net" || updated.CanonicalURL != "https://loom2.tail1234.ts.net" {
		t.Errorf("updated = %+v", updated)
	}

	loaded, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(loaded.Hosts) != 3 || loaded.Hosts[0].Name != "alpha" || loaded.Hosts[1].Name != "new-name" || loaded.Hosts[2].Name != "corp" {
		t.Errorf("order or names unexpected: %+v", loaded.Hosts)
	}

	// Same-name update is a no-op.
	same, err := UpdateName(path, "new-name", "new-name")
	if err != nil || same.Name != "new-name" {
		t.Errorf("UpdateName(same) = (%+v, %v)", same, err)
	}

	// Unknown host returns ErrHostNotFound.
	if _, err := UpdateName(path, "ghost", "other"); !errors.Is(err, ErrHostNotFound) {
		t.Errorf("UpdateName(unknown) err = %v, want ErrHostNotFound", err)
	}

	// Collision with another entry returns ErrNameCollision and does not mutate.
	if _, err := UpdateName(path, "corp", "alpha"); !errors.Is(err, ErrNameCollision) {
		t.Errorf("UpdateName(collision) err = %v, want ErrNameCollision", err)
	}
	loaded2, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if loaded2.Hosts[2].Name != "corp" {
		t.Errorf("corp name mutated on collision: %+v", loaded2.Hosts[2])
	}
}
