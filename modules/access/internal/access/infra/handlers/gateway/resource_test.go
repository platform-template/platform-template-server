package gateway

import (
	"context"
	"errors"
	"net/http"
	"testing"
	"uuid"

	"access/internal/access/domain"

	api "github.com/distributed-programming-2026/lib/gateway/interceptor"
	"github.com/stretchr/testify/require"
)

type checker struct {
	user     uuid.UUID
	resource domain.Resource
	role     domain.Role
	allowed  bool
	err      error
}

func (c *checker) Check(_ context.Context, user uuid.UUID, resource domain.Resource, role domain.Role) (bool, error) {
	c.user, c.resource, c.role = user, resource, role
	return c.allowed, c.err
}

func TestResourcePolicy(t *testing.T) {
	userID, resourceID := uuid.New(), uuid.New()
	for _, tc := range []struct {
		name     string
		method   string
		role     domain.Role
		allowed  bool
		err      error
		headers  []*api.Header
		id       string
		expected int32
	}{
		{name: "viewer reads", method: http.MethodGet, role: domain.Viewer, allowed: true},
		{name: "editor writes", method: http.MethodPatch, role: domain.Editor, allowed: true},
		{name: "viewer cannot write", method: http.MethodPost, role: domain.Editor, expected: 404},
		{name: "storage unavailable", method: http.MethodGet, role: domain.Viewer, err: errors.New("offline"), expected: 503},
		{name: "missing identity", method: http.MethodGet, headers: []*api.Header{}, expected: 401},
		{name: "duplicate identity", method: http.MethodGet, headers: []*api.Header{
			{Key: "X-Auth-User", Value: userID.String()},
			{Key: "x-auth-user", Value: uuid.New().String()},
		}, expected: 401},
		{name: "invalid resource", method: http.MethodGet, id: "not-a-uuid", expected: 400},
		{name: "unsupported method", method: http.MethodTrace, expected: 403},
	} {
		t.Run(tc.name, func(t *testing.T) {
			headers := tc.headers
			if headers == nil {
				headers = []*api.Header{{Key: "X-Auth-User", Value: userID.String()}}
			}
			id := tc.id
			if id == "" {
				id = resourceID.String()
			}
			access := &checker{allowed: tc.allowed, err: tc.err}
			request := &api.InterceptRequest{
				Context: &api.ProcessingContext{
					Request: &api.HttpRequest{Method: tc.method, Headers: headers},
					Parameters: map[string]string{
						"policy": "resource", "resource_type": "inventory", "required_role": "by_method",
					},
					PathParameters: map[string]string{"resource_id": id},
				},
				Event: &api.InterceptRequest_RequestHeaders{RequestHeaders: &api.HttpHeaders{}},
			}

			response, err := NewHandler(access).Intercept(t.Context(), request)

			require.NoError(t, err)
			if tc.expected == 0 {
				require.NotNil(t, response.GetContinueResponse())
			} else {
				require.Equal(t, tc.expected, response.GetImmediateResponse().GetStatusCode())
			}
			if tc.role != "" {
				require.Equal(t, userID, access.user)
				require.Equal(t, domain.Resource{Type: domain.InventoryResource, ID: resourceID}, access.resource)
				require.Equal(t, tc.role, access.role)
			} else {
				require.Equal(t, uuid.Nil(), access.user)
			}
		})
	}
}
