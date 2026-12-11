package domain

import (
	"testing"
	"uuid"

	"github.com/stretchr/testify/require"
)

func TestAllocationRoutes(t *testing.T) {
	list := uuid.New()
	const monday = "2026-12-07"
	require.True(t, ValidAllocationRoute(list, "", false))
	require.True(t, ValidAllocationRoute(list, "", true))
	require.True(t, ValidAllocationRoute(uuid.Nil(), monday, false))
	require.True(t, ValidAllocationRoute(list, monday, true))
	require.False(t, ValidAllocationRoute(uuid.Nil(), "", false))
	require.False(t, ValidAllocationRoute(list, monday, false))
	require.False(t, ValidAllocationRoute(uuid.Nil(), monday, true))
	for _, invalid := range []string{"2026-12-08", "2026-12-7", "2026-02-30", "2026-12-07T00:00:00Z", "0000-01-03", "0001-01-01", "9999-12-27"} {
		require.False(t, ValidAllocationRoute(uuid.Nil(), invalid, false), invalid)
	}
}
