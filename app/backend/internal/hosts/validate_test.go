package hosts

import (
	"strings"
	"testing"
)

func TestNormalizeOrigin(t *testing.T) {
	cases := []struct {
		raw  string
		want string
	}{
		{"https://hk-loom2.tail1234.ts.net", "https://hk-loom2.tail1234.ts.net"},
		{"HTTPS://HK-Loom2.tail1234.ts.net:443/api/health?x=1#frag", "https://hk-loom2.tail1234.ts.net"},
		{"  http://127.0.0.1:80/mcp  ", "http://127.0.0.1"},
		{"http://127.0.0.1:6123/some/path", "http://127.0.0.1:6123"},
		{"https://box.local:8443/", "https://box.local:8443"},
		{"http://[::1]:80/api", "http://[::1]"},
		{"https://[::1]:6123/api", "https://[::1]:6123"},
		{"https://[2001:DB8::1]:443", "https://[2001:db8::1]"},
	}
	for _, tc := range cases {
		t.Run(tc.raw, func(t *testing.T) {
			got, err := NormalizeOrigin(tc.raw)
			if err != nil {
				t.Fatalf("NormalizeOrigin(%q) error = %v, want %q", tc.raw, err, tc.want)
			}
			if got != tc.want {
				t.Errorf("NormalizeOrigin(%q) = %q, want %q", tc.raw, got, tc.want)
			}
		})
	}
}

func TestNormalizeOrigin_RejectsInvalid(t *testing.T) {
	bad := []string{
		"",
		"   ",
		"ssh://box",
		"ftp://box.local",
		"box.local:6123",
		"http:///mcp",
		"https://:6123",
		"https://user:pass@box.ts.net",
		"https://user@box.ts.net",
		"https://box.ts.net/foo bar",
		"https://box\t.ts.net",
		"https://box\n.ts.net",
		"https://box.ts.net:0",
		"https://box.ts.net:70000",
		"https://box.ts.net:abc",
	}
	for _, raw := range bad {
		t.Run(raw, func(t *testing.T) {
			if got, err := NormalizeOrigin(raw); err == nil {
				t.Errorf("NormalizeOrigin(%q) = %q, want error", raw, got)
			}
		})
	}
}

func TestNormalizePeerOrigin(t *testing.T) {
	valid := []struct {
		raw  string
		want string
	}{
		{"hk-mac-mini.bat-ordinal.ts.net", "https://hk-mac-mini.bat-ordinal.ts.net"},
		{"  HK-Box.Tail1234.TS.NET  ", "https://hk-box.tail1234.ts.net"},
		{"hk-box.tail1234.ts.net:443", "https://hk-box.tail1234.ts.net"},
		{"hk-box.tail1234.ts.net:8443", "https://hk-box.tail1234.ts.net:8443"},
		{"https://hk-box.tail1234.ts.net/api/health", "https://hk-box.tail1234.ts.net"},
		{"http://10.0.0.12:6123", "http://10.0.0.12:6123"},
	}
	for _, tc := range valid {
		t.Run(tc.raw, func(t *testing.T) {
			got, err := NormalizePeerOrigin(tc.raw)
			if err != nil {
				t.Fatalf("NormalizePeerOrigin(%q) error = %v, want %q", tc.raw, err, tc.want)
			}
			if got != tc.want {
				t.Errorf("NormalizePeerOrigin(%q) = %q, want %q", tc.raw, got, tc.want)
			}
		})
	}

	if got, err := NormalizeOrigin("hk-mac-mini.bat-ordinal.ts.net"); err == nil {
		t.Errorf("NormalizeOrigin(scheme-less ts.net) = %q, want error", got)
	}

	invalid := []string{
		"",
		"   ",
		"not-a-url",
		"ts.net",
		".ts.net",
		"example.com",
		"hk-box.tail1234.ts.net/api/health",
		"hk-box.tail1234.ts.net?x=1",
		"hk-box.tail1234.ts.net#frag",
		"user@hk-box.tail1234.ts.net",
		"user:pass@hk-box.tail1234.ts.net",
		"hk box.tail1234.ts.net",
		"hk-box.tail1234.ts.net:0",
		"hk-box.tail1234.ts.net:70000",
		"ssh://hk-box.tail1234.ts.net",
	}
	for _, raw := range invalid {
		t.Run("reject_"+raw, func(t *testing.T) {
			if got, err := NormalizePeerOrigin(raw); err == nil {
				t.Errorf("NormalizePeerOrigin(%q) = %q, want error", raw, got)
			}
		})
	}
}

