package main

import (
	"fmt"

	runtimegrpc "github.com/distributed-programming-2026/lib/runtime/grpc"

	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"

	"auth/internal/auth/app"
	"auth/internal/auth/config"
	sessiongrpc "auth/internal/auth/infra/grpc/session"
)

func newSessionClient(conf config.Env) (app.SessionClient, func() error, error) {
	conn, err := runtimegrpc.NewClient(
		conf.Session.Address,
		grpc.WithTransportCredentials(insecure.NewCredentials()),
	)
	if err != nil {
		return nil, nil, fmt.Errorf("connect session: %w", err)
	}
	return sessiongrpc.NewClient(conn), conn.Close, nil
}
