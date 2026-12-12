package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"

	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"

	"github.com/distributed-programming-2026/go-sdk/pkg/amqp"
	"github.com/urfave/cli/v3"

	domainevent "github.com/distributed-programming-2026/lib/event"
	runtimegrpc "github.com/distributed-programming-2026/lib/runtime/grpc"
	"github.com/distributed-programming-2026/lib/runtime/http"

	mealplannerapi "mealplanner/api/server/internalapi"
	"shopping/internal/shopping/app"
	"shopping/internal/shopping/config"
	eventinfra "shopping/internal/shopping/infra/event"
	mealplannerclient "shopping/internal/shopping/infra/grpc/mealplanner"
)

func (a *application) messageHandlerCmd() *cli.Command {
	return &cli.Command{
		Name: "message-handler",
		Action: func(ctx context.Context, _ *cli.Command) error {
			return messageHandler(ctx, a.logger, a.conf)
		},
	}
}

func messageHandler(ctx context.Context, logger *slog.Logger, conf config.Env) (err error) {
	db, err := openDatabase(ctx, logger, conf)
	if err != nil {
		return err
	}
	defer func() {
		err = errors.Join(err, db.connector.Close())
	}()

	consumerCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	connection := newConnection(logger, conf)
	defer func() { err = errors.Join(err, connection.Stop()) }()
	dispatcher, _, err := newDispatcher(logger, conf, db, connection)
	if err != nil {
		return err
	}
	svc := app.NewService(db.unit, eventinfra.NewDispatcherFactory(appID, dispatcher))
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

	handler, err := newMessageHandler(logger, conf, db, svc)
	if err != nil {
		return err
	}

	consumer := connection.Consumer(
		consumerCtx,
		handler,
		domainevent.DomainExchange(),
		eventQueue(conf),
		eventBinding(conf),
		&amqp.QoSConfig{
			PrefetchCount: conf.AMQP.PrefetchCount,
		},
	)
	defer func() {
		cancel()
		closeCtx, closeCancel := context.WithTimeout(context.Background(), conf.App.GraceTimeout)
		defer closeCancel()

		err = errors.Join(err, consumer.Close(closeCtx))
	}()

	err = connection.Start()
	if err != nil {
		return err
	}

	server, err := http.NewServer(http.Config{
		Address:      conf.HTTP.Address,
		GraceTimeout: conf.App.GraceTimeout,
	})
	if err != nil {
		return err
	}
	return server.Serve(ctx)
}
