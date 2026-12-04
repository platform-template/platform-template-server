package identity

import (
	identityapi "identity/api/server/internalapi"
	"strings"

	"google.golang.org/grpc"
)

type Client struct {
	client identityapi.IdentityServiceClient
}

func NewClient(conn grpc.ClientConnInterface) *Client {
	return &Client{client: identityapi.NewIdentityServiceClient(conn)}
}

func optionalString(value string) *string {
	value = strings.TrimSpace(value)
	if value == "" {
		return nil
	}
	return &value
}
