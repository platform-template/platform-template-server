package access

import (
	"context"
	"testing"
	"uuid"

	accessapi "access/api/server/internalapi"

	"github.com/stretchr/testify/require"
	"google.golang.org/grpc"
)

type fakeAPI struct {
	accessapi.AccessServiceClient

	checkRequest *accessapi.CheckRequest
	allowed      bool
}

func (f *fakeAPI) Check(
	_ context.Context,
	request *accessapi.CheckRequest,
	_ ...grpc.CallOption,
) (*accessapi.CheckResponse, error) {
	f.checkRequest = request
	return &accessapi.CheckResponse{Allowed: f.allowed}, nil
}

func TestCheckResourcesRequiresEditor(t *testing.T) {
	api := &fakeAPI{allowed: true}
	userID, inventoryID := uuid.New(), uuid.New()

	err := NewClient(api).CheckResources(t.Context(), userID, "inventory", []uuid.UUID{inventoryID}, "editor")

	require.NoError(t, err)
	require.Equal(t, "inventory", api.checkRequest.GetResourceType())
	require.Equal(t, inventoryID.String(), api.checkRequest.GetResourceId())
	require.Equal(t, userID.String(), api.checkRequest.GetUserId())
	require.Equal(t, "editor", api.checkRequest.GetRequiredRole())
}
