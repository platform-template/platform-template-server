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

	"recipes/internal/recipes/app"
	public "recipes/internal/recipes/infra/handlers/public"

	"github.com/go-chi/chi/v5"
	"github.com/stretchr/testify/require"
)

func testRecipeHTTP(t *testing.T, service *app.Service, product uuid.UUID) {
	t.Helper()
	users := map[string]uuid.UUID{"owner": uuid.New(), "stranger": uuid.New()}
	app.NewUserCheckingService(
		service,
		knownUsers{ids: map[uuid.UUID]bool{users["owner"]: true, users["stranger"]: true}},
	)
	register, err := public.Register(service, slog.Default())
	require.NoError(t, err)
	router := chi.NewRouter()
	require.NoError(t, register(router))
	request := func(method, path, token, body, origin string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		if user, ok := users[token]; ok {
			req.Header.Set("X-Auth-User", user.String())
		} else if token != "" {
			req.Header.Set("X-Auth-User", token)
		}
		if origin != "" {
			req.Header.Set("Origin", origin)
		}
		if body != "" {
			req.Header.Set("Content-Type", "application/json")
		}
		result := httptest.NewRecorder()
		router.ServeHTTP(result, req)
		return result
	}
	base := "/api/public/v1/recipes"
	body := fmt.Sprintf(
		`{"name":"Soup","description":"","instructions":"Cook","servings":2,"ingredients":[{"productId":%q,"quantity":5}]}`,
		product.String(),
	)
	require.Equal(t, http.StatusUnauthorized, request("GET", base, "", "", "").Code)
	require.Equal(t, http.StatusUnauthorized, request("GET", base, "invalid", "", "").Code)
	require.Equal(t, http.StatusForbidden, request("POST", base, "owner", body, "https://evil.example").Code)
	created := request("POST", base, "owner", body, "")
	require.Equal(t, http.StatusCreated, created.Code, created.Body.String())
	var item struct {
		ID string `json:"id"`
	}
	require.NoError(t, json.Unmarshal(created.Body.Bytes(), &item))
	require.NotEmpty(t, item.ID)
	path := base + "/" + item.ID
	require.Equal(t, http.StatusNotFound, request("GET", path, "stranger", "", "").Code)
	require.Equal(t, http.StatusOK, request("GET", path, "owner", "", "").Code)
	scaled := request("GET", path+"/ingredients?servings=3", "owner", "", "")
	require.Equal(t, http.StatusOK, scaled.Code, scaled.Body.String())
	require.Contains(t, scaled.Body.String(), `"quantity":8`)
	require.Equal(t, http.StatusNoContent, request("PUT", path, "owner", body, "").Code)
	require.Equal(t, http.StatusNotFound, request("DELETE", path, "stranger", "", "").Code)
	membersPath := path + "/members"
	grant := fmt.Sprintf(`{"userId":%q,"role":"viewer"}`, users["stranger"].String())
	require.Equal(t, http.StatusForbidden, request("GET", membersPath, "stranger", "", "").Code)
	require.Equal(t, http.StatusNoContent, request("POST", membersPath, "owner", grant, "").Code)
	require.Equal(t, http.StatusOK, request("GET", membersPath, "stranger", "", "").Code)
	require.Equal(t, http.StatusOK, request("GET", path, "stranger", "", "").Code)
	require.Equal(t, http.StatusNotFound, request("PUT", path, "stranger", body, "").Code)
	memberPath := membersPath + "/" + users["stranger"].String()
	require.Equal(t, http.StatusForbidden, request("PUT", memberPath, "stranger", `{"role":"owner"}`, "").Code)
	require.Equal(t, http.StatusNoContent, request("PUT", memberPath, "owner", `{"role":"editor"}`, "").Code)
	require.Equal(t, http.StatusNoContent, request("PUT", path, "stranger", body, "").Code)
	require.Equal(t, http.StatusNoContent, request("DELETE", memberPath, "owner", "", "").Code)
	require.Equal(t, http.StatusNotFound, request("GET", path, "stranger", "", "").Code)

	require.Equal(t, http.StatusNoContent, request("DELETE", path, "owner", "", "").Code)
	require.Equal(t, http.StatusNotFound, request("GET", path, "owner", "", "").Code)
}
