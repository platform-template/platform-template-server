package shopping

import (
	"context"
	"errors"
	"testing"
	"uuid"

	shoppingapi "shopping/api/server/internalapi"

	"github.com/stretchr/testify/require"
	"google.golang.org/grpc"
)

type fakeShopping struct {
	shoppingapi.ShoppingServiceClient
	response *shoppingapi.CheckShoppingListAccessResponse
	err      error
	request  *shoppingapi.CheckShoppingListAccessRequest
}

func (f *fakeShopping) CheckShoppingListAccess(
	_ context.Context,
	req *shoppingapi.CheckShoppingListAccessRequest,
	_ ...grpc.CallOption,
) (*shoppingapi.CheckShoppingListAccessResponse, error) {
	f.request = req
	return f.response, f.err
}
func TestCheckEditor(t *testing.T) {
	owner, list := uuid.New(), uuid.New()
	api := &fakeShopping{response: &shoppingapi.CheckShoppingListAccessResponse{Allowed: true}}
	client := NewClient(api)
	require.NoError(t, client.CheckEditor(t.Context(), owner, list))
	require.Equal(t, owner.String(), api.request.GetUserId())
	require.Equal(t, list.String(), api.request.GetListId())
	require.Equal(t, "editor", api.request.GetRequiredRole())
	api.response.Allowed = false
	require.ErrorIs(t, client.CheckEditor(t.Context(), owner, list), ErrListNotAccessible)
	api.response = nil
	require.ErrorIs(t, client.CheckEditor(t.Context(), owner, list), ErrListNotAccessible)
	failure := errors.New("unavailable")
	api.err = failure
	require.ErrorIs(t, client.CheckEditor(t.Context(), owner, list), failure)
	require.ErrorIs(t, client.CheckEditor(t.Context(), uuid.Nil(), list), ErrListNotAccessible)
}
