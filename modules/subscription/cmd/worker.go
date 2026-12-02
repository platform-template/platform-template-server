package main

import (
	"context"
	"errors"
	"log/slog"

	"github.com/urfave/cli/v3"
	"go.temporal.io/sdk/client"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"

	"subscription/internal/subscription/app"
	"subscription/internal/subscription/config"
	eventinfra "subscription/internal/subscription/infra/event"
	authzgrpc "subscription/internal/subscription/infra/grpc/authz"
	subscriptiontemporal "subscription/internal/subscription/infra/temporal"

	runtimegrpc "github.com/distributed-programming-2026/lib/runtime/grpc"
	runtimehttp "github.com/distributed-programming-2026/lib/runtime/http"
)

func (a *application) workerCmd() *cli.Command {
	return &cli.Command{Name: "worker", Action: func(ctx context.Context, _ *cli.Command) error {
		return serveWorker(ctx, a.logger, a.conf)
	}}
}

func serveWorker(ctx context.Context, logger *slog.Logger, conf config.Env) (err error) {
	db, err := openDatabase(ctx, logger, conf)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, db.connector.Close()) }()
	connection := newConnection(logger, conf)
	defer func() { err = errors.Join(err, connection.Stop()) }()
	dispatcher, _, err := newDispatcher(logger, conf, db, connection)
	if err != nil {
		return err
	}
	if err := connection.Start(); err != nil {
		return err
	}
	authzConn, err := runtimegrpc.NewClient(conf.AuthzAddress, grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, authzConn.Close()) }()
	temporalClient, err := client.DialContext(
		ctx,
		client.Options{HostPort: conf.Temporal.Address, Namespace: conf.Temporal.Namespace},
	)
	if err != nil {
		return err
	}
	defer temporalClient.Close()
	store := app.NewService(db.unit, eventinfra.NewDispatcherFactory(appID, dispatcher))
	w := subscriptiontemporal.NewWorker(temporalClient, app.NewActivities(store, authzgrpc.NewClient(authzConn)))
	if err := w.Start(); err != nil {
		return err
	}
	defer w.Stop()
	server, err := runtimehttp.NewServer(
		runtimehttp.Config{Address: conf.HTTP.Address, GraceTimeout: conf.App.GraceTimeout},
	)
	if err != nil {
		return err
	}
	return server.Serve(ctx)
}
