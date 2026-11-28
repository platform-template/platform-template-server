package gateway

import (
	"context"
	"net/http"
	"strings"
	"uuid"

	"access/internal/access/domain"

	api "github.com/distributed-programming-2026/lib/gateway/interceptor"
)

type resourceChecker interface {
	Check(context.Context, uuid.UUID, domain.Resource, domain.Role) (bool, error)
}

func (h *handler) authorizeResource(ctx context.Context, req *api.InterceptRequest) *api.InterceptResponse {
	if req.GetRequestHeaders() == nil || h.access == nil {
		return deny(http.StatusServiceUnavailable)
	}

	userID, ok := authenticatedUser(req.GetContext().GetRequest().GetHeaders())
	if !ok {
		return deny(http.StatusUnauthorized)
	}
	parameters := req.GetContext().GetParameters()
	resourceType, err := domain.NewResourceType(parameters["resource_type"])
	if err != nil {
		return deny(http.StatusServiceUnavailable)
	}
	resourceID, err := uuid.Parse(req.GetContext().GetPathParameters()["resource_id"])
	if err != nil || resourceID == uuid.Nil() {
		return deny(http.StatusBadRequest)
	}

	requiredRole := parameters["required_role"]
	if requiredRole == "by_method" {
		switch req.GetContext().GetRequest().GetMethod() {
		case http.MethodGet:
			requiredRole = string(domain.Viewer)
		case http.MethodPost, http.MethodPatch, http.MethodPut, http.MethodDelete:
			requiredRole = string(domain.Editor)
		default:
			return deny(http.StatusForbidden)
		}
	}
	role, err := domain.NewRole(requiredRole)
	if err != nil {
		return deny(http.StatusServiceUnavailable)
	}
	resource := domain.Resource{Type: resourceType, ID: resourceID}
	allowed, err := h.access.Check(ctx, userID, resource, role)
	if err != nil {
		return deny(http.StatusServiceUnavailable)
	}
	if !allowed {
		return deny(http.StatusNotFound)
	}
	return &api.InterceptResponse{Result: &api.InterceptResponse_ContinueResponse{
		ContinueResponse: &api.ContinueResponse{},
	}}
}

// Only the Session interceptor may set this header. Gateway removes external
// values before routing; internal RPC endpoints must not be exposed publicly.
func authenticatedUser(headers []*api.Header) (uuid.UUID, bool) {
	var userID uuid.UUID
	found := false
	for _, header := range headers {
		if !strings.EqualFold(header.GetKey(), "X-Auth-User") {
			continue
		}
		if found {
			return uuid.Nil(), false
		}
		found = true
		id, err := uuid.Parse(header.GetValue())
		if err != nil || id == uuid.Nil() {
			return uuid.Nil(), false
		}
		userID = id
	}
	return userID, found
}

func deny(code int32) *api.InterceptResponse {
	return &api.InterceptResponse{Result: &api.InterceptResponse_ImmediateResponse{
		ImmediateResponse: &api.ImmediateResponse{StatusCode: code},
	}}
}
