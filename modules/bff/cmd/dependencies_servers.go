package main

import (
	"log/slog"

	"github.com/distributed-programming-2026/lib/runtime/http"

	"bff/internal/bff/app"
	"bff/internal/bff/config"
	publichandler "bff/internal/bff/infra/handlers/public"
)

func newHTTPServer(
	logger *slog.Logger,
	conf config.Env,
	bootstrap *app.BootstrapService,
) (*http.Server, error) {
	register, err := publichandler.Register(bootstrap, logger)
	if err != nil {
		return nil, err
	}

	return http.NewServer(http.Config{
		Address:      conf.HTTP.Address,
		GraceTimeout: conf.App.GraceTimeout,
	}, register)
}
