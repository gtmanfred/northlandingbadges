package roster_test

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"sync"
	"testing"
	"time"

	"github.com/northlanding/badges/internal/domain"
	"github.com/northlanding/badges/internal/roster"
)

const (
	idCasey = "0123456789ab"
	idRobin = "ba9876543210"
)

func mustNY(t *testing.T) *time.Location {
	t.Helper()
	loc, err := time.LoadLocation("America/New_York")
	if err != nil {
		t.Fatalf("LoadLocation: %v", err)
	}
	return loc
}

type fakeFetcher struct {
	mu         sync.Mutex
	calls      int
	candidates []domain.Candidate
	errs       []error
	block      chan struct{} // when non-nil, Fetch waits for it to close
}

func (f *fakeFetcher) Fetch(context.Context) ([]domain.Candidate, []error) {
	f.mu.Lock()
	f.calls++
	cands, errs, block := f.candidates, f.errs, f.block
	f.mu.Unlock()
	if block != nil {
		<-block
	}
	return cands, errs
}

func (f *fakeFetcher) set(cands []domain.Candidate, errs []error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.candidates, f.errs = cands, errs
}

func (f *fakeFetcher) count() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.calls
}

type clock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *clock) now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.t
}

func (c *clock) advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.t = c.t.Add(d)
}

func seasonCand(id, name string, loc *time.Location) domain.Candidate {
	return domain.Candidate{
		Registration: domain.Registration{
			ID: id, Name: name, Email: id + "@example.com", RawPassType: "MEM",
			PurchasedAt: time.Date(2026, 4, 1, 8, 0, 0, 0, loc), SeasonYear: 2026,
		},
		PassType: domain.PassTypeSeason,
	}
}

func founderCand(id, name string, loc *time.Location) domain.Candidate {
	c := seasonCand(id, name, loc)
	c.PassType = domain.PassTypeFounder
	return c
}

func newRoster(t *testing.T, cands ...domain.Candidate) (*roster.Roster, *fakeFetcher, *clock) {
	t.Helper()
	f := &fakeFetcher{candidates: cands}
	c := &clock{t: time.Date(2026, 8, 1, 12, 0, 0, 0, mustNY(t))}
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	return roster.New(f, mustNY(t), 5*time.Minute, log).WithClock(c.now), f, c
}

func TestLookupFindsRegistration(t *testing.T) {
	t.Parallel()
	loc := mustNY(t)
	r, _, _ := newRoster(t, seasonCand(idCasey, "Casey Chains", loc))

	entry, ok, err := r.Lookup(context.Background(), idCasey)
	if err != nil || !ok {
		t.Fatalf("Lookup = (%+v, %v, %v), want a hit", entry, ok, err)
	}
	if entry.Name != "Casey Chains" || entry.PassType != domain.PassTypeSeason {
		t.Errorf("entry = %+v", entry)
	}
	if want := time.Date(2026, 12, 31, 23, 59, 59, 0, loc); !entry.ExpiresAt.Equal(want) {
		t.Errorf("ExpiresAt = %s, want %s", entry.ExpiresAt, want)
	}
}

func TestFounderEntryNeverExpires(t *testing.T) {
	t.Parallel()
	loc := mustNY(t)
	r, _, _ := newRoster(t, founderCand(idCasey, "Casey Chains", loc))

	entry, ok, err := r.Lookup(context.Background(), idCasey)
	if err != nil || !ok {
		t.Fatalf("Lookup = (%+v, %v, %v)", entry, ok, err)
	}
	if !entry.ExpiresAt.IsZero() {
		t.Errorf("founder ExpiresAt = %s, want zero", entry.ExpiresAt)
	}
}

func TestLookupUnknownIDIsNotFoundWithoutError(t *testing.T) {
	t.Parallel()
	r, _, _ := newRoster(t, seasonCand(idCasey, "Casey Chains", mustNY(t)))

	_, ok, err := r.Lookup(context.Background(), idRobin)
	if err != nil || ok {
		t.Fatalf("Lookup = (_, %v, %v), want (_, false, nil)", ok, err)
	}
}

