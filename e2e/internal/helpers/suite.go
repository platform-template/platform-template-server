package helpers

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"e2e/internal/testenv"
)

type Suite struct {
	env   *testenv.Environment
	admin User
}

func Run(composeFile string, run func(*Suite) int) (result int) {
	composePath, err := filepath.Abs(composeFile)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	env, err := testenv.Start(ctx, composePath)
	cancel()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	defer func() {
		if err := env.Close(); err != nil {
			fmt.Fprintln(os.Stderr, "cleanup:", err)
			result = 1
		}
	}()
	return run(&Suite{
		env: env,
	})
}
