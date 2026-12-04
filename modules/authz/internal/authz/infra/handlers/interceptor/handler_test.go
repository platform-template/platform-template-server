package interceptor

import (
	"context"
	"errors"
	"testing"
	"uuid"

	interceptorgrpc "github.com/distributed-programming-2026/lib/gateway/interceptor"
	"github.com/stretchr/testify/require"
)

type access struct {
	allow     bool
	superuser bool
	err       error
}

func (a access) CheckAccess(
	context.Context,
	uuid.UUID,
	string,
) (bool, error) {
	return a.allow, a.err
}

func (a access) IsSuperuser(context.Context, uuid.UUID) (bool, error) {
	return a.superuser, a.err
}

func TestInterceptor(t *testing.T) {
	const inventory = "inventory"
	user := uuid.New()
	valid := []*interceptorgrpc.Header{
		{Key: authUserHeader, Value: user.String()},
	}
	for _, tc := range []struct {
		name, key, superuser string
		headers              []*interceptorgrpc.Header
		access               access
		status               int32
	}{
		{name: "allow", key: inventory, headers: valid, access: access{allow: true}},
		{name: "forbid", key: inventory, headers: valid, status: 403},
		{name: "missing identity", key: inventory, status: 401},
		{name: "cookie is not trusted identity", key: inventory, headers: []*interceptorgrpc.Header{{Key: "Cookie", Value: "session=valid"}}, status: 401},
		{name: "invalid identity", key: inventory, headers: []*interceptorgrpc.Header{{Key: authUserHeader, Value: "invalid"}}, status: 401},
		{name: "duplicate identity", key: inventory, headers: []*interceptorgrpc.Header{{Key: authUserHeader, Value: user.String()}, {Key: "x-auth-user", Value: uuid.New().String()}}, status: 401},
		{name: "storage unavailable", key: inventory, headers: valid, access: access{err: errors.New("unavailable")}, status: 503},
		{name: "missing module", headers: valid, status: 503},
		{name: "module grant is not admin", key: inventory, superuser: "true", headers: valid, access: access{allow: true}, status: 403},
		{name: "superuser", key: inventory, superuser: "true", headers: valid, access: access{superuser: true}},
		{name: "invalid policy", key: inventory, superuser: "yes", headers: valid, access: access{allow: true}, status: 503},
	} {
		t.Run(tc.name, func(t *testing.T) {
			request := &interceptorgrpc.InterceptRequest{
				Context: &interceptorgrpc.ProcessingContext{
					Parameters: map[string]string{
						"module_key": tc.key,
						"superuser":  tc.superuser,
					},
					Request: &interceptorgrpc.HttpRequest{
						Headers: tc.headers,
					},
				},
				Event: &interceptorgrpc.InterceptRequest_RequestHeaders{
					RequestHeaders: &interceptorgrpc.HttpHeaders{},
				},
			}

			response, err := NewHandler(
				tc.access,
			).Intercept(t.Context(), request)

			require.NoError(t, err)
			if tc.status == 0 {
				require.NotNil(t, response.GetContinueResponse())
				return
			}
			require.Equal(
				t,
				tc.status,
				response.GetImmediateResponse().GetStatusCode(),
			)
		})
	}
}
