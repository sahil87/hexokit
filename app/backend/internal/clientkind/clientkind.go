// Package clientkind reduces User-Agents to the client buckets used by
// telemetry and the terminal connection display.
package clientkind

import (
	"fmt"
	"slices"
	"strings"
)

type Surface string

const (
	SurfaceBrowser Surface = "browser"
	SurfaceShell   Surface = "shell"
	SurfacePWA     Surface = "pwa"
	SurfaceOther   Surface = "other"
)

func ParseSurface(value string) (Surface, error) {
	return parse(value, SurfaceBrowser, SurfaceShell, SurfacePWA, SurfaceOther)
}

type OS string

const (
	OSMacOS    OS = "macos"
	OSWindows  OS = "windows"
	OSLinux    OS = "linux"
	OSIOS      OS = "ios"
	OSAndroid  OS = "android"
	OSChromeOS OS = "chromeos"
	OSOther    OS = "other"
)

func ParseOS(value string) (OS, error) {
	return parse(value, OSMacOS, OSWindows, OSLinux, OSIOS, OSAndroid, OSChromeOS, OSOther)
}

type Browser string

const (
	BrowserChrome   Browser = "chrome"
	BrowserSafari   Browser = "safari"
	BrowserFirefox  Browser = "firefox"
	BrowserEdge     Browser = "edge"
	BrowserElectron Browser = "electron"
	BrowserOther    Browser = "other"
)

func ParseBrowser(value string) (Browser, error) {
	return parse(value, BrowserChrome, BrowserSafari, BrowserFirefox, BrowserEdge, BrowserElectron, BrowserOther)
}

type Form string

const (
	FormDesktop Form = "desktop"
	FormMobile  Form = "mobile"
	FormOther   Form = "other"
)

func ParseForm(value string) (Form, error) {
	return parse(value, FormDesktop, FormMobile, FormOther)
}

func parse[T ~string](value string, values ...T) (T, error) {
	if slices.Contains(values, T(value)) {
		return T(value), nil
	}
	return "", fmt.Errorf("invalid client kind value %q", value)
}

// Kind is the full set of client attributes allowed in a telemetry ping.
type Kind struct {
	Surface Surface `json:"surface"`
	OS      OS      `json:"os"`
	Browser Browser `json:"browser"`
	Form    Form    `json:"form"`
}

func (k Kind) Valid() bool {
	_, surfaceErr := ParseSurface(string(k.Surface))
	_, osErr := ParseOS(string(k.OS))
	_, browserErr := ParseBrowser(string(k.Browser))
	_, formErr := ParseForm(string(k.Form))
	return surfaceErr == nil && osErr == nil && browserErr == nil && formErr == nil
}

// IsUI reports whether the UA identifies a browser or desktop shell.
func IsUI(ua string) bool {
	return strings.Contains(ua, "Mozilla/")
}

type traits struct {
	electron, applePhone, ipad, android, mobile, tablet bool
}

func scan(ua string) traits {
	return traits{
		electron:   strings.Contains(ua, "Electron/"),
		applePhone: strings.Contains(ua, "iPhone") || strings.Contains(ua, "iPod"),
		ipad:       strings.Contains(ua, "iPad"),
		android:    strings.Contains(ua, "Android"),
		mobile:     strings.Contains(ua, "Mobi"),
		tablet:     strings.Contains(ua, "Tablet"),
	}
}

// Installed returns the kind of a browser client that reports running as an
// installed web app. The desktop shell keeps its own surface.
func (k Kind) Installed() Kind {
	if k.Surface == SurfaceBrowser {
		k.Surface = SurfacePWA
	}
	return k
}

// Classify applies the v1 allowlist, with tablets grouped under mobile. A
// User-Agent cannot tell an installed web app from a browser tab: the client
// reports that itself, and the caller applies Installed.
func Classify(ua string) Kind {
	markers := scan(ua)
	kind := Kind{Surface: SurfaceBrowser, OS: classifyOS(ua, markers), Browser: classifyBrowser(ua, markers), Form: FormDesktop}
	if markers.electron {
		kind.Surface = SurfaceShell
	}
	if markers.applePhone || markers.ipad || markers.android || markers.mobile || markers.tablet {
		kind.Form = FormMobile
	}
	return kind
}

func classifyOS(ua string, markers traits) OS {
	switch {
	case markers.applePhone || markers.ipad:
		return OSIOS
	case markers.android:
		return OSAndroid
	case strings.Contains(ua, "CrOS"):
		return OSChromeOS
	case strings.Contains(ua, "Windows"):
		return OSWindows
	case strings.Contains(ua, "Macintosh") || strings.Contains(ua, "Mac OS X"):
		return OSMacOS
	case strings.Contains(ua, "Linux") || strings.Contains(ua, "X11"):
		return OSLinux
	default:
		return OSOther
	}
}

func classifyBrowser(ua string, markers traits) Browser {
	switch {
	case markers.electron:
		return BrowserElectron
	case strings.Contains(ua, "Edg/") || strings.Contains(ua, "EdgA/") || strings.Contains(ua, "EdgiOS/"):
		return BrowserEdge
	case strings.Contains(ua, "Firefox/") || strings.Contains(ua, "FxiOS/"):
		return BrowserFirefox
	case strings.Contains(ua, "Chrome/") || strings.Contains(ua, "CriOS/") || strings.Contains(ua, "Chromium/"):
		return BrowserChrome
	case strings.Contains(ua, "Safari/"):
		return BrowserSafari
	default:
		return BrowserOther
	}
}

// TerminalDevice preserves the display's phone/tablet distinction. iPadOS
// Safari's default Macintosh UA can only be identified as desktop.
func TerminalDevice(ua string) string {
	markers := scan(ua)
	switch {
	case ua == "":
		return "unknown"
	case markers.electron:
		return "desktop-shell"
	case markers.ipad || (markers.android && !strings.Contains(ua, "Mobile")) || markers.tablet:
		return "tablet"
	case markers.applePhone || markers.mobile:
		return "phone"
	default:
		return "desktop"
	}
}
