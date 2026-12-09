package requestid

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestValid(t *testing.T) {
	for _, id := range []string{"client-42", "A request /+=", New(), strings.Repeat("X", MaxLength)} {
		require.True(t, Valid(id), "%q", id)
		require.Equal(t, id, ID(With(t.Context(), id)))
	}
	for _, id := range []string{"", " ", " leading", "trailing ", "a\tb", "a\nb", "a\x00b", "é", strings.Repeat("X", MaxLength+1)} {
		require.False(t, Valid(id), "%q", id)
		require.Empty(t, ID(With(t.Context(), id)))
	}
}
