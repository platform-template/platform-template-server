package main

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/distributed-programming-2026/go-sdk/pkg/mysql"
	"github.com/distributed-programming-2026/go-sdk/pkg/uow"
	runtimegrpc "github.com/distributed-programming-2026/lib/runtime/grpc"
	"github.com/urfave/cli/v3"
	"golang.org/x/sync/errgroup"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"

	"registration/internal/registration/app"
	"registration/internal/registration/config"
	authgrpc "registration/internal/registration/infra/grpc/auth"
	identitygrpc "registration/internal/registration/infra/grpc/identity"
	"registration/internal/registration/infra/mysql/registrationjournal"
	"registration/internal/registration/infra/recovery"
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
	connector, err := openDatabase(ctx, logger, conf)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, connector.Close()) }()

	db, err := sql.Open("mysql", mysqlDSN(conf))
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, db.Close()) }()
	db.SetMaxOpenConns(conf.MySQL.MaxConnections)
	db.SetMaxIdleConns(2)
	db.SetConnMaxLifetime(conf.MySQL.ConnectionMaxLifeTime)
	db.SetConnMaxIdleTime(conf.MySQL.ConnectionMaxIdleTime)
	if err := db.PingContext(ctx); err != nil {
		return fmt.Errorf("ping registration journal: %w", err)
	}

	var cutoverComplete bool
	err = db.QueryRowContext(ctx, "SELECT EXISTS (SELECT 1 FROM journal_cutover WHERE id = 1)").Scan(&cutoverComplete)
	if err != nil {
		return fmt.Errorf("registration journal cutover must be completed before startup: %w", err)
	}
	if !cutoverComplete {
		return errors.New("registration journal cutover is not complete")
	}

	auth, err := runtimegrpc.NewClient(conf.Auth.Address, grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		return fmt.Errorf("connect Auth: %w", err)
	}
	defer func() { err = errors.Join(err, auth.Close()) }()

	identity, err := runtimegrpc.NewClient(
		conf.Identity.Address,
		grpc.WithTransportCredentials(insecure.NewCredentials()),
	)
	if err != nil {
		return fmt.Errorf("connect Identity: %w", err)
	}
	defer func() { err = errors.Join(err, identity.Close()) }()

	client := connector.TransactionalClient()
	unit := uow.NewUnitOfWork(mysql.NewConnectionPool(client), func(client mysql.ClientContext) mysql.ClientContext {
		return client
	})
	connection := newConnection(logger, conf)
	defer func() { err = errors.Join(err, connection.Stop()) }()
	dispatcher, relay, err := newDispatcher(conf, connection, unit)
	if err != nil {
		return err
	}
	if err := connection.Start(); err != nil {
		return err
	}

	coordinator := app.NewRegistrationCoordinator(
		registrationjournal.NewRegistrationJournal(client, unit, dispatcher),
		registrationjournal.NewLeaseStore(db),
		authgrpc.NewClient(auth),
		identitygrpc.NewClient(identity),
	)
	worker, err := recovery.NewWorker(coordinator, logger, recovery.Config{
		Interval:       10 * time.Second,
		AttemptTimeout: 2 * time.Minute,
	})
	if err != nil {
		return err
	}
	server, err := newHTTPServer(logger, conf, coordinator)
	if err != nil {
		return err
	}

	group, groupCtx := errgroup.WithContext(ctx)
	group.Go(func() error { return server.Serve(groupCtx) })
	group.Go(func() error { return worker.Run(groupCtx) })
	group.Go(func() error { return runRelay(groupCtx, logger, relay, conf.Relay) })
	return group.Wait()
}
