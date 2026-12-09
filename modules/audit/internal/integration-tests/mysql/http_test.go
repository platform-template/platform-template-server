package mysql_tests

import (
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"
	"uuid"

	"github.com/distributed-programming-2026/go-sdk/pkg/mysql"
	"github.com/distributed-programming-2026/go-sdk/pkg/uow"
	"github.com/go-chi/chi/v5"
	"github.com/stretchr/testify/require"

	"audit/internal/audit/app"
	"audit/internal/audit/infra/handlers/public"
	auditmysql "audit/internal/audit/infra/mysql"
)

func TestAuditHTTP(t *testing.T) {
	unit := uow.NewUnitOfWork(mysql.NewConnectionPool(testClient), auditmysql.NewRepositoryProvider)
	svc := app.NewService(unit)
	actor := uuid.New()
	input := app.RecordAuditEntryInput{
		EventID:       "http/" + uuid.New().String(),
		ActorID:       &actor,
		ModuleKey:     "http_test",
		Action:        "http.login",
		TargetType:    "account",
		TargetID:      "account:123",
		CorrelationID: "request:123",
		RequestID:     "Client/" + uuid.New().String(),
		Metadata:      []byte(`{"ok":true}`),
		OccurredAt:    time.Now(),
	}
	_, err := svc.RecordAuditEntry(t.Context(), input)
	require.NoError(t, err)
	register, err := public.Register(svc, slog.New(slog.NewTextHandler(io.Discard, nil)))
	require.NoError(t, err)
	router := chi.NewRouter()
	require.NoError(t, register(router))
	server := httptest.NewServer(router)
	defer server.Close()

	request := func(path, identity string) (int, []byte) {
		t.Helper()
		req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, server.URL+path, http.NoBody)
		require.NoError(t, err)
		if identity != "" {
			req.Header.Set("X-Auth-User", identity)
		}
		req.Header.Set("X-User-ID", uuid.New().String())
		response, err := server.Client().Do(req)
		require.NoError(t, err)
		defer response.Body.Close()
		body, err := io.ReadAll(response.Body)
		require.NoError(t, err)
		return response.StatusCode, body
	}
	base := "/api/public/v1/audit/entries"
	accessCases := []struct {
		identity string
		status   int
	}{
		{"", 401},
		{"invalid", 401},
		{uuid.Nil().String(), 401},
	}
	for _, path := range []string{base, base + "/by-event-id?eventId=missing"} {
		for _, test := range accessCases {
			statusCode, _ := request(path, test.identity)
			require.Equal(t, test.status, statusCode)
		}
	}
	for _, query := range []string{"?requestId=" + strings.Repeat("x", 256), "?requestId=bad%09value", "?actorId=bad", "?from=bad", "?limit=101", "?offset=-1"} {
		statusCode, _ := request(base+query, actor.String())
		require.Equal(t, http.StatusBadRequest, statusCode)
	}
	statusCode, body := request(base+"?actorId="+actor.String()+"&limit=1", actor.String())
	require.Equal(t, http.StatusOK, statusCode)
	var result struct {
		Entries []struct {
			EventID  string         `json:"eventId"`
			Metadata map[string]any `json:"metadata"`
		} `json:"entries"`
	}
	require.NoError(t, json.Unmarshal(body, &result))
	require.Len(t, result.Entries, 1)
	require.Equal(t, input.EventID, result.Entries[0].EventID)
	require.Equal(t, true, result.Entries[0].Metadata["ok"])
	statusCode, body = request(base+"/by-event-id?eventId="+url.QueryEscape(input.EventID), actor.String())
	require.Equal(t, http.StatusOK, statusCode)
	var entry map[string]any
	require.NoError(t, json.Unmarshal(body, &entry))
	require.Equal(t, actor.String(), entry["actorId"])
	require.Equal(t, input.TargetType, entry["targetType"])
	require.Equal(t, input.TargetID, entry["targetId"])
	require.Equal(t, input.CorrelationID, entry["correlationId"])
	require.Equal(t, input.RequestID, entry["requestId"])
	statusCode, body = request(base+"?requestId="+url.QueryEscape(input.RequestID), actor.String())
	require.Equal(t, http.StatusOK, statusCode)
	require.NoError(t, json.Unmarshal(body, &result))
	require.Len(t, result.Entries, 1)
	require.Equal(t, input.EventID, result.Entries[0].EventID)
	statusCode, body = request(base+"?requestId="+url.QueryEscape(strings.ToLower(input.RequestID)), actor.String())
	require.Equal(t, http.StatusOK, statusCode)
	require.NoError(t, json.Unmarshal(body, &result))
	require.Empty(t, result.Entries)

	emptyInput := app.RecordAuditEntryInput{
		EventID:    "http/" + uuid.New().String(),
		ModuleKey:  "http_test",
		Action:     "http.login",
		OccurredAt: time.Now(),
	}
	_, err = svc.RecordAuditEntry(t.Context(), emptyInput)
	require.NoError(t, err)
	statusCode, body = request(base+"/by-event-id?eventId="+url.QueryEscape(emptyInput.EventID), actor.String())
	require.Equal(t, http.StatusOK, statusCode)
	entry = nil
	require.NoError(t, json.Unmarshal(body, &entry))
	for _, field := range []string{"actorId", "targetType", "targetId", "correlationId"} {
		require.NotContains(t, entry, field)
	}
	statusCode, body = request(base+"?moduleKey=http_test", actor.String())
	require.Equal(t, http.StatusOK, statusCode)
	var list struct {
		Entries []map[string]any `json:"entries"`
	}
	require.NoError(t, json.Unmarshal(body, &list))
	foundEmpty := false
	for _, item := range list.Entries {
		if item["eventId"] != emptyInput.EventID {
			continue
		}
		foundEmpty = true
		for _, field := range []string{"actorId", "targetType", "targetId", "correlationId"} {
			require.NotContains(t, item, field)
		}
	}
	require.True(t, foundEmpty)
	statusCode, _ = request(base+"/by-event-id?eventId=missing", actor.String())
	require.Equal(t, http.StatusNotFound, statusCode)
	_, body = request(base+"?actorId="+uuid.New().String(), actor.String())
	require.NoError(t, json.Unmarshal(body, &result))
	require.NotNil(t, result.Entries)
	require.Empty(t, result.Entries)
}
