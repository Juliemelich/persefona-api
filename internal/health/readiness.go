// Package health implements the readiness probe (GET /ready). Liveness
// (GET /health) stays a constant 200 in the router and checks nothing.
package health

import (
	"context"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"syscall"
	"time"
)

// DefaultTimeout bounds one readiness request: every check shares a single
// context with this deadline.
const DefaultTimeout = 2 * time.Second

// DevelopmentEnv is the only exact ENV value for which missing object storage
// does not fail readiness.
const DevelopmentEnv = "development"

// maxInFlightPerCheck caps the probes of one check that may still be running,
// so probes that ignore their context cannot pile up goroutines across
// requests. When the cap is reached the check fails immediately.
const maxInFlightPerCheck = 4

var (
	// ErrNotConfigured fails a required dependency that is not configured.
	ErrNotConfigured = errors.New("dependency is not configured")

	errBusy  = errors.New("previous probes are still running")
	errPanic = errors.New("probe panicked")
)

// Probe checks one dependency. It must honor ctx.
type Probe func(ctx context.Context) error

// Check is a named probe. Name is only logged, never returned to clients.
type Check struct {
	Name  string
	Probe Probe
}

type check struct {
	name  string
	probe Probe
	slots chan struct{}
}

type result struct {
	index int
	err   error
}

// Readiness runs every check in parallel on each request. Results are never
// cached.
type Readiness struct {
	checks  []check
	timeout time.Duration
}

// NewReadiness returns a probe that is ready only when every check succeeds
// within timeout.
func NewReadiness(timeout time.Duration, checks ...Check) *Readiness {
	r := &Readiness{timeout: timeout}
	for _, c := range checks {
		r.checks = append(r.checks, check{name: c.Name, probe: c.Probe, slots: make(chan struct{}, maxInFlightPerCheck)})
	}
	return r
}

// StorageCheck returns the object storage check. bucket is nil when S3 is not
// configured: storage is then skipped only when env is exactly
// DevelopmentEnv and fails readiness otherwise, including an empty env.
func StorageCheck(bucket Probe, env string) (Check, bool) {
	switch {
	case bucket != nil:
		return Check{Name: "storage", Probe: bucket}, true
	case env == DevelopmentEnv:
		return Check{}, false
	default:
		return Check{Name: "storage", Probe: func(context.Context) error { return ErrNotConfigured }}, true
	}
}

// Ready reports whether every check succeeded before the deadline. It returns
// at the deadline even if a probe is still running.
func (r *Readiness) Ready(ctx context.Context) bool {
	ctx, cancel := context.WithTimeout(ctx, r.timeout)
	defer cancel()

	// Buffered so probes finishing after the deadline never block.
	results := make(chan result, len(r.checks))
	pending := make([]bool, len(r.checks))
	for i, c := range r.checks {
		pending[i] = true
		select {
		case c.slots <- struct{}{}:
		default:
			results <- result{index: i, err: errBusy}
			continue
		}
		go func() {
			defer func() { <-c.slots }()
			probeCtx, cancelProbe := context.WithTimeout(ctx, r.timeout)
			defer cancelProbe()
			results <- result{index: i, err: runProbe(probeCtx, c.probe)}
		}()
	}

	logger := slog.With("service", "health")
	ready := true
	for range r.checks {
		select {
		case res := <-results:
			pending[res.index] = false
			if res.err != nil {
				logFailure(logger, r.checks[res.index].name, res.err)
				ready = false
			}
		case <-ctx.Done():
			for i, waiting := range pending {
				if waiting {
					logFailure(logger, r.checks[i].name, ctx.Err())
				}
			}
			return false
		}
	}
	return ready && ctx.Err() == nil
}

func logFailure(logger *slog.Logger, name string, err error) {
	// Raw errors can contain credentials, hosts or other connection details.
	reason := "probe_failed"
	var networkError net.Error
	switch {
	case errors.Is(err, context.DeadlineExceeded), errors.As(err, &networkError) && networkError.Timeout():
		reason = "timeout"
	case errors.Is(err, context.Canceled):
		reason = "canceled"
	case errors.Is(err, syscall.ECONNREFUSED):
		reason = "connection_refused"
	case errors.Is(err, ErrNotConfigured):
		reason = "not_configured"
	case errors.Is(err, errBusy):
		reason = "probes_busy"
	case errors.Is(err, errPanic):
		reason = "probe_panicked"
	}
	logger.Warn("readiness check failed", "check", name, "reason", reason)
}

func runProbe(ctx context.Context, probe Probe) (err error) {
	defer func() {
		if recover() != nil {
			err = errPanic
		}
	}()
	return probe(ctx)
}

// ServeHTTP reports readiness.
//
//	@Summary		Readiness probe
//	@Description	Unauthenticated readiness probe for the deployment platform. Required checks run in parallel with a 2-second overall deadline. Responses have no body. GET /health remains the liveness probe and checks nothing.
//	@Tags			health
//	@Success		200	"Ready"
//	@Failure		503	"Not ready"
//	@Router			/ready [get]
func (r *Readiness) ServeHTTP(w http.ResponseWriter, req *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if !r.Ready(req.Context()) {
		w.WriteHeader(http.StatusServiceUnavailable)
		return
	}
	w.WriteHeader(http.StatusOK)
}
