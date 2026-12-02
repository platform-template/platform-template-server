package main

import (
	"log/slog"

	"github.com/distributed-programming-2026/lib/runtime/grpc"
	"github.com/distributed-programming-2026/lib/runtime/http"
	grpcserver "google.golang.org/grpc"
	"google.golang.org/grpc/reflection"

	internalapi "auth/api/server/internalapi"
	internalhandler "auth/internal/auth/infra/handlers/internalapi"

	"auth/internal/auth/app"
	"auth/internal/auth/config"
	publichandler "auth/internal/auth/infra/handlers/public"
)

func newHTTPServer(logger *slog.Logger, conf config.Env, svc *app.Service) (*http.Server, error) {
	register, err := publichandler.Register(svc, logger)
	if err != nil {
		return nil, err
	}

	return http.NewServer(http.Config{
		Address:      conf.HTTP.Address,
		GraceTimeout: conf.App.GraceTimeout,
	}, register)
}

func newGRPCServer(
	logger *slog.Logger,
	conf config.Env,
	participant app.RegistrationAuthParticipant,
) (*grpc.Server, error) {
	return grpc.NewServer(grpc.Config{
		Address:      conf.GRPC.Address,
		GraceTimeout: conf.App.GraceTimeout,
	}, func(server *grpcserver.Server) error {
		internalapi.RegisterRegistrationParticipantServiceServer(
			server,
			internalhandler.NewHandler(participant, logger),
		)
		reflection.Register(server)
		return nil
	})
}
