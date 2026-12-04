package integration_tests

import (
	"context"
	"io"
	"log/slog"
	"testing"
	"time"
	"uuid"

	accessevents "access/api/events"
	internalapi "access/api/server/internalapi"

	"github.com/distributed-programming-2026/go-sdk/pkg/amqp"
	"github.com/distributed-programming-2026/go-sdk/pkg/event"
	eventamqp "github.com/distributed-programming-2026/go-sdk/pkg/event/amqp"
	domainevent "github.com/distributed-programming-2026/lib/event"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
)

const inventoryModule = "inventory"

func TestOwnerRegistrationDeliveredThroughRabbitMQ(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	broker := amqp.NewConnection(inventoryModule, amqp.ConnectionConfig{
		URL:            testEnv.conf.AMQP.URL,
		ConnectTimeout: time.Second,
	}, logger)
	t.Cleanup(func() { require.NoError(t, broker.Stop()) })
	dispatcher, err := eventamqp.NewDispatcher(broker.Producer(domainevent.DomainExchange(), nil, nil))
	require.NoError(t, err)
	require.NoError(t, broker.Start())

	resource, owner := uuid.New(), uuid.New()
	request := &accessevents.ResourceOwnerRegistrationRequested{
		ResourceType: inventoryModule,
		ResourceId:   resource.String(),
		OwnerId:      owner.String(),
	}
	envelope, err := event.New(ctx, inventoryModule, "ResourceOwnerRegistrationRequested", request)
	require.NoError(t, err)
	require.NoError(t, dispatcher.Dispatch(ctx, envelope))
	require.NoError(t, dispatcher.Dispatch(ctx, envelope))
	waitHandled(t, envelope, 2)

	connection, err := grpc.NewClient(
		testEnv.conf.GRPC.Address,
		grpc.WithTransportCredentials(insecure.NewCredentials()),
	)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, connection.Close()) })
	api := internalapi.NewAccessServiceClient(connection)
	require.Eventually(t, func() bool {
		response, err := api.Check(ctx, &internalapi.CheckRequest{
			ResourceType: inventoryModule,
			ResourceId:   resource.String(),
			UserId:       owner.String(),
			RequiredRole: "owner",
		})
		return err == nil && response.GetAllowed()
	}, 20*time.Second, 100*time.Millisecond)
	resources, err := api.ListResources(ctx, &internalapi.ListResourcesRequest{
		UserId:       owner.String(),
		ResourceType: inventoryModule,
	})
	require.NoError(t, err)
	require.Len(t, resources.GetGrants(), 1)
	require.Equal(t, resource.String(), resources.GetGrants()[0].GetResourceId())
}
