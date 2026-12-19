package server_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/northlanding/badges/internal/config"
	"github.com/northlanding/badges/internal/domain"
	"github.com/northlanding/badges/internal/roster"
	"github.com/northlanding/badges/internal/server"
)

const verifyID = "0123456789ab"

type fakeRoster struct {
	entry roster.Entry
	found bool
	err   error
	calls atomic.Int64
}

func (f *fakeRoster) Lookup(context.Context, string) (roster.Entry, bool, error) {
	f.calls.Add(1)
	return f.entry, f.found, f.err
}

var verifyNow = time.Date(2026, 8, 1, 12, 0, 0, 0, time.UTC)

func verifyHandler(t *testing.T, rl server.RosterLookup) http.Handler {
	t.Helper()
	s, err := server.New(server.Options{
		Config: testConfig(t, config.ModeLive),
		Runner: &fakeRunner{},
		Roster: rl,
		Now:    func() time.Time { return verifyNow },
		Log:    quietLogger(),
	})
	if err != nil {
		t.Fatalf("server.New: %v", err)
	}
	return s.Handler()
}

func verifyGET(h http.Handler, id string) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	// No Authorization header on purpose: the endpoint is public.
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/verify/"+id, nil))
	return rec
}

func decodeVerify(t *testing.T, rec *httptest.ResponseRecorder) server.VerifyResponse {
	t.Helper()
	var body server.VerifyResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode %q: %v", rec.Body.String(), err)
	}
	return body
}

func TestVerifyValidRegistrationReturnsName(t *testing.T) {
	t.Parallel()
	fr := &fakeRoster{found: true, entry: roster.Entry{
		Name: "Casey Chains", PassType: domain.PassTypeSeason,
		ExpiresAt: verifyNow.Add(24 * time.Hour),
	}}
	rec := verifyGET(verifyHandler(t, fr), verifyID)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d", rec.Code)
	}
	if got := decodeVerify(t, rec); got.Status != "valid" || got.Name != "Casey Chains" {
		t.Errorf("body = %+v", got)
	}
	if cc := rec.Header().Get("Cache-Control"); cc != "no-store" {
		t.Errorf("Cache-Control = %q, want no-store", cc)
	}
}

func TestVerifyFounderNeverExpires(t *testing.T) {
	t.Parallel()
	fr := &fakeRoster{found: true, entry: roster.Entry{Name: "Casey Chains", PassType: domain.PassTypeFounder}}
	if got := decodeVerify(t, verifyGET(verifyHandler(t, fr), verifyID)); got.Status != "valid" {
		t.Errorf("status = %q, want valid", got.Status)
	}
}

func TestVerifyUnknownRegistrationIsInvalidWithoutName(t *testing.T) {
	t.Parallel()
	rec := verifyGET(verifyHandler(t, &fakeRoster{found: false}), verifyID)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d", rec.Code)
	}
	if got := decodeVerify(t, rec); got.Status != "invalid" {
		t.Errorf("status = %q, want invalid", got.Status)
	}
	if strings.Contains(rec.Body.String(), "name") {
		t.Errorf("invalid body leaks a name field: %s", rec.Body.String())
	}
	if cc := rec.Header().Get("Cache-Control"); cc != "no-store" {
		t.Errorf("Cache-Control = %q, want no-store", cc)
	}
}

func TestVerifyExpiredRegistrationIsInvalid(t *testing.T) {
	t.Parallel()
	fr := &fakeRoster{found: true, entry: roster.Entry{
		Name: "Casey Chains", PassType: domain.PassTypeSeason,
		ExpiresAt: verifyNow.Add(-time.Second),
	}}
	rec := verifyGET(verifyHandler(t, fr), verifyID)

	if got := decodeVerify(t, rec); got.Status != "invalid" || got.Name != "" {
		t.Errorf("body = %+v, want invalid with no name", got)
	}
}

func TestVerifyMalformedIDIsInvalidWithoutTouchingRoster(t *testing.T) {
	t.Parallel()
	for _, id := range []string{"ABC", "0123456789AB", "zzzzzzzzzzzz", "0123456789abc", "x"} {
		fr := &fakeRoster{found: true, entry: roster.Entry{Name: "Should Not Appear"}}
		rec := verifyGET(verifyHandler(t, fr), id)

		if got := decodeVerify(t, rec); got.Status != "invalid" || got.Name != "" {
			t.Errorf("id %q: body = %+v, want invalid", id, got)
		}
		if n := fr.calls.Load(); n != 0 {
			t.Errorf("id %q: roster consulted %d times, want 0", id, n)
		}
	}
}

func TestVerifyRosterUnavailableIs503(t *testing.T) {
	t.Parallel()
	rec := verifyGET(verifyHandler(t, &fakeRoster{err: roster.ErrUnavailable}), verifyID)

	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("status = %d, want 503", rec.Code)
	}
	if got := decodeVerify(t, rec); got.Status != "unavailable" {
		t.Errorf("status = %q, want unavailable", got.Status)
	}
}

func TestVerifyUnexpectedRosterErrorIs503(t *testing.T) {
	t.Parallel()
	rec := verifyGET(verifyHandler(t, &fakeRoster{err: errors.New("boom")}), verifyID)
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("status = %d, want 503", rec.Code)
	}
}

func TestVerifyWithoutRosterConfiguredIs503(t *testing.T) {
	t.Parallel()
	rec := verifyGET(verifyHandler(t, nil), verifyID)
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("status = %d, want 503", rec.Code)
	}
	if got := decodeVerify(t, rec); got.Status != "unavailable" {
		t.Errorf("status = %q, want unavailable", got.Status)
	}
}
