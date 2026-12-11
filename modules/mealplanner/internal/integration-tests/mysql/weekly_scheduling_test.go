package mysql_tests

import (
	"context"
	"log/slog"
	"testing"
	"time"
	"uuid"

	inventoryevents "inventory/api/events"
	mealplannerevents "mealplanner/api/events"
	"mealplanner/internal/mealplanner/app"
	"mealplanner/internal/mealplanner/domain"
	handler "mealplanner/internal/mealplanner/infra/handlers/events"
	notificationsevents "notifications/api/events"
	shoppingevents "shopping/api/events"

	"github.com/distributed-programming-2026/go-sdk/pkg/event"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/proto"
)

const (
	firstWeek = "2026-12-14"
	nextWeek  = "2026-12-21"
)

type weeklyShoppingStub struct{ calls int }

func (s *weeklyShoppingStub) CheckEditor(context.Context, uuid.UUID, uuid.UUID) error {
	s.calls++
	return domain.ErrResourceAccessDenied
}

type weeklyTestFixture struct {
	fixture
	svc      *app.Service
	shopping *weeklyShoppingStub
	actor    uuid.UUID
	input    app.ScheduleInput
	inbox    event.Handler
}

func weeklyFixture(t *testing.T) weeklyTestFixture {
	t.Helper()
	f := newFixture(t)
	owner := uuid.New()
	shopping := &weeklyShoppingStub{}
	svc := app.NewPlanningService(f.service, app.PlanningDependencies{
		Inventory: fakeInventory{},
		Shopping:  shopping,
		Recipes:   fakeRecipes{},
	})
	plan, err := svc.CreatePlanWithSettings(
		t.Context(), owner, "Weekly", []uuid.UUID{uuid.New()}, "Europe/Vienna",
	)
	require.NoError(t, err)
	inbox, err := handler.WithInbox(handler.NewHandler(slog.Default(), svc), f.unit, "weekly-test")
	require.NoError(t, err)
	return weeklyTestFixture{
		fixture:  f,
		svc:      svc,
		shopping: shopping,
		actor:    owner,
		input: app.ScheduleInput{
			PlanID:      plan.ID(),
			ScheduledAt: time.Date(2026, 12, 13, 23, 30, 0, 0, time.UTC),
			Kind:        domain.Product,
			ProductID:   uuid.New(),
			Quantity:    10,
		},
		inbox: inbox,
	}
}

func (f weeklyTestFixture) schedule(t *testing.T) domain.ItemData {
	t.Helper()
	item, err := f.svc.Schedule(t.Context(), f.actor, f.input)
	require.NoError(t, err)
	return item.Data()
}

func (f weeklyTestFixture) stored(t *testing.T, data domain.ItemData) domain.ItemData {
	t.Helper()
	item, err := f.svc.GetItem(t.Context(), f.actor, data.PlanID, data.ID)
	require.NoError(t, err)
	return item.Data()
}

func (f weeklyTestFixture) deliver(t *testing.T, producer, kind string, payload proto.Message) {
	t.Helper()
	envelope, err := event.New(t.Context(), producer, kind, payload)
	require.NoError(t, err)
	require.NoError(t, f.inbox.Handle(t.Context(), envelope))
	require.NoError(t, f.inbox.Handle(t.Context(), envelope))
}

func (f weeklyTestFixture) outbox(t *testing.T, kind string) []event.Envelope {
	t.Helper()
	rows, err := f.client.QueryContext(
		t.Context(),
		"test.weekly.outbox",
		"SELECT payload FROM event_outbox ORDER BY id",
	)
	require.NoError(t, err)
	defer rows.Close()
	var events []event.Envelope
	for rows.Next() {
		var raw []byte
		require.NoError(t, rows.Scan(&raw))
		envelope, err := event.Unmarshal(raw)
		require.NoError(t, err)
		if envelope.Type() == kind {
			events = append(events, envelope)
		}
	}
	require.NoError(t, rows.Err())
	return events
}

func (f weeklyTestFixture) binding(data domain.ItemData, listID uuid.UUID) *shoppingevents.WeeklyShortagesRecorded {
	return &shoppingevents.WeeklyShortagesRecorded{
		PlanId:         data.PlanID.String(),
		ItemId:         data.ID.String(),
		Revision:       data.Revision.String(),
		ActorId:        f.actor.String(),
		WeekStart:      data.WeekStart,
		ShoppingListId: listID.String(),
	}
}

