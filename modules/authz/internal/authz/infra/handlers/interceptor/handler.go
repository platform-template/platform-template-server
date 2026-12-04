package interceptor

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"uuid"

	interceptorgrpc "github.com/distributed-programming-2026/lib/gateway/interceptor"

	"authz/internal/authz/domain"
)

const authUserHeader = "X-Auth-User"

type accessChecker interface {
	CheckAccess(context.Context, uuid.UUID, string) (bool, error)
	IsSuperuser(context.Context, uuid.UUID) (bool, error)
}

type handler struct {
	interceptorgrpc.UnimplementedInterceptorServer
	access accessChecker
}

func NewHandler(access accessChecker) interceptorgrpc.InterceptorServer {
	return &handler{access: access}
}

func (h *handler) Intercept(
	ctx context.Context,
	req *interceptorgrpc.InterceptRequest,
) (*interceptorgrpc.InterceptResponse, error) {
	if req.GetRequestHeaders() == nil {
		return deny(http.StatusServiceUnavailable), nil
	}
	key, err := domain.NewModuleKey(
		req.GetContext().GetParameters()["module_key"],
	)
	if err != nil {
		return deny(http.StatusServiceUnavailable), nil
	}
	// Every platform Authz route runs Session first. Gateway strips external
	// identity headers before the chain and internal interceptor RPCs are private.
	userID, ok := gatewayUser(req.GetContext().GetRequest().GetHeaders())
	if !ok {
		return deny(http.StatusUnauthorized), nil
	}
	policy := req.GetContext().GetParameters()["superuser"]
	if policy == "write" {
		if req.GetContext().GetRequest().GetMethod() == http.MethodGet {
			policy = "false"
		} else {
			policy = "true"
		}
	}
	allowed, err := h.checkPolicy(ctx, userID, key.String(), policy)
	if err != nil {
		return deny(http.StatusServiceUnavailable), nil
	}
	if !allowed {
		return deny(http.StatusForbidden), nil
	}
	return &interceptorgrpc.InterceptResponse{
		Result: &interceptorgrpc.InterceptResponse_ContinueResponse{
			ContinueResponse: &interceptorgrpc.ContinueResponse{},
		},
	}, nil
}

func deny(code int32) *interceptorgrpc.InterceptResponse {
	return &interceptorgrpc.InterceptResponse{
		Result: &interceptorgrpc.InterceptResponse_ImmediateResponse{
			ImmediateResponse: &interceptorgrpc.ImmediateResponse{
				StatusCode: code,
			},
		},
	}
}

func (h *handler) checkPolicy(
	ctx context.Context,
	userID uuid.UUID,
	moduleKey, superuser string,
) (bool, error) {
	switch superuser {
	case "true":
		return h.access.IsSuperuser(ctx, userID)
	case "", "false":
		return h.access.CheckAccess(ctx, userID, moduleKey)
	default:
		return false, errors.New("invalid superuser policy")
	}
}

func gatewayUser(headers []*interceptorgrpc.Header) (uuid.UUID, bool) {
	var userID uuid.UUID
	found := false
	for _, header := range headers {
		if !strings.EqualFold(header.GetKey(), authUserHeader) {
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