func TestEmptyRosterWithoutErrorsIsAValidSnapshot(t *testing.T) {
	t.Parallel()
	r, _, _ := newRoster(t)

	_, ok, err := r.Lookup(context.Background(), idCasey)
	if err != nil || ok {
		t.Fatalf("Lookup = (_, %v, %v), want (_, false, nil) for an empty but successful export", ok, err)
	}
}

func TestSnapshotIsReusedWithinTTL(t *testing.T) {
	t.Parallel()
	r, f, c := newRoster(t, seasonCand(idCasey, "Casey Chains", mustNY(t)))
	ctx := context.Background()

	for i := 0; i < 3; i++ {
		if _, _, err := r.Lookup(ctx, idCasey); err != nil {
			t.Fatalf("Lookup: %v", err)
		}
	}
	if got := f.count(); got != 1 {
		t.Fatalf("fetches within TTL = %d, want 1", got)
	}

	c.advance(5*time.Minute + time.Second)
	if _, _, err := r.Lookup(ctx, idCasey); err != nil {
		t.Fatalf("Lookup after TTL: %v", err)
	}
	if got := f.count(); got != 2 {
		t.Fatalf("fetches after TTL = %d, want 2", got)
	}
}

func TestRegistrationRemovedUpstreamDisappearsAfterRefresh(t *testing.T) {
	t.Parallel()
	loc := mustNY(t)
	r, f, c := newRoster(t, seasonCand(idCasey, "Casey Chains", loc), seasonCand(idRobin, "Robin Rollaway", loc))
	ctx := context.Background()

	if _, ok, _ := r.Lookup(ctx, idCasey); !ok {
		t.Fatal("setup: Casey should be present")
	}
	f.set([]domain.Candidate{seasonCand(idRobin, "Robin Rollaway", loc)}, nil)
	c.advance(6 * time.Minute)

	if _, ok, err := r.Lookup(ctx, idCasey); err != nil || ok {
		t.Fatalf("Casey after removal = (_, %v, %v), want not found", ok, err)
	}
	if _, ok, _ := r.Lookup(ctx, idRobin); !ok {
		t.Error("Robin should remain")
	}
}

func TestRefreshFailureServesStaleSnapshot(t *testing.T) {
	t.Parallel()
	r, f, c := newRoster(t, seasonCand(idCasey, "Casey Chains", mustNY(t)))
	ctx := context.Background()

	if _, ok, _ := r.Lookup(ctx, idCasey); !ok {
		t.Fatal("setup: expected a hit")
	}
	f.set(nil, []error{errors.New("dgs down")})
	c.advance(6 * time.Minute)

	entry, ok, err := r.Lookup(ctx, idCasey)
	if err != nil || !ok || entry.Name != "Casey Chains" {
		t.Fatalf("stale Lookup = (%+v, %v, %v), want the old snapshot", entry, ok, err)
	}
}

func TestNoSnapshotAndRefreshFailureIsUnavailable(t *testing.T) {
	t.Parallel()
	r, f, _ := newRoster(t)
	f.set(nil, []error{errors.New("dgs down")})

	_, _, err := r.Lookup(context.Background(), idCasey)
	if !errors.Is(err, roster.ErrUnavailable) {
		t.Fatalf("err = %v, want ErrUnavailable", err)
	}
}

func TestFailureBackoffAvoidsHammeringUpstream(t *testing.T) {
	t.Parallel()
	r, f, c := newRoster(t)
	f.set(nil, []error{errors.New("dgs down")})
	ctx := context.Background()

	_, _, _ = r.Lookup(ctx, idCasey)
	_, _, _ = r.Lookup(ctx, idCasey)
	if got := f.count(); got != 1 {
		t.Fatalf("fetches during backoff = %d, want 1", got)
	}

	c.advance(31 * time.Second)
	_, _, _ = r.Lookup(ctx, idCasey)
	if got := f.count(); got != 2 {
		t.Fatalf("fetches after backoff = %d, want 2", got)
	}
}

func TestRowErrorsDoNotBlockTheSnapshot(t *testing.T) {
	t.Parallel()
	r, f, _ := newRoster(t, seasonCand(idCasey, "Casey Chains", mustNY(t)))
	f.set(f.candidates, []error{errors.New("row 7: missing email")})

	if _, ok, err := r.Lookup(context.Background(), idCasey); err != nil || !ok {
		t.Fatalf("Lookup = (_, %v, %v), want a hit despite a bad row", ok, err)
	}
}

