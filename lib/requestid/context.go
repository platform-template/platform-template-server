// Package requestid carries the originating HTTP request identifier without
// changing event IDs, idempotency keys or business operation identities.
package requestid

import (
	"context"

	"github.com/google/uuid"
)

const (
	Header      = "X-Request-ID"
	MetadataKey = "x-request-id"
	// ForwardHeader is a signed context supplied only by internal HTTP callers.
	ForwardHeader  = "X-Request-Context"
	InternalHeader = "X-Internal-Request-Context"
)

type contextKey struct{}

type requestContext struct {
	id    string
	token string
}

func Valid(id string) bool {
	parsed, err := uuid.Parse(id)
	return err == nil && parsed != uuid.Nil && parsed.String() == id
}

func With(ctx context.Context, id string) context.Context {
	return WithToken(ctx, id, "")
}

func WithToken(ctx context.Context, id, token string) context.Context {
	if !Valid(id) {
		return ctx
	}
	return context.WithValue(ctx, contextKey{}, requestContext{id: id, token: token})
}

func ID(ctx context.Context) string {
	value, _ := ctx.Value(contextKey{}).(requestContext)
	return value.id
}

func Token(ctx context.Context) string {
	value, _ := ctx.Value(contextKey{}).(requestContext)
	return value.token
}

func New() string {
	return uuid.NewString()
}
