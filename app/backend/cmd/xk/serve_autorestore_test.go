package main

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"reflect"
	"testing"
	"time"

	"hexokit/internal/daemon/autostart"
	"hexokit/internal/snapshot"
)

type fakeAutostartBackend struct {
	status    autostart.Status
	statusErr error
	gotCtx    context.Context
}

func (f *fakeAutostartBackend) On(context.Context, autostart.OnOptions) (autostart.Result, error) {
	return autostart.Result{}, nil
}

func (f *fakeAutostartBackend) Off(context.Context) (autostart.Result, error) {
	return autostart.Result{}, nil
}

func (f *fakeAutostartBackend) Status(ctx context.Context) (autostart.Status, error) {
	f.gotCtx = ctx
	return f.status, f.statusErr
}

func stubAutorestoreServeSeams(t *testing.T) {
	t.Helper()
	origEnabled, origBackend, origRun := autorestoreEnabledFn, autostartBackendFor, runAutorestoreFn
	t.Cleanup(func() {
		autorestoreEnabledFn, autostartBackendFor, runAutorestoreFn = origEnabled, origBackend, origRun
	})
}

func TestStartAutorestoreOnBoot(t *testing.T) {
	discardLogger := slog.New(slog.NewTextHandler(io.Discard, nil))

	t.Run("skips immediately without probing autostart when disabled", func(t *testing.T) {
		stubAutorestoreServeSeams(t)
		autorestoreEnabledFn = func() bool { return false }
		autostartBackendFor = func(string) (autostart.Backend, error) {
			t.Fatal("autostartBackendFor should not be called when daemon.autorestore is false")
			return nil, nil
		}
		runAutorestoreFn = func(context.Context, snapshot.AutorestoreOptions) snapshot.AutorestoreSummary {
			t.Fatal("runAutorestoreFn should not be called when daemon.autorestore is false")
			return snapshot.AutorestoreSummary{}
		}
		startAutorestoreOnBoot(context.Background(), snapshot.NewStore(t.TempDir()), nil, "boot-2", discardLogger)
	})

	t.Run("skips when store is nil", func(t *testing.T) {
		stubAutorestoreServeSeams(t)
		autorestoreEnabledFn = func() bool { return true }
		autostartBackendFor = func(string) (autostart.Backend, error) {
			t.Fatal("autostartBackendFor should not be called with nil store")
			return nil, nil
		}
		startAutorestoreOnBoot(context.Background(), nil, nil, "boot-2", discardLogger)
	})

	t.Run("skips cleanly on unsupported OS or status error or inactive autostart", func(t *testing.T) {
		for _, tc := range []struct {
			name       string
			backendErr error
			status     autostart.Status
			statusErr  error
		}{
			{name: "unsupported OS", backendErr: errors.New("unsupported")},
			{name: "status error", statusErr: errors.New("systemctl failed")},
			{name: "inactive autostart", status: autostart.Status{Platform: "linux"}},
		} {
			t.Run(tc.name, func(t *testing.T) {
				stubAutorestoreServeSeams(t)
				autorestoreEnabledFn = func() bool { return true }
				probed := make(chan struct{}, 1)
				called := make(chan struct{}, 1)
				autostartBackendFor = func(string) (autostart.Backend, error) {
					probed <- struct{}{}
					if tc.backendErr != nil {
						return nil, tc.backendErr
					}
					return &fakeAutostartBackend{status: tc.status, statusErr: tc.statusErr}, nil
				}
				runAutorestoreFn = func(context.Context, snapshot.AutorestoreOptions) snapshot.AutorestoreSummary {
					called <- struct{}{}
					return snapshot.AutorestoreSummary{}
				}

				startAutorestoreOnBoot(context.Background(), snapshot.NewStore(t.TempDir()), nil, "boot-2", discardLogger)
				select {
				case <-probed:
				case <-time.After(time.Second):
					t.Fatal("timed out waiting for autostart probe")
				}
				select {
				case <-called:
					t.Fatal("runAutorestoreFn unexpectedly called")
				case <-time.After(50 * time.Millisecond):
				}
			})
		}
	})

	t.Run("invokes RunAutorestoreOnBoot asynchronously when autostart is active on Linux or macOS", func(t *testing.T) {
		for _, tc := range []struct {
			name   string
			status autostart.Status
		}{
			{
				name:   "linux on (boot)",
				status: autostart.Status{Platform: "linux", Registered: true, Enabled: true, StartsAt: autostart.StartsAtBoot},
			},
			{
				name:   "darwin login only (not boot)",
				status: autostart.Status{Platform: "darwin", Registered: true, Enabled: true, StartsAt: autostart.StartsAtLogin},
			},
		} {
			t.Run(tc.name, func(t *testing.T) {
				stubAutorestoreServeSeams(t)
				autorestoreEnabledFn = func() bool { return true }
				backend := &fakeAutostartBackend{status: tc.status}
				autostartBackendFor = func(string) (autostart.Backend, error) {
					return backend, nil
				}
				gotCh := make(chan snapshot.AutorestoreOptions, 1)
				runAutorestoreFn = func(_ context.Context, opts snapshot.AutorestoreOptions) snapshot.AutorestoreSummary {
					gotCh <- opts
					return snapshot.AutorestoreSummary{}
				}

				store := snapshot.NewStore(t.TempDir())
				startAutorestoreOnBoot(context.Background(), store, []string{"kit"}, "boot-2", discardLogger)

				select {
				case opts := <-gotCh:
					if !opts.Enabled || !opts.AutostartEnabled {
						t.Errorf("Enabled=%v AutostartEnabled=%v, want true/true", opts.Enabled, opts.AutostartEnabled)
					}
					if opts.CurrentBootID != "boot-2" || opts.Store != store || !reflect.DeepEqual(opts.LiveServers, []string{"kit"}) {
						t.Errorf("unexpected opts: %+v", opts)
					}
					if _, hasDeadline := backend.gotCtx.Deadline(); !hasDeadline {
						t.Error("autostart Status probe context has no timeout")
					}
				case <-time.After(time.Second):
					t.Fatal("timed out waiting for runAutorestoreFn")
				}
			})
		}
	})
}
