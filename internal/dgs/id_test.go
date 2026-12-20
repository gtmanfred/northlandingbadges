package dgs_test

import (
	"testing"

	"github.com/northlanding/badges/internal/dgs"
)

func TestIsRegistrationID(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name string
		in   string
		want bool
	}{
		{"derived id", dgs.RegistrationID("slug", "casey@example.com"), true},
		{"twelve lowercase hex", "0123456789ab", true},
		{"uppercase hex", "0123456789AB", false},
		{"too short", "0123456789a", false},
		{"too long", "0123456789abc", false},
		{"non hex", "0123456789zz", false},
		{"empty", "", false},
		{"path traversal", "../../etc/pw", false},
	} {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if got := dgs.IsRegistrationID(tc.in); got != tc.want {
				t.Errorf("IsRegistrationID(%q) = %v, want %v", tc.in, got, tc.want)
			}
		})
	}
}
