// Package roster keeps a short-lived, in-memory snapshot of the DiscGolfScene
// registration export so the public verify endpoint can answer "is this
// registration still valid?" without logging in to DiscGolfScene on every scan.
//
// DiscGolfScene stays the source of truth: a registration that disappears from
// the export disappears from the snapshot on the next refresh. The snapshot is
// per process, so a scaled-to-zero machine pays one export on its first scan.
package roster

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/northlanding/badges/internal/domain"
	"github.com/northlanding/badges/internal/expiry"
)

// ErrUnavailable means no snapshot exists and the first refresh failed, so the
// roster cannot answer at all. It is deliberately distinct from "not found": a
// DiscGolfScene outage must never turn a valid member red.
var ErrUnavailable = errors.New("roster: no snapshot available")

const (
	// refreshTimeout bounds one login-and-export round trip. It is detached from
	// the triggering request so one impatient client cannot fail the refresh that
	// every concurrent scan is waiting on.
	refreshTimeout = 90 * time.Second
	// failureBackoff is how long after a failed refresh the roster stops trying,
	// so a DiscGolfScene outage does not make every scan wait on a doomed fetch.
	failureBackoff = 30 * time.Second
	// defaultTTL applies when New is given a non-positive TTL.
	defaultTTL = 5 * time.Minute
)

// Fetcher downloads the current export, already parsed and classified. It has the
// same shape as poll.Fetcher, and *dgs.ExportClient satisfies both.
type Fetcher interface {
	Fetch(ctx context.Context) ([]domain.Candidate, []error)
}

// Entry is what the roster knows about one registration.
type Entry struct {
	Name     string
	PassType domain.PassType
	// ExpiresAt is the end of the badge's validity. The zero time means it never
	// expires (founder badges).
	ExpiresAt time.Time
}

// ValidAt reports whether the badge is still good at t.
func (e Entry) ValidAt(t time.Time) bool {
	return e.ExpiresAt.IsZero() || !t.After(e.ExpiresAt)
}

// Roster is the cached export. Use New.
type Roster struct {
	fetcher Fetcher
	loc     *time.Location
	ttl     time.Duration
	log     *slog.Logger
	now     func() time.Time

	mu         sync.Mutex
	snap       map[string]Entry
	haveSnap   bool
	fetchedAt  time.Time
	retryAfter time.Time
	inflight   *refresh
}

// refresh is one in-flight export that concurrent lookups wait on.
type refresh struct{ done chan struct{} }

// New builds a Roster. loc is the club timezone used for expiry arithmetic; a
// non-positive ttl means five minutes.
func New(f Fetcher, loc *time.Location, ttl time.Duration, log *slog.Logger) *Roster {
	if loc == nil {
		loc = time.UTC
	}
	if ttl <= 0 {
		ttl = defaultTTL
	}
	if log == nil {
		log = slog.Default()
	}
	return &Roster{fetcher: f, loc: loc, ttl: ttl, log: log, now: time.Now}
}

// WithClock replaces the time source. Tests use it to step past the TTL.
func (r *Roster) WithClock(now func() time.Time) *Roster {
	r.now = now
	return r
}

// Lookup returns the entry for a registration ID, refreshing the snapshot first
// when it is older than the TTL.
//
// found is false when the snapshot has no such registration. err is
// ErrUnavailable only when there is no snapshot at all. If a refresh fails but an
// older snapshot exists, that snapshot is served and the failure is only logged.
func (r *Roster) Lookup(ctx context.Context, id string) (entry Entry, found bool, err error) {
	r.ensureFresh(ctx)

	r.mu.Lock()
	defer r.mu.Unlock()
	if !r.haveSnap {
		return Entry{}, false, ErrUnavailable
	}
	entry, found = r.snap[id]
	return entry, found, nil
}

// ensureFresh refreshes the snapshot if it is stale and nobody else already is.
func (r *Roster) ensureFresh(ctx context.Context) {
	r.mu.Lock()
	now := r.now()
	if r.haveSnap && now.Sub(r.fetchedAt) < r.ttl {
		r.mu.Unlock()
		return
	}
	if now.Before(r.retryAfter) {
		r.mu.Unlock()
		return
	}
	if call := r.inflight; call != nil {
		r.mu.Unlock()
		select {
		case <-call.done:
		case <-ctx.Done():
		}
		return
	}
	call := &refresh{done: make(chan struct{})}
	r.inflight = call
	r.mu.Unlock()

	// A panic in the fetcher is treated as a failed refresh: state is cleaned up
	// (so later lookups do not wait on a call that will never finish) and the
	// panic then propagates so the HTTP server still recovers the request.
	var (
		snap      map[string]Entry
		err       error
		completed bool
	)
	defer func() {
		r.mu.Lock()
		if !completed {
			err = errors.New("roster: refresh panicked")
		}
		if err != nil {
			r.retryAfter = r.now().Add(failureBackoff)
			r.log.Error("roster refresh failed", "error", err, "serving_stale", r.haveSnap)
		} else {
			r.snap = snap
			r.haveSnap = true
			r.fetchedAt = r.now()
			r.retryAfter = time.Time{}
		}
		r.inflight = nil
		r.mu.Unlock()
		close(call.done)
	}()
	snap, err = r.fetch(ctx)
	completed = true
}

// fetch downloads the export and indexes it by registration ID.
func (r *Roster) fetch(ctx context.Context) (map[string]Entry, error) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), refreshTimeout)
	defer cancel()

	candidates, errs := r.fetcher.Fetch(ctx)
	// An export that yielded nothing but errors is a failure, not an empty roster.
	if len(candidates) == 0 && len(errs) > 0 {
		return nil, fmt.Errorf("roster: refresh failed: %w", errors.Join(errs...))
	}
	for _, err := range errs {
		r.log.Warn("roster export row warning", "error", err)
	}

	snap := make(map[string]Entry, len(candidates))
	for _, c := range candidates {
		reg := c.Registration
		expires, err := expiry.Calculate(c.PassType, reg.PurchasedAt, reg.SeasonYear, r.loc)
		if err != nil {
			r.log.Warn("roster skipped registration", "registration_id", reg.ID, "error", err)
			continue
		}
		next := Entry{Name: reg.Name, PassType: c.PassType, ExpiresAt: expires}
		// One person can appear twice (same email, two divisions). Keep whichever
		// badge lives longest so a re-registration never hides a founder badge.
		if prev, ok := snap[reg.ID]; ok && !outlives(next, prev) {
			continue
		}
		snap[reg.ID] = next
	}
	return snap, nil
}

// outlives reports whether a stays valid strictly longer than b.
func outlives(a, b Entry) bool {
	switch {
	case a.ExpiresAt.IsZero():
		return !b.ExpiresAt.IsZero()
	case b.ExpiresAt.IsZero():
		return false
	default:
		return a.ExpiresAt.After(b.ExpiresAt)
	}
}
