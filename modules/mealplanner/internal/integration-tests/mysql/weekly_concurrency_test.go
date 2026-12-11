package mysql_tests

import (
	"testing"
	"uuid"

	"mealplanner/internal/mealplanner/domain"

	"github.com/distributed-programming-2026/go-sdk/pkg/event"
	"github.com/stretchr/testify/require"
)

func TestWeeklyBindingAndAllocationCanCommitConcurrently(t *testing.T) {
	f := weeklyFixture(t)
	data := f.schedule(t)
	listID := uuid.New()
	binding, err := event.New(t.Context(), "shopping", "WeeklyShortagesRecorded", f.binding(data, listID))
	require.NoError(t, err)
	allocation, err := event.New(t.Context(), "inventory", "AllocationCompleted", f.allocation(data, false))
	require.NoError(t, err)

	start := make(chan struct{})
	results := make(chan error, 2)
	for _, envelope := range []event.Envelope{
		binding,
		allocation,
	} {
		go func() {
			<-start
			results <- f.inbox.Handle(t.Context(), envelope)
		}()
	}
	close(start)
	for range 2 {
		require.NoError(t, <-results)
	}

	stored := f.stored(t, data)
	require.Equal(t, domain.Missing, stored.State)
	require.Equal(t, listID, stored.ShoppingListID)
	require.Equal(t, data.Ingredients, stored.Shortages)
	require.Equal(t, firstWeek, stored.WeekStart)
}
