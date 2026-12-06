package clientkind

import "testing"

func TestClassify(t *testing.T) {
	cases := []struct {
		name string
		ua   string
		want Kind
		ui   bool
	}{
		{"Mac Chrome", "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36", Kind{SurfaceBrowser, OSMacOS, BrowserChrome, FormDesktop}, true},
		{"Windows Edge", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36 Edg/131.0.0.0", Kind{SurfaceBrowser, OSWindows, BrowserEdge, FormDesktop}, true},
		{"Linux Firefox", "Mozilla/5.0 (X11; Linux x86_64; rv:133.0) Gecko/20100101 Firefox/133.0", Kind{SurfaceBrowser, OSLinux, BrowserFirefox, FormDesktop}, true},
		{"Mac Safari and iPad default UA", "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/18.1 Safari/605.1.15", Kind{SurfaceBrowser, OSMacOS, BrowserSafari, FormDesktop}, true},
		{"iPhone Safari", "Mozilla/5.0 (iPhone; CPU iPhone OS 18_1 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/18.1 Mobile/15E148 Safari/604.1", Kind{SurfaceBrowser, OSIOS, BrowserSafari, FormMobile}, true},
		{"iPad mobile UA", "Mozilla/5.0 (iPad; CPU OS 18_1 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/18.1 Mobile/15E148 Safari/604.1", Kind{SurfaceBrowser, OSIOS, BrowserSafari, FormMobile}, true},
		{"iOS Edge", "Mozilla/5.0 (iPhone; CPU iPhone OS 18_1 like Mac OS X) AppleWebKit/605.1.15 CriOS/131.0.0.0 Mobile/15E148 Safari/604.1 EdgiOS/131.0", Kind{SurfaceBrowser, OSIOS, BrowserEdge, FormMobile}, true},
		{"iOS Firefox", "Mozilla/5.0 (iPhone; CPU iPhone OS 18_1 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) FxiOS/132.0 Mobile/15E148 Safari/605.1.15", Kind{SurfaceBrowser, OSIOS, BrowserFirefox, FormMobile}, true},
		{"Android Chrome", "Mozilla/5.0 (Linux; Android 14; Pixel 8) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Mobile Safari/537.36", Kind{SurfaceBrowser, OSAndroid, BrowserChrome, FormMobile}, true},
		{"Android Edge tablet", "Mozilla/5.0 (Linux; Android 14; SM-X710) AppleWebKit/537.36 Chrome/131.0.0.0 Safari/537.36 EdgA/131.0.0.0", Kind{SurfaceBrowser, OSAndroid, BrowserEdge, FormMobile}, true},
		{"ChromeOS", "Mozilla/5.0 (X11; CrOS x86_64 16093.68.0) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36", Kind{SurfaceBrowser, OSChromeOS, BrowserChrome, FormDesktop}, true},
		{"Electron", "Mozilla/5.0 (X11; Linux x86_64) AppleWebKit/537.36 (KHTML, like Gecko) hexokit/2.14.0 Chrome/131.0.0.0 Electron/33.2.0 Safari/537.36", Kind{SurfaceShell, OSLinux, BrowserElectron, FormDesktop}, true},
		{"curl", "curl/8.11.0", Kind{SurfaceBrowser, OSOther, BrowserOther, FormDesktop}, false},
		{"empty", "", Kind{SurfaceBrowser, OSOther, BrowserOther, FormDesktop}, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := Classify(c.ua); got != c.want || !got.Valid() {
				t.Errorf("Classify() = %+v, want %+v", got, c.want)
			}
			if got := IsUI(c.ua); got != c.ui {
				t.Errorf("IsUI() = %t, want %t", got, c.ui)
			}
		})
	}
}

func TestInstalled(t *testing.T) {
	browser := Kind{SurfaceBrowser, OSAndroid, BrowserChrome, FormMobile}
	if got, want := browser.Installed(), (Kind{SurfacePWA, OSAndroid, BrowserChrome, FormMobile}); got != want || !got.Valid() {
		t.Errorf("Installed() = %+v, want %+v", got, want)
	}
	shell := Kind{SurfaceShell, OSLinux, BrowserElectron, FormDesktop}
	if got := shell.Installed(); got != shell {
		t.Errorf("the desktop shell became %+v", got)
	}
}
