package event

import (
	"context"
	"fmt"

	"github.com/distributed-programming-2026/go-sdk/pkg/event"
	"github.com/distributed-programming-2026/lib/requestid"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"
)

const requestIDField = "request_id"

func attachRequestID(ctx context.Context, message proto.Message) proto.Message {
	id := requestid.ID(ctx)
	if id == "" || message == nil {
		return message
	}
	field := message.ProtoReflect().Descriptor().Fields().ByName(requestIDField)
	if field == nil || field.Kind() != protoreflect.StringKind {
		return message
	}
	cloned := proto.Clone(message)
	cloned.ProtoReflect().Set(field, protoreflect.ValueOfString(id))
	return cloned
}

// WithRequestID restores the originating context before the SDK Inbox/UOW
// starts its transaction. Deriving a context inside the transaction would
// break transaction sharing in the current SDK.
func WithRequestID(next event.Handler, payloads ...proto.Message) event.Handler {
	types := make(map[string]protoreflect.MessageType, len(payloads))
	for _, payload := range payloads {
		messageType := payload.ProtoReflect().Type()
		types[string(messageType.Descriptor().Name())] = messageType
	}
	return event.HandlerFunc(func(ctx context.Context, envelope event.Envelope) error {
		if messageType, ok := types[envelope.Type()]; ok {
			payload := messageType.New()
			if err := envelope.UnmarshalPayload(payload.Interface()); err != nil {
				return fmt.Errorf("read event request context: %w", err)
			}
			field := payload.Descriptor().Fields().ByName(requestIDField)
			if field != nil && field.Kind() == protoreflect.StringKind {
				ctx = requestid.With(ctx, payload.Get(field).String())
			}
		}
		return next.Handle(ctx, envelope)
	})
}