func TestValidateOrigin(t *testing.T) {
	valid := []string{
		"https://hk-loom2.tail1234.ts.net",
		"http://127.0.0.1:6123",
		"https://[::1]:8443",
		"http://[::1]",
	}
	for _, raw := range valid {
		if msg := ValidateOrigin(raw); msg != "" {
			t.Errorf("ValidateOrigin(%q) = %q, want valid", raw, msg)
		}
	}

	invalid := []string{
		"",
		" https://box.ts.net",
		"https://BOX.ts.net",
		"https://box.ts.net:443",
		"http://box.local:80",
		"https://box.ts.net/",
		"https://box.ts.net/api",
		"https://box.ts.net?x=1",
		"https://box.ts.net?",
		"https://box.ts.net#frag",
		"https://box.ts.net#",
		"https://user:pass@box.ts.net",
		"ssh://box",
	}
	for _, raw := range invalid {
		if msg := ValidateOrigin(raw); msg == "" {
			t.Errorf("ValidateOrigin(%q) = empty, want error", raw)
		}
	}
}

func TestValidateName(t *testing.T) {
	for _, ok := range []string{"loom2", "hk-loom_2", "a", strings.Repeat("a", MaxNameLength)} {
		if msg := ValidateName(ok); msg != "" {
			t.Errorf("ValidateName(%q) = %q, want valid", ok, msg)
		}
	}
	for _, bad := range []string{
		"",
		"   ",
		"-leading",
		"has space",
		"has.dot",
		"has:colon",
		"has/slash",
		"bad;cmd",
		strings.Repeat("a", MaxNameLength+1),
	} {
		if msg := ValidateName(bad); msg == "" {
			t.Errorf("ValidateName(%q) = empty, want error", bad)
		}
	}
}

