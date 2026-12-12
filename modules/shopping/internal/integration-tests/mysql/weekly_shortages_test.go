package mysql_tests

import (
	"context"
	"log/slog"
	"sync"
	"testing"
	"uuid"

	inventoryevents "inventory/api/events"
	mealplannerevents "mealplanner/api/events"
	shoppingevents "shopping/api/events"
	"shopping/internal/shopping/app"
	"shopping/internal/shopping/domain"
	handler "shopping/internal/shopping/infra/handlers/events"

	"github.com/distributed-programming-2026/go-sdk/pkg/event"
	"github.com/stretchr/testify/require"
)

const (
	shortageWeek   = "2026-12-07"
	recordedEvent  = "WeeklyShortagesRecorded"
	rejectedEvent  = "WeeklyShortagesRejected"
	cancelledEvent = "ShortagesCancelled"
)

func weeklyResult(actor, plan uuid.UUID, quantity int64) app.AllocationResult {
	result := app.AllocationResult{
		ActorID: actor,
		Source: domain.Source{
			MealPlanID: plan,
			MealItemID: uuid.New(),
			Revision:   uuid.New(),
		},
		WeekStart: shortageWeek,
		Version:   1,
	}
	if quantity > 0 {
		result.Shortages = []app.Shortage{
			{
				ProductID: uuid.New(),
				Quantity:  quantity,
			},
		}
	}
	return result
}

func weeklyOutbox(t *testing.T, f fixture, eventType string) []event.Envelope {
	t.Helper()
	rows, err := f.client.QueryContext(
		t.Context(), "test.weekly.outbox", "SELECT payload FROM event_outbox ORDER BY id",
	)
	require.NoError(t, err)
	defer rows.Close()
	var result []event.Envelope
	for rows.Next() {
		var raw []byte
		require.NoError(t, rows.Scan(&raw))
		envelope, err := event.Unmarshal(raw)
		require.NoError(t, err)
		if envelope.Type() == eventType {
			result = append(result, envelope)
		}
	}
	require.NoError(t, rows.Err())
	return result
}

func assertWeeklySource(
	t *testing.T,
	f fixture,
	revision, listID uuid.UUID,
	version uint64,
	cancelled, rejected bool,
) {
	t.Helper()
	var rawID []byte
	var actualVersion uint64
	var actualCancelled, actualRejected bool
	var week string
	require.NoError(t, f.client.QueryRowContext(
		t.Context(), "test.weekly.source",
		`SELECT list_id,allocation_version,cancelled,rejected,CAST(week_start AS CHAR)
		 FROM shopping_source_states WHERE revision = ?`, revision[:],
	).Scan(&rawID, &actualVersion, &actualCancelled, &actualRejected, &week))
	if listID == uuid.Nil() {
		require.Nil(t, rawID)
	} else {
		require.Equal(t, listID[:], rawID)
	}
	require.Equal(t, version, actualVersion)
	require.Equal(t, cancelled, actualCancelled)
	require.Equal(t, rejected, actualRejected)
	require.Equal(t, shortageWeek, week)
}

func assertNoWeeklyLists(t *testing.T, f fixture) {
	t.Helper()
	var count int
	require.NoError(t, f.client.QueryRowContext(
		t.Context(), "test.weekly.list_count",
		"SELECT COUNT(*) FROM shopping_lists WHERE weekly_plan_id IS NOT NULL",
	).Scan(&count))
	require.Zero(t, count)
}

func TestWeeklyShortagesZeroRegistersVersionWithoutList(t *testing.T) {
	f := newFixture(t)
	ctx := t.Context()
	result := weeklyResult(uuid.New(), uuid.New(), 0)
	result.Version = 2
	require.NoError(t, f.service.RecordShortages(ctx, result))
	require.NoError(t, f.service.RecordShortages(ctx, result))
	assertWeeklySource(t, f, result.Source.Revision, uuid.Nil(), 2, false, false)

	positive := []app.Shortage{
		{
			ProductID: uuid.New(),
			Quantity:  5,
		},
	}
	stale := result
	stale.Version = 1
	stale.Shortages = positive
	require.NoError(t, f.service.RecordShortages(ctx, stale))
	conflict := result
	conflict.Shortages = positive
	require.ErrorIs(t, f.service.RecordShortages(ctx, conflict), domain.ErrDemandConflict)

	assertNoWeeklyLists(t, f)
	require.Empty(t, weeklyOutbox(t, f, recordedEvent))
	require.Empty(t, weeklyOutbox(t, f, rejectedEvent))
	assertWeeklySource(t, f, result.Source.Revision, uuid.Nil(), 2, false, false)
}

