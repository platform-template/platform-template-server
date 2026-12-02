package event

import (
	"context"
	"testing"

	sdk "github.com/distributed-programming-2026/go-sdk/pkg/event"
	"github.com/distributed-programming-2026/lib/requestid"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protodesc"
	"google.golang.org/protobuf/types/descriptorpb"
	"google.golang.org/protobuf/types/dynamicpb"
)

func testMessage(t *testing.T) *dynamicpb.Message {
	t.Helper()
	file, err := protodesc.NewFile(&descriptorpb.FileDescriptorProto{
		Name:    proto.String("request_context_test.proto"),
		Package: proto.String("requestcontexttest"),
		Syntax:  proto.String("proto3"),
		MessageType: []*descriptorpb.DescriptorProto{{
			Name: proto.String("Example"),
			Field: []*descriptorpb.FieldDescriptorProto{{
				Name:   proto.String(requestIDField),
				Number: proto.Int32(100),
				Type:   descriptorpb.FieldDescriptorProto_TYPE_STRING.Enum(),
			}},
		}},
	}, nil)
	require.NoError(t, err)
	return dynamicpb.NewMessage(file.Messages().Get(0))
}

func TestRequestIDSurvivesEventSerializationAndRedispatch(t *testing.T) {
	message := testMessage(t)
	id := requestid.New()
	field := message.Descriptor().Fields().ByName(requestIDField)
	var envelope sdk.Envelope
	dispatcher := sdk.DispatcherFunc(func(_ context.Context, item sdk.Envelope) error {
		envelope = item
		return nil
	})
	require.NoError(t, NewDispatcherProxy(requestid.With(t.Context(), id), "example", dispatcher).Dispatch(message))
	require.Empty(t, message.Get(field).String(), "must not mutate the producer's payload")
	encoded, err := envelope.Marshal()
	require.NoError(t, err)
	persisted, err := sdk.Unmarshal(encoded)
	require.NoError(t, err)
	require.Equal(t, envelope.ID(), persisted.ID())

	handler := WithRequestID(sdk.HandlerFunc(func(ctx context.Context, _ sdk.Envelope) error {
		require.Equal(t, id, requestid.ID(ctx))
		return NewDispatcherProxy(ctx, "consumer", dispatcher).Dispatch(message)
	}), message)
	require.NoError(t, handler.Handle(t.Context(), persisted))
	downstream := dynamicpb.NewMessage(message.Descriptor())
	require.NoError(t, envelope.UnmarshalPayload(downstream))
	require.Equal(t, id, downstream.Get(field).String())
	require.NotEqual(t, persisted.ID(), envelope.ID())
}

func TestLegacyEventDoesNotInventRequestID(t *testing.T) {
	message := testMessage(t)
	envelope, err := sdk.New(t.Context(), "example", "Example", message)
	require.NoError(t, err)
	handler := WithRequestID(sdk.HandlerFunc(func(ctx context.Context, _ sdk.Envelope) error {
		require.Empty(t, requestid.ID(ctx))
		return nil
	}), message)
	require.NoError(t, handler.Handle(t.Context(), envelope))
}