func (f weeklyTestFixture) allocation(data domain.ItemData, ready bool) *inventoryevents.AllocationCompleted {
	payload := &inventoryevents.AllocationCompleted{
		PlanId:         data.PlanID.String(),
		ItemId:         data.ID.String(),
		Revision:       data.Revision.String(),
		ActorId:        f.actor.String(),
		WeekStart:      data.WeekStart,
		ShoppingListId: data.EventShoppingListID(),
		ResultVersion:  1,
	}
	ingredient := data.Ingredients[0]
	if ready {
		payload.Allocations = []*inventoryevents.AllocationLine{
			{
				InventoryId:   data.InventoryIDs[0].String(),
				ReservationId: uuid.New().String(),
				ProductId:     ingredient.ProductID.String(),
				Quantity:      ingredient.Quantity,
			},
		}
	} else {
		payload.Shortages = []*inventoryevents.ReservationLine{
			{
				ProductId: ingredient.ProductID.String(),
				Quantity:  ingredient.Quantity,
			},
		}
	}
	return payload
}

func TestConfiguredPlanSchedulesFromSettings(t *testing.T) {
	f := weeklyFixture(t)
	plan, err := f.svc.GetPlan(t.Context(), f.actor, f.input.PlanID)
	require.NoError(t, err)

	for _, days := range []int{0, 2, 9} {
		input := f.input
		input.ScheduledAt = input.ScheduledAt.AddDate(0, 0, days)
		item, err := f.svc.Schedule(t.Context(), f.actor, input)
		require.NoError(t, err)
		data := f.stored(t, item.Data())
		want := firstWeek
		if days == 9 {
			want = nextWeek
		}
		require.Equal(t, want, data.WeekStart)
		require.Equal(t, plan.InventoryIDs(), data.InventoryIDs)
		require.Equal(t, uuid.Nil(), data.ShoppingListID)
	}
	require.Zero(t, f.shopping.calls)
	requests := f.outbox(t, "MealPlanningRequested")
	require.Len(t, requests, 3)
	for index, envelope := range requests {
		var payload mealplannerevents.MealPlanningRequested
		require.NoError(t, envelope.UnmarshalPayload(&payload))
		require.Equal(t, []string{firstWeek, firstWeek, nextWeek}[index], payload.WeekStart)
		require.Empty(t, payload.ShoppingListId)
	}
}

func TestConfiguredPlanRejectsExplicitLinks(t *testing.T) {
	f := weeklyFixture(t)
	f.input.InventoryIDs = []uuid.UUID{uuid.New()}
	f.input.ShoppingListID = uuid.New()
	_, err := f.svc.Schedule(t.Context(), f.actor, f.input)
	require.ErrorIs(t, err, domain.ErrInvalidItem)
	require.Zero(t, f.shopping.calls)
}

func TestConfiguredPlanCrossWeekMovePreservesSnapshot(t *testing.T) {
	f := weeklyFixture(t)
	ctx := t.Context()
	before := f.schedule(t)
	listID := uuid.New()
	f.deliver(t, "shopping", "WeeklyShortagesRecorded", f.binding(before, listID))
	require.NoError(t, f.svc.UpdatePlanInventories(ctx, f.actor, before.PlanID, []uuid.UUID{uuid.New()}))
	nextDate := before.ScheduledAt.AddDate(0, 0, 7)
	require.NoError(t, f.svc.RescheduleItem(ctx, f.actor, before.PlanID, before.ID, nextDate))

	pending := f.stored(t, before)
	require.Equal(t, domain.Cancelling, pending.State)
	require.Equal(t, firstWeek, pending.WeekStart)
	require.Equal(t, listID, pending.ShoppingListID)
	require.NotNil(t, pending.PendingReplacement)
	replacement := pending.PendingReplacement.Data
	require.Equal(t, before.InventoryIDs, replacement.InventoryIDs)
	require.Equal(t, before.Ingredients, replacement.Ingredients)
	require.Equal(t, nextDate, replacement.ScheduledAt)
	require.Equal(t, nextWeek, replacement.WeekStart)
	require.Equal(t, uuid.Nil(), replacement.ShoppingListID)
	require.NoError(t, f.svc.RescheduleItem(ctx, f.actor, before.PlanID, before.ID, nextDate))
	require.ErrorIs(
		t,
		f.svc.RescheduleItem(ctx, f.actor, before.PlanID, before.ID, nextDate.Add(time.Hour)),
		domain.ErrConcurrentUpdate,
	)
	cancellations := f.outbox(t, "MealCancellationRequested")
	require.Len(t, cancellations, 1)
	var cancellation mealplannerevents.MealCancellationRequested
	require.NoError(t, cancellations[0].UnmarshalPayload(&cancellation))
	require.Equal(t, firstWeek, cancellation.WeekStart)
	require.Empty(t, cancellation.ShoppingListId)
	f.confirmCancellation(t, before)
	after := f.stored(t, before)
	require.Equal(t, domain.Planning, after.State)
	require.Equal(t, nextDate, after.ScheduledAt)
	require.Equal(t, nextWeek, after.WeekStart)
	require.Equal(t, uuid.Nil(), after.ShoppingListID)
	require.Equal(t, before.InventoryIDs, after.InventoryIDs)
	require.Equal(t, before.Ingredients, after.Ingredients)
	require.NotEqual(t, before.Revision, after.Revision)
	require.Zero(t, f.shopping.calls)
	f.deliver(t, "shopping", "WeeklyShortagesRecorded", f.binding(before, listID))
	f.deliver(t, "inventory", "AllocationCompleted", f.allocation(before, false))
	require.Equal(t, after, f.stored(t, before))
	requests := f.outbox(t, "MealPlanningRequested")
	require.Len(t, requests, 2)
	var request mealplannerevents.MealPlanningRequested
	require.NoError(t, requests[1].UnmarshalPayload(&request))
	require.Equal(t, nextWeek, request.WeekStart)
	require.Empty(t, request.ShoppingListId)
	require.Equal(t, after.Revision.String(), request.Revision)
}

