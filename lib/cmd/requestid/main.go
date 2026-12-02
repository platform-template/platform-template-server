package main

import (
	"context"
	"errors"
	"log"
	"os"
	"os/signal"
	"syscall"
	"time"

	api "github.com/distributed-programming-2026/lib/gateway/interceptor"
	"github.com/distributed-programming-2026/lib/requestid"
	runtimegrpc "github.com/distributed-programming-2026/lib/runtime/grpc"
	runtimehttp "github.com/distributed-programming-2026/lib/runtime/http"
	"google.golang.org/grpc"
)

func main() {
	if err := run(); err != nil {
		log.Fatal(err)
	}
}

func run() error {
	signer, err := requestid.NewSigner(os.Getenv("REQUEST_ID_SIGNING_KEY"))
	if err != nil {
		return err
	}
	server, err := runtimegrpc.NewServer(runtimegrpc.Config{Address: ":8081", GraceTimeout: 5 * time.Second},
		func(server *grpc.Server) error {
			api.RegisterInterceptorServer(server, requestid.NewInterceptor(signer))
			return nil
		})
	if err != nil {
		return err
	}
	health, err := runtimehttp.NewServer(runtimehttp.Config{Address: ":8082", GraceTimeout: 5 * time.Second})
	if err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	results := make(chan error, 2)
	go func() { results <- server.Serve(ctx) }()
	go func() { results <- health.Serve(ctx) }()
	first := <-results
	cancel()
	return errors.Join(first, <-results)
}
