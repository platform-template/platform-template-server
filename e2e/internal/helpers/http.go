package helpers

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type HTTP struct {
	address string
	client  *http.Client
}

type Response struct {
	StatusCode int
	Body       []byte
	Cookies    []*http.Cookie
}

func (s *Suite) HTTP(ctx context.Context, t *testing.T) HTTP {
	t.Helper()
	address, err := s.env.GatewayAddress(ctx)
	require.NoError(t, err)
	return HTTP{
		address: address,
		client:  http.DefaultClient,
	}
}

func (c HTTP) Call(
	ctx context.Context,
	user User,
	method string,
	path string,
	body any,
) (Response, error) {
	var encoded bytes.Buffer
	if body != nil {
		if err := json.NewEncoder(&encoded).Encode(body); err != nil {
			return Response{}, err
		}
	}
	req, err := http.NewRequestWithContext(ctx, method, c.address+path, &encoded)
	if err != nil {
		return Response{}, err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if method != http.MethodGet {
		req.Header.Set("Origin", c.address)
	}
	if user.Cookie != nil {
		req.AddCookie(user.Cookie)
	}
	res, err := c.client.Do(req)
	if err != nil {
		return Response{}, err
	}
	defer res.Body.Close()
	data, err := io.ReadAll(res.Body)
	return Response{
		StatusCode: res.StatusCode,
		Body:       data,
		Cookies:    res.Cookies(),
	}, err
}

func (c HTTP) Expect(
	ctx context.Context,
	t *testing.T,
	user User,
	method string,
	path string,
	body any,
	expected int,
) []byte {
	t.Helper()
	response, err := c.Call(ctx, user, method, path, body)
	require.NoError(t, err)
	require.Equal(t, expected, response.StatusCode, "%s %s: %s", method, path, response.Body)
	return response.Body
}

func (c HTTP) WaitJSON(
	ctx context.Context,
	t *testing.T,
	user User,
	path string,
	check func(*assert.CollectT, []byte),
) {
	t.Helper()
	c.waitJSON(ctx, t, user, path, 25*time.Second, 200*time.Millisecond, check)
}

func (c HTTP) waitJSON(
	ctx context.Context,
	t *testing.T,
	user User,
	path string,
	timeout time.Duration,
	interval time.Duration,
	check func(*assert.CollectT, []byte),
) {
	t.Helper()
	require.EventuallyWithT(t, func(collected *assert.CollectT) {
		response, err := c.Call(ctx, user, http.MethodGet, path, nil)
		require.NoError(collected, err)
		require.Equal(collected, http.StatusOK, response.StatusCode, "%s: %s", path, response.Body)
		check(collected, response.Body)
	}, timeout, interval, "asynchronous result: %s", path)
}

func DecodeJSON[T any](t require.TestingT, data []byte) T {
	var result T
	require.NoError(t, json.Unmarshal(data, &result), "%s", data)
	return result
}

func GetJSON[T any](ctx context.Context, t *testing.T, c HTTP, user User, path string) T {
	t.Helper()
	data := c.Expect(ctx, t, user, http.MethodGet, path, nil, http.StatusOK)
	return DecodeJSON[T](t, data)
}

func WaitEqual[T any](
	ctx context.Context,
	t *testing.T,
	c HTTP,
	user User,
	path string,
	expected T,
) {
	t.Helper()
	c.WaitJSON(ctx, t, user, path, func(a *assert.CollectT, data []byte) {
		require.Equal(a, expected, DecodeJSON[T](a, data))
	})
}