func (f weeklyTestFixture) confirmCancellation(t *testing.T, before domain.ItemData) {
	t.Helper()
	f.deliver(t, "inventory", "AllocationCancelled", &inventoryevents.AllocationCancelled{
		PlanId:         before.PlanID.String(),
		ItemId:         before.ID.String(),
		Revision:       before.Revision.String(),
		ActorId:        f.actor.String(),
		WeekStart:      before.WeekStart,
		ShoppingListId: before.EventShoppingListID(),
	})
	stored := f.stored(t, before)
	require.Equal(t, domain.Cancelling, stored.State)
	require.True(t, stored.InventoryCancellationConfirmed)
	require.False(t, stored.ShoppingCancellationConfirmed)
	f.deliver(t, "shopping", "ShortagesCancelled", &shoppingevents.ShortagesCancelled{
		PlanId:         before.PlanID.String(),
		ItemId:         before.ID.String(),
		Revision:       before.Revision.String(),
		ActorId:        f.actor.String(),
		WeekStart:      before.WeekStart,
		ShoppingListId: before.EventShoppingListID(),
	})
}

func TestConfiguredPlanSameWeekMoveDoesNotReplan(t *testing.T) {
	f := weeklyFixture(t)
	before := f.schedule(t)
	date := before.ScheduledAt.Add(time.Hour)
	require.NoError(t, f.svc.RescheduleItem(t.Context(), f.actor, before.PlanID, before.ID, date))
	stored := f.stored(t, before)
	require.Equal(t, date, stored.ScheduledAt)
	require.Equal(t, before.Revision, stored.Revision)
	require.Equal(t, firstWeek, stored.WeekStart)
	require.Equal(t, uuid.Nil(), stored.ShoppingListID)
	require.Len(t, f.outbox(t, "MealPlanningRequested"), 1)
	require.Empty(t, f.outbox(t, "MealCancellationRequested"))
	require.Zero(t, f.shopping.calls)
}

func TestWeeklyReadyCompletesWithoutShoppingList(t *testing.T) {
	f := weeklyFixture(t)
	data := f.schedule(t)
	f.deliver(t, "inventory", "AllocationCompleted", f.allocation(data, true))
	ready := f.stored(t, data)
	require.Equal(t, domain.Ready, ready.State)
	require.Equal(t, uuid.Nil(), ready.ShoppingListID)
	require.NoError(t, f.svc.CompleteItem(t.Context(), f.actor, data.PlanID, data.ID))
	requests := f.outbox(t, "MealCompletionRequested")
	require.Len(t, requests, 1)
	var request mealplannerevents.MealCompletionRequested
	require.NoError(t, requests[0].UnmarshalPayload(&request))
	require.Equal(t, firstWeek, request.WeekStart)
	require.Empty(t, request.ShoppingListId)
	f.deliver(t, "inventory", "AllocationConsumed", &inventoryevents.AllocationConsumed{
		PlanId:    data.PlanID.String(),
		ItemId:    data.ID.String(),
		Revision:  data.Revision.String(),
		ActorId:   f.actor.String(),
		WeekStart: firstWeek,
	})
	completed := f.stored(t, data)
	require.Equal(t, domain.Completed, completed.State)
	require.Equal(t, uuid.Nil(), completed.ShoppingListID)
	require.Zero(t, f.shopping.calls)
}

