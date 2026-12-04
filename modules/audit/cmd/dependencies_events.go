package main

import (
	auditevents "audit/api/events"
	"log/slog"

	"github.com/distributed-programming-2026/go-sdk/pkg/amqp"
	"github.com/distributed-programming-2026/go-sdk/pkg/event"
	eventamqp "github.com/distributed-programming-2026/go-sdk/pkg/event/amqp"

	domainevent "github.com/distributed-programming-2026/lib/event"

	"audit/internal/audit/app"
	"audit/internal/audit/config"
	eventhandler "audit/internal/audit/infra/handlers/events"
)

func newMessageHandler(logger *slog.Logger, conf config.Env, db *database) (amqp.Handler, error) {
	handler, err := eventhandler.WithInbox(
		eventhandler.NewHandler(app.NewService(db.unit)),
		db.unit,
		conf.AMQP.Queue,
	)
	if err != nil {
		return nil, err
	}

	handler = domainevent.WithRequestID(handler, &auditevents.AuditRecordRequested{})
	return eventamqp.NewHandler(event.ChainHandler(handler, event.HandlerLogging(logger)))
}
