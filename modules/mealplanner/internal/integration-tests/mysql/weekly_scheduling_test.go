package mysql_tests

import (
	"context"
	"testing"
	"time"
	"uuid"

	"mealplanner/internal/mealplanner/app"
	"mealplanner/internal/mealplanner/domain"

	"github.com/stretchr/testify/require"
)

type weeklyShoppingStub struct {
	lists map[string]uuid.UUID
	err   error
	calls int
}

func (s *weeklyShoppingStub) CheckEditor(context.Context, uuid.UUID, uuid.UUID) error {
	return domain.ErrResourceAccessDenied
}

func (s *weeklyShoppingStub) EnsureWeeklyList(
	_ context.Context,
	_, planID uuid.UUID,
	week string,
) (uuid.UUID, error) {
	s.calls++
	if s.err != nil {
		return uuid.Nil(), s.err
	}
	key := planID.String() + "/" + week
	if s.lists[key] == uuid.Nil() {
		s.lists[key] = uuid.New()
	}
	return s.lists[key], nil
}

func weeklyFixture(t *testing.T) (*app.Service, *weeklyShoppingStub, uuid.UUID, app.ScheduleInput) {
	t.Helper()
	f := newFixture(t)
	owner := uuid.New()
	shopping := &weeklyShoppingStub{
		lists: make(map[string]uuid.UUID),
	}
	svc := app.NewPlanningService(f.service, app.PlanningDependencies{
		Inventory: fakeInventory{},
		Shopping:  shopping,
		Recipes:   fakeRecipes{},
	})
	plan, err := svc.CreatePlanWithSettings(
		t.Context(), owner, "Weekly", []uuid.UUID{uuid.New()}, "Europe/Vienna",
	)
	require.NoError(t, err)
	input := app.ScheduleInput{
		PlanID:      plan.ID(),
		ScheduledAt: time.Date(2026, 12, 13, 23, 30, 0, 0, time.UTC),
		Kind:        domain.Product,
		ProductID:   uuid.New(),
		Quantity:    10,
	}
	return svc, shopping, owner, input
}

func TestConfiguredPlanSchedulesFromSettings(t *testing.T) {
	svc, shopping, actor, input := weeklyFixture(t)
	ctx := t.Context()
	plan, err := svc.GetPlan(ctx, actor, input.PlanID)
	require.NoError(t, err)

	first, err := svc.Schedule(ctx, actor, input)
	require.NoError(t, err)
	require.Equal(t, plan.InventoryIDs(), first.Data().InventoryIDs)
	require.Equal(t, shopping.lists[input.PlanID.String()+"/2026-12-14"], first.Data().ShoppingListID)

	input.ScheduledAt = input.ScheduledAt.AddDate(0, 0, 2)
	second, err := svc.Schedule(ctx, actor, input)
	require.NoError(t, err)
	require.Equal(t, first.Data().ShoppingListID, second.Data().ShoppingListID)

	input.ScheduledAt = input.ScheduledAt.AddDate(0, 0, 7)
	third, err := svc.Schedule(ctx, actor, input)
	require.NoError(t, err)
	require.NotEqual(t, first.Data().ShoppingListID, third.Data().ShoppingListID)
}

func TestConfiguredPlanRejectsExplicitLinks(t *testing.T) {
	svc, shopping, actor, input := weeklyFixture(t)
	input.InventoryIDs = []uuid.UUID{uuid.New()}
	input.ShoppingListID = uuid.New()
	_, err := svc.Schedule(t.Context(), actor, input)
	require.ErrorIs(t, err, domain.ErrInvalidItem)
	require.Zero(t, shopping.calls)
}