func TestWeeklyShortagesCancellationBeforeAllocation(t *testing.T) {
	f := newFixture(t)
	ctx := t.Context()
	result := weeklyResult(uuid.New(), uuid.New(), 8)
	wrapped, err := handler.WithInbox(
		handler.NewHandler(slog.Default(), f.service), f.unit, "weekly-cancel-"+uuid.New().String(),
	)
	require.NoError(t, err)
	cancel := &mealplannerevents.MealCancellationRequested{
		PlanId:    result.Source.MealPlanID.String(),
		ItemId:    result.Source.MealItemID.String(),
		Revision:  result.Source.Revision.String(),
		ActorId:   result.ActorID.String(),
		WeekStart: result.WeekStart,
	}
	envelope, err := event.New(ctx, "mealplanner", "MealCancellationRequested", cancel)
	require.NoError(t, err)
	require.NoError(t, wrapped.Handle(ctx, envelope))
	require.NoError(t, f.service.CancelWeeklyShortages(ctx, result.ActorID, result.WeekStart, result.Source))

	allocation := &inventoryevents.AllocationCompleted{
		PlanId:        cancel.PlanId,
		ItemId:        cancel.ItemId,
		Revision:      cancel.Revision,
		ActorId:       cancel.ActorId,
		WeekStart:     cancel.WeekStart,
		ResultVersion: 1,
		Shortages: []*inventoryevents.ReservationLine{
			{
				ProductId: result.Shortages[0].ProductID.String(),
				Quantity:  8,
			},
		},
	}
	envelope, err = event.New(ctx, "inventory", "AllocationCompleted", allocation)
	require.NoError(t, err)
	require.NoError(t, wrapped.Handle(ctx, envelope))
	require.NoError(t, f.service.RecordShortages(ctx, result))

	assertNoWeeklyLists(t, f)
	assertWeeklySource(t, f, result.Source.Revision, uuid.Nil(), 0, true, false)
	events := weeklyOutbox(t, f, cancelledEvent)
	require.Len(t, events, 1)
	var cancelled shoppingevents.ShortagesCancelled
	require.NoError(t, events[0].UnmarshalPayload(&cancelled))
	require.Equal(t, result.WeekStart, cancelled.WeekStart)
	require.Equal(t, result.Source.Revision.String(), cancelled.Revision)
	require.Empty(t, cancelled.ShoppingListId)
	require.Empty(t, weeklyOutbox(t, f, "AuditRecordRequested"))
}

func TestWeeklyShortagesFirstPositiveBindingAndReuse(t *testing.T) {
	f := newFixture(t)
	ctx := t.Context()
	owner, plan := uuid.New(), uuid.New()
	f.setPlanAccess(plan, owner, 1)
	first := weeklyResult(owner, plan, 0)
	require.NoError(t, f.service.RecordShortages(ctx, first))
	first.Version++
	first.Shortages = []app.Shortage{
		{
			ProductID: uuid.New(),
			Quantity:  4,
		},
	}
	second := weeklyResult(owner, plan, 3)
	require.NoError(t, f.service.RecordShortages(ctx, first))
	require.NoError(t, f.service.RecordShortages(ctx, first))
	require.NoError(t, f.service.RecordShortages(ctx, second))
	lists, err := f.service.ListLists(ctx, owner)
	require.NoError(t, err)
	require.Len(t, lists, 1)
	listID := lists[0].ID()
	assertWeeklySource(t, f, first.Source.Revision, listID, 2, false, false)
	assertWeeklySource(t, f, second.Source.Revision, listID, 1, false, false)
	demands, err := f.service.ListDemands(ctx, owner, listID)
	require.NoError(t, err)
	require.Len(t, demands, 2)

	events := weeklyOutbox(t, f, recordedEvent)
	require.Len(t, events, 2)
	revisions := make([]string, 0, len(events))
	for _, envelope := range events {
		var payload shoppingevents.WeeklyShortagesRecorded
		require.NoError(t, envelope.UnmarshalPayload(&payload))
		require.Equal(t, listID.String(), payload.ShoppingListId)
		require.Equal(t, owner.String(), payload.ActorId)
		require.Equal(t, plan.String(), payload.PlanId)
		require.Equal(t, shortageWeek, payload.WeekStart)
		revisions = append(revisions, payload.Revision)
	}
	require.ElementsMatch(t, []string{first.Source.Revision.String(), second.Source.Revision.String()}, revisions)

	require.NoError(t, f.service.CancelWeeklyShortages(ctx, owner, shortageWeek, first.Source))
	first.Version++
	require.NoError(t, f.service.RecordShortages(ctx, first))
	demands, err = f.service.ListDemands(ctx, owner, listID)
	require.NoError(t, err)
	require.Len(t, demands, 2)
	for _, demand := range demands {
		require.Equal(t, demand.Data().Source.Revision == first.Source.Revision, demand.Data().Cancelled)
	}
	cancelled := weeklyOutbox(t, f, cancelledEvent)
	require.Len(t, cancelled, 1)
	var payload shoppingevents.ShortagesCancelled
	require.NoError(t, cancelled[0].UnmarshalPayload(&payload))
	require.Equal(t, shortageWeek, payload.WeekStart)
	require.Empty(t, payload.ShoppingListId)
}

