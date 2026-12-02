//go:build e2e

package e2e

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"testing"
	"time"

	"e2e/internal/clients"
	"e2e/internal/fixtures"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type systemUser struct {
	id     string
	cookie *http.Cookie
}

var initialAdmin systemUser

func createSystemUser(ctx context.Context, t *testing.T, firstName string) systemUser {
	t.Helper()
	client, err := clients.Auth(ctx, env)
	require.NoError(t, err)
	user, err := fixtures.User()
	require.NoError(t, err)
	user.FirstName = firstName
	id := registeredUser(t, ctx, client, user)
	return systemUser{id: id, cookie: loggedIn(t, ctx, client, user.Login, user.Password)}
}

func adminUser(ctx context.Context, t *testing.T) systemUser {
	t.Helper()
	if initialAdmin.id == "" {
		created := createSystemUser(ctx, t, "Admin")
		// This is the supported operational bootstrap command, not SQL or a
		// test-only API. All subsequent setup and assertions use public HTTP.
		require.NoError(t, env.BootstrapSuperuser(ctx, created.id))
		initialAdmin = created
	}
	return initialAdmin
}

type systemHTTP struct {
	address string
}

func newSystemHTTP(ctx context.Context, t *testing.T) systemHTTP {
	t.Helper()
	address, err := env.GatewayAddress(ctx)
	require.NoError(t, err)
	return systemHTTP{address: address}
}

func (c systemHTTP) call(
	ctx context.Context, user systemUser, method, path string, body any, headers http.Header,
) (int, []byte, error) {
	code, data, _, err := c.callWithHeaders(ctx, user, method, path, body, headers)
	return code, data, err
}

func (c systemHTTP) callWithHeaders(
	ctx context.Context, user systemUser, method, path string, body any, headers http.Header,
) (int, []byte, http.Header, error) {
	var encoded bytes.Buffer
	if body != nil {
		if err := json.NewEncoder(&encoded).Encode(body); err != nil {
			return 0, nil, nil, err
		}
	}
	req, err := http.NewRequestWithContext(ctx, method, c.address+path, &encoded)
	if err != nil {
		return 0, nil, nil, err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if method != http.MethodGet && len(headers.Values("Origin")) == 0 {
		req.Header.Set("Origin", c.address)
	}
	if user.cookie != nil {
		req.AddCookie(user.cookie)
	}
	for key, values := range headers {
		for _, value := range values {
			req.Header.Add(key, value)
		}
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return 0, nil, nil, err
	}
	defer res.Body.Close()
	data, err := io.ReadAll(res.Body)
	return res.StatusCode, data, res.Header.Clone(), err
}

func (c systemHTTP) expect(
	ctx context.Context, t *testing.T, user systemUser, method, path string, body any, expected int,
) []byte {
	t.Helper()
	code, data, err := c.call(ctx, user, method, path, body, nil)
	require.NoError(t, err)
	require.Equal(t, expected, code, "%s %s: %s", method, path, data)
	return data
}

func (c systemHTTP) grantModules(ctx context.Context, t *testing.T, admin, user systemUser, modules ...string) {
	t.Helper()
	for _, module := range modules {
		c.expect(ctx, t, admin, http.MethodPost, "/api/v1/authz/grants",
			map[string]string{"target_user_id": user.id, "module_key": module}, http.StatusNoContent)
	}
}

func (c systemHTTP) waitJSON(
	ctx context.Context, t *testing.T, user systemUser, path string, check func(*assert.CollectT, []byte),
) {
	t.Helper()
	require.EventuallyWithT(t, func(collected *assert.CollectT) {
		code, data, err := c.call(ctx, user, http.MethodGet, path, nil, nil)
		require.NoError(collected, err)
		require.Equal(collected, http.StatusOK, code, "%s: %s", path, data)
		check(collected, data)
	}, 25*time.Second, 200*time.Millisecond, "asynchronous result: %s", path)
}

func decodeJSON[T any](t require.TestingT, data []byte) T {
	var result T
	require.NoError(t, json.Unmarshal(data, &result), "%s", data)
	return result
}
