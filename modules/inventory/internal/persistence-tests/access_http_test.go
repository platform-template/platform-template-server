package persistence_tests

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"uuid"

	sharedaccess "github.com/distributed-programming-2026/lib/access"

	"inventory/internal/inventory/app"
	"inventory/internal/inventory/domain"
	"inventory/internal/inventory/infra/handlers/public"

	"github.com/go-chi/chi/v5"
	"github.com/stretchr/testify/require"
)

type inventoryGrants struct {
	inventoryID uuid.UUID
	role        string
	err         error
}

func (g *inventoryGrants) CanViewInventory(_ context.Context, userID, inventoryID uuid.UUID) (bool, error) {
	return userID == httpUserID && inventoryID == g.inventoryID && g.role != "", g.err
}

func (g *inventoryGrants) CanEditInventory(_ context.Context, userID, inventoryID uuid.UUID) (bool, error) {
	return userID == httpUserID && inventoryID == g.inventoryID && g.role == "editor", g.err
}

func (g *inventoryGrants) ListInventories(_ context.Context, userID uuid.UUID) (sharedaccess.ResourceRoles, error) {
	if userID != httpUserID || g.role == "" {
		return nil, g.err
	}
	return sharedaccess.ResourceRoles{g.inventoryID: g.role}, g.err
}

func TestSharedInventoryHTTP(t *testing.T) {
	svc := newService()
	shared, err := svc.CreateOwnedInventory(t.Context(), httpAdminID, "Холодос Величайшего")
	require.NoError(t, err)
	_, err = svc.CreateOwnedInventory(t.Context(), httpUserID, "Закуп на лейт")
	require.NoError(t, err)
	product, err := svc.CreateProduct(t.Context(), "Рис "+uuid.New().String(), domain.UnitGrams)
	require.NoError(t, err)

	grants := &inventoryGrants{inventoryID: shared.ID(), role: "viewer"}
	app.NewAccessCheckingService(svc, grants)
	register, err := public.Register(
		svc,
		slog.New(slog.NewTextHandler(io.Discard, nil)),
	)
	require.NoError(t, err)
	router := chi.NewRouter()
	require.NoError(t, register(router))

	request := func(method, path, token, body string) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequestWithContext(t.Context(), method, path, strings.NewReader(body))
		setGatewayActor(req, token)
		if body != "" {
			req.Header.Set("Content-Type", "application/json")
		}
		response := httptest.NewRecorder()
		router.ServeHTTP(response, req)
		return response
	}

	base := "/api/public/v1/inventories"
	inventoryPath := base + "/" + shared.ID().String()
	stockPath := inventoryPath + "/stocks/" + product.ID().String()

	t.Run("viewer sees only accessible inventory", func(t *testing.T) {
		response := request(http.MethodGet, base, "user", "")
		require.Equal(t, http.StatusOK, response.Code, response.Body.String())

		var list struct {
			Inventories []struct {
				ID   string `json:"id"`
				Role string `json:"role"`
			} `json:"inventories"`
		}
		require.NoError(t, json.Unmarshal(response.Body.Bytes(), &list))
		require.Len(t, list.Inventories, 1)
		require.Equal(t, shared.ID().String(), list.Inventories[0].ID)
		require.Equal(t, "viewer", list.Inventories[0].Role)
	})

	t.Run("viewer can read but cannot replenish", func(t *testing.T) {
		require.Equal(t, http.StatusOK, request(http.MethodGet, inventoryPath, "user", "").Code)
		require.Equal(t, http.StatusOK, request(http.MethodGet, inventoryPath+"/stocks", "user", "").Code)
		require.Equal(t, http.StatusOK, request(http.MethodGet, stockPath, "user", "").Code)
		response := request(http.MethodPost, stockPath+"/add", "user", `{"quantity":250}`)
		require.Equal(t, http.StatusNotFound, response.Code)
	})

	t.Run("editor can replenish shared inventory", func(t *testing.T) {
		grants.role = "editor"
		response := request(http.MethodPost, stockPath+"/add", "user", `{"quantity":250}`)
		require.Equal(t, http.StatusNoContent, response.Code, response.Body.String())

		stock, err := svc.GetStock(t.Context(), shared.ID(), product.ID())
		require.NoError(t, err)
		require.EqualValues(t, 250, stock.Quantity)
	})

	t.Run("legacy ownership does not override Access", func(t *testing.T) {
		response := request(http.MethodGet, inventoryPath, "admin", "")
		require.Equal(t, http.StatusNotFound, response.Code)
	})

	t.Run("unavailable Access does not fall back to ownership", func(t *testing.T) {
		grants.err = errors.New("access unavailable")
		require.Equal(t, http.StatusInternalServerError, request(http.MethodGet, base, "admin", "").Code)
		require.Equal(t, http.StatusInternalServerError, request(http.MethodGet, inventoryPath, "admin", "").Code)
	})
}