func TestWeeklyShortageBindingOrder(t *testing.T) {
	for _, bindingFirst := range []bool{false, true} {
		name := "allocation first"
		if bindingFirst {
			name = "binding first"
		}
		t.Run(name, func(t *testing.T) {
			f := weeklyFixture(t)
			data := f.schedule(t)
			listID := uuid.New()
			binding := f.binding(data, listID)
			allocation := f.allocation(data, false)
			if bindingFirst {
				f.deliver(t, "shopping", "WeeklyShortagesRecorded", binding)
				require.Equal(t, domain.Planning, f.stored(t, data).State)
			} else {
				f.deliver(t, "inventory", "AllocationCompleted", allocation)
				missing := f.stored(t, data)
				require.Equal(t, domain.Missing, missing.State)
				require.Equal(t, uuid.Nil(), missing.ShoppingListID)
			}
			f.deliver(t, "inventory", "AllocationCompleted", allocation)
			f.deliver(t, "shopping", "WeeklyShortagesRecorded", binding)
			stored := f.stored(t, data)
			require.Equal(t, domain.Missing, stored.State)
			require.Equal(t, listID, stored.ShoppingListID)
			require.Equal(t, firstWeek, stored.WeekStart)
			require.Equal(t, data.Ingredients, stored.Shortages)
			require.Empty(t, stored.EventShoppingListID())
			require.ErrorIs(t, f.svc.BindWeeklyShortages(t.Context(), app.WeeklyShortageConfirmation{
				ActorID:   f.actor,
				PlanID:    data.PlanID,
				ItemID:    data.ID,
				Revision:  data.Revision,
				ListID:    uuid.New(),
				WeekStart: firstWeek,
			}), domain.ErrInvalidItem)
			require.Equal(t, stored, f.stored(t, data))
		})
	}
}

func TestWeeklyCancellationIgnoresLateBinding(t *testing.T) {
	f := weeklyFixture(t)
	data := f.schedule(t)
	require.NoError(t, f.svc.CancelItem(t.Context(), f.actor, data.PlanID, data.ID))
	binding := f.binding(data, uuid.New())
	f.deliver(t, "shopping", "WeeklyShortagesRecorded", binding)
	require.Equal(t, uuid.Nil(), f.stored(t, data).ShoppingListID)
	f.confirmCancellation(t, data)
	f.deliver(t, "shopping", "WeeklyShortagesRecorded", binding)
	f.deliver(t, "inventory", "AllocationCompleted", f.allocation(data, false))
	stored := f.stored(t, data)
	require.Equal(t, domain.Cancelled, stored.State)
	require.Equal(t, uuid.Nil(), stored.ShoppingListID)
	require.Zero(t, stored.ReservationVersion)
}

func TestWeeklyRejectionCompensatesAndNotifies(t *testing.T) {
	f := weeklyFixture(t)
	data := f.schedule(t)
	f.deliver(t, "inventory", "AllocationCompleted", f.allocation(data, false))
	rejected := &shoppingevents.WeeklyShortagesRejected{
		PlanId:    data.PlanID.String(),
		ItemId:    data.ID.String(),
		Revision:  data.Revision.String(),
		ActorId:   f.actor.String(),
		WeekStart: firstWeek,
	}
	f.deliver(t, "shopping", "WeeklyShortagesRejected", rejected)
	require.Equal(t, domain.Cancelling, f.stored(t, data).State)
	f.deliver(t, "shopping", "WeeklyShortagesRejected", rejected)
	requests := f.outbox(t, "MealCancellationRequested")
	require.Len(t, requests, 1)
	var request mealplannerevents.MealCancellationRequested
	require.NoError(t, requests[0].UnmarshalPayload(&request))
	require.Equal(t, firstWeek, request.WeekStart)
	require.Empty(t, request.ShoppingListId)
	var denied int
	for _, envelope := range f.outbox(t, "NotificationRequested") {
		var notification notificationsevents.NotificationRequested
		require.NoError(t, envelope.UnmarshalPayload(&notification))
		if notification.Kind == "meal_item.shopping_access_denied" {
			denied++
			require.Equal(t, f.actor.String(), notification.UserId)
			require.Equal(t, data.Revision.String()+":shopping_access_denied", notification.IdempotencyKey)
		}
	}
	require.Equal(t, 1, denied)
	f.confirmCancellation(t, data)
	require.Equal(t, domain.Cancelled, f.stored(t, data).State)
}

