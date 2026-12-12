package main

import (
	"context"
	"errors"
	"fmt"
	identityapi "identity/api/server/internalapi"
	inventoryapi "inventory/api/server/internalapi"
	"log/slog"
	recipesapi "recipes/api/server/internalapi"
	shoppingapi "shopping/api/server/internalapi"

	runtimegrpc "github.com/distributed-programming-2026/lib/runtime/grpc"

	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"

	"github.com/urfave/cli/v3"
	"golang.org/x/sync/errgroup"

	"mealplanner/internal/mealplanner/app"
	"mealplanner/internal/mealplanner/config"
	eventinfra "mealplanner/internal/mealplanner/infra/event"
	identityclient "mealplanner/internal/mealplanner/infra/grpc/identity"
	inventoryclient "mealplanner/internal/mealplanner/infra/grpc/inventory"
	recipesclient "mealplanner/internal/mealplanner/infra/grpc/recipes"
	shoppingclient "mealplanner/internal/mealplanner/infra/grpc/shopping"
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
	identityConn, err := runtimegrpc.NewClient(
		conf.Identity.Address,
		grpc.WithTransportCredentials(insecure.NewCredentials()),
	)
	if err != nil {
		return fmt.Errorf("create identity client: %w", err)
	}
	defer func() { err = errors.Join(err, identityConn.Close()) }()
	svc = app.NewUserCheckingService(svc, identityclient.NewClient(identityapi.NewIdentityServiceClient(identityConn)))
	inventoryConn, err := runtimegrpc.NewClient(
		conf.Inventory.Address,
		grpc.WithTransportCredentials(insecure.NewCredentials()),
	)
	if err != nil {
		return fmt.Errorf("create inventory client: %w", err)
	}
	defer func() { err = errors.Join(err, inventoryConn.Close()) }()
	recipesConn, err := runtimegrpc.NewClient(
		conf.Recipes.Address,
		grpc.WithTransportCredentials(insecure.NewCredentials()),
	)
	if err != nil {
		return fmt.Errorf("create recipes client: %w", err)
	}
	defer func() { err = errors.Join(err, recipesConn.Close()) }()
	shoppingConn, err := runtimegrpc.NewClient(
		conf.Shopping.Address,
		grpc.WithTransportCredentials(insecure.NewCredentials()),
	)
	if err != nil {
		return fmt.Errorf("create shopping client: %w", err)
	}
	defer func() { err = errors.Join(err, shoppingConn.Close()) }()
	svc = app.NewPlanningService(svc, app.PlanningDependencies{
		Inventory: inventoryclient.NewClient(inventoryapi.NewInventoryServiceClient(inventoryConn)),
		Recipes:   recipesclient.NewClient(recipesapi.NewRecipesServiceClient(recipesConn)),
		Shopping:  shoppingclient.NewClient(shoppingapi.NewShoppingServiceClient(shoppingConn)),
	})
	if err := svc.BackfillPlanAccess(ctx); err != nil {
		return fmt.Errorf("backfill plan access: %w", err)
	}
	httpServer, err := newHTTPServer(logger, conf, svc)
	if err != nil {
		return err
	}

	grpcServer, err := newGRPCServer(conf, svc)
	if err != nil {
		return err
	}
	errGroup, egCtx := errgroup.WithContext(ctx)
	errGroup.Go(func() error {
		return grpcServer.Serve(egCtx)
	})
	errGroup.Go(func() error {
		return httpServer.Serve(egCtx)
	})
	errGroup.Go(func() error {
		return runRelay(egCtx, logger, relay, conf.Relay)
	})
	return errGroup.Wait()
}
