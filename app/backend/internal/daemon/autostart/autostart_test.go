package autostart

import (
	"context"
	"strings"
	"testing"
)

type fakeBackend struct{}

func (fakeBackend) On(context.Context, OnOptions) (Result, error) { return Result{}, nil }
func (fakeBackend) Off(context.Context) (Result, error)           { return Result{}, nil }
func (fakeBackend) Status(context.Context) (Status, error)        { return Status{}, nil }

// withRegistry swaps the package registry for the test's duration so tests
// never see (or disturb) the backends real files register from init().
func withRegistry(t *testing.T, r map[string]func() Backend) {
	t.Helper()
	orig := registry
	registry = r
	t.Cleanup(func() { registry = orig })
}

func TestFor_RegisteredGOOS(t *testing.T) {
	withRegistry(t, map[string]func() Backend{})
	Register("plan9", func() Backend { return fakeBackend{} })

	b, err := For("plan9")
	if err != nil {
		t.Fatalf("For(plan9) error = %v", err)
	}
	if _, ok := b.(fakeBackend); !ok {
		t.Fatalf("For(plan9) = %T, want fakeBackend", b)
	}
}

func TestFor_UnregisteredGOOSNamesPlatform(t *testing.T) {
	withRegistry(t, map[string]func() Backend{})
	Register("plan9", func() Backend { return fakeBackend{} })
	Register("aix", func() Backend { return fakeBackend{} })

	_, err := For("windows")
	if err == nil {
		t.Fatal("For(windows) error = nil, want unsupported-platform error")
	}
	msg := err.Error()
	if !strings.Contains(msg, "not supported on windows") {
		t.Errorf("error %q does not name the platform", msg)
	}
	if !strings.Contains(msg, "aix, plan9") {
		t.Errorf("error %q does not list the supported platforms sorted", msg)
	}
}

func TestRegister_DuplicatePanics(t *testing.T) {
	withRegistry(t, map[string]func() Backend{})
	Register("plan9", func() Backend { return fakeBackend{} })
	defer func() {
		if recover() == nil {
			t.Error("second Register(plan9) did not panic")
		}
	}()
	Register("plan9", func() Backend { return fakeBackend{} })
}

func TestStartScript(t *testing.T) {
	tests := []struct {
		name     string
		rkPath   string
		unsetEnv []string
		want     string
	}{
		{
			name:   "no unset",
			rkPath: "/opt/homebrew/bin/hexokit",
			want:   `exec '/opt/homebrew/bin/hexokit' daemon start --if-not-running`,
		},
		{
			name:     "unset prefix",
			rkPath:   "/usr/local/bin/rk",
			unsetEnv: []string{"INVOCATION_ID", "JOURNAL_STREAM"},
			want:     `exec env -u 'INVOCATION_ID' -u 'JOURNAL_STREAM' '/usr/local/bin/rk' daemon start --if-not-running`,
		},
		{
			name:   "path with space and quote stays one word",
			rkPath: "/Users/o'neil/my bin/rk",
			want:   `exec '/Users/o'\''neil/my bin/rk' daemon start --if-not-running`,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := StartScript(tt.rkPath, tt.unsetEnv); got != tt.want {
				t.Errorf("StartScript() = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestStatusSummary(t *testing.T) {
	yes, no := true, false
	cases := []struct {
		name string
		s    Status
		want string
	}{
		{"unregistered", Status{}, SummaryOff},
		{"unregistered but enabled flag", Status{Enabled: true, StartsAt: StartsAtBoot}, SummaryOff},
		{"registered disabled", Status{Registered: true, StartsAt: StartsAtLogin}, SummaryDisabled},
		{"boot", Status{Registered: true, Enabled: true, StartsAt: StartsAtBoot, Linger: &yes}, SummaryOnBoot},
		{"boot, linger nil", Status{Registered: true, Enabled: true, StartsAt: StartsAtBoot}, SummaryOnBoot},
		{"linux login, linger off", Status{Platform: "linux", Registered: true, Enabled: true, StartsAt: StartsAtLogin, Linger: &no}, SummaryLingerOff},
		{"linux login, linger nil", Status{Platform: "linux", Registered: true, Enabled: true, StartsAt: StartsAtLogin}, SummaryLingerUnknown},
		{"linux login, linger on is inconsistent and off", Status{Platform: "linux", Registered: true, Enabled: true, StartsAt: StartsAtLogin, Linger: &yes}, SummaryLingerUnknown},
		{"linux enabled, unknown starts_at", Status{Platform: "linux", Registered: true, Enabled: true}, SummaryLingerUnknown},
		{"macOS login", Status{Platform: "darwin", Registered: true, Enabled: true, StartsAt: StartsAtLogin}, SummaryLoginNotBoot},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := tc.s.Summary(); got != tc.want {
				t.Errorf("Summary() = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestIsActiveSummaryAndStatusIsActive(t *testing.T) {
	summaryCases := []struct {
		summary string
		want    bool
	}{
		{SummaryOnBoot, true},
		{SummaryLoginNotBoot, true},
		{SummaryOff, false},
		{SummaryDisabled, false},
		{SummaryLingerOff, false},
		{SummaryLingerUnknown, false},
		{"", false},
	}
	for _, tc := range summaryCases {
		t.Run("summary/"+tc.summary, func(t *testing.T) {
			if got := IsActiveSummary(tc.summary); got != tc.want {
				t.Errorf("IsActiveSummary(%q) = %v, want %v", tc.summary, got, tc.want)
			}
		})
	}

	yes, no := true, false
	statusCases := []struct {
		name string
		s    Status
		want bool
	}{
		{"linux on boot", Status{Platform: "linux", Registered: true, Enabled: true, StartsAt: StartsAtBoot, Linger: &yes}, true},
		{"darwin login", Status{Platform: "darwin", Registered: true, Enabled: true, StartsAt: StartsAtLogin}, true},
		{"unregistered off", Status{}, false},
		{"registered disabled", Status{Registered: true, StartsAt: StartsAtBoot}, false},
		{"linux linger off", Status{Platform: "linux", Registered: true, Enabled: true, StartsAt: StartsAtLogin, Linger: &no}, false},
		{"linux linger unknown", Status{Platform: "linux", Registered: true, Enabled: true, StartsAt: StartsAtLogin}, false},
	}
	for _, tc := range statusCases {
		t.Run("status/"+tc.name, func(t *testing.T) {
			if got := tc.s.IsActive(); got != tc.want {
				t.Errorf("Status.IsActive() = %v (summary=%q), want %v", got, tc.s.Summary(), tc.want)
			}
		})
	}
}
