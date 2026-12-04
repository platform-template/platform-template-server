package main

import (
	"log/slog"

	"github.com/distributed-programming-2026/lib/runtime/http"

	"notifications/internal/notifications/app"
	"notifications/internal/notifications/config"
	publichandler "notifications/internal/notifications/infra/handlers/public"
)

func newHTTPServer(
	logger *slog.Logger,
	conf config.Env,
	svc *app.Service,
) (*http.Server, error) {
	register, err := publichandler.Register(svc, logger)
	if err != nil {
		return nil, err
	}

	return http.NewServer(http.Config{
		Address:      conf.HTTP.Address,
		GraceTimeout: conf.App.GraceTimeout,
	}, register)
}
