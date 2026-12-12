package mysql_tests

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"uuid"

	"mealplanner/internal/mealplanner/app"
	"mealplanner/internal/mealplanner/domain"
	public "mealplanner/internal/mealplanner/infra/handlers/public"
	mealdb "mealplanner/internal/mealplanner/infra/mysql"

	"github.com/go-chi/chi/v5"
	"github.com/stretchr/testify/require"
)

type settingsInventoryAccess struct {
	allowed map[uuid.UUID]map[uuid.UUID]bool
	owned   map[uuid.UUID]map[uuid.UUID]bool
}

func (s settingsInventoryAccess) ValidateProduct(context.Context, uuid.UUID) error { return nil }

func (s settingsInventoryAccess) CheckEditors(_ context.Context, actor uuid.UUID, ids []uuid.UUID) error {
	for _, id := range ids {
		if !s.allowed[actor][id] {
			return domain.ErrResourceAccessDenied
		}
	}
	return nil
}

func (s settingsInventoryAccess) CheckOwners(_ context.Context, actor uuid.UUID, ids []uuid.UUID) error {
	for _, id := range ids {
		if !s.owned[actor][id] {
			return domain.ErrResourceAccessDenied
		}
	}
	return nil
}

func TestPlanSettingsHTTP(t *testing.T) {
	f := newFixture(t)
	ctx := t.Context()
	owner, editor, viewer, stranger, coOwner := uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New()
	first, second, third := uuid.New(), uuid.New(), uuid.New()
	svc := app.NewPlanningService(
		app.NewUserCheckingService(f.service, knownUsers{
			owner:   true,
			coOwner: true,
			editor:  true,
			viewer:  true,
		}),
		app.PlanningDependencies{
			Inventory: settingsInventoryAccess{
				allowed: map[uuid.UUID]map[uuid.UUID]bool{
					owner:   {first: true, second: true, third: true},
					coOwner: {first: true, second: true},
					editor:  {second: true},
					viewer:  {second: true},
				},
				owned: map[uuid.UUID]map[uuid.UUID]bool{
					owner:   {first: true, third: true},
					coOwner: {second: true},
				},
			},
		},
	)
	register, err := public.Register(svc, slog.Default())
	require.NoError(t, err)
	router := chi.NewRouter()
	require.NoError(t, register(router))
	request := func(method, path string, actor uuid.UUID, body string) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.Header.Set("X-Auth-User", actor.String())
		req.Header.Set("Content-Type", "application/json")
		response := httptest.NewRecorder()
		router.ServeHTTP(response, req)
		return response
	}
	const base = "/api/public/v1/meal-plans"
	input := func(ids ...uuid.UUID) string {
		body, err := json.Marshal(map[string]any{"inventoryIds": ids})
		require.NoError(t, err)
		return string(body)
	}
	created := request("POST", base, owner,
		`{"name":"Week","inventoryIds":["`+first.String()+`"],"timeZone":"Europe/Vienna"}`)
	require.Equal(t, http.StatusCreated, created.Code, created.Body.String())
	var result struct {
		ID           string   `json:"id"`
		InventoryIDs []string `json:"inventoryIds"`
		TimeZone     string   `json:"timeZone"`
	}
	require.NoError(t, json.Unmarshal(created.Body.Bytes(), &result))
	require.Equal(t, []string{first.String()}, result.InventoryIDs)
	require.Equal(t, "Europe/Vienna", result.TimeZone)
	planID, err := uuid.Parse(result.ID)
	require.NoError(t, err)
	path := base + "/" + result.ID
	require.NoError(t, svc.Grant(ctx, owner, planID, coOwner, domain.Owner))
	require.NoError(t, svc.Grant(ctx, owner, planID, editor, domain.Editor))
	require.NoError(t, svc.Grant(ctx, owner, planID, viewer, domain.Viewer))
	require.Equal(t, http.StatusNotFound, request("PUT", path+"/inventories", editor, input(first)).Code)
	require.Equal(t, http.StatusNotFound, request("PUT", path+"/inventories", viewer, input(second)).Code)
	require.Equal(t, http.StatusNotFound, request("PUT", path+"/inventories", stranger, input(second)).Code)
	require.Equal(t, http.StatusBadRequest, request("PUT", path+"/inventories", owner, input(first, first)).Code)
	require.Equal(t, http.StatusNotFound, request("PUT", path+"/inventories", editor, input(second)).Code)
	require.Equal(t, http.StatusNoContent, request("PUT", path+"/inventories", coOwner, input(first, second)).Code)
	retained := request("GET", path, owner, "")
	require.Equal(t, http.StatusOK, retained.Code)
	require.NoError(t, json.Unmarshal(retained.Body.Bytes(), &result))
	require.Equal(t, []string{first.String(), second.String()}, result.InventoryIDs)
	require.Equal(t, http.StatusNoContent, request("PUT", path+"/inventories", owner, input(first, third)).Code)
	require.Equal(t, http.StatusNoContent, request("PATCH", path, owner, `{"name":"Renamed"}`).Code)
	got := request("GET", path, owner, "")
	require.Equal(t, http.StatusOK, got.Code, got.Body.String())
	require.NoError(t, json.Unmarshal(got.Body.Bytes(), &result))
	require.Equal(t, []string{first.String(), third.String()}, result.InventoryIDs)
	require.Equal(t, "Europe/Vienna", result.TimeZone)
	require.NoError(t, svc.UpdatePlanInventories(ctx, owner, planID, []uuid.UUID{}))
	clearedUpdate := request("PUT", path+"/inventories", owner, `{"inventoryIds":[]}`)
	require.Equal(t, http.StatusNoContent, clearedUpdate.Code, clearedUpdate.Body.String())
	cleared := request("GET", path, owner, "")
	require.Equal(t, http.StatusOK, cleared.Code, cleared.Body.String())
	require.NoError(t, json.Unmarshal(cleared.Body.Bytes(), &result))
	require.Empty(t, result.InventoryIDs)
	require.Equal(t, http.StatusForbidden, request("PUT", path+"/inventories", owner, input(second)).Code)
	require.Equal(t, http.StatusNoContent, request("PUT", path+"/inventories", owner, input(third)).Code)
	listed := request("GET", base, owner, "")
	require.Equal(t, http.StatusOK, listed.Code, listed.Body.String())
	require.Contains(t, listed.Body.String(), third.String())
	require.Contains(t, listed.Body.String(), "Europe/Vienna")
	require.NotContains(t, listed.Body.String(), first.String())

	require.Equal(t, http.StatusForbidden, request("POST", base, editor,
		`{"name":"Denied","inventoryIds":["`+first.String()+`"]}`).Code)
	require.Equal(t, http.StatusBadRequest, request("POST", base, owner,
		`{"name":"Invalid zone","timeZone":"Local"}`).Code)
	require.Equal(t, http.StatusBadRequest, request("POST", base, owner,
		`{"name":"Invalid inventories","inventoryIds":[]}`).Code)
	legacy := request("POST", base, owner, `{"name":"Legacy client"}`)
	require.Equal(t, http.StatusCreated, legacy.Code, legacy.Body.String())
	require.Contains(t, legacy.Body.String(), `"inventoryIds":[]`)
	require.Contains(t, legacy.Body.String(), `"timeZone":"UTC"`)
}

