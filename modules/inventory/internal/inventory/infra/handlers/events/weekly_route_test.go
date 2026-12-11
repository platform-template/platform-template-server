package events

import (
	"log/slog"
	"testing"
	"uuid"

	"inventory/internal/inventory/domain"
	mealplannerevents "mealplanner/api/events"

	"github.com/distributed-programming-2026/go-sdk/pkg/event"
	"github.com/stretchr/testify/require"
)

func TestWeeklyPlanningRoute(t *testing.T) {
	const monday = "2026-12-07"
	list, operation := uuid.New(), uuid.New()
	for _, tc := range []struct {
		name      string
		week      string
		list      string
		operation string
		extend    bool
		skip      bool
		valid     bool
	}{
		{
			name:  "weekly",
			week:  monday,
			valid: true,
		},
		{
			name:      "purchase retry",
			week:      monday,
			list:      list.String(),
			operation: operation.String(),
			extend:    true,
			valid:     true,
		},
		{
			name:      "legacy skip",
			list:      list.String(),
			operation: operation.String(),
			extend:    true,
			skip:      true,
			valid:     true,
		},
		{
			name: "ambiguous initial",
			week: monday,
			list: list.String(),
		},
		{
			name:      "purchase missing list",
			week:      monday,
			operation: operation.String(),
			extend:    true,
		},
		{
			name:      "purchase missing extend",
			week:      monday,
			operation: operation.String(),
			list:      list.String(),
		},
		{
			name:      "weekly skip",
			week:      monday,
			operation: operation.String(),
			list:      list.String(),
			extend:    true,
			skip:      true,
		},
		{
			name: "invalid monday",
			week: "2026-12-08",
		},
		{
			name: "explicit zero UUID",
			week: monday,
			list: uuid.Nil().String(),
		},
		{
			name: "malformed list",
			week: monday,
			list: "bad",
		},
		{
			name: "missing route",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			allocator := &purchaseAllocator{}
			h := NewHandler(slog.Default(), allocator)
			payload := &mealplannerevents.MealPlanningRequested{
				PlanId:                      uuid.New().String(),
				ItemId:                      uuid.New().String(),
				Revision:                    uuid.New().String(),
				ActorId:                     uuid.New().String(),
				ShoppingListId:              tc.list,
				WeekStart:                   tc.week,
				ReplenishmentOperationId:    tc.operation,
				ExtendReservation:           tc.extend,
				SkipReplenishmentAllocation: tc.skip,
			}
			envelope, err := event.New(t.Context(), mealPlannerProducer, "MealPlanningRequested", payload)
			require.NoError(t, err)
			err = h.Handle(t.Context(), envelope)
			if !tc.valid {
				require.Error(t, err)
				require.Equal(t, uuid.Nil(), allocator.allocation.Revision)
				return
			}
			require.NoError(t, err)
			require.Equal(t, tc.week, allocator.allocation.WeekStart)
			if tc.list == "" {
				require.Equal(t, uuid.Nil(), allocator.allocation.ShoppingListID)
			} else {
				require.Equal(t, list, allocator.allocation.ShoppingListID)
			}
		})
	}
}

func TestTerminalAllocationRoutes(t *testing.T) {
	plan, item, revision, actor := uuid.New().String(), uuid.New().String(), uuid.New().String(), uuid.New().String()
	const monday = "2026-12-07"
	list := uuid.New().String()
	inventories := []string{uuid.New().String()}
	identity, err := allocationIdentity(plan, item, revision, actor, "", monday, inventories)
	require.NoError(t, err)
	require.Equal(t, monday, identity.WeekStart)
	require.Equal(t, uuid.Nil(), identity.ShoppingListID)
	_, err = allocationIdentity(plan, item, revision, actor, list, monday, inventories)
	require.ErrorIs(t, err, domain.ErrInvalidAllocation)
	_, err = allocationIdentity(plan, item, revision, actor, "", "", inventories)
	require.ErrorIs(t, err, domain.ErrInvalidAllocation)
	_, err = allocationIdentity(plan, item, revision, actor, "", "2026-12-08", inventories)
	require.ErrorIs(t, err, domain.ErrInvalidAllocation)
	identity, err = allocationIdentity(plan, item, revision, actor, list, "", inventories)
	require.NoError(t, err)
	require.Equal(t, list, identity.EventShoppingListID())
}