func TestWeeklyShortagesRejectsConflictingSourceRoute(t *testing.T) {
	f := newFixture(t)
	ctx := t.Context()
	result := weeklyResult(uuid.New(), uuid.New(), 0)
	require.NoError(t, f.service.RecordShortages(ctx, result))
	conflict := result
	conflict.WeekStart = "2026-12-14"
	require.ErrorIs(t, f.service.RecordShortages(ctx, conflict), domain.ErrDemandConflict)
	require.ErrorIs(t, f.service.CancelWeeklyShortages(
		ctx, result.ActorID, conflict.WeekStart, result.Source,
	), domain.ErrDemandConflict)
	conflict = result
	conflict.Source.MealItemID = uuid.New()
	require.ErrorIs(t, f.service.RecordShortages(ctx, conflict), domain.ErrDemandConflict)
	conflict = result
	conflict.Source.MealPlanID = uuid.New()
	require.ErrorIs(t, f.service.RecordShortages(ctx, conflict), domain.ErrDemandConflict)
	conflict = result
	conflict.ListID = f.createList(t, result.ActorID)
	conflict.WeekStart = ""
	require.ErrorIs(t, f.service.RecordShortages(ctx, conflict), domain.ErrDemandConflict)
	assertNoWeeklyLists(t, f)
}

func TestWeeklyShortagesRejectedSourceNeverBindsAfterGrant(t *testing.T) {
	f := newFixture(t)
	ctx := t.Context()
	owner, actor, plan := uuid.New(), uuid.New(), uuid.New()
	f.setPlanAccess(plan, owner, 1)
	listID, err := f.service.GetOrCreateWeeklyList(ctx, owner, plan, shortageWeek)
	require.NoError(t, err)
	f.setPlanAccess(plan, owner, 2, domain.PlanAccessMember{
		UserID: actor,
		Role:   domain.Viewer,
	})
	result := weeklyResult(actor, plan, 5)
	require.NoError(t, f.service.RecordShortages(ctx, result))
	require.NoError(t, f.service.RecordShortages(ctx, result))
	assertWeeklySource(t, f, result.Source.Revision, uuid.Nil(), 1, false, true)
	demands, err := f.service.ListDemands(ctx, owner, listID)
	require.NoError(t, err)
	require.Empty(t, demands)

	events := weeklyOutbox(t, f, rejectedEvent)
	require.Len(t, events, 1)
	var rejected shoppingevents.WeeklyShortagesRejected
	require.NoError(t, events[0].UnmarshalPayload(&rejected))
	require.Equal(t, result.Source.Revision.String(), rejected.Revision)
	require.Equal(t, actor.String(), rejected.ActorId)
	require.Equal(t, plan.String(), rejected.PlanId)
	require.Equal(t, result.Source.MealItemID.String(), rejected.ItemId)
	require.Equal(t, shortageWeek, rejected.WeekStart)

	f.setPlanAccess(plan, owner, 3, domain.PlanAccessMember{
		UserID: actor,
		Role:   domain.Editor,
	})
	result.Version++
	require.NoError(t, f.service.RecordShortages(ctx, result))
	require.NoError(t, f.service.CancelWeeklyShortages(ctx, actor, shortageWeek, result.Source))
	assertWeeklySource(t, f, result.Source.Revision, uuid.Nil(), 1, true, true)
	require.Len(t, weeklyOutbox(t, f, rejectedEvent), 1)
	require.Len(t, weeklyOutbox(t, f, cancelledEvent), 1)
	require.Empty(t, weeklyOutbox(t, f, recordedEvent))
	demands, err = f.service.ListDemands(ctx, owner, listID)
	require.NoError(t, err)
	require.Empty(t, demands)
}