func TestShortHostLabel(t *testing.T) {
	cases := []struct {
		in   string
		want string
	}{
		{"dev-ws-sahil-04.asia-south1-a.c.dev2-k8s.internal", "dev-ws-sahil-04"},
		{"MacBook-Pro.local", "MacBook-Pro"},
		{"  loom2  ", "loom2"},
		{"10.0.0.1", "10.0.0.1"},
		{"::1", "::1"},
		{".local", ".local"},
		{"   ", ""},
	}
	for _, tc := range cases {
		if got := ShortHostLabel(tc.in); got != tc.want {
			t.Errorf("ShortHostLabel(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestDeriveName(t *testing.T) {
	cases := []struct {
		name   string
		health HealthInfo
		want   string
	}{
		{"prefers instanceName", HealthInfo{InstanceName: "Loom 2", Hostname: "ignored.local"}, "loom-2"},
		{"uses short hostname", HealthInfo{Hostname: "hk-loom2.tail1234.ts.net"}, "hk-loom2"},
		{"preserves IPv4 hostname instead of truncating to first octet", HealthInfo{Hostname: "10.0.0.1"}, "10-0-0-1"},
		{"strips dots and punctuation", HealthInfo{InstanceName: "My.Box/1!"}, "my-box-1"},
		{"strips leading/trailing dashes", HealthInfo{InstanceName: "--box--"}, "box"},
		{"preserves underscores", HealthInfo{InstanceName: "dev_box"}, "dev_box"},
		{"caps at 64 chars", HealthInfo{InstanceName: strings.Repeat("a", 80)}, strings.Repeat("a", MaxNameLength)},
		{"caps without trailing dash", HealthInfo{InstanceName: strings.Repeat("a", 63) + " b"}, strings.Repeat("a", 63)},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := DeriveName(tc.health)
			if err != nil {
				t.Fatalf("DeriveName(%+v) error = %v", tc.health, err)
			}
			if got != tc.want {
				t.Errorf("DeriveName(%+v) = %q, want %q", tc.health, got, tc.want)
			}
		})
	}

	for _, bad := range []HealthInfo{
		{},
		{Hostname: "---"},
		{InstanceName: "!!!"},
	} {
		if _, err := DeriveName(bad); err == nil || !strings.Contains(err.Error(), "--name") {
			t.Errorf("DeriveName(%+v) error = %v, want --name hint", bad, err)
		}
	}
}

func TestIsSelf(t *testing.T) {
	selfOrigins := []string{"http://127.0.0.1:6123", "http://localhost:6123"}
	const selfCanonical = "https://hk-loom1.tail1234.ts.net"

	if !IsSelf("https://HK-LOOM1.tail1234.ts.net:443", "", selfCanonical, selfOrigins) {
		t.Error("expected canonical origin match to be self")
	}
	if !IsSelf("http://127.0.0.1:9999", "https://hk-loom1.tail1234.ts.net", selfCanonical, selfOrigins) {
		t.Error("expected targetCanonical match to be self")
	}
	if !IsSelf("http://localhost:6123/api", "", selfCanonical, selfOrigins) {
		t.Error("expected local origin match to be self")
	}
	if IsSelf("https://hk-loom2.tail1234.ts.net", "https://hk-loom2.tail1234.ts.net", selfCanonical, selfOrigins) {
		t.Error("different host must not be self")
	}
	if IsSelf("https://hk-loom2.tail1234.ts.net", "", "", nil) {
		t.Error("empty self identity must not match")
	}
}

func TestIsLoopbackOrigin(t *testing.T) {
	for _, yes := range []string{
		"http://127.0.0.1:6123",
		"http://127.0.1.1:6123/api",
		"http://localhost:6123",
		"https://LOCALHOST",
		"http://[::1]:6123",
	} {
		if !IsLoopbackOrigin(yes) {
			t.Errorf("IsLoopbackOrigin(%q) = false, want true", yes)
		}
	}
	for _, no := range []string{
		"https://hk-loom2.tail1234.ts.net",
		"https://rk.company.com",
		"http://10.0.0.5:6123",
		"not-a-url",
	} {
		if IsLoopbackOrigin(no) {
			t.Errorf("IsLoopbackOrigin(%q) = true, want false", no)
		}
	}
}

func TestIsTsnetOrigin(t *testing.T) {
	for _, yes := range []string{
		"https://loom2.tail1234.ts.net",
		"HTTPS://HK-LOOM2.TAIL1234.TS.NET:443/api",
		"http://box.ts.net:8080",
	} {
		if !IsTsnetOrigin(yes) {
			t.Errorf("IsTsnetOrigin(%q) = false, want true", yes)
		}
	}
	for _, no := range []string{
		"https://ts.net",
		"https://rk.company.com",
		"https://not-ts-net.example.com",
		"http://127.0.0.1:6123",
		"http://localhost:6123",
		"",
		"ssh://box.ts.net",
	} {
		if IsTsnetOrigin(no) {
			t.Errorf("IsTsnetOrigin(%q) = true, want false", no)
		}
	}
}

func TestCanAutoSwitchURL(t *testing.T) {
	cases := []struct {
		name      string
		cur       string
		canonical string
		want      bool
	}{
		{"ts.net to distinct ts.net", "https://loom2.tail1234.ts.net", "https://hk-loom2.tail1234.ts.net", true},
		{"ts.net normalized equivalent", "HTTPS://HK-Loom2.tail1234.ts.net:443", "https://hk-loom2.tail1234.ts.net", false},
		{"loopback 127.0.0.1 rejected", "http://127.0.0.1:6123", "https://hk-loom2.tail1234.ts.net", false},
		{"loopback localhost rejected", "http://localhost:6123", "https://hk-loom2.tail1234.ts.net", false},
		{"loopback ::1 rejected", "http://[::1]:6123", "https://hk-loom2.tail1234.ts.net", false},
		{"custom domain rejected", "https://rk.company.com", "https://hk-loom2.tail1234.ts.net", false},
		{"non-tsnet canonical rejected", "https://loom2.tail1234.ts.net", "https://rk.company.com", false},
		{"bare ts.net rejected", "https://ts.net", "https://hk-loom2.tail1234.ts.net", false},
		{"empty canonical rejected", "https://loom2.tail1234.ts.net", "", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := CanAutoSwitchURL(tc.cur, tc.canonical); got != tc.want {
				t.Errorf("CanAutoSwitchURL(%q, %q) = %v, want %v", tc.cur, tc.canonical, got, tc.want)
			}
		})
	}
}
