package health

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func ok(context.Context) error { return nil }

// counter is a probe whose result can be switched and whose calls are counted.
type counter struct {
	calls atomic.Int32
	fail  atomic.Bool
}

func (c *counter) probe(context.Context) error {
	c.calls.Add(1)
	if c.fail.Load() {
		return errors.New("refused")
	}
	return nil
}

func serve(r *Readiness) (int, http.Header, string) {
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/ready", nil))
	res := rec.Result()
	defer res.Body.Close()
	body, _ := io.ReadAll(res.Body)
	return res.StatusCode, res.Header, string(body)
}

func TestReadyWhenEveryCheckSucceeds(t *testing.T) {
	status, header, body := serve(NewReadiness(time.Second,
		Check{Name: "database", Probe: ok}, Check{Name: "valkey", Probe: ok}, Check{Name: "storage", Probe: ok}))
	if status != http.StatusOK || body != "" {
		t.Fatalf("expected 200 ready, got %d %s", status, body)
	}
	if header.Get("Cache-Control") != "no-store" {
		t.Errorf("expected no-store, got %q", header.Get("Cache-Control"))
	}
}

func TestEachFailingCheckFailsWithTheSameGenericBody(t *testing.T) {
	leaks := map[string]string{
		"database": "pq: password authentication failed for user persefona at 10.0.0.5:5432",
		"valkey":   "dial tcp valkey.railway.internal:6379: connect: connection refused",
		"storage":  "AccessDenied: key GKsecret on bucket persefona-prod",
	}
	bodies := map[string]bool{}
	for failing, detail := range leaks {
		checks := []Check{}
		for _, name := range []string{"database", "valkey", "storage"} {
			probe := ok
			if name == failing {
				probe = func(context.Context) error { return errors.New(detail) }
			}
			checks = append(checks, Check{Name: name, Probe: probe})
		}
		status, header, body := serve(NewReadiness(time.Second, checks...))
		if status != http.StatusServiceUnavailable || body != "" {
			t.Errorf("%s failing: expected 503, got %d", failing, status)
		}
		if header.Get("Cache-Control") != "no-store" {
			t.Errorf("%s failing: expected no-store", failing)
		}
		for _, leak := range []string{detail, failing, "persefona", "10.0.0.5", "railway", "GKsecret"} {
			if strings.Contains(body, leak) {
				t.Errorf("%s failing: body leaked %q: %s", failing, leak, body)
			}
		}
		bodies[body] = true
	}
	if len(bodies) != 1 {
		t.Errorf("failure bodies must be identical, got %v", bodies)
	}
}

func TestChecksRunInParallel(t *testing.T) {
	slow := func(ctx context.Context) error {
		select {
		case <-time.After(300 * time.Millisecond):
			return nil
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	started := time.Now()
	ready := NewReadiness(2*time.Second,
		Check{Name: "a", Probe: slow}, Check{Name: "b", Probe: slow}, Check{Name: "c", Probe: slow}).Ready(context.Background())
	if !ready {
		t.Fatal("expected ready")
	}
	if elapsed := time.Since(started); elapsed >= 800*time.Millisecond {
		t.Fatalf("checks ran sequentially: %v", elapsed)
	}
}

func TestHungProbeIsBoundedByTheDeadline(t *testing.T) {
	release := make(chan struct{})
	defer close(release)
	var sawDeadline atomic.Bool
	hung := func(ctx context.Context) error {
		if _, ok := ctx.Deadline(); ok {
			sawDeadline.Store(true)
		}
		<-release // ignores ctx, like a probe stuck in I/O
		return nil
	}
	const timeout = 100 * time.Millisecond
	r := NewReadiness(timeout, Check{Name: "database", Probe: ok}, Check{Name: "valkey", Probe: hung})

	started := time.Now()
	status, _, _ := serve(r)
	if status != http.StatusServiceUnavailable {
		t.Fatalf("expected 503 for a hung probe, got %d", status)
	}
	if elapsed := time.Since(started); elapsed < timeout || elapsed > timeout+500*time.Millisecond {
		t.Fatalf("expected to return at the deadline, took %v", elapsed)
	}
	if !sawDeadline.Load() {
		t.Error("probes must receive the bounded context")
	}
}

func TestStuckProbesDoNotAccumulate(t *testing.T) {
	release := make(chan struct{})
	var running, maxRunning atomic.Int32
	hung := func(context.Context) error {
		n := running.Add(1)
		for {
			m := maxRunning.Load()
			if n <= m || maxRunning.CompareAndSwap(m, n) {
				break
			}
		}
		<-release
		running.Add(-1)
		return nil
	}
	r := NewReadiness(10*time.Millisecond, Check{Name: "valkey", Probe: hung})

	var wg sync.WaitGroup
	for range 3 * maxInFlightPerCheck {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if r.Ready(context.Background()) {
				t.Error("expected not ready")
			}
		}()
	}
	wg.Wait()
	if got := maxRunning.Load(); got > maxInFlightPerCheck {
		t.Fatalf("expected at most %d stuck probes, got %d", maxInFlightPerCheck, got)
	}

	// Once the stuck probes finish, the check runs again.
	close(release)
	deadline := time.Now().Add(time.Second)
	for running.Load() != 0 || len(r.checks[0].slots) != 0 {
		if time.Now().After(deadline) {
			t.Fatal("probe slots were not released")
		}
		time.Sleep(5 * time.Millisecond)
	}
	if !r.Ready(context.Background()) {
		t.Fatal("expected ready after the stuck probes finished")
	}
}

func TestResultsAreNotCached(t *testing.T) {
	c := &counter{}
	r := NewReadiness(time.Second, Check{Name: "database", Probe: c.probe})

	if status, _, _ := serve(r); status != http.StatusOK {
		t.Fatalf("expected 200, got %d", status)
	}
	c.fail.Store(true)
	if status, _, _ := serve(r); status != http.StatusServiceUnavailable {
		t.Fatalf("expected 503 right after the dependency failed, got %d", status)
	}
	c.fail.Store(false)
	if status, _, _ := serve(r); status != http.StatusOK {
		t.Fatalf("expected 200 right after recovery, got %d", status)
	}
	if got := c.calls.Load(); got != 3 {
		t.Fatalf("expected one probe per request, got %d", got)
	}
}

func TestPanickingProbeFailsReadiness(t *testing.T) {
	r := NewReadiness(time.Second, Check{Name: "storage", Probe: func(context.Context) error { panic("boom") }})
	if r.Ready(context.Background()) {
		t.Fatal("expected not ready")
	}
}

func TestStorageCheck(t *testing.T) {
	c := &counter{}
	check, required := StorageCheck(c.probe, "production")
	if !required || check.Probe(context.Background()) != nil || c.calls.Load() != 1 {
		t.Fatal("configured storage must be checked with its probe")
	}
	if _, required := StorageCheck(c.probe, DevelopmentEnv); !required {
		t.Fatal("configured storage must be checked in development too")
	}

	if _, required := StorageCheck(nil, "development"); required {
		t.Fatal("missing storage must be optional for ENV=development")
	}
	for _, env := range []string{"production", "", "Development", " development", "dev", "staging"} {
		check, required := StorageCheck(nil, env)
		if !required {
			t.Errorf("ENV=%q: missing storage must fail readiness", env)
			continue
		}
		if !errors.Is(check.Probe(context.Background()), ErrNotConfigured) {
			t.Errorf("ENV=%q: expected ErrNotConfigured", env)
		}
		if NewReadiness(time.Second, check).Ready(context.Background()) {
			t.Errorf("ENV=%q: expected not ready", env)
		}
	}
}
