package rpc

import (
	"context"
	"encoding/hex"
	"testing"
	"time"

	chain "github.com/phantasma-io/phantasma-sdk-go/pkg/blockchain"
	"github.com/phantasma-io/phantasma-sdk-go/pkg/carbon"
	"github.com/phantasma-io/phantasma-sdk-go/pkg/cryptography"
	"github.com/phantasma-io/phantasma-sdk-go/pkg/io"
	"github.com/phantasma-io/phantasma-sdk-go/pkg/jsonrpc"
	"github.com/stretchr/testify/require"
)

// The script path builds, signs and broadcasts inside one call, so what it stamped is read back
// from the transaction the node was given.
func broadcastScriptTransaction(t *testing.T, recorder *recordingRPCClient) chain.Transaction {
	t.Helper()

	require.Equal(t, "sendRawTransaction", recorder.method)
	require.Len(t, recorder.params, 1)
	raw, err := hex.DecodeString(recorder.params[0].(string))
	require.NoError(t, err)

	reader := io.NewBinReaderFromBuf(raw)
	tx := chain.Transaction{}
	tx.Deserialize(reader)
	require.NoError(t, reader.Err)
	return tx
}

func scriptSender(t *testing.T) (PhantasmaRPC, *recordingRPCClient, cryptography.KeyPair) {
	t.Helper()

	recorder := &recordingRPCClient{response: &jsonrpc.RPCResponse{Result: "HASH"}}
	keys, err := cryptography.FromWIF("KwPpBSByydVKqStGHAnZzQofCqhDmD2bfRgc9BmZqM3ZmsdWJw4d")
	require.NoError(t, err)
	return PhantasmaRPC{client: recorder}, recorder, keys
}

// A chain refuses an expiry at or beyond its own window, and that window can be as short as the
// node default. Both transaction paths are admitted by that same check, so they stamp the same
// lifetime. This one counts in seconds while carbon counts in milliseconds.
func TestSignAndSendTransactionStampsTheCarbonDefaultLifetime(t *testing.T) {
	client, recorder, keys := scriptSender(t)

	before := time.Now().UTC().Unix()
	_, err := client.SignAndSendTransaction(context.Background(), keys, "simnet", []byte{0x0d, 0x00, 0x0b}, "main", nil)
	require.NoError(t, err)
	after := time.Now().UTC().Unix()

	lifetime := int64(carbon.DefaultTxExpiry.Seconds())
	expiration := int64(broadcastScriptTransaction(t, recorder).Expiration)
	require.GreaterOrEqual(t, expiration, before+lifetime)
	require.LessOrEqual(t, expiration, after+lifetime)
}

func TestSignAndSendTransactionKeepsTheExpirationTheCallerPasses(t *testing.T) {
	client, recorder, keys := scriptSender(t)

	_, err := client.SignAndSendTransactionWithExpiration(context.Background(), keys, "simnet", []byte{0x0d, 0x00, 0x0b}, "main", nil, 1_900_000_000)
	require.NoError(t, err)

	require.Equal(t, uint32(1_900_000_000), broadcastScriptTransaction(t, recorder).Expiration)
}
