package main

import (
	"context"
	"errors"
	"log/slog"

	domainevent "github.com/distributed-programming-2026/lib/event"
	"github.com/urfave/cli/v3"

	"notifications/internal/notifications/app"
	"notifications/internal/notifications/config"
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

	// Keep the durable business-event queue available before the consumer starts.
	connection.Producer(domainevent.DomainExchange(), eventQueue(conf), eventBinding(conf))

	err = connection.Start()
	if err != nil {
		return err
	}

	svc := app.NewService(db.unit)
	httpServer, err := newHTTPServer(logger, conf, svc)
	if err != nil {
		return err
	}

	return httpServer.Serve(ctx)
}
