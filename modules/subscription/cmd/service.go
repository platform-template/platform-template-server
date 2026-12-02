package main

import (
	"context"
	"errors"
	"log/slog"

	"github.com/urfave/cli/v3"
	"golang.org/x/sync/errgroup"

	"subscription/internal/subscription/app"
	"subscription/internal/subscription/config"
	eventinfra "subscription/internal/subscription/infra/event"
	subscriptiontemporal "subscription/internal/subscription/infra/temporal"

	"go.temporal.io/sdk/client"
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
	temporalClient, err := client.NewLazyClient(
		client.Options{HostPort: conf.Temporal.Address, Namespace: conf.Temporal.Namespace},
	)
	if err != nil {
		return err
	}
	defer temporalClient.Close()
	subscriptions := app.NewSubscriptionService(
		svc,
		subscriptiontemporal.NewEngine(temporalClient),
		conf.Temporal.PaymentTimeout,
		conf.Temporal.Term,
	)
	httpServer, err := newHTTPServer(logger, conf, svc, subscriptions)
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
