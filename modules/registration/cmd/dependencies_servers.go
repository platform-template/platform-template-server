package main

import (
	"log/slog"
	"registration/internal/registration/app"
	"registration/internal/registration/config"
	publichandler "registration/internal/registration/infra/handlers/public"

	"github.com/distributed-programming-2026/lib/runtime/http"
)

func newHTTPServer(logger *slog.Logger, conf config.Env, svc *app.RegistrationCoordinator) (*http.Server, error) {
	register, err := publichandler.Register(svc, logger)
	if err != nil {
		return nil, err
	}
	return http.NewServer(http.Config{
		Address:      conf.HTTP.Address,
		GraceTimeout: conf.App.GraceTimeout,
	}, register)
}
