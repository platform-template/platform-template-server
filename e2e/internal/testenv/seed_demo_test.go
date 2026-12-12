//go:build e2e && seeds

package testenv

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestDemoSeed(t *testing.T) {
	t.Setenv("E2E_SUBSCRIPTION_PAYMENT_TIMEOUT", "15m")
	t.Setenv("E2E_SUBSCRIPTION_DURATION", "30m")
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Minute)
	defer cancel()

	env, err := Start(ctx, "../../compose.yaml")
	require.NoError(t, err)
	t.Cleanup(func() {
		require.NoError(t, env.Close())
	})
	address, err := env.GatewayAddress(ctx)
	require.NoError(t, err)

	const login = "seed-test-admin"
	const password = "seed-test-admin-password"
	body, err := json.Marshal(map[string]string{
		"firstName": "Seed",
		"lastName":  "Operator",
		"login":     login,
		"email":     "seed-test-admin@example.com",
		"password":  password,
	})
	require.NoError(t, err)
	req, err := http.NewRequestWithContext(
		ctx, http.MethodPost, address+"/api/v1/auth/register", bytes.NewReader(body),
	)
	require.NoError(t, err)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Origin", address)
	response, err := http.DefaultClient.Do(req)
	require.NoError(t, err)
	defer response.Body.Close()
	require.Equal(t, http.StatusCreated, response.StatusCode)
	var registered struct {
		UserID string `json:"userId"`
	}
	require.NoError(t, json.NewDecoder(response.Body).Decode(&registered))
	require.NotEmpty(t, registered.UserID)
	require.NoError(t, env.BootstrapSuperuser(ctx, registered.UserID))

	script, err := filepath.Abs("../../../seeds/seed.py")
	require.NoError(t, err)
	run := func() (string, error) {
		command := exec.CommandContext(ctx, "python3", script, "--apply", "--url", address)
		command.Env = append(os.Environ(),
			"UGOLOK_ADMIN_LOGIN="+login,
			"UGOLOK_ADMIN_PASSWORD="+password,
			"UGOLOK_SEED_PASSWORD=12345678",
		)
		output, err := command.CombinedOutput()
		return string(output), err
	}

	output, err := run()
	require.NoError(t, err, output)
	require.Contains(t, output, "SEED_OK")
	t.Log(output)

	output, err = run()
	require.Error(t, err)
	require.Contains(t, output, "already exists")
	require.NotContains(t, strings.TrimSpace(output), "Creating demo users")
}
