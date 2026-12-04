package main

import (
	"log/slog"
	notificationsevents "notifications/api/events"

	"github.com/distributed-programming-2026/go-sdk/pkg/amqp"
	"github.com/distributed-programming-2026/go-sdk/pkg/event"
	eventamqp "github.com/distributed-programming-2026/go-sdk/pkg/event/amqp"

	domainevent "github.com/distributed-programming-2026/lib/event"

	"notifications/internal/notifications/app"
	"notifications/internal/notifications/config"
	eventhandler "notifications/internal/notifications/infra/handlers/events"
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

	handler = domainevent.WithRequestID(
		handler,
		&notificationsevents.NotificationRequested{},
	)
	return eventamqp.NewHandler(event.ChainHandler(handler, event.HandlerLogging(logger)))
}
