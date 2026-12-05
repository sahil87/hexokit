// Package telemetry records an installation's coarse client kinds and sends
// usage pings when an eligible daemon has passed the notice gate.
package telemetry

import (
	"crypto/rand"
	"fmt"
	"regexp"
	"runtime"

	"rk/internal/clientkind"
)

const (
	schemaVersion = 1
	maxClients    = 12
	maxDailyPings = 12
)

var (
	installIDPattern = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$`)
	versionPattern   = regexp.MustCompile(`^\d{1,4}\.\d{1,4}\.\d{1,4}$`)
)

type daemonOS string

const (
	osLinux   daemonOS = "linux"
	osDarwin  daemonOS = "darwin"
	osWindows daemonOS = "windows"
	osFreeBSD daemonOS = "freebsd"
	osOther   daemonOS = "other"
)

func parseDaemonOS(value string) daemonOS {
	switch value {
	case string(osLinux):
		return osLinux
	case string(osDarwin):
		return osDarwin
	case string(osWindows):
		return osWindows
	case string(osFreeBSD):
		return osFreeBSD
	default:
		return osOther
	}
}

type daemonArch string

const (
	archAMD64 daemonArch = "amd64"
	archARM64 daemonArch = "arm64"
	archOther daemonArch = "other"
)

func parseDaemonArch(value string) daemonArch {
	switch value {
	case string(archAMD64):
		return archAMD64
	case string(archARM64):
		return archARM64
	default:
		return archOther
	}
}

type channel string

const (
	channelBrew  channel = "brew"
	channelOther channel = "other"
)

func parseChannel(value string) channel {
	if value == string(channelBrew) {
		return channelBrew
	}
	return channelOther
}

type payload struct {
	Schema    int               `json:"schema"`
	Tool      string            `json:"tool"`
	InstallID string            `json:"install_id"`
	Version   string            `json:"version"`
	OS        daemonOS          `json:"os"`
	Arch      daemonArch        `json:"arch"`
	Channel   channel           `json:"channel"`
	Clients   []clientkind.Kind `json:"clients"`
}

func (cfg Config) payload(installID string, clients []clientkind.Kind) payload {
	source := channelOther
	if cfg.Brew {
		source = parseChannel("brew")
	}
	return payload{
		Schema: schemaVersion, Tool: "hexokit", InstallID: installID, Version: cfg.releaseVersion(),
		OS: parseDaemonOS(runtime.GOOS), Arch: parseDaemonArch(runtime.GOARCH), Channel: source, Clients: clients,
	}
}

func newInstallID() string {
	var id [16]byte
	_, _ = rand.Read(id[:]) // crypto/rand.Read always fills the buffer on Go 1.25.
	id[6] = (id[6] & 0x0f) | 0x40
	id[8] = (id[8] & 0x3f) | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", id[:4], id[4:6], id[6:8], id[8:10], id[10:])
}
