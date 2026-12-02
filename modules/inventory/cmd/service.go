package main

import (
	accessapi "access/api/server/internalapi"
	"context"
	"errors"
	"fmt"
	"log/slog"

	runtimegrpc "github.com/distributed-programming-2026/lib/runtime/grpc"

	"github.com/urfave/cli/v3"
	"golang.org/x/sync/errgroup"
	grpcclient "google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"

	"inventory/internal/inventory/app"
	"inventory/internal/inventory/config"
	eventinfra "inventory/internal/inventory/infra/event"
	accessclient "inventory/internal/inventory/infra/grpc/access"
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
	accessAddress := conf.Access.Address
	if accessAddress == "" {
		accessAddress = "access-service:8081"
	}
	accessConn, err := runtimegrpc.NewClient(
		accessAddress,
		grpcclient.WithTransportCredentials(insecure.NewCredentials()),
	)
	if err != nil {
		return fmt.Errorf("create access client: %w", err)
	}
	defer func() { err = errors.Join(err, accessConn.Close()) }()
	if err := svc.BackfillOwnerRegistrations(ctx); err != nil {
		return err
	}
	svc = app.NewAccessCheckingService(
		svc,
		accessclient.NewClient(accessapi.NewAccessServiceClient(accessConn)),
	)
	httpServer, err := newHTTPServer(logger, conf, svc)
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