func TestConcurrentLookupsShareOneFetch(t *testing.T) {
	t.Parallel()
	r, f, _ := newRoster(t, seasonCand(idCasey, "Casey Chains", mustNY(t)))
	f.block = make(chan struct{})

	var wg sync.WaitGroup
	for i := 0; i < 10; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, ok, err := r.Lookup(context.Background(), idCasey); err != nil || !ok {
				t.Errorf("Lookup = (_, %v, %v)", ok, err)
			}
		}()
	}
	deadline := time.Now().Add(2 * time.Second)
	for f.count() == 0 && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	close(f.block)
	wg.Wait()

	if got := f.count(); got != 1 {
		t.Fatalf("fetches = %d, want 1 shared refresh", got)
	}
}

func TestDuplicateIDKeepsTheLongestLivedEntry(t *testing.T) {
	t.Parallel()
	loc := mustNY(t)
	for name, cands := range map[string][]domain.Candidate{
		"season then founder": {seasonCand(idCasey, "Casey Chains", loc), founderCand(idCasey, "Casey Chains", loc)},
		"founder then season": {founderCand(idCasey, "Casey Chains", loc), seasonCand(idCasey, "Casey Chains", loc)},
	} {
		cands := cands
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			r, _, _ := newRoster(t, cands...)
			entry, ok, err := r.Lookup(context.Background(), idCasey)
			if err != nil || !ok {
				t.Fatalf("Lookup = (_, %v, %v)", ok, err)
			}
			if entry.PassType != domain.PassTypeFounder || !entry.ExpiresAt.IsZero() {
				t.Errorf("entry = %+v, want the founder entry", entry)
			}
		})
	}
}

func TestEntryValidAt(t *testing.T) {
	t.Parallel()
	exp := time.Date(2026, 12, 31, 23, 59, 59, 0, time.UTC)
	for _, tc := range []struct {
		name  string
		entry roster.Entry
		at    time.Time
		want  bool
	}{
		{"never expires", roster.Entry{}, exp.AddDate(50, 0, 0), true},
		{"before expiry", roster.Entry{ExpiresAt: exp}, exp.Add(-time.Hour), true},
		{"at expiry", roster.Entry{ExpiresAt: exp}, exp, true},
		{"after expiry", roster.Entry{ExpiresAt: exp}, exp.Add(time.Second), false},
	} {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if got := tc.entry.ValidAt(tc.at); got != tc.want {
				t.Errorf("ValidAt = %v, want %v", got, tc.want)
			}
		})
	}
}

// panicOnceFetcher panics on its first call and serves candidates afterwards.
type panicOnceFetcher struct {
	mu         sync.Mutex
	calls      int
	candidates []domain.Candidate
}

func (f *panicOnceFetcher) Fetch(context.Context) ([]domain.Candidate, []error) {
	f.mu.Lock()
	f.calls++
	first := f.calls == 1
	f.mu.Unlock()
	if first {
		panic("fetcher blew up")
	}
	return f.candidates, nil
}

func TestFetchPanicDoesNotWedgeLaterLookups(t *testing.T) {
	t.Parallel()
	loc := mustNY(t)
	f := &panicOnceFetcher{candidates: []domain.Candidate{seasonCand(idCasey, "Casey Chains", loc)}}
	c := &clock{t: time.Date(2026, 8, 1, 12, 0, 0, 0, loc)}
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	r := roster.New(f, loc, 5*time.Minute, log).WithClock(c.now)

	func() {
		defer func() {
			if recover() == nil {
				t.Fatal("expected the fetcher panic to propagate")
			}
		}()
		_, _, _ = r.Lookup(context.Background(), idCasey)
	}()

	c.advance(31 * time.Second)
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	done := make(chan error, 1)
	go func() {
		_, found, err := r.Lookup(ctx, idCasey)
		if err == nil && !found {
			err = errors.New("registration not found")
		}
		done <- err
	}()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("Lookup after panic: %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("Lookup hung after a fetcher panic")
	}
}