func TestLegacyPlanSettingsDefaultsInRepository(t *testing.T) {
	f := newFixture(t)
	ctx := t.Context()
	id := uuid.New()
	_, err := f.client.ExecContext(
		ctx,
		"test.legacy_plan",
		"INSERT INTO meal_plans (id,name) VALUES (?,?)",
		id[:],
		"Legacy",
	)
	require.NoError(t, err)

	plan, err := mealdb.NewRepositoryProvider(f.client).Plan(ctx).GetByID(id)
	require.NoError(t, err)
	require.NotNil(t, plan)
	require.NotNil(t, plan.InventoryIDs())
	require.Empty(t, plan.InventoryIDs())
	require.Equal(t, "UTC", plan.TimeZone())
}

func TestPlanInventoryUpdateDoesNotRewriteExistingItemSnapshot(t *testing.T) {
	f := newFixture(t)
	ctx := t.Context()
	owner := uuid.New()
	input, deps, _ := f.planningInput(t, owner)
	svc := app.NewPlanningService(f.service, deps)
	item, err := svc.Schedule(ctx, owner, input)
	require.NoError(t, err)

	require.NoError(t, svc.UpdatePlanInventories(ctx, owner, input.PlanID, []uuid.UUID{uuid.New()}))
	stored, err := svc.GetItem(ctx, owner, input.PlanID, item.Data().ID)
	require.NoError(t, err)
	require.Equal(t, item.Data().InventoryIDs, stored.Data().InventoryIDs)
	require.Equal(t, item.Data().ShoppingListID, stored.Data().ShoppingListID)
	require.Equal(t, item.Data().Revision, stored.Data().Revision)
}
