// Package gateway implements resource authorization for trusted Gateway requests.
package gateway

import (
	"context"
	"net/http"

	api "github.com/distributed-programming-2026/lib/gateway/interceptor"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

func NewHandler(access resourceChecker) api.InterceptorServer {
	return &handler{access: access}
}

type handler struct {
	api.UnimplementedInterceptorServer
	access resourceChecker
}

func (h *handler) Intercept(ctx context.Context, req *api.InterceptRequest) (*api.InterceptResponse, error) {
	if req.GetContext().GetRequest() == nil {
		return nil, status.Error(codes.InvalidArgument, "request context required")
	}

	if req.GetContext().GetParameters()["policy"] == "resource" {
		return h.authorizeResource(ctx, req), nil
	}
	return deny(http.StatusServiceUnavailable), nil
}
