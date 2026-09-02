package rpc

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/phantasma-io/phantasma-sdk-go/pkg/jsonrpc"
	"github.com/stretchr/testify/require"
)

// The node answers a lookup it cannot satisfy with an HTTP error status AND a JSON-RPC error body.
// The body is the answer, and it reaches the caller as the typed JSON-RPC error - not as a transport
// error with the reason buried in its text.
func TestRPCErrorInsideAnHTTPErrorResponseIsSurfacedAsTheJSONRPCError(t *testing.T) {
	for _, status := range []int{http.StatusBadRequest, http.StatusInternalServerError, http.StatusOK} {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("content-type", "application/json")
			w.WriteHeader(status)
			_, _ = w.Write([]byte(`{"jsonrpc":"2.0","id":0,"error":{"code":-32603,"message":"Token symbol not found"}}`))
		}))
		defer server.Close()

		_, err := NewRPC(server.URL).GetTokenWithID(context.Background(), "NOPE", false, 0)

		var rpcErr *jsonrpc.RPCError
		require.ErrorAs(t, err, &rpcErr, "status %d", status)
		require.Equal(t, -32603, rpcErr.Code)
		require.Equal(t, "Token symbol not found", rpcErr.Message)
	}
}

// Without a JSON-RPC body there is nothing to surface: an HTTP error stays a transport error.
func TestHTTPErrorWithoutAJSONRPCBodyStaysATransportError(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadGateway)
		_, _ = w.Write([]byte("upstream down"))
	}))
	defer server.Close()

	_, err := NewRPC(server.URL).GetTokenWithID(context.Background(), "NOPE", false, 0)

	var rpcErr *jsonrpc.RPCError
	require.False(t, errors.As(err, &rpcErr))
	var httpErr *jsonrpc.HTTPError
	require.ErrorAs(t, err, &httpErr)
	require.Equal(t, http.StatusBadGateway, httpErr.Code)
}
