package main

import "testing"

// Development serve requires the explicit opt-in, while release serve
// enables managed observation even with no viewer or environment override.
func TestManagedPollingEnabled(t *testing.T) {
	previousVersion := version
	t.Cleanup(func() { version = previousVersion })
	for _, tt := range []struct {
		name, build, optIn string
		want               bool
	}{
		{name: "dev default", build: "dev"},
		{name: "dev opt-in", build: "dev", optIn: "1", want: true},
		{name: "dev disabled", build: "dev", optIn: "0"},
		{name: "release default", build: "1.2.3", want: true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			version = tt.build
			t.Setenv(devAlwaysOnEnv, tt.optIn)
			if got := managedPollingEnabled(); got != tt.want {
				t.Errorf("managedPollingEnabled() = %v, want %v", got, tt.want)
			}
		})
	}
}
