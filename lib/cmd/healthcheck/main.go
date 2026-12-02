package main

import (
	"context"
	"fmt"
	"os"

	"github.com/distributed-programming-2026/lib/runtime/healthcheck"
)

func main() {
	if len(os.Args) != 2 {
		fmt.Fprintln(os.Stderr, "usage: healthcheck <url>")
		os.Exit(1)
	}

	if err := healthcheck.CheckHTTP(context.Background(), os.Args[1]); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
