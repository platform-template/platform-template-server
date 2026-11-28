package main

import (
	accessapi "access/api/server/internalapi"
	"context"
	"errors"
	"fmt"
	inventoryapi "inventory/api/server/internalapi"
	"log/slog"
	sessionapi "session/api/server/internalapi"

	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"

	"github.com/urfave/cli/v3"
	"golang.org/x/sync/errgroup"

	"shopping/internal/shopping/app"
	"shopping/internal/shopping/config"
	eventinfra "shopping/internal/shopping/infra/event"
	accessclient "shopping/internal/shopping/infra/grpc/access"
	inventoryclient "shopping/internal/shopping/infra/grpc/inventory"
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
	db, err := openDatabase(ctx, logger, conf)
	if err != nil {
		return err
	}
	defer func() {
		err = errors.Join(err, db.connector.Close())
	}()

	connection := newConnection(logger, conf)
	defer func() {
		err = errors.Join(err, connection.Stop())
	}()

	dispatcher, relay, err := newDispatcher(logger, conf, db, connection)
	if err != nil {
		return err
	}

	err = connection.Start()
	if err != nil {
		return err
	}

	dispatcherFactory := eventinfra.NewDispatcherFactory(appID, dispatcher)
	svc := app.NewService(db.unit, dispatcherFactory)
	inventoryConn, err := grpc.NewClient(
		conf.Inventory.Address,
		grpc.WithTransportCredentials(insecure.NewCredentials()),
	)
	if err != nil {
		return fmt.Errorf("create inventory client: %w", err)
	}
	defer func() { err = errors.Join(err, inventoryConn.Close()) }()
	svc = app.NewProductCheckingService(
		svc,
		inventoryclient.NewClient(inventoryapi.NewInventoryServiceClient(inventoryConn)),
	)
	accessConn, err := grpc.NewClient(
		conf.Access.Address,
		grpc.WithTransportCredentials(insecure.NewCredentials()),
	)
	if err != nil {
		return fmt.Errorf("create access client: %w", err)
	}
	defer func() { err = errors.Join(err, accessConn.Close()) }()
	svc = app.NewInventoryAccessCheckingService(
		svc,
		accessclient.NewClient(accessapi.NewAccessServiceClient(accessConn)),
	)
	svc = app.NewAccessRegisteringService(
		svc,
		accessclient.NewClient(accessapi.NewAccessServiceClient(accessConn)),
	)
	svc = app.NewAccessCheckingService(
		svc,
		accessclient.NewClient(accessapi.NewAccessServiceClient(accessConn)),
	)
	sessionConn, err := grpc.NewClient(conf.Session.Address, grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		return fmt.Errorf("create session client: %w", err)
	}
	defer func() { err = errors.Join(err, sessionConn.Close()) }()
	httpServer, err := newHTTPServer(logger, conf, svc, sessionapi.NewSessionServiceClient(sessionConn))
	if err != nil {
		return err
	}

	grpcServer, err := newGRPCServer(logger, conf, svc)
	if err != nil {
		return err
	}

	errGroup, egCtx := errgroup.WithContext(ctx)
	errGroup.Go(func() error {
		return httpServer.Serve(egCtx)
	})
	errGroup.Go(func() error {
		return grpcServer.Serve(egCtx)
	})
	errGroup.Go(func() error {
		return runRelay(egCtx, logger, relay, conf.Relay)
	})
	return errGroup.Wait()
}
