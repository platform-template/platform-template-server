package integration_tests

import (
	"io"
	"log/slog"
	"net/http"
	"testing"
	"time"
	"uuid"

	"github.com/distributed-programming-2026/go-sdk/pkg/amqp"
	"github.com/distributed-programming-2026/go-sdk/pkg/event"
	eventamqp "github.com/distributed-programming-2026/go-sdk/pkg/event/amqp"
	"github.com/stretchr/testify/require"

	domainevent "github.com/distributed-programming-2026/lib/event"

	auditcontract "audit/api/events"
)

func TestGenericEventIsAuditedOnce(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	connection := amqp.NewConnection(
		moduleID,
		amqp.ConnectionConfig{URL: testEnv.conf.AMQP.URL, ConnectTimeout: time.Second},
		logger,
	)
	defer func() { require.NoError(t, connection.Stop()) }()
	dispatcher, err := eventamqp.NewDispatcher(connection.Producer(domainevent.DomainExchange(), nil, nil))
	require.NoError(t, err)
	require.NoError(t, connection.Start())
	for _, producer := range []string{"first-service", "new-service"} {
		actor, target := uuid.New(), uuid.New()
		envelope, err := event.New(t.Context(), producer, "AuditRecordRequested", &auditcontract.AuditRecordRequested{
			ActorId:      actor.String(),
			Action:       "arbitrary.action",
			TargetType:   "object",
			TargetId:     target.String(),
			MetadataJson: []byte(`{}`),
		})
		require.NoError(t, err)
		require.NoError(t, dispatcher.Dispatch(t.Context(), envelope))
		require.NoError(t, dispatcher.Dispatch(t.Context(), envelope))
		waitHandled(t, envelope, 2)
		var action, targetID, module string
		err = testEnv.connector.TransactionalClient().QueryRowContext(t.Context(), "test.audit.event",
			`SELECT action, target_id, module_key FROM audit_entries WHERE event_id = ?`, envelope.ID()).
			Scan(&action, &targetID, &module)
		require.NoError(t, err)
		require.Equal(t, "arbitrary.action", action)
		require.Equal(t, target.String(), targetID)
		require.Equal(t, producer, module)
	}
}

func TestAuditBackendRequiresGatewayIdentity(t *testing.T) {
	client := &http.Client{Timeout: 6 * time.Second}
	for _, test := range []struct {
		name   string
		token  string
		status int
	}{
		{name: "missing session", status: http.StatusUnauthorized},
		{
			name:   "cookie without gateway identity",
			token:  "unverified",
			status: http.StatusUnauthorized,
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			request, err := http.NewRequestWithContext(t.Context(), http.MethodGet,
				"http://"+testEnv.conf.HTTP.Address+"/api/public/v1/audit/entries", http.NoBody)
			require.NoError(t, err)
			request.Header.Set("X-User-ID", "spoofed")
			if test.token != "" {
				request.Header.Set("Cookie", "session="+test.token)
			}
			response, err := client.Do(request)
			require.NoError(t, err)
			require.NoError(t, response.Body.Close())
			require.Equal(t, test.status, response.StatusCode)
		})
	}
}
