package mysql_tests

import (
	"context"
	"errors"
	"testing"
	"uuid"

	accessevents "access/api/events"
	auditevents "audit/api/events"
	"mealplanner/internal/mealplanner/app"
	"mealplanner/internal/mealplanner/domain"
	mealdb "mealplanner/internal/mealplanner/infra/mysql"

	"github.com/distributed-programming-2026/go-sdk/pkg/event"
	"github.com/stretchr/testify/require"
)

func TestPlanApplicationOwnershipAndOutbox(t *testing.T) {
	f := newFixture(t)
	ctx := t.Context()
	client, service := f.client, f.service
	owner, stranger := uuid.New(), uuid.New()
	plan, err := service.CreatePlan(ctx, owner, "Plan")
	require.NoError(t, err)
	_, err = service.GetPlan(ctx, stranger, plan.ID())
	require.ErrorIs(t, err, domain.ErrPlanNotFound)
	require.ErrorIs(t, service.RenamePlan(ctx, stranger, plan.ID(), "No"), domain.ErrPlanNotFound)
	require.NoError(t, service.RenamePlan(ctx, owner, plan.ID(), "New name"))
	require.NoError(t, service.RenamePlan(ctx, owner, plan.ID(), "New name"))
	plans, err := service.ListPlans(ctx, owner)
	require.NoError(t, err)
	require.Len(t, plans, 1)
	rows, err := client.QueryContext(ctx, "test.outbox", `SELECT payload FROM event_outbox ORDER BY id`)
	require.NoError(t, err)
	var actions []string
	registrations := 0
	for rows.Next() {
		var raw []byte
		require.NoError(t, rows.Scan(&raw))
		envelope, err := event.Unmarshal(raw)
		require.NoError(t, err)
		if envelope.Type() == "ResourceOwnerRegistrationRequested" {
			var request accessevents.ResourceOwnerRegistrationRequested
			require.NoError(t, envelope.UnmarshalPayload(&request))
			require.Equal(t, "meal_plan", request.ResourceType)
			require.Equal(t, owner.String(), request.OwnerId)
			require.Equal(t, plan.ID().String(), request.ResourceId)
			registrations++
			continue
		}
		require.Equal(t, "AuditRecordRequested", envelope.Type())
		var record auditevents.AuditRecordRequested
		require.NoError(t, envelope.UnmarshalPayload(&record))
		require.Equal(t, owner.String(), record.ActorId)
		require.Equal(t, plan.ID().String(), record.TargetId)
		actions = append(actions, record.Action)
	}
	require.NoError(t, rows.Err())
	require.NoError(t, rows.Close())
	require.Equal(t, 1, registrations)
	require.Equal(t, []string{"meal_plan.created", "meal_plan.renamed"}, actions)
}

func TestPlanApplicationRollbackIncludesOutbox(t *testing.T) {
	f := newFixture(t)
	ctx := t.Context()
	client, unit, service := f.client, f.unit, f.service
	owner := uuid.New()
	f.createPlan(t, owner)
	var before int
	require.NoError(
		t,
		client.QueryRowContext(ctx, "test.outbox.count", "SELECT COUNT(*) FROM event_outbox").Scan(&before),
	)

	rollback := errors.New("force rollback")
	operationCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	var rolledID uuid.UUID
	err := unit.ExecuteWithRepositoryProvider(operationCtx, func(_ *mealdb.RepositoryProvider) error {
		created, err := service.CreatePlan(operationCtx, owner, "Rolled back")
		if err != nil {
			return err
		}
		rolledID = created.ID()
		return rollback
	})
	require.ErrorIs(t, err, rollback)
	_, err = service.GetPlan(ctx, owner, rolledID)
	require.ErrorIs(t, err, domain.ErrPlanNotFound)
	var count int
	require.NoError(
		t,
		client.QueryRowContext(ctx, "test.outbox.count", `SELECT COUNT(*) FROM event_outbox`).Scan(&count),
	)
	require.Equal(t, before, count)
}

func TestPlanCreationWithoutDispatcherRollsBack(t *testing.T) {
	f := newFixture(t)
	ctx := t.Context()
	owner := uuid.New()
	f.createPlan(t, owner)

	failing := app.NewService(f.unit, nil)
	_, err := failing.CreatePlan(ctx, owner, "No dispatcher")

	require.Error(t, err)
	plans, err := f.service.ListPlans(ctx, owner)
	require.NoError(t, err)
	require.Len(t, plans, 1)
}
