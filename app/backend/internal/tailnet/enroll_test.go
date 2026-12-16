package tailnet

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestEnroll_InteractiveLoginToReadyAndClosesBackend(t *testing.T) {
	stateDir := filepath.Join(t.TempDir(), "tsnet")
	fb := newFakeBackend(BackendOptions{})
	fb.snap = BackendSnapshot{BackendState: "NeedsLogin"}

	var progress []Status
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	go func() {
		deadline := time.Now().Add(2 * time.Second)
		for time.Now().Before(deadline) {
			fb.mu.Lock()
			called := fb.loginCalls
			fb.mu.Unlock()
			if called > 0 {
				break
			}
			time.Sleep(5 * time.Millisecond)
		}
		fb.setSnap(BackendSnapshot{
			BackendState: "NeedsLogin",
			AuthURL:      "https://login.tailscale.com/a/enroll123",
		})
		time.Sleep(15 * time.Millisecond)
		fb.setSnap(BackendSnapshot{
			BackendState: "Running",
			FQDN:         "hk-box.tail1234.ts.net.",
			CertDomains:  []string{"hk-box.tail1234.ts.net"},
			Account:      "alice@example.com",
		})
	}()

	st, err := Enroll(ctx, EnrollOptions{
		StateDir:   stateDir,
		Hostname:   "hk-box",
		ControlURL: "https://hs.example.com",
		NewBackend: func(bo BackendOptions) Backend {
			fb.mu.Lock()
			fb.opts = bo
			fb.mu.Unlock()
			return fb
		},
		OnProgress: func(s Status) {
			progress = append(progress, s)
		},
	})
	if err != nil {
		t.Fatalf("Enroll() error = %v", err)
	}

	info, err := os.Stat(stateDir)
	if err != nil {
		t.Fatalf("stat stateDir: %v", err)
	}
	if info.Mode().Perm() != 0o700 {
		t.Errorf("stateDir mode = %o, want 700", info.Mode().Perm())
	}

	fb.mu.Lock()
	closed := fb.closed
	opts := fb.opts
	listeners := len(fb.listeners)
	loginCalls := fb.loginCalls
	fb.mu.Unlock()

	if !closed {
		t.Error("Enroll must close Backend before returning")
	}
	if listeners != 0 {
		t.Errorf("Enroll must not call ListenTLS, got %d listeners", listeners)
	}
	if loginCalls != 1 {
		t.Errorf("StartLoginInteractive calls = %d, want 1", loginCalls)
	}
	if opts.Hostname != "hk-box" || opts.ControlURL != "https://hs.example.com" || opts.StateDir != stateDir {
		t.Errorf("BackendOptions = %+v", opts)
	}

	if st.State != StateReady || st.URL != "https://hk-box.tail1234.ts.net" || st.CanonicalURL != "https://hk-box.tail1234.ts.net" {
		t.Errorf("returned status = %+v", st)
	}
	if st.Account != "alice@example.com" || st.Tailnet != "tail1234.ts.net" || st.AssignedHostname != "hk-box" {
		t.Errorf("returned metadata = %+v", st)
	}

	var sawAuth, sawCert, sawReady bool
	for _, s := range progress {
		if s.State == StateNeedsLogin && s.AuthURL == "https://login.tailscale.com/a/enroll123" {
			sawAuth = true
		}
		if s.State == StateWaitingCert {
			sawCert = true
		}
		if s.State == StateReady && s.CanonicalURL == "https://hk-box.tail1234.ts.net" {
			sawReady = true
		}
	}
	if !sawAuth || !sawCert || !sawReady {
		t.Errorf("progress missing states (auth=%v cert=%v ready=%v): %+v", sawAuth, sawCert, sawReady, progress)
	}
}

func TestEnroll_AlreadyEnrolledShortCircuit(t *testing.T) {
	stateDir := t.TempDir()
	fb := newFakeBackend(BackendOptions{})
	fb.snap = BackendSnapshot{
		BackendState: "Running",
		FQDN:         "hk-box-1.tail1234.ts.net",
		CertDomains:  []string{"hk-box-1.tail1234.ts.net"},
		Account:      "bob@example.com",
	}

	var states []State
	st, err := Enroll(context.Background(), EnrollOptions{
		StateDir:   stateDir,
		Hostname:   "hk-box",
		NewBackend: func(BackendOptions) Backend { return fb },
		OnProgress: func(s Status) { states = append(states, s.State) },
	})
	if err != nil {
		t.Fatalf("Enroll() error = %v", err)
	}
	if st.State != StateReady || !st.HostnameSuffixed || st.AssignedHostname != "hk-box-1" {
		t.Errorf("status = %+v", st)
	}
	fb.mu.Lock()
	closed := fb.closed
	loginCalls := fb.loginCalls
	fb.mu.Unlock()
	if !closed || loginCalls != 0 {
		t.Errorf("closed=%v loginCalls=%d, want true and 0", closed, loginCalls)
	}
	for _, s := range states {
		if s == StateNeedsLogin {
			t.Errorf("already-enrolled should not emit StateNeedsLogin, got %v", states)
		}
	}
}

