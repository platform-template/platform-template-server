package main

import (
	authzapi "authz/api/server/internalapi"
	"context"
	"errors"
	"fmt"
	identityapi "identity/api/server/internalapi"
	"log/slog"
	sessionapi "session/api/server/internalapi"

	runtimegrpc "github.com/distributed-programming-2026/lib/runtime/grpc"

	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"

	"github.com/urfave/cli/v3"

	"bff/internal/bff/app"
	"bff/internal/bff/config"
	authzclient "bff/internal/bff/infra/grpc/authz"
	identityclient "bff/internal/bff/infra/grpc/identity"
	sessionclient "bff/internal/bff/infra/grpc/session"
	gatewayclient "bff/internal/bff/infra/http/gateway"
)

func (a *application) serviceCmd() *cli.Command {
	return &cli.Command{
		Name: "service",
		Action: func(ctx context.Context, _ *cli.Command) error {
			return service(ctx, a.logger, a.conf)
		},
	}
}

func service(ctx context.Context, logger *slog.Logger, conf config.Env) (err error) {
	sessionConn, err := runtimegrpc.NewClient(
		conf.Session.Address,
		grpc.WithTransportCredentials(insecure.NewCredentials()),
	)
	if err != nil {
		return fmt.Errorf("create session client: %w", err)
	}
	defer func() { err = errors.Join(err, sessionConn.Close()) }()
	authzConn, err := runtimegrpc.NewClient(
		conf.Authz.Address,
		grpc.WithTransportCredentials(insecure.NewCredentials()),
	)
	if err != nil {
		return fmt.Errorf("create authz client: %w", err)
	}
	defer func() { err = errors.Join(err, authzConn.Close()) }()
	bootstrap := app.NewBootstrapService(
		sessionclient.NewClient(sessionapi.NewSessionServiceClient(sessionConn)),
		authzclient.NewClient(authzapi.NewAuthzServiceClient(authzConn)),
	)
	identityConn, err := runtimegrpc.NewClient(
		conf.Identity.Address,
		grpc.WithTransportCredentials(insecure.NewCredentials()),
	)
	if err != nil {
		return fmt.Errorf("create identity client: %w", err)
	}
	defer func() { err = errors.Join(err, identityConn.Close()) }()
	bootstrap.SetProfileReader(identityclient.NewClient(identityapi.NewIdentityServiceClient(identityConn)))
	gateway, err := gatewayclient.NewClient(conf.Gateway.URL)
	if err != nil {
		return err
	}
	bootstrap.SetNotificationReader(gateway)
	httpServer, err := newHTTPServer(logger, conf, bootstrap)
	if err != nil {
		return err
	}

	return httpServer.Serve(ctx)
}
