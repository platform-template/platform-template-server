package grpc

import (
	"context"
	"net"
	"sync/atomic"
	"testing"
	"time"

	api "github.com/distributed-programming-2026/lib/gateway/interceptor"
	"github.com/distributed-programming-2026/lib/requestid"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/health"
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

// Each connection attempt receives the logical endpoint rather than a cached IP.
func TestClientReconnectsUsingLogicalEndpoint(t *testing.T) {
	const address = "localhost:8081"
	startServer := func(status healthpb.HealthCheckResponse_ServingStatus) (*grpc.Server, *bufconn.Listener) {
		listener := bufconn.Listen(1024 * 1024)
		server := grpc.NewServer()
		service := health.NewServer()
		service.SetServingStatus("", status)
		healthpb.RegisterHealthServer(server, service)
		go func() { _ = server.Serve(listener) }()
		t.Cleanup(func() {
			server.Stop()
			_ = listener.Close()
		})
		return server, listener
	}
	first, firstListener := startServer(healthpb.HealthCheckResponse_SERVING)
	_, secondListener := startServer(healthpb.HealthCheckResponse_NOT_SERVING)
	var restarted atomic.Bool
	targets := make(chan string, 4)
	client, err := NewClient(address,
		grpc.WithTransportCredentials(insecure.NewCredentials()),
		grpc.WithContextDialer(func(ctx context.Context, target string) (net.Conn, error) {
			select {
			case targets <- target:
			case <-ctx.Done():
				return nil, ctx.Err()
			}
			if restarted.Load() {
				return secondListener.DialContext(ctx)
			}
			return firstListener.DialContext(ctx)
		}))
	require.NoError(t, err)
	defer client.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	healthClient := healthpb.NewHealthClient(client)
	response, err := healthClient.Check(ctx, &healthpb.HealthCheckRequest{})
	require.NoError(t, err)
	require.Equal(t, healthpb.HealthCheckResponse_SERVING, response.Status)
	restarted.Store(true)
	first.Stop()
	response, err = healthClient.Check(ctx, &healthpb.HealthCheckRequest{}, grpc.WaitForReady(true))
	require.NoError(t, err)
	require.Equal(t, healthpb.HealthCheckResponse_NOT_SERVING, response.Status)
	for range 2 {
		select {
		case target := <-targets:
			require.Equal(t, address, target)
		case <-ctx.Done():
			t.Fatal("missing dial target")
		}
	}
}
