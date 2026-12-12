package hosts

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"sync"
	"time"
)

const (
	// ProbeTimeout bounds each /api/health probe request.
	ProbeTimeout = 5 * time.Second
	// DefaultCheckConcurrency bounds concurrent /api/health probes in CheckAll.
	DefaultCheckConcurrency = 8

	maxProbeBodyBytes = 64 * 1024
)

// HealthInfo is the subset of GET /api/health consumed by host registration
// and health checking.
type HealthInfo struct {
	Status       string `json:"status"`
	Hostname     string `json:"hostname"`
	InstanceName string `json:"instanceName,omitempty"`
	CanonicalURL string `json:"canonicalUrl,omitempty"`
	OS           string `json:"os,omitempty"`
	Version      string `json:"version,omitempty"`
	Tunnel       int    `json:"tunnel,omitempty"`
}

// CheckTarget describes one host entry to probe concurrently in CheckAll.
type CheckTarget struct {
	Name         string
	URL          string
	CanonicalURL string
	Transport    Transport
}

// CheckResult captures the reachability, version, latency, and canonical-URL
// drift for one probed host.
type CheckResult struct {
	Name               string    `json:"name"`
	URL                string    `json:"url"`
	Transport          Transport `json:"transport"`
	Reachable          bool      `json:"reachable"`
	Version            string    `json:"version,omitempty"`
	CanonicalURL       string    `json:"canonicalUrl,omitempty"`
	StoredCanonicalURL string    `json:"storedCanonicalUrl,omitempty"`
	Drift              bool      `json:"drift"`
	LatencyMs          int64     `json:"latencyMs,omitempty"`
	Error              string    `json:"error,omitempty"`
}

// Probe queries GET <origin>/api/health under a bounded 5 s timeout, refuses
// redirects, caps the body at 64 KiB, and verifies HTTP 200 with status=="ok".
func Probe(ctx context.Context, client *http.Client, origin string) (HealthInfo, time.Duration, error) {
	norm, err := NormalizeOrigin(origin)
	if err != nil {
		return HealthInfo{}, 0, err
	}

	probeCtx, cancel := context.WithTimeout(ctx, ProbeTimeout)
	defer cancel()

	var hc http.Client
	if client != nil {
		hc = *client
	}
	if hc.Timeout == 0 || hc.Timeout > ProbeTimeout {
		hc.Timeout = ProbeTimeout
	}
	hc.CheckRedirect = func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	}

	req, err := http.NewRequestWithContext(probeCtx, http.MethodGet, norm+"/api/health", nil)
	if err != nil {
		return HealthInfo{}, 0, fmt.Errorf("building health request for %s: %w", norm, err)
	}
	req.Header.Set("Accept", "application/json")

	start := time.Now()
	resp, err := hc.Do(req)
	latency := time.Since(start)
	if err != nil {
		return HealthInfo{}, latency, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return HealthInfo{}, latency, fmt.Errorf("health probe %s returned HTTP %d", norm, resp.StatusCode)
	}

	body, err := io.ReadAll(io.LimitReader(resp.Body, maxProbeBodyBytes+1))
	if err != nil {
		return HealthInfo{}, latency, fmt.Errorf("reading health response from %s: %w", norm, err)
	}
	if len(body) > maxProbeBodyBytes {
		return HealthInfo{}, latency, fmt.Errorf("health response from %s exceeded %d bytes", norm, maxProbeBodyBytes)
	}

	var info HealthInfo
	if err := json.Unmarshal(body, &info); err != nil {
		return HealthInfo{}, latency, fmt.Errorf("decoding health response from %s: %w", norm, err)
	}
	if info.Status != "ok" {
		return HealthInfo{}, latency, fmt.Errorf("health probe %s returned status %q", norm, info.Status)
	}
	if info.CanonicalURL != "" {
		if normCanonical, err := NormalizeOrigin(info.CanonicalURL); err == nil {
			info.CanonicalURL = normCanonical
		} else {
			info.CanonicalURL = ""
		}
	}
	return info, latency, nil
}

// CheckAll probes targets concurrently with bounded concurrency and returns
// results in the exact input order.
func CheckAll(ctx context.Context, client *http.Client, targets []CheckTarget, maxConcurrency int) []CheckResult {
	if len(targets) == 0 {
		return []CheckResult{}
	}
	if maxConcurrency <= 0 {
		maxConcurrency = DefaultCheckConcurrency
	}
	if maxConcurrency > len(targets) {
		maxConcurrency = len(targets)
	}

	results := make([]CheckResult, len(targets))
	sem := make(chan struct{}, maxConcurrency)
	var wg sync.WaitGroup

	for i, tgt := range targets {
		transport := tgt.Transport
		if transport == "" {
			transport = ClassifyTransport(tgt.URL)
		}
		results[i] = CheckResult{
			Name:               tgt.Name,
			URL:                tgt.URL,
			Transport:          transport,
			StoredCanonicalURL: tgt.CanonicalURL,
		}

		wg.Add(1)
		go func(idx int, target CheckTarget, tr Transport) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()

			info, latency, err := Probe(ctx, client, target.URL)
			if err != nil {
				results[idx].Error = err.Error()
				return
			}
			results[idx].Reachable = true
			results[idx].Version = info.Version
			results[idx].CanonicalURL = info.CanonicalURL
			results[idx].LatencyMs = latency.Milliseconds()

			if tr != TransportSSH && info.CanonicalURL != "" {
				expected := target.CanonicalURL
				if expected == "" {
					expected = target.URL
				}
				if normExpected, err := NormalizeOrigin(expected); err == nil && info.CanonicalURL != normExpected {
					results[idx].Drift = true
				}
			}
		}(i, tgt, transport)
	}

	wg.Wait()
	return results
}
