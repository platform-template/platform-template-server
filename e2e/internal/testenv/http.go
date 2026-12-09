package testenv

import "context"

func (e *Environment) GatewayAddress(ctx context.Context) (string, error) {
	addr, err := e.gatewayAddress(ctx)
	if err != nil {
		return "", err
	}
	return "http://" + addr, nil
}
