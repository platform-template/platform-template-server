package mysql_tests

import (
	"errors"
	"testing"
	"time"
	"uuid"

	"mealplanner/internal/mealplanner/domain"
	mealdb "mealplanner/internal/mealplanner/infra/mysql"

	"github.com/stretchr/testify/require"
)

func TestPlanRepositoryOwnershipAndRename(t *testing.T) {
	f := newFixture(t)
	ctx := t.Context()
	owner, planID := uuid.New(), uuid.New()
	plan, err := domain.NewPlan(planID, owner, "Week")
	require.NoError(t, err)
	repo := mealdb.NewRepositoryProvider(f.client)
	require.NoError(t, repo.Plan(ctx).Create(plan))

	loadedPlan, err := repo.Plan(ctx).Get(owner, planID)
	require.NoError(t, err)
	require.Equal(t, "Week", loadedPlan.Name())
	require.NoError(t, repo.Plan(ctx).Update(loadedPlan))
	require.NoError(t, loadedPlan.Rename("Renamed"))
	require.NoError(t, repo.Plan(ctx).Update(loadedPlan))
	loadedPlan, err = repo.Plan(ctx).Get(owner, planID)
	require.NoError(t, err)
	require.Equal(t, "Renamed", loadedPlan.Name())
	wrongPlan, err := domain.NewPlan(planID, uuid.New(), "Wrong")
	require.NoError(t, err)
	require.ErrorIs(t, repo.Plan(ctx).Update(wrongPlan), domain.ErrPlanNotFound)
	absent, err := repo.Plan(ctx).Get(uuid.New(), planID)
	require.NoError(t, err)
	require.Nil(t, absent)
	plans, err := repo.Plan(ctx).List(owner)
	require.NoError(t, err)
	require.Len(t, plans, 1)
}

func TestItemRepositoryRoundTripAndOptimisticLock(t *testing.T) {
	f := newFixture(t)
	ctx := t.Context()
	unit, client := f.unit, f.client
	owner, planID, itemID, product, revision := uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New()
	plan, err := domain.NewPlan(planID, owner, "Week")
	require.NoError(t, err)
	when := time.Now().UTC().Truncate(time.Microsecond)
	item, err := domain.NewItem(
		domain.ItemData{
			ID:             itemID,
			PlanID:         planID,
			Kind:           domain.Dish,
			RecipeID:       uuid.New(),
			RecipeName:     testRecipeName,
			Servings:       2,
			ScheduledAt:    when,
			Ingredients:    []domain.Ingredient{{ProductID: product, Quantity: 8}},
			InventoryIDs:   []uuid.UUID{uuid.New()},
			ShoppingListID: uuid.New(),
			Revision:       revision,
		},
	)
	require.NoError(t, err)
	err = unit.ExecuteWithRepositoryProvider(ctx, func(p *mealdb.RepositoryProvider) error {
		if err := p.Plan(ctx).Create(plan); err != nil {
			return err
		}
		return p.Item(ctx).Create(item)
	})
	require.NoError(t, err)
	repo := mealdb.NewRepositoryProvider(client)
	loaded, version, err := repo.Item(ctx).Get(planID, itemID)
	require.NoError(t, err)
	require.EqualValues(t, 1, version)
	require.Equal(t, item.Data(), loaded.Data())
	changed, err := loaded.ApplyReservation(revision, 1, []domain.Ingredient{{ProductID: product, Quantity: 3}})
	require.NoError(t, err)
	require.True(t, changed)
	require.NoError(t, repo.Item(ctx).Update(loaded, version))
	require.ErrorIs(t, repo.Item(ctx).Update(item, version), domain.ErrConcurrentUpdate)
	restored, newVersion, err := repo.Item(ctx).Get(planID, itemID)
	require.NoError(t, err)
	require.EqualValues(t, 2, newVersion)
	require.Equal(t, domain.Missing, restored.Data().State)
	require.EqualValues(t, 3, restored.Data().Shortages[0].Quantity)
	items, err := repo.Item(ctx).List(planID, when.Add(-time.Hour), when.Add(time.Hour))
	require.NoError(t, err)
	require.Len(t, items, 1)
}

func TestItemRepositoryRollback(t *testing.T) {
	f := newFixture(t)
	ctx := t.Context()
	unit := f.unit
	planID := f.createPlan(t, uuid.New())
	product := uuid.New()
	when := time.Now().UTC().Truncate(time.Microsecond)
	repo := mealdb.NewRepositoryProvider(f.client)

	failure := errors.New("rollback")
	rollbackItem, err := domain.NewItem(
		domain.ItemData{
			ID:             uuid.New(),
			PlanID:         planID,
			Kind:           domain.Product,
			ScheduledAt:    when,
			Ingredients:    []domain.Ingredient{{ProductID: product, Quantity: 1}},
			InventoryIDs:   []uuid.UUID{uuid.New()},
			ShoppingListID: uuid.New(),
			Revision:       uuid.New(),
		},
	)
	require.NoError(t, err)
	err = unit.ExecuteWithRepositoryProvider(ctx, func(p *mealdb.RepositoryProvider) error {
		if err := p.Item(ctx).Create(rollbackItem); err != nil {
			return err
		}
		return failure
	})
	require.ErrorIs(t, err, failure)
	missing, _, err := repo.Item(ctx).Get(planID, rollbackItem.Data().ID)
	require.NoError(t, err)
	require.Nil(t, missing)
}