func TestConfiguredPlanCrossWeekMovePreservesSnapshot(t *testing.T) {
	svc, shopping, actor, input := weeklyFixture(t)
	ctx := t.Context()
	item, err := svc.Schedule(ctx, actor, input)
	require.NoError(t, err)
	before := item.Data()
	require.NoError(t, svc.UpdatePlanInventories(ctx, actor, input.PlanID, []uuid.UUID{uuid.New()}))
	nextDate := before.ScheduledAt.AddDate(0, 0, 7)
	require.NoError(t, svc.RescheduleItem(ctx, actor, input.PlanID, before.ID, nextDate))

	pending, err := svc.GetItem(ctx, actor, input.PlanID, before.ID)
	require.NoError(t, err)
	require.Equal(t, domain.Cancelling, pending.Data().State)
	require.Equal(t, before.ShoppingListID, pending.Data().ShoppingListID)
	require.NotNil(t, pending.Data().PendingReplacement)
	replacement := pending.Data().PendingReplacement.Data
	require.Equal(t, before.InventoryIDs, replacement.InventoryIDs)
	require.Equal(t, before.Ingredients, replacement.Ingredients)
	require.Equal(t, nextDate, replacement.ScheduledAt)
	require.NotEqual(t, before.ShoppingListID, replacement.ShoppingListID)
	require.NoError(t, svc.RescheduleItem(ctx, actor, input.PlanID, before.ID, nextDate))
	require.Equal(t, 2, shopping.calls)
	require.ErrorIs(
		t,
		svc.RescheduleItem(ctx, actor, input.PlanID, before.ID, nextDate.Add(time.Hour)),
		domain.ErrConcurrentUpdate,
	)

	for _, participant := range []domain.CancellationParticipant{domain.InventoryParticipant, domain.ShoppingParticipant} {
		require.NoError(t, svc.ConfirmCancellation(ctx, app.CancellationConfirmation{
			ActorID:        actor,
			PlanID:         input.PlanID,
			ItemID:         before.ID,
			Revision:       before.Revision,
			ShoppingListID: before.ShoppingListID,
			Participant:    participant,
		}))
	}
	after, err := svc.GetItem(ctx, actor, input.PlanID, before.ID)
	require.NoError(t, err)
	require.Equal(t, domain.Planning, after.Data().State)
	require.Equal(t, nextDate, after.Data().ScheduledAt)
	require.Equal(t, replacement.ShoppingListID, after.Data().ShoppingListID)
	require.Equal(t, before.InventoryIDs, after.Data().InventoryIDs)
	require.Equal(t, before.Ingredients, after.Data().Ingredients)
	require.NotEqual(t, before.Revision, after.Data().Revision)
}

func TestConfiguredPlanSameWeekMoveDoesNotReplan(t *testing.T) {
	svc, shopping, actor, input := weeklyFixture(t)
	ctx := t.Context()
	item, err := svc.Schedule(ctx, actor, input)
	require.NoError(t, err)
	before := item.Data()
	date := before.ScheduledAt.Add(time.Hour)
	require.NoError(t, svc.RescheduleItem(ctx, actor, input.PlanID, before.ID, date))

	stored, err := svc.GetItem(ctx, actor, input.PlanID, before.ID)
	require.NoError(t, err)
	require.Equal(t, date, stored.Data().ScheduledAt)
	require.Equal(t, before.Revision, stored.Data().Revision)
	require.Equal(t, before.ShoppingListID, stored.Data().ShoppingListID)
	require.Equal(t, 1, shopping.calls)
}

func TestConfiguredPlanDeniedDestinationPreservesMeal(t *testing.T) {
	svc, shopping, actor, input := weeklyFixture(t)
	ctx := t.Context()
	item, err := svc.Schedule(ctx, actor, input)
	require.NoError(t, err)
	before := item.Data()
	shopping.err = domain.ErrResourceAccessDenied

	err = svc.RescheduleItem(ctx, actor, input.PlanID, before.ID, before.ScheduledAt.AddDate(0, 0, 7))
	require.ErrorIs(t, err, domain.ErrResourceAccessDenied)
	stored, err := svc.GetItem(ctx, actor, input.PlanID, before.ID)
	require.NoError(t, err)
	require.Equal(t, before, stored.Data())
}
