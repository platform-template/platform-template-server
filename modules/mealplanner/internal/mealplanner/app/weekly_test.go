package app

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestWeekStartUsesPlanTimeZone(t *testing.T) {
	for _, tc := range []struct {
		name, instant, zone, want string
	}{
		{
			name:    "UTC Sunday",
			instant: "2026-12-13T23:30:00Z",
			zone:    "UTC",
			want:    "2026-12-07",
		},
		{
			name:    "Vienna Monday",
			instant: "2026-12-13T23:30:00Z",
			zone:    "Europe/Vienna",
			want:    "2026-12-14",
		},
		{
			name:    "Sunday after DST switch",
			instant: "2026-03-29T22:30:00Z",
			zone:    "Europe/Vienna",
			want:    "2026-03-30",
		},
		{
			name:    "Year boundary",
			instant: "2027-01-01T10:00:00Z",
			zone:    "UTC",
			want:    "2026-12-28",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			at, err := time.Parse(time.RFC3339, tc.instant)
			require.NoError(t, err)
			week, err := weekStart(at, tc.zone)
			require.NoError(t, err)
			require.Equal(t, tc.want, week)
		})
	}
}
