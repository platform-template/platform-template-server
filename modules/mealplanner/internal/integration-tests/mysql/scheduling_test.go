package mysql_tests

import (
	"context"
	"errors"
	"testing"
	"time"
	"uuid"

	mealplannerevents "mealplanner/api/events"
	"mealplanner/internal/mealplanner/app"
	"mealplanner/internal/mealplanner/domain"
	mealdb "mealplanner/internal/mealplanner/infra/mysql"

	"github.com/distributed-programming-2026/go-sdk/pkg/event"
	"github.com/stretchr/testify/require"
)

type fakeInventory struct{ err error }

const testRecipeName = "Soup"

func (f fakeInventory) CheckEditors(context.Context, uuid.UUID, []uuid.UUID) error { return f.err }
func (f fakeInventory) ValidateProduct(context.Context, uuid.UUID) error           { return f.err }

type fakeShopping struct {
	err    error
	listID uuid.UUID
}

func (f fakeShopping) CheckEditor(context.Context, uuid.UUID, uuid.UUID) error {
	return f.err
}

func (f fakeShopping) EnsureWeeklyList(context.Context, uuid.UUID, uuid.UUID, string) (uuid.UUID, error) {
	return f.listID, f.err
}

type fakeRecipes struct {
	snapshot domain.RecipeSnapshot
	err      error
}

func (f fakeRecipes) Snapshot(context.Context, uuid.UUID, uuid.UUID, int64) (domain.RecipeSnapshot, error) {
	return f.snapshot, f.err
}

func (f fixture) planningInput(
	t *testing.T,
	owner uuid.UUID,
) (app.ScheduleInput, app.PlanningDependencies, []domain.Ingredient) {
	t.Helper()
	planID := f.createPlan(t, owner)
	recipe, product := uuid.New(), uuid.New()
	ingredients := []domain.Ingredient{
		{
			ProductID: product,
			Quantity:  5,
		},
	}
	deps := app.PlanningDependencies{
		Inventory: fakeInventory{},
		Shopping:  fakeShopping{},
		Recipes: fakeRecipes{
			snapshot: domain.RecipeSnapshot{
				RecipeID:    recipe,
				Name:        testRecipeName,
				Servings:    2,
				Ingredients: ingredients,
			},
		},
	}
	input := app.ScheduleInput{
		PlanID:         planID,
		ShoppingListID: uuid.New(),
		InventoryIDs:   []uuid.UUID{uuid.New()},
		ScheduledAt:    time.Now(),
		Kind:           domain.Dish,
		RecipeID:       recipe,
		Servings:       2,
	}
	return input, deps, ingredients
}

func (f fixture) scheduledDish(t *testing.T, owner uuid.UUID) *domain.Item {
	t.Helper()
	input, deps, _ := f.planningInput(t, owner)
	service := app.NewPlanningService(f.service, deps)
	item, err := service.Schedule(t.Context(), owner, input)
	require.NoError(t, err)
	return item
}

func TestSchedulingPersistsSnapshotAndOutbox(t *testing.T) {
	f := newFixture(t)
	ctx := t.Context()
	client := f.client
	owner := uuid.New()
	input, deps, ingredients := f.planningInput(t, owner)
	planID := input.PlanID
	service := app.NewPlanningService(f.service, deps)

	item, err := service.Schedule(ctx, owner, input)
	require.NoError(t, err)
	require.Equal(t, domain.Planning, item.Data().State)
	ingredients[0].Quantity = 100
	require.EqualValues(t, 5, item.Data().Ingredients[0].Quantity)
	stored, _, err := mealdb.NewRepositoryProvider(client).Item(ctx).Get(planID, item.Data().ID)
	require.NoError(t, err)
	require.EqualValues(t, 5, stored.Data().Ingredients[0].Quantity)
	rows, err := client.QueryContext(
		ctx,
		"test.schedule.events",
		`SELECT payload FROM event_outbox ORDER BY id DESC LIMIT 2`,
	)
	require.NoError(t, err)
	types := map[string]bool{}
	for rows.Next() {
		var raw []byte
		require.NoError(t, rows.Scan(&raw))
		envelope, err := event.Unmarshal(raw)
		require.NoError(t, err)
		types[envelope.Type()] = true
		if envelope.Type() == "MealPlanningRequested" {
			var payload mealplannerevents.MealPlanningRequested
			require.NoError(t, envelope.UnmarshalPayload(&payload))
			require.Equal(t, item.Data().ID.String(), payload.ItemId)
			require.Equal(t, item.Data().Revision.String(), payload.Revision)
			require.EqualValues(t, 5, payload.Ingredients[0].Quantity)
		}
	}
	require.NoError(t, rows.Err())
	require.NoError(t, rows.Close())
	require.True(t, types["MealPlanningRequested"])
	require.True(t, types["AuditRecordRequested"])
}

func TestSchedulingRollbackIncludesOutbox(t *testing.T) {
	f := newFixture(t)
	ctx := t.Context()
	client, unit := f.client, f.unit
	owner := uuid.New()
	input, deps, _ := f.planningInput(t, owner)
	planID := input.PlanID
	service := app.NewPlanningService(f.service, deps)
	var countBefore, countAfter int
	require.NoError(
		t,
		client.QueryRowContext(ctx, "test.outbox.count", `SELECT COUNT(*) FROM event_outbox`).Scan(&countBefore),
	)
	failure := errors.New("rollback")
	operationCtx, done := context.WithCancel(ctx)
	defer done()
	var rolled uuid.UUID
	err := unit.ExecuteWithRepositoryProvider(operationCtx, func(_ *mealdb.RepositoryProvider) error {
		item, err := service.Schedule(operationCtx, owner, input)
		if err != nil {
			return err
		}
		rolled = item.Data().ID
		return failure
	})
	require.ErrorIs(t, err, failure)
	missing, _, err := mealdb.NewRepositoryProvider(client).Item(ctx).Get(planID, rolled)
	require.NoError(t, err)
	require.Nil(t, missing)
	require.NoError(
		t,
		client.QueryRowContext(ctx, "test.outbox.count", `SELECT COUNT(*) FROM event_outbox`).Scan(&countAfter),
	)
	require.Equal(t, countBefore, countAfter)
}

func TestSchedulingDeniesAccessWithoutOutbox(t *testing.T) {
	f := newFixture(t)
	ctx := t.Context()
	client := f.client
	owner := uuid.New()
	input, deps, _ := f.planningInput(t, owner)
	var countBefore, countAfter int
	require.NoError(
		t,
		client.QueryRowContext(ctx, "test.outbox.count", "SELECT COUNT(*) FROM event_outbox").Scan(&countBefore),
	)
	deps.Shopping = fakeShopping{
		err: errors.New("denied"),
	}
	denied := app.NewPlanningService(f.service, deps)
	_, err := denied.Schedule(ctx, owner, input)
	require.Error(t, err)
	require.NoError(
		t,
		client.QueryRowContext(ctx, "test.outbox.count", `SELECT COUNT(*) FROM event_outbox`).Scan(&countAfter),
	)
	require.Equal(t, countBefore, countAfter)
}
