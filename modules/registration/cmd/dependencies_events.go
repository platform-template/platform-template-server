package main

import (
	"log/slog"

	"github.com/distributed-programming-2026/go-sdk/pkg/amqp"
	"github.com/distributed-programming-2026/go-sdk/pkg/event"
	eventamqp "github.com/distributed-programming-2026/go-sdk/pkg/event/amqp"
	"github.com/distributed-programming-2026/go-sdk/pkg/event/outbox"
	"github.com/distributed-programming-2026/go-sdk/pkg/mysql"
	"github.com/distributed-programming-2026/go-sdk/pkg/uow"
	domainevent "github.com/distributed-programming-2026/lib/event"

	"registration/internal/registration/config"
)

func newConnection(logger *slog.Logger, conf config.Env) amqp.Connection {
	return amqp.NewConnection(appID, amqp.ConnectionConfig{
		URL:            conf.AMQP.URL,
		ConnectTimeout: conf.AMQP.ConnectTimeout,
	}, logger)
}

func newDispatcher(
	conf config.Env,
	connection amqp.Connection,
	unit uow.UnitOfWorkWithRepositoryProvider[mysql.ClientContext],
) (event.Dispatcher, *outbox.Relay, error) {
	domainevent.DeclareSubscriber(connection, conf.AMQP.AuditQueue, "*.AuditRecordRequested")
	transport, err := eventamqp.NewDispatcher(connection.Producer(domainevent.DomainExchange(), nil, nil))
	if err != nil {
		return nil, nil, err
	}
	return outbox.Decorate(transport, uow.NewLockableUnitOfWork(unit), outbox.Config{
		Transport:   "rabbitmq",
		BatchSize:   conf.Relay.BatchSize,
		LockTimeout: conf.Relay.LockTimeout,
	})
}
