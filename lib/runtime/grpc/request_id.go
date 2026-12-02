package grpc

import (
	"context"
	"net"

	api "github.com/distributed-programming-2026/lib/gateway/interceptor"
	"github.com/distributed-programming-2026/lib/requestid"
	"google.golang.org/grpc"
	"google.golang.org/grpc/metadata"
)

// NewClient keeps the standard gRPC client and attaches the platform's
// transport-wide unary metadata propagation.
func NewClient(target string, options ...grpc.DialOption) (*grpc.ClientConn, error) {
	// Keep the logical endpoint on each reconnect. The default DNS resolver
	// can cache a container IP which Docker assigns to another service after
	// a restart. A successful TCP connection to that IP does not trigger
	// re-resolution. Dial the original hostname instead.
	if _, _, err := net.SplitHostPort(target); err == nil {
		target = "passthrough:///" + target
		dialer := &net.Dialer{}
		options = append(
			[]grpc.DialOption{grpc.WithContextDialer(func(ctx context.Context, address string) (net.Conn, error) {
				return dialer.DialContext(ctx, "tcp", address)
			})},
			options...)
	}
	options = append(options, grpc.WithChainUnaryInterceptor(outgoingRequestID))
	return grpc.NewClient(target, options...)
}

func outgoingRequestID(
	ctx context.Context, method string, req, reply any, cc *grpc.ClientConn,
	invoker grpc.UnaryInvoker, options ...grpc.CallOption,
) error {
	md, _ := metadata.FromOutgoingContext(ctx)
	md = md.Copy()
	md.Delete(requestid.MetadataKey)
	if id := requestid.ID(ctx); id != "" {
		md.Set(requestid.MetadataKey, id)
	}
	ctx = metadata.NewOutgoingContext(ctx, md)
	return invoker(ctx, method, req, reply, cc, options...)
}

func incomingRequestID(ctx context.Context, req any, _ *grpc.UnaryServerInfo, next grpc.UnaryHandler) (any, error) {
	var id string
	if interceptor, ok := req.(*api.InterceptRequest); ok {
		// Gateway passes the sanitized HTTP headers in the interceptor context.
		id = requestid.SingleHeader(interceptor.GetContext().GetRequest().GetHeaders(), requestid.Header)
	} else if md, ok := metadata.FromIncomingContext(ctx); ok {
		values := md.Get(requestid.MetadataKey)
		if len(values) == 1 {
			id = values[0]
		}
	}
	if !requestid.Valid(id) {
		id = requestid.New()
	}
	return next(requestid.With(ctx, id), req)
}
