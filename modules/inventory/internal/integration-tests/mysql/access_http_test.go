package mysql_tests

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"uuid"

	"github.com/go-chi/chi/v5"
	"github.com/stretchr/testify/require"

	"inventory/internal/inventory/app"
	"inventory/internal/inventory/domain"
	"inventory/internal/inventory/infra/handlers/public"
)

type knownUsers struct{ ids map[uuid.UUID]bool }

func (u knownUsers) UserExists(_ context.Context, id uuid.UUID) (bool, error) { return u.ids[id], nil }

func TestSharedInventoryHTTP(t *testing.T) {
	svc := newService()
	shared, err := svc.CreateOwnedInventory(t.Context(), httpAdminID, "Холодос Величайшего")
	require.NoError(t, err)
	_, err = svc.CreateOwnedInventory(t.Context(), uuid.New(), "Закуп на лейт")
	require.NoError(t, err)
	product, err := svc.CreateProduct(t.Context(), "Рис "+uuid.New().String(), domain.UnitGrams)
	require.NoError(t, err)

	app.NewUserCheckingService(svc, knownUsers{
		ids: map[uuid.UUID]bool{
			httpUserID:  true,
			httpAdminID: true,
		},
	})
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
	membersPath := inventoryPath + "/members"
	grant := func(id uuid.UUID) string {
		return fmt.Sprintf(`{"userId":%q,"role":"viewer"}`, id.String())
	}
	require.Equal(t, http.StatusBadRequest, request(http.MethodPost, membersPath, "admin", grant(uuid.New())).Code)
	response := request(http.MethodPost, membersPath, "admin", grant(httpUserID))
	require.Equal(t, http.StatusNoContent, response.Code, response.Body.String())
	inheritedViewer := uuid.New()
	require.NoError(t, svc.ApplyPlanAccess(t.Context(), domain.PlanAccessSnapshot{
		PlanID:       uuid.New(),
		Version:      1,
		AuthorizerID: httpAdminID,
		InventoryIDs: []uuid.UUID{shared.ID()},
		Members: []domain.PlanAccessMember{
			{
				UserID: httpAdminID,
				Role:   domain.Owner,
			},
			{
				UserID: inheritedViewer,
				Role:   domain.Viewer,
			},
		},
	}))
	require.Equal(t, http.StatusForbidden,
		request(http.MethodDelete, membersPath+"/"+inheritedViewer.String(), "admin", "").Code)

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
		require.Equal(
			t,
			http.StatusNoContent,
			request(http.MethodPut, membersPath+"/"+httpUserID.String(), "admin", `{"role":"editor"}`).Code,
		)
		response := request(http.MethodPost, stockPath+"/add", "user", `{"quantity":250}`)
		require.Equal(t, http.StatusNoContent, response.Code, response.Body.String())

		stock, err := svc.GetStock(app.WithTrustedInternal(t.Context()), shared.ID(), product.ID())
		require.NoError(t, err)
		require.EqualValues(t, 250, stock.Quantity)
	})

	t.Run("owner can manage membership, editor cannot", func(t *testing.T) {
		require.Equal(t, http.StatusOK, request(http.MethodGet, inventoryPath+"/members", "user", "").Code)
		body := `{"role":"owner"}`
		require.Equal(
			t,
			http.StatusForbidden,
			request(http.MethodPut, inventoryPath+"/members/"+httpUserID.String(), "user", body).Code,
		)
		require.Equal(
			t,
			http.StatusForbidden,
			request(http.MethodDelete, inventoryPath+"/members/"+httpAdminID.String(), "admin", "").Code,
		)
		require.Equal(
			t,
			http.StatusNoContent,
			request(http.MethodDelete, inventoryPath+"/members/"+httpUserID.String(), "admin", "").Code,
		)
		require.Equal(t, http.StatusNotFound, request(http.MethodGet, inventoryPath, "user", "").Code)
		require.Equal(t, http.StatusOK, request(http.MethodGet, inventoryPath, "admin", "").Code)
	})
}

func TestReservationLookupHTTP(t *testing.T) {
	svc := newService()
	ctx := t.Context()
	owner, viewer, stranger := uuid.New(), uuid.New(), uuid.New()
	app.NewUserCheckingService(svc, knownUsers{
		ids: map[uuid.UUID]bool{
			owner:  true,
			viewer: true,
		},
	})
	inventory, err := svc.CreateOwnedInventory(ctx, owner, "Reservation lookup")
	require.NoError(t, err)
	other, err := svc.CreateOwnedInventory(ctx, owner, "Other inventory")
	require.NoError(t, err)
	require.NoError(t, svc.Grant(ctx, owner, inventory.ID(), viewer, domain.Viewer))
	product, err := svc.CreateProduct(ctx, "Reservation lookup "+uuid.New().String(), domain.UnitGrams)
	require.NoError(t, err)
	ownerCtx := app.WithActor(ctx, owner)
	require.NoError(t, svc.CreateStock(ownerCtx, inventory.ID(), product.ID()))
	require.NoError(t, svc.AddStock(ownerCtx, inventory.ID(), product.ID(), 10))
	id := uuid.New()
	require.NoError(t, svc.Reserve(ownerCtx, inventory.ID(), id, []domain.ReservationItem{
		{
			ProductID: product.ID(),
			Quantity:  3,
		},
	}))
	register, err := public.Register(svc, slog.Default())
	require.NoError(t, err)
	router := chi.NewRouter()
	require.NoError(t, register(router))
	request := func(actor, inventoryID, reservationID uuid.UUID) *httptest.ResponseRecorder {
		t.Helper()
		path := "/api/public/v1/inventories/" + inventoryID.String() + "/reservations/" + reservationID.String()
		req := httptest.NewRequestWithContext(ctx, http.MethodGet, path, nil)
		if actor != uuid.Nil() {
			req.Header.Set("X-Auth-User", actor.String())
		}
		response := httptest.NewRecorder()
		router.ServeHTTP(response, req)
		return response
	}

	got := request(viewer, inventory.ID(), id)
	require.Equal(t, http.StatusOK, got.Code, got.Body.String())
	require.Contains(t, got.Body.String(), product.ID().String())
	require.Contains(t, got.Body.String(), `"quantity":3`)
	require.Equal(t, http.StatusNotFound, request(stranger, inventory.ID(), id).Code)
	require.Equal(t, http.StatusNotFound, request(owner, other.ID(), id).Code)
	require.Equal(t, http.StatusNotFound, request(owner, inventory.ID(), uuid.New()).Code)
	require.Equal(t, http.StatusUnauthorized, request(uuid.Nil(), inventory.ID(), id).Code)
	require.NoError(t, svc.Revoke(ctx, owner, inventory.ID(), viewer))
	require.Equal(t, http.StatusNotFound, request(viewer, inventory.ID(), id).Code)
}