func TestWeeklyShortagesBoundSourceReconcilesAfterRevocation(t *testing.T) {
	f := newFixture(t)
	ctx := t.Context()
	owner, actor, plan := uuid.New(), uuid.New(), uuid.New()
	f.setPlanAccess(plan, owner, 1)
	listID, err := f.service.GetOrCreateWeeklyList(ctx, owner, plan, shortageWeek)
	require.NoError(t, err)
	f.setPlanAccess(plan, owner, 3, domain.PlanAccessMember{
		UserID: actor,
		Role:   domain.Editor,
	})
	result := weeklyResult(actor, plan, 5)
	require.NoError(t, f.service.RecordShortages(ctx, result))
	require.NoError(t, f.service.ApplyPlanAccess(ctx, f.setPlanAccess(plan, owner, 4)))

	result.Version++
	result.Shortages[0].Quantity = 2
	require.NoError(t, f.service.RecordShortages(ctx, result))
	assertWeeklySource(t, f, result.Source.Revision, listID, 2, false, false)
	demands, err := f.service.ListDemands(ctx, owner, listID)
	require.NoError(t, err)
	require.Len(t, demands, 1)
	require.EqualValues(t, 2, demands[0].Remaining())
	result.Version++
	result.Shortages = nil
	require.NoError(t, f.service.RecordShortages(ctx, result))
	demands, err = f.service.ListDemands(ctx, owner, listID)
	require.NoError(t, err)
	require.Len(t, demands, 1)
	require.Zero(t, demands[0].Remaining())
	require.Len(t, weeklyOutbox(t, f, recordedEvent), 1)
	require.Empty(t, weeklyOutbox(t, f, rejectedEvent))
}

func TestWeeklyShortagesConcurrentCreatorsRejectNonmember(t *testing.T) {
	f := newFixture(t)
	ctx := t.Context()
	plan := uuid.New()
	first, second := weeklyResult(uuid.New(), plan, 5), weeklyResult(uuid.New(), plan, 7)
	f.setPlanAccess(plan, first.ActorID, 1)
	start := make(chan struct{})
	failures := make(chan error, 2)
	var group sync.WaitGroup
	for _, result := range []app.AllocationResult{
		first,
		second,
	} {
		group.Go(func() {
			<-start
			requestCtx, cancel := context.WithCancel(ctx)
			defer cancel()
			failures <- f.service.RecordShortages(requestCtx, result)
		})
	}
	close(start)
	group.Wait()
	close(failures)
	for err := range failures {
		require.NoError(t, err)
	}
	recorded := weeklyOutbox(t, f, recordedEvent)
	rejected := weeklyOutbox(t, f, rejectedEvent)
	require.Len(t, recorded, 1)
	require.Len(t, rejected, 1)
	var accepted shoppingevents.WeeklyShortagesRecorded
	var denied shoppingevents.WeeklyShortagesRejected
	require.NoError(t, recorded[0].UnmarshalPayload(&accepted))
	require.NoError(t, rejected[0].UnmarshalPayload(&denied))
	require.NotEqual(t, accepted.ActorId, denied.ActorId)
	owner, err := uuid.Parse(accepted.ActorId)
	require.NoError(t, err)
	loser, err := uuid.Parse(denied.ActorId)
	require.NoError(t, err)
	listID, err := uuid.Parse(accepted.ShoppingListId)
	require.NoError(t, err)
	lists, err := f.service.ListLists(ctx, owner)
	require.NoError(t, err)
	require.Len(t, lists, 1)
	require.Equal(t, listID, lists[0].ID())
	lists, err = f.service.ListLists(ctx, loser)
	require.NoError(t, err)
	require.Empty(t, lists)
	members, err := f.service.ListMembers(ctx, owner, listID)
	require.NoError(t, err)
	require.Len(t, members, 1)
	require.Equal(t, owner, members[0].UserID())
}
