package mysql_tests

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"sync"
	"testing"
	"uuid"

	"shopping/internal/shopping/app"
	"shopping/internal/shopping/domain"

	"github.com/stretchr/testify/require"
)

func TestManualAdditionReplayAndSources(t *testing.T) {
	f := newFixture(t)
	ctx := t.Context()
	owner, product, inventory := uuid.New(), uuid.New(), uuid.New()
	list := f.createList(t, owner)
	source := domain.Source{
		MealPlanID: uuid.New(),
		MealItemID: uuid.New(),
		Revision:   uuid.New(),
	}
	require.NoError(t, f.service.RecordShortages(ctx, app.AllocationResult{
		ActorID: owner,
		ListID:  list,
		Source:  source,
		Version: 1,
		Shortages: []app.Shortage{
			{
				ProductID: product,
				Quantity:  7,
			},
		},
	}))
	cancelled, err := f.service.CreateManualDemand(ctx, owner, list, product, 4)
	require.NoError(t, err)
	require.NoError(t, f.service.DeleteManualDemand(ctx, owner, list, cancelled.Data().ID))

	router := purchaseTestRouter(t, f)
	path := "/api/public/v1/shopping-lists/" + list.String() + "/demands"
	operation := uuid.New()
	payload := func(op uuid.UUID, quantity int64) string {
		return fmt.Sprintf(`{"productId":%q,"quantity":%d,"operationId":%q}`, product, quantity, op)
	}
	for _, quantity := range []int64{5, 5} {
		response := numericRequest(router, owner, http.MethodPost, path, payload(operation, quantity))
		require.Equal(t, http.StatusCreated, response.Code, response.Body.String())
	}
	response := numericRequest(router, owner, http.MethodPost, path, payload(operation, 6))
	require.Equal(t, http.StatusBadRequest, response.Code)
	response = numericRequest(router, owner, http.MethodPost, path, payload(uuid.New(), 3))
	require.Equal(t, http.StatusCreated, response.Code, response.Body.String())

	demands, err := f.service.ListDemands(ctx, owner, list)
	require.NoError(t, err)
	require.Len(t, demands, 3)
	var manual *domain.Demand
	for _, demand := range demands {
		data := demand.Data()
		switch {
		case data.Source != nil:
			require.EqualValues(t, 7, data.Required)
			require.Equal(t, source, *data.Source)
		case data.Cancelled:
			require.Equal(t, cancelled.Data().ID, data.ID)
			require.EqualValues(t, 4, data.Required)
		default:
			manual = demand
		}
	}
	require.NotNil(t, manual)
	require.EqualValues(t, 8, manual.Data().Required)
	require.NoError(t, f.service.ConfirmPurchase(ctx, owner, list, uuid.New(), manual.Data().ID, inventory, 10))
	reopened, err := f.service.CreateManualDemand(ctx, owner, list, product, 2)
	require.NoError(t, err)
	require.Equal(t, manual.Data().ID, reopened.Data().ID)
	require.EqualValues(t, 12, reopened.Data().Required)
	require.EqualValues(t, 2, reopened.Remaining())
	require.EqualValues(t, 10, reopened.Data().Pending)
}

func TestConcurrentManualAdditionsAreSerialized(t *testing.T) {
	f := newFixture(t)
	owner, product := uuid.New(), uuid.New()
	list := f.createList(t, owner)
	sharedOperation := uuid.New()
	operations := []uuid.UUID{sharedOperation, sharedOperation, uuid.New(), uuid.New()}
	start := make(chan struct{})
	results := make(chan error, len(operations))
	var group sync.WaitGroup
	for _, operation := range operations {
		group.Go(func() {
			<-start
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			_, err := f.service.AddManualDemand(ctx, owner, list, product, operation, 5)
			results <- err
		})
	}
	close(start)
	group.Wait()
	close(results)
	for err := range results {
		require.NoError(t, err)
	}

	demands, err := f.service.ListDemands(t.Context(), owner, list)
	require.NoError(t, err)
	require.Len(t, demands, 1)
	require.EqualValues(t, 15, demands[0].Data().Required)
}

func TestManualAdditionQuantityLimit(t *testing.T) {
	f := newFixture(t)
	ctx := t.Context()
	owner, product := uuid.New(), uuid.New()
	list := f.createList(t, owner)
	original, err := f.service.CreateManualDemand(ctx, owner, list, product, domain.MaxQuantity-1)
	require.NoError(t, err)
	operation := uuid.New()

	_, err = f.service.AddManualDemand(ctx, owner, list, product, operation, 2)
	require.ErrorIs(t, err, domain.ErrInvalidDemand)
	demand, err := f.service.AddManualDemand(ctx, owner, list, product, operation, 1)
	require.NoError(t, err)
	require.Equal(t, original.Data().ID, demand.Data().ID)
	require.EqualValues(t, domain.MaxQuantity, demand.Data().Required)
	_, err = f.service.AddManualDemand(ctx, owner, list, product, operation, 1)
	require.NoError(t, err)
	_, err = f.service.CreateManualDemand(ctx, owner, list, product, 1)
	require.ErrorIs(t, err, domain.ErrInvalidDemand)
	demands, err := f.service.ListDemands(ctx, owner, list)
	require.NoError(t, err)
	require.Len(t, demands, 1)
	require.EqualValues(t, domain.MaxQuantity, demands[0].Data().Required)
}

