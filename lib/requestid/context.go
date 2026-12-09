package requestid

import (
	"context"
	"crypto/rand"
	"strings"
)

const (
	Header      = "X-Request-ID"
	MetadataKey = "x-request-id"
	MaxLength   = 255
)

type contextKey struct{}

func Valid(id string) bool {
	if id == "" || len(id) > MaxLength || strings.TrimSpace(id) != id {
		return false
	}
	for i := range len(id) {
		if id[i] < 0x20 || id[i] > 0x7e {
			return false
		}
	}
	return true
}

func With(ctx context.Context, id string) context.Context {
	if !Valid(id) {
		return ctx
	}
	return context.WithValue(ctx, contextKey{}, id)
}

func ID(ctx context.Context) string {
	id, _ := ctx.Value(contextKey{}).(string)
	return id
}

func New() string {
	return rand.Text()
}
