package inventory

import (
	"context"
	"net"
	"testing"
	"uuid"

	inventoryapi "inventory/api/server/internalapi"
	"mealplanner/internal/mealplanner/domain"

	"github.com/stretchr/testify/require"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/status"
	"google.golang.org/grpc/test/bufconn"
)

type ownershipServer struct {
	inventoryapi.UnimplementedInventoryServiceServer
	owner, allowed string
}

func (s ownershipServer) CheckInventoryAccess(
	_ context.Context,
	req *inventoryapi.CheckInventoryAccessRequest,
) (*inventoryapi.CheckInventoryAccessResponse, error) {
	return &inventoryapi.CheckInventoryAccessResponse{
		Allowed: req.UserId == s.owner && req.InventoryId == s.allowed && req.RequiredRole == "editor",
	}, nil
}
func TestCheckEditorsOverGRPC(t *testing.T) {
	owner, inventoryID := uuid.New(), uuid.New()
	listener := bufconn.Listen(1024 * 1024)
	server := grpc.NewServer()
	inventoryapi.RegisterInventoryServiceServer(
		server,
		ownershipServer{owner: owner.String(), allowed: inventoryID.String()},
	)
	go func() { _ = server.Serve(listener) }()
	t.Cleanup(server.Stop)
	conn, err := grpc.NewClient(
		"passthrough:///inventory",
		grpc.WithContextDialer(func(context.Context, string) (net.Conn, error) { return listener.Dial() }),
		grpc.WithTransportCredentials(insecure.NewCredentials()),
	)
	require.NoError(t, err)
	t.Cleanup(func() { _ = conn.Close() })
	client := NewClient(inventoryapi.NewInventoryServiceClient(conn))
	require.NoError(t, client.CheckEditors(t.Context(), owner, []uuid.UUID{inventoryID}))
	require.ErrorIs(
		t,
		client.CheckEditors(t.Context(), owner, []uuid.UUID{inventoryID, uuid.New()}),
		ErrInventoryNotAccessible,
	)
	require.ErrorIs(
		t,
		client.CheckEditors(t.Context(), uuid.New(), []uuid.UUID{inventoryID}),
		ErrInventoryNotAccessible,
	)
	require.ErrorIs(t, client.CheckEditors(t.Context(), owner, nil), ErrInventoryNotAccessible)
	server.Stop()
	require.Error(t, client.CheckEditors(t.Context(), owner, []uuid.UUID{inventoryID}))
}

type productClient struct {
	inventoryapi.InventoryServiceClient
	err error
}

func (c productClient) GetProduct(
	context.Context, *inventoryapi.GetProductRequest, ...grpc.CallOption,
) (*inventoryapi.Product, error) {
	return nil, c.err
}

func TestValidateProductErrors(t *testing.T) {
	for _, code := range []codes.Code{codes.NotFound, codes.InvalidArgument, codes.Unavailable} {
		t.Run(code.String(), func(t *testing.T) {
			failure := status.Error(code, "dependency response")
			client := NewClient(productClient{err: failure})
			err := client.ValidateProduct(t.Context(), uuid.New())
			if code == codes.Unavailable {
				require.ErrorIs(t, err, failure)
				return
			}
			require.ErrorIs(t, err, domain.ErrInvalidItem)
		})
	}
}