func TestManualAdditionAfterCompletedQuantityLimit(t *testing.T) {
	f := newFixture(t)
	ctx := t.Context()
	owner, product, inventory := uuid.New(), uuid.New(), uuid.New()
	list := f.createList(t, owner)
	original, err := f.service.CreateManualDemand(ctx, owner, list, product, domain.MaxQuantity)
	require.NoError(t, err)
	require.NoError(t, f.service.ConfirmPurchase(
		ctx, owner, list, uuid.New(), original.Data().ID, inventory, domain.MaxQuantity,
	))

	next, err := f.service.CreateManualDemand(ctx, owner, list, product, 1)
	require.NoError(t, err)
	require.NotEqual(t, original.Data().ID, next.Data().ID)
	require.EqualValues(t, 1, next.Remaining())

	demands, err := f.service.ListDemands(ctx, owner, list)
	require.NoError(t, err)
	require.Len(t, demands, 2)
	for _, demand := range demands {
		if demand.Data().ID == original.Data().ID {
			require.EqualValues(t, domain.MaxQuantity, demand.Data().Purchased)
			require.Zero(t, demand.Remaining())
			require.False(t, demand.Data().Cancelled)
		}
	}
}

func TestManualAdditionReplayProjectsPendingPurchases(t *testing.T) {
	f := newFixture(t)
	ctx := t.Context()
	owner, product, inventory := uuid.New(), uuid.New(), uuid.New()
	list := f.createList(t, owner)
	demand, err := f.service.CreateManualDemand(ctx, owner, list, product, 10)
	require.NoError(t, err)
	operation := uuid.New()
	require.NoError(t, f.service.ConfirmPurchase(ctx, owner, list, operation, demand.Data().ID, inventory, 4))

	addition := uuid.New()
	for range 2 {
		updated, err := f.service.AddManualDemand(ctx, owner, list, product, addition, 3)
		require.NoError(t, err)
		require.Equal(t, demand.Data().ID, updated.Data().ID)
		require.EqualValues(t, 13, updated.Data().Required)
		require.EqualValues(t, 4, updated.Data().Purchased)
		require.EqualValues(t, 4, updated.Data().Pending)
		require.EqualValues(t, 9, updated.Remaining())
	}
}

func TestWaitingMealItemsProjection(t *testing.T) {
	f := newFixture(t)
	ctx := t.Context()
	owner, product, otherProduct := uuid.New(), uuid.New(), uuid.New()
	list := f.createList(t, owner)
	first := domain.Source{
		MealPlanID: uuid.New(),
		MealItemID: uuid.New(),
		Revision:   uuid.New(),
	}
	second := domain.Source{
		MealPlanID: first.MealPlanID,
		MealItemID: uuid.New(),
		Revision:   uuid.New(),
	}
	revision := first
	revision.Revision = uuid.New()
	for _, source := range []domain.Source{first, second, revision} {
		require.NoError(t, f.service.RecordShortages(ctx, app.AllocationResult{
			ActorID: owner,
			ListID:  list,
			Source:  source,
			Version: 1,
			Shortages: []app.Shortage{
				{
					ProductID: product,
					Quantity:  5,
				},
				{
					ProductID: otherProduct,
					Quantity:  2,
				},
			},
		}))
	}
	_, err := f.service.CreateManualDemand(ctx, owner, list, product, 9)
	require.NoError(t, err)
	router := purchaseTestRouter(t, f)
	path := "/api/public/v1/shopping-lists/" + list.String() + "/demands"
	check := func(expected int) {
		t.Helper()
		response := numericRequest(router, owner, http.MethodGet, path, "")
		require.Equal(t, http.StatusOK, response.Code, response.Body.String())
		var projection struct {
			WaitingMealItems *int `json:"waitingMealItems"`
		}
		require.NoError(t, json.Unmarshal(response.Body.Bytes(), &projection))
		require.NotNil(t, projection.WaitingMealItems)
		require.Equal(t, expected, *projection.WaitingMealItems)
		require.NotContains(t, response.Body.String(), first.MealItemID.String())
	}
	check(2)
	require.NoError(t, f.service.CancelShortages(ctx, owner, list, second))
	check(1)
	require.NoError(t, f.service.CancelShortages(ctx, owner, list, first))
	check(1)
	require.NoError(t, f.service.CancelShortages(ctx, owner, list, revision))
	check(0)
	require.Equal(t, http.StatusNotFound, numericRequest(router, uuid.New(), http.MethodGet, path, "").Code)
}