func TestEnroll_NeedsApprovalAndTailnetLockProgress(t *testing.T) {
	stateDir := t.TempDir()
	fb := newFakeBackend(BackendOptions{})
	fb.snap = BackendSnapshot{BackendState: "NeedsMachineAuth"}

	var progress []Status
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	go func() {
		time.Sleep(15 * time.Millisecond)
		fb.setSnap(BackendSnapshot{
			BackendState:       "Running",
			TailnetLockEnabled: true,
			NodeKeySigned:      false,
			LockNodeKey:        "nodekey:deadbeef",
		})
		time.Sleep(15 * time.Millisecond)
		fb.setSnap(BackendSnapshot{
			BackendState:       "Running",
			TailnetLockEnabled: true,
			NodeKeySigned:      true,
			FQDN:               "hk-locked.tail1234.ts.net",
			CertDomains:        []string{"hk-locked.tail1234.ts.net"},
		})
	}()

	st, err := Enroll(ctx, EnrollOptions{
		StateDir:   stateDir,
		Hostname:   "hk-locked",
		NewBackend: func(BackendOptions) Backend { return fb },
		OnProgress: func(s Status) { progress = append(progress, s) },
	})
	if err != nil {
		t.Fatalf("Enroll() error = %v", err)
	}
	if st.State != StateReady {
		t.Fatalf("state = %s, want ready", st.State)
	}

	var sawApproval, sawLock bool
	for _, s := range progress {
		if s.State == StateNeedsApproval && s.DocsURL == adminMachinesURL {
			sawApproval = true
		}
		if s.State == StateTailnetLock && s.LockCommand == "tailscale lock sign nodekey:deadbeef" {
			sawLock = true
		}
	}
	if !sawApproval || !sawLock {
		t.Errorf("sawApproval=%v sawLock=%v, progress=%+v", sawApproval, sawLock, progress)
	}
}

func TestEnroll_ErrorPathsAndBackendClose(t *testing.T) {
	t.Run("empty state dir", func(t *testing.T) {
		if _, err := Enroll(context.Background(), EnrollOptions{}); err == nil {
			t.Fatal("expected error for empty StateDir")
		}
	})

	t.Run("missing CertDomains closes backend and points to admin DNS", func(t *testing.T) {
		fb := newFakeBackend(BackendOptions{})
		fb.snap = BackendSnapshot{BackendState: "Running", FQDN: "hk-box.tail1234.ts.net"}
		_, err := Enroll(context.Background(), EnrollOptions{
			StateDir:   t.TempDir(),
			Hostname:   "hk-box",
			NewBackend: func(BackendOptions) Backend { return fb },
		})
		if err == nil || !strings.Contains(err.Error(), adminDNSURL) {
			t.Fatalf("err = %v, want admin DNS URL", err)
		}
		fb.mu.Lock()
		closed := fb.closed
		fb.mu.Unlock()
		if !closed {
			t.Error("Backend.Close() must run on error")
		}
	})

	t.Run("EnsureCert error closes backend", func(t *testing.T) {
		fb := newFakeBackend(BackendOptions{})
		fb.snap = BackendSnapshot{
			BackendState: "Running",
			FQDN:         "hk-box.tail1234.ts.net",
			CertDomains:  []string{"hk-box.tail1234.ts.net"},
		}
		fb.certErr = errors.New("acme challenge failed")
		_, err := Enroll(context.Background(), EnrollOptions{
			StateDir:   t.TempDir(),
			Hostname:   "hk-box",
			NewBackend: func(BackendOptions) Backend { return fb },
		})
		if err == nil || !strings.Contains(err.Error(), "acme challenge failed") {
			t.Fatalf("err = %v, want acme error", err)
		}
		fb.mu.Lock()
		closed := fb.closed
		fb.mu.Unlock()
		if !closed {
			t.Error("Backend.Close() must run on EnsureCert failure")
		}
	})

	t.Run("context cancellation during login closes backend", func(t *testing.T) {
		fb := newFakeBackend(BackendOptions{})
		fb.snap = BackendSnapshot{
			BackendState: "NeedsLogin",
			AuthURL:      "https://login.tailscale.com/a/cancel",
		}
		ctx, cancel := context.WithCancel(context.Background())
		go func() {
			time.Sleep(20 * time.Millisecond)
			cancel()
		}()
		_, err := Enroll(ctx, EnrollOptions{
			StateDir:   t.TempDir(),
			Hostname:   "hk-box",
			NewBackend: func(BackendOptions) Backend { return fb },
		})
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("err = %v, want context.Canceled", err)
		}
		fb.mu.Lock()
		closed := fb.closed
		fb.mu.Unlock()
		if !closed {
			t.Error("Backend.Close() must run on context cancellation")
		}
	})

	t.Run("context cancellation during EnsureCert closes backend", func(t *testing.T) {
		fb := newFakeBackend(BackendOptions{})
		fb.snap = BackendSnapshot{
			BackendState: "Running",
			FQDN:         "hk-box.tail1234.ts.net",
			CertDomains:  []string{"hk-box.tail1234.ts.net"},
		}
		fb.certGate = make(chan struct{})
		ctx, cancel := context.WithCancel(context.Background())
		go func() {
			time.Sleep(20 * time.Millisecond)
			cancel()
		}()
		_, err := Enroll(ctx, EnrollOptions{
			StateDir:   t.TempDir(),
			Hostname:   "hk-box",
			NewBackend: func(BackendOptions) Backend { return fb },
		})
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("err = %v, want context.Canceled", err)
		}
		fb.mu.Lock()
		closed := fb.closed
		fb.mu.Unlock()
		if !closed {
			t.Error("Backend.Close() must run when cancelled during EnsureCert")
		}
	})
}
