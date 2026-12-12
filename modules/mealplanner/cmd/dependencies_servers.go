package main

import (
	"log/slog"
	internalapi "mealplanner/api/server/internalapi"
	internalhandler "mealplanner/internal/mealplanner/infra/handlers/internalapi"

	"github.com/distributed-programming-2026/lib/runtime/grpc"
	grpcserver "google.golang.org/grpc"
	"google.golang.org/grpc/reflection"

	"github.com/distributed-programming-2026/lib/runtime/http"

	"mealplanner/internal/mealplanner/app"
	"mealplanner/internal/mealplanner/config"
	publichandler "mealplanner/internal/mealplanner/infra/handlers/public"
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

func newGRPCServer(conf config.Env, svc *app.Service) (*grpc.Server, error) {
	return grpc.NewServer(grpc.Config{
		Address:      conf.GRPC.Address,
		GraceTimeout: conf.App.GraceTimeout,
	}, func(server *grpcserver.Server) error {
		internalapi.RegisterMealPlannerServiceServer(server, internalhandler.NewHandler(svc))
		reflection.Register(server)
		return nil
	})
}
