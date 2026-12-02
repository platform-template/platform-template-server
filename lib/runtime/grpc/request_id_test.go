package grpc

import (
	"context"
	"net"
	"testing"

	api "github.com/distributed-programming-2026/lib/gateway/interceptor"
	"github.com/distributed-programming-2026/lib/requestid"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
	healthpb "google.golang.org/grpc/health/grpc_health_v1"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/test/bufconn"
)

type healthService struct {
	healthpb.UnimplementedHealthServer
	requests chan string
}

func (h *healthService) Check(
	ctx context.Context,
	_ *healthpb.HealthCheckRequest,
) (*healthpb.HealthCheckResponse, error) {
	h.requests <- requestid.ID(ctx)
	return &healthpb.HealthCheckResponse{Status: healthpb.HealthCheckResponse_SERVING}, nil
}

func TestUnaryRequestIDAcrossGRPC(t *testing.T) {
	listener := bufconn.Listen(1024 * 1024)
	defer listener.Close()
	server := grpc.NewServer(grpc.ChainUnaryInterceptor(incomingRequestID))
	service := &healthService{requests: make(chan string, 2)}
	healthpb.RegisterHealthServer(server, service)
	go func() { _ = server.Serve(listener) }()
	defer server.Stop()

	client, err := NewClient("passthrough:///request-id-test",
		grpc.WithTransportCredentials(insecure.NewCredentials()),
		grpc.WithContextDialer(func(context.Context, string) (net.Conn, error) {
			return listener.Dial()
		}))
	require.NoError(t, err)
	defer client.Close()
	id := requestid.New()
	ctx := metadata.NewOutgoingContext(t.Context(), metadata.Pairs(requestid.MetadataKey, requestid.New()))
	_, err = healthpb.NewHealthClient(client).Check(requestid.With(ctx, id), &healthpb.HealthCheckRequest{})
	require.NoError(t, err)
	require.Equal(t, id, <-service.requests)
	_, err = healthpb.NewHealthClient(client).Check(ctx, &healthpb.HealthCheckRequest{})
	require.NoError(t, err)
	require.True(t, requestid.Valid(<-service.requests))
}

func TestGatewayInterceptorContext(t *testing.T) {
	id := requestid.New()
	req := &api.InterceptRequest{Context: &api.ProcessingContext{Request: &api.HttpRequest{
		Headers: []*api.Header{{Key: requestid.Header, Value: id}},
	}}}
	_, err := incomingRequestID(t.Context(), req, nil, func(ctx context.Context, _ any) (any, error) {
		require.Equal(t, id, requestid.ID(ctx))
		return nil, nil
	})
	require.NoError(t, err)
}
