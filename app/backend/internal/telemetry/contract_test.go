package telemetry

import (
	"encoding/json"
	"reflect"
	"regexp"
	"slices"
	"testing"

	"rk/internal/clientkind"
)

func TestTelemetryContractV1(t *testing.T) {
	id := newInstallID()
	if id == newInstallID() {
		t.Fatal("two newly generated install IDs match")
	}
	cfg := Config{Version: "v2.14.0", Brew: true}
	clients := make([]clientkind.Kind, 0, 12)
	for _, ua := range []string{
		"Mozilla/5.0 Macintosh Chrome/", "Mozilla/5.0 Macintosh Safari/", "Mozilla/5.0 Macintosh Electron/",
		"Mozilla/5.0 Windows Edg/", "Mozilla/5.0 iPhone FxiOS/", "Mozilla/5.0 iPad CriOS/",
		"Mozilla/5.0 Android Chrome/", "Mozilla/5.0 Tablet Android EdgA/", "Mozilla/5.0 CrOS Chromium/",
		"Mozilla/5.0 X11 Firefox/", "Mozilla/5.0 X11 Electron/", "Mozilla/5.0 unknown",
	} {
		clients = append(clients, clientkind.Classify(ua))
	}
	ping := cfg.payload(id, clients)
	body, err := json.Marshal(ping)
	if err != nil {
		t.Fatal(err)
	}
	if len(body) > 2048 || len(clients) != maxClients || !regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$`).MatchString(ping.InstallID) ||
		!regexp.MustCompile(`^\d{1,4}\.\d{1,4}\.\d{1,4}$`).MatchString(ping.Version) ||
		ping.Schema != 1 || ping.Tool != "hexokit" || ping.Version != "2.14.0" {
		t.Fatalf("v1 body violates size or field constraints: %s", body)
	}
	assertKeys(t, body, []string{"schema", "tool", "install_id", "version", "os", "arch", "channel", "clients"})
	for _, kind := range clients {
		b, err := json.Marshal(kind)
		if err != nil {
			t.Fatal(err)
		}
		assertKeys(t, b, []string{"surface", "os", "browser", "form"})
		assertEnum(t, kind.Surface, "browser", "shell", "pwa", "other")
		assertEnum(t, kind.OS, "macos", "windows", "linux", "ios", "android", "chromeos", "other")
		assertEnum(t, kind.Browser, "chrome", "safari", "firefox", "edge", "electron", "other")
		assertEnum(t, kind.Form, "desktop", "mobile", "other")
	}
	for _, os := range []string{"linux", "darwin", "windows", "freebsd", "plan9"} {
		assertEnum(t, parseDaemonOS(os), "linux", "darwin", "windows", "freebsd", "other")
	}
	for _, arch := range []string{"amd64", "arm64", "386"} {
		assertEnum(t, parseDaemonArch(arch), "amd64", "arm64", "other")
	}
	assertEnum(t, ping.Channel, "brew", "other")
	if ping.Channel != channelBrew || (Config{}).payload(id, clients).Channel != channelOther {
		t.Fatal("channel does not follow the Homebrew install signal")
	}
}

func assertKeys(t *testing.T, data []byte, keys []string) {
	t.Helper()
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(data, &fields); err != nil {
		t.Fatal(err)
	}
	var got []string
	for key := range fields {
		got = append(got, key)
	}
	slices.Sort(got)
	slices.Sort(keys)
	if !reflect.DeepEqual(got, keys) {
		t.Errorf("JSON keys = %v, want %v", got, keys)
	}
}

func assertEnum[T ~string](t *testing.T, value T, allowed ...string) {
	t.Helper()
	if !slices.Contains(allowed, string(value)) {
		t.Errorf("enum %q outside contract values %v", value, allowed)
	}
}
