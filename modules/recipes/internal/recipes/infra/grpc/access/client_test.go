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
	request *accessapi.RegisterOwnerRequest
}

func (f *fakeAPI) RegisterOwner(
	_ context.Context,
	request *accessapi.RegisterOwnerRequest,
	_ ...grpc.CallOption,
) (*accessapi.RegisterOwnerResponse, error) {
	f.request = request
	return &accessapi.RegisterOwnerResponse{}, nil
}

func TestRegisterOwnerUsesRecipeResourceType(t *testing.T) {
	api := &fakeAPI{}
	ownerID, recipeID := uuid.New(), uuid.New()

	err := NewClient(api).RegisterOwner(t.Context(), recipeID, ownerID)

	require.NoError(t, err)
	require.Equal(t, "recipe", api.request.GetResourceType())
	require.Equal(t, recipeID.String(), api.request.GetResourceId())
	require.Equal(t, ownerID.String(), api.request.GetOwnerId())
}
