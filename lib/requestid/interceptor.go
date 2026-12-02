package requestid

import (
	"context"
	"strings"
	"time"

	api "github.com/distributed-programming-2026/lib/gateway/interceptor"
)

type Interceptor struct {
	api.UnimplementedInterceptorServer
	signer *Signer
}

func NewInterceptor(signer *Signer) *Interceptor {
	return &Interceptor{signer: signer}
}

func (h *Interceptor) Intercept(_ context.Context, req *api.InterceptRequest) (*api.InterceptResponse, error) {
	response := &api.ContinueResponse{}
	if req.GetRequestHeaders() != nil {
		now := time.Now()
		id := h.signer.Verify(SingleHeader(req.GetContext().GetRequest().GetHeaders(), ForwardHeader), now)
		if id == "" {
			id = New()
		}
		response.HeaderMutation = &api.HeaderMutation{
			Remove: []string{ForwardHeader},
			Set: []*api.HeaderValues{
				{Key: Header, Values: []string{id}},
				{Key: InternalHeader, Values: []string{h.signer.Sign(id, now)}},
			},
		}
		response.ResponseHeaderMutation = &api.HeaderMutation{
			Remove: []string{InternalHeader, ForwardHeader},
			Set:    []*api.HeaderValues{{Key: Header, Values: []string{id}}},
		}
	}
	return &api.InterceptResponse{
		Result: &api.InterceptResponse_ContinueResponse{ContinueResponse: response},
	}, nil
}

func SingleHeader(headers []*api.Header, name string) string {
	var value string
	found := false
	for _, header := range headers {
		if !strings.EqualFold(header.GetKey(), name) {
			continue
		}
		if found {
			return ""
		}
		found = true
		value = header.GetValue()
	}
	return value
}
