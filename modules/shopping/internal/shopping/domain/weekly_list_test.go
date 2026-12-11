package domain

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestWeeklyListName(t *testing.T) {
	tests := map[string]string{
		"2026-12-07": "Покупки на 07.12–13.12.2026",
		"2026-12-28": "Покупки на 28.12.2026–03.01.2027",
		"2026-11-30": "Покупки на 30.11–06.12.2026",
	}
	for date, expected := range tests {
		t.Run(date, func(t *testing.T) {
			name, err := WeeklyListName(date)
			require.NoError(t, err)
			require.Equal(t, expected, name)
		})
	}
}

func TestWeeklyListNameRejectsInvalidMonday(t *testing.T) {
	for _, date := range []string{
		"", "2026-12-08", "2026-12-7", "2026-02-30", "2026-12-07T00:00:00Z",
		" 2026-12-07", "0001-01-01",
	} {
		t.Run(date, func(t *testing.T) {
			_, err := WeeklyListName(date)
			require.ErrorIs(t, err, ErrInvalidList)
		})
	}
}
