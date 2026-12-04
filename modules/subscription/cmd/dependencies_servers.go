package main

import (
	"log/slog"

	"github.com/distributed-programming-2026/lib/runtime/http"

	"subscription/internal/subscription/app"
	"subscription/internal/subscription/config"
	publichandler "subscription/internal/subscription/infra/handlers/public"
)

func newHTTPServer(
	logger *slog.Logger,
	conf config.Env,
	subscriptions *app.SubscriptionService,
) (*http.Server, error) {
	register, err := publichandler.Register(subscriptions, logger)
	if err != nil {
		return nil, err
	}

	return http.NewServer(http.Config{
		Address:      conf.HTTP.Address,
		GraceTimeout: conf.App.GraceTimeout,
	}, register)
}
