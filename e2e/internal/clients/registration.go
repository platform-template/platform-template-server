package clients

import (
	"context"
	"e2e/internal/testenv"
	publicapi "registration/api/server/publicapi"
)

func Registration(ctx context.Context, env *testenv.Environment) (*publicapi.ClientWithResponses, error) {
	address, err := env.GatewayAddress(ctx)
	if err != nil {
		return nil, err
	}
	return publicapi.NewClientWithResponses(address)
}
