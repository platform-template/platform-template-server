package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"

	"github.com/urfave/cli/v3"
	"golang.org/x/sync/errgroup"

	"auth/internal/auth/app"
	"auth/internal/auth/config"
	"auth/internal/auth/infra/password"
	"auth/internal/auth/infra/registration"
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

	_, relay, err := newDispatcher(logger, conf, db, connection)
	if err != nil {
		return err
	}

	err = connection.Start()
	if err != nil {
		return err
	}

	sessionClient, closeClient, err := newSessionClient(conf)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, closeClient()) }()

	xaResource, xaDB, err := openXAResource(ctx, conf)
	if err != nil {
		return fmt.Errorf("open registration XA resource: %w", err)
	}
	defer func() {
		err = errors.Join(err, xaDB.Close())
	}()

	authParticipant := registration.NewParticipant(
		xaResource,
		password.NewArgon2Hasher(),
	)

	svc := app.NewService(
		db.unit,
		password.NewArgon2Hasher(),
		sessionClient,
	)

	httpServer, err := newHTTPServer(logger, conf, svc)
	if err != nil {
		return err
	}

	grpcServer, err := newGRPCServer(logger, conf, authParticipant)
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
