package mysql_tests

import (
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"uuid"

	"shopping/internal/shopping/domain"
	public "shopping/internal/shopping/infra/handlers/public"
	shoppingdb "shopping/internal/shopping/infra/mysql"

	"github.com/distributed-programming-2026/lib/runtime/jsonnumber"
	"github.com/go-chi/chi/v5"
	"github.com/stretchr/testify/require"
)

func purchaseTestRouter(t *testing.T, f fixture) http.Handler {
	t.Helper()
	register, err := public.Register(f.service, slog.Default())
	require.NoError(t, err)
	router := chi.NewRouter()
	require.NoError(t, register(router))
	return router
}

func numericRequest(router http.Handler, owner uuid.UUID, method, path, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.Header.Set("X-Auth-User", owner.String())
	req.Header.Set("Content-Type", "application/json")
	response := httptest.NewRecorder()
	router.ServeHTTP(response, req)
	return response
}

func seedHistoricalPurchase(t *testing.T, f fixture, listID uuid.UUID, data domain.PurchaseData) {
	t.Helper()
	ctx := t.Context()
	purchase, err := domain.NewPurchase(data)
	require.NoError(t, err)
	require.NoError(t, f.unit.ExecuteWithRepositoryProvider(ctx, func(p *shoppingdb.RepositoryProvider) error {
		created, err := p.Purchase(ctx).Create(listID, purchase)
		if err != nil {
			return err
		}
		require.True(t, created)
		locked, err := p.Demand(ctx).Lock(listID, data.DemandID)
		if err != nil {
			return err
		}
		changed, err := locked.ApplyPurchase(purchase)
		if err != nil {
			return err
		}
		require.True(t, changed)
		return p.Demand(ctx).Update(locked)
	}))
}

func TestPurchaseQuantityBoundaryAndLegacyReplay(t *testing.T) {
	f := newFixture(t)
	ctx := t.Context()
	service := f.service
	owner := uuid.New()

	list, err := service.CreateList(ctx, owner, "Numeric boundaries")
	require.NoError(t, err)
	product, inventory, operation := uuid.New(), uuid.New(), uuid.New()
	demand, err := service.CreateManualDemand(ctx, owner, list.ID(), product, 5)
	require.NoError(t, err)
	demandID := demand.Data().ID
	quantity := jsonnumber.MaxSafeInteger
	router := purchaseTestRouter(t, f)
	path := "/api/public/v1/shopping-lists/" + list.ID().String() + "/demands/" + demandID.String() + "/purchases"
	request := func(method string, body string) *httptest.ResponseRecorder {
		return numericRequest(router, owner, method, path, body)
	}
	payload := func(id uuid.UUID, value int64) string {
		return fmt.Sprintf(`{"operationId":%q,"inventoryId":%q,"quantity":%d}`, id.String(), inventory.String(), value)
	}
	var before int
	require.NoError(
		t,
		f.client.QueryRowContext(ctx, "test.outbox.count", "SELECT COUNT(*) FROM event_outbox").Scan(&before),
	)
	response := request(http.MethodPost, payload(operation, quantity))
	require.Equal(t, http.StatusBadRequest, response.Code, response.Body.String())
	history, err := service.ListPurchases(ctx, owner, list.ID(), demandID)
	require.NoError(t, err)
	require.Empty(t, history)
	// Seed an operation accepted before the new command limit.
	seedHistoricalPurchase(t, f, list.ID(), domain.PurchaseData{
		ID: operation, DemandID: demandID, ProductID: product, InventoryID: inventory, Quantity: quantity,
	})
	response = request(http.MethodPost, payload(operation, quantity))
	require.Equal(t, http.StatusAccepted, response.Code, response.Body.String())
	response = request(http.MethodPost, payload(operation, quantity-1))
	require.Equal(t, http.StatusBadRequest, response.Code, response.Body.String())
	response = request(http.MethodPost, payload(uuid.New(), quantity))
	require.Equal(t, http.StatusBadRequest, response.Code, response.Body.String())
	response = request(http.MethodPost, payload(uuid.New(), 1))
	require.Equal(t, http.StatusBadRequest, response.Code, response.Body.String())
	response = request(http.MethodGet, "")
	require.Equal(t, http.StatusOK, response.Code, response.Body.String())
	var result struct {
		Purchases []struct {
			OperationID string `json:"operationId"`
			Quantity    int64
		}
	}
	require.NoError(t, json.Unmarshal(response.Body.Bytes(), &result))
	require.Len(t, result.Purchases, 1)
	require.Equal(t, operation.String(), result.Purchases[0].OperationID)
	require.Equal(t, quantity, result.Purchases[0].Quantity)
	var after int
	require.NoError(
		t,
		f.client.QueryRowContext(ctx, "test.outbox.count", "SELECT COUNT(*) FROM event_outbox").Scan(&after),
	)
	require.Equal(t, before, after)
	history, err = service.ListPurchases(ctx, owner, list.ID(), demandID)
	require.NoError(t, err)
	require.Len(t, history, 1)
	demands, err := service.ListDemands(ctx, owner, list.ID())
	require.NoError(t, err)
	require.Len(t, demands, 1)
	require.Equal(t, quantity, demands[0].Data().Purchased)
}

func TestUnsafeHistoricalPurchaseAndDemandReturnExplicitError(t *testing.T) {
	f := newFixture(t)
	owner, product := uuid.New(), uuid.New()
	listID := f.createList(t, owner)
	demand, err := f.service.CreateManualDemand(t.Context(), owner, listID, product, 5)
	require.NoError(t, err)
	seedHistoricalPurchase(t, f, listID, domain.PurchaseData{
		ID: uuid.New(), DemandID: demand.Data().ID, ProductID: product,
		InventoryID: uuid.New(), Quantity: jsonnumber.MaxSafeInteger + 1,
	})
	router := purchaseTestRouter(t, f)
	base := "/api/public/v1/shopping-lists/" + listID.String() + "/demands"

	for _, path := range []string{base, base + "/" + demand.Data().ID.String() + "/purchases"} {
		response := numericRequest(router, owner, http.MethodGet, path, "")

		require.Equal(t, http.StatusInternalServerError, response.Code, response.Body.String())
		require.Contains(t, response.Body.String(), jsonnumber.ErrUnsafeInteger.Error())
	}
}
