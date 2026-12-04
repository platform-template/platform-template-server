package mysql_tests

import (
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"uuid"

	"shopping/internal/shopping/app"
	"shopping/internal/shopping/infra/handlers/public"

	"github.com/go-chi/chi/v5"
	"github.com/stretchr/testify/require"
)

func TestShoppingMembershipHTTP(t *testing.T) {
	f := newFixture(t)
	owner, viewer, outsider := uuid.New(), uuid.New(), uuid.New()
	listID := f.createList(t, owner)
	f.createList(t, outsider)
	app.NewUserCheckingService(f.service, knownUsers{ids: map[uuid.UUID]bool{owner: true, viewer: true}})
	register, err := public.Register(f.service, slog.New(slog.NewTextHandler(io.Discard, nil)))
	require.NoError(t, err)
	router := chi.NewRouter()
	require.NoError(t, register(router))

	request := func(method, path string, actor uuid.UUID, body string) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequestWithContext(t.Context(), method, path, strings.NewReader(body))
		if actor != uuid.Nil() {
			req.Header.Set("X-Auth-User", actor.String())
		}
		if body != "" {
			req.Header.Set("Content-Type", "application/json")
		}
		response := httptest.NewRecorder()
		router.ServeHTTP(response, req)
		return response
	}
	base := "/api/public/v1/shopping-lists"
	listPath := base + "/" + listID.String()
	members := listPath + "/members"
	memberPath := members + "/" + viewer.String()
	grant := fmt.Sprintf(`{"userId":%q,"role":"viewer"}`, viewer.String())
	require.Equal(t, http.StatusUnauthorized, request(http.MethodGet, members, uuid.Nil(), "").Code)
	require.Equal(t, http.StatusForbidden, request(http.MethodGet, members, outsider, "").Code)
	require.Equal(t, http.StatusNotFound, request(http.MethodGet, listPath, outsider, "").Code)
	require.Equal(t, http.StatusNoContent, request(http.MethodPost, members, owner, grant).Code)

	response := request(http.MethodGet, base, viewer, "")
	require.Equal(t, http.StatusOK, response.Code, response.Body.String())
	var lists struct {
		Lists []struct {
			ID   string `json:"id"`
			Role string `json:"role"`
		} `json:"lists"`
	}
	require.NoError(t, json.Unmarshal(response.Body.Bytes(), &lists))
	require.Len(t, lists.Lists, 1)
	require.Equal(t, listID.String(), lists.Lists[0].ID)
	require.Equal(t, "viewer", lists.Lists[0].Role)
	require.Equal(t, http.StatusOK, request(http.MethodGet, members, viewer, "").Code)
	require.Equal(t, http.StatusOK, request(http.MethodGet, listPath+"/demands", viewer, "").Code)
	require.Equal(t, http.StatusNotFound, request(http.MethodPatch, listPath, viewer, `{"name":"Forbidden"}`).Code)
	require.Equal(t, http.StatusForbidden, request(http.MethodPut, memberPath, viewer, `{"role":"owner"}`).Code)

	require.Equal(t, http.StatusNoContent, request(http.MethodPut, memberPath, owner, `{"role":"editor"}`).Code)
	require.Equal(t, http.StatusNoContent, request(http.MethodPatch, listPath, viewer, `{"name":"Shared"}`).Code)
	require.Equal(t, http.StatusForbidden, request(http.MethodDelete, members+"/"+owner.String(), owner, "").Code)
	require.Equal(t, http.StatusNoContent, request(http.MethodDelete, memberPath, owner, "").Code)
	require.Equal(t, http.StatusNotFound, request(http.MethodGet, listPath, viewer, "").Code)
	require.Equal(t, http.StatusForbidden, request(http.MethodGet, members, viewer, "").Code)
}
