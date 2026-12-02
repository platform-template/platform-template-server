package requestid

import (
	"strings"
	"testing"
	"time"

	api "github.com/distributed-programming-2026/lib/gateway/interceptor"
	"github.com/stretchr/testify/require"
)

func TestSignedContext(t *testing.T) {
	signer, err := NewSigner("")
	require.NoError(t, err)
	another, err := NewSigner("")
	require.NoError(t, err)
	id := New()
	now := time.Now()
	token := signer.Sign(id, now)
	require.Equal(t, id, signer.Verify(token, now))
	require.Empty(t, signer.Verify(token, now.Add(tokenLifetime)))
	require.Empty(t, another.Verify(token, now))
	require.Empty(t, signer.Verify(strings.Replace(token, id, New(), 1), now))
	require.Empty(t, signer.Verify("invalid", now))
	_, err = NewSigner("invalid")
	require.Error(t, err)
}

func TestGatewayInterceptorIgnoresUntrustedIDsAndRestoresSignedContext(t *testing.T) {
	signer, err := NewSigner("")
	require.NoError(t, err)
	handler := NewInterceptor(signer)
	external := New()
	request := func(headers ...*api.Header) *api.InterceptRequest {
		return &api.InterceptRequest{
			Context: &api.ProcessingContext{
				RequestId: "gw-1",
				Request:   &api.HttpRequest{Headers: headers},
			},
			Event: &api.InterceptRequest_RequestHeaders{RequestHeaders: &api.HttpHeaders{}},
		}
	}
	call := func(req *api.InterceptRequest) (string, string) {
		t.Helper()
		response, err := handler.Intercept(t.Context(), req)
		require.NoError(t, err)
		decision := response.GetContinueResponse()
		headers := decision.GetHeaderMutation().GetSet()
		require.Len(t, headers, 2)
		require.Equal(t, Header, headers[0].Key)
		require.Equal(t, InternalHeader, headers[1].Key)
		id, token := headers[0].Values[0], headers[1].Values[0]
		require.True(t, Valid(id))
		require.Equal(t, id, signer.Verify(token, time.Now()))
		require.Equal(t, id, decision.GetResponseHeaderMutation().GetSet()[0].GetValues()[0])
		require.Contains(t, decision.GetResponseHeaderMutation().GetRemove(), InternalHeader)
		return id, token
	}

	id, token := call(
		request(&api.Header{Key: Header, Value: external}, &api.Header{Key: ForwardHeader, Value: external}),
	)
	require.NotEqual(t, external, id)
	other, _ := call(request())
	require.NotEqual(t, id, other) // The Gateway exchange counter can repeat.
	nested, _ := call(request(&api.Header{Key: ForwardHeader, Value: token}))
	require.Equal(t, id, nested)
	duplicated, _ := call(request(&api.Header{Key: ForwardHeader, Value: token},
		&api.Header{Key: strings.ToLower(ForwardHeader), Value: token}))
	require.NotEqual(t, id, duplicated)
}