func TestWeeklyPurchaseBeforeBindingUsesActualListAndWeek(t *testing.T) {
	f := weeklyFixture(t)
	data := f.schedule(t)
	listID, operationID := uuid.New(), uuid.New()
	f.deliver(t, "inventory", "StockReplenished", &inventoryevents.StockReplenished{
		OperationId:    operationID.String(),
		InventoryId:    data.InventoryIDs[0].String(),
		ProductId:      data.Ingredients[0].ProductID.String(),
		Quantity:       data.Ingredients[0].Quantity,
		ActorId:        f.actor.String(),
		ShoppingListId: listID.String(),
		MealPlanId:     data.PlanID.String(),
		MealItemId:     data.ID.String(),
		Revision:       data.Revision.String(),
		DemandId:       uuid.New().String(),
	})
	bound := f.stored(t, data)
	require.Equal(t, listID, bound.ShoppingListID)
	require.Equal(t, firstWeek, bound.WeekStart)
	requests := f.outbox(t, "MealPlanningRequested")
	require.Len(t, requests, 2)
	var retry mealplannerevents.MealPlanningRequested
	require.NoError(t, requests[1].UnmarshalPayload(&retry))
	require.True(t, retry.ExtendReservation)
	require.False(t, retry.SkipReplenishmentAllocation)
	require.Equal(t, operationID.String(), retry.ReplenishmentOperationId)
	require.Equal(t, listID.String(), retry.ShoppingListId)
	require.Equal(t, firstWeek, retry.WeekStart)
	require.Equal(t, data.Revision.String(), retry.Revision)
	f.deliver(t, "shopping", "WeeklyShortagesRecorded", f.binding(data, listID))
	f.deliver(t, "inventory", "AllocationCompleted", f.allocation(data, true))
	require.Equal(t, domain.Ready, f.stored(t, data).State)
	require.Equal(t, listID, f.stored(t, data).ShoppingListID)
}

func TestLegacyEagerRouteRemainsUntilCrossWeekReplacement(t *testing.T) {
	f := weeklyFixture(t)
	// Create a legacy eager item before configuring its plan; existing list ID
	// and week-less event route must survive a subsequent plan settings update.
	legacyPlan := f.createPlan(t, f.actor)
	svc := app.NewPlanningService(f.service, app.PlanningDependencies{
		Inventory: fakeInventory{},
		Shopping:  fakeShopping{},
		Recipes:   fakeRecipes{},
	})
	input := f.input
	input.PlanID = legacyPlan
	input.InventoryIDs = []uuid.UUID{uuid.New()}
	input.ShoppingListID = uuid.New()
	item, err := svc.Schedule(t.Context(), f.actor, input)
	require.NoError(t, err)
	before := item.Data()
	require.NoError(t, svc.UpdatePlanInventories(t.Context(), f.actor, legacyPlan, []uuid.UUID{uuid.New()}))
	require.NoError(
		t,
		svc.RescheduleItem(t.Context(), f.actor, legacyPlan, before.ID, before.ScheduledAt.Add(-time.Hour)),
	)
	old := f.stored(t, before)
	require.Empty(t, old.WeekStart)
	require.Equal(t, input.ShoppingListID, old.ShoppingListID)
	require.Equal(t, before.Revision, old.Revision)
	require.NoError(
		t,
		svc.RescheduleItem(t.Context(), f.actor, legacyPlan, before.ID, before.ScheduledAt.AddDate(0, 0, 7)),
	)
	pending := f.stored(t, before)
	require.Equal(t, input.ShoppingListID, pending.ShoppingListID)
	require.Empty(t, pending.WeekStart)
	require.NotNil(t, pending.PendingReplacement)
	require.Equal(t, firstWeek, pending.PendingReplacement.Data.WeekStart)
	require.Equal(t, uuid.Nil(), pending.PendingReplacement.Data.ShoppingListID)
	f.confirmCancellation(t, before)
	after := f.stored(t, before)
	require.Equal(t, domain.Planning, after.State)
	require.Equal(t, firstWeek, after.WeekStart)
	require.Equal(t, uuid.Nil(), after.ShoppingListID)
	require.Equal(t, before.InventoryIDs, after.InventoryIDs)
}
