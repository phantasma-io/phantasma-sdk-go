package rpc

import (
	"bytes"
	"context"
	"errors"
	"io"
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

// The node answers a request without a params field with HTTP 400 "Parse error", so every
// parameterless wrapper must put an empty list on the wire. getGasConfig used to omit it.
func TestGetGasConfigSendsAnEmptyParameterList(t *testing.T) {
	var body []byte
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ = io.ReadAll(r.Body)
		if !bytes.Contains(body, []byte(`"params":[]`)) {
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(`{"jsonrpc":"2.0","id":null,"error":{"code":-32700,"message":"Parse error"}}`))
			return
		}
		w.Header().Set("content-type", "application/json")
		_, _ = w.Write([]byte(`{"jsonrpc":"2.0","id":0,"result":{"gasModelVersion":2,"blockRateTarget":1000,"expiryWindow":60000}}`))
	}))
	defer server.Close()

	result, err := NewRPC(server.URL).GetGasConfig(context.Background())
	require.NoError(t, err, "request body: %s", body)
	require.Equal(t, uint32(2), result.GasModelVersion)
}
