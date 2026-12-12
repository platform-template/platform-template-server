package main

import (
	"context"
	"errors"
	"fmt"
	identityapi "identity/api/server/internalapi"
	inventoryapi "inventory/api/server/internalapi"
	"log/slog"

	runtimegrpc "github.com/distributed-programming-2026/lib/runtime/grpc"

	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"

	"github.com/urfave/cli/v3"
	"golang.org/x/sync/errgroup"

	mealplannerapi "mealplanner/api/server/internalapi"
	"shopping/internal/shopping/app"
	"shopping/internal/shopping/config"
	eventinfra "shopping/internal/shopping/infra/event"
	identityclient "shopping/internal/shopping/infra/grpc/identity"
	inventoryclient "shopping/internal/shopping/infra/grpc/inventory"
	mealplannerclient "shopping/internal/shopping/infra/grpc/mealplanner"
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
	mealplannerConn, err := runtimegrpc.NewClient(
		conf.MealPlanner.Address,
		grpc.WithTransportCredentials(insecure.NewCredentials()),
	)
	if err != nil {
		return fmt.Errorf("create meal planner client: %w", err)
	}
	defer func() { err = errors.Join(err, mealplannerConn.Close()) }()
	svc = app.NewPlanAccessCheckingService(svc, mealplannerclient.NewClient(
		mealplannerapi.NewMealPlannerServiceClient(mealplannerConn),
	))

	inventoryConn, err := runtimegrpc.NewClient(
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
	identityConn, err := runtimegrpc.NewClient(
		conf.Identity.Address,
		grpc.WithTransportCredentials(insecure.NewCredentials()),
	)
	if err != nil {
		return fmt.Errorf("create identity client: %w", err)
	}
	defer func() { err = errors.Join(err, identityConn.Close()) }()
	svc = app.NewInventoryAccessCheckingService(
		svc,
		inventoryclient.NewClient(inventoryapi.NewInventoryServiceClient(inventoryConn)),
	)
	svc = app.NewUserCheckingService(
		svc,
		identityclient.NewClient(identityapi.NewIdentityServiceClient(identityConn)),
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
