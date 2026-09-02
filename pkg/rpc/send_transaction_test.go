package rpc

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/phantasma-io/phantasma-sdk-go/pkg/carbon"
	"github.com/phantasma-io/phantasma-sdk-go/pkg/cryptography"
	"github.com/phantasma-io/phantasma-sdk-go/pkg/jsonrpc"
	resp "github.com/phantasma-io/phantasma-sdk-go/pkg/rpc/response"
	"github.com/stretchr/testify/require"
)

// cannedNode is a JSON-RPC client whose answers are canned: the gas config, the token lookups a
// pre-flight makes, the account queries an infusion read makes, and the broadcast, which records
// what it was given. Results are Go values; the response decoder marshals them to JSON and back the
// way a wire answer would arrive.
type cannedNode struct {
	t       *testing.T
	sent    []string
	tokens  map[string]resp.TokenResult
	lookups int
	// What the node answers for something that is not there; changed to simulate a broken node.
	lookupError string
	// reachable is true when the node answers lookups at all; false simulates one that cannot
	// serve getToken.
	reachable bool
	// sendError, when set, is the node's refusal of the broadcast.
	sendError string
	// Fungible balances per Carbon-hex address; an address the node knows nothing about is empty.
	fungible map[string][]resp.BalanceResult
	// NFT tokens held per Carbon-hex address, with the instance count each.
	ownedNfts map[string][]heldNft
}

type heldNft struct {
	token     resp.TokenResult
	instances string
}

func newCannedNode(t *testing.T) *cannedNode {
	return &cannedNode{
		t:           t,
		tokens:      map[string]resp.TokenResult{},
		lookupError: "Token symbol not found",
		reachable:   true,
		fungible:    map[string][]resp.BalanceResult{},
		ownedNfts:   map[string][]heldNft{},
	}
}

func (n *cannedNode) Call(_ context.Context, method string, params ...interface{}) (*jsonrpc.RPCResponse, error) {
	result, rpcErr := n.answer(method, params)
	if rpcErr != nil {
		return &jsonrpc.RPCResponse{Error: rpcErr}, nil
	}
	encoded, err := json.Marshal(result)
	require.NoError(n.t, err)
	var decoded interface{}
	require.NoError(n.t, json.Unmarshal(encoded, &decoded))
	return &jsonrpc.RPCResponse{Result: decoded}, nil
}

func (n *cannedNode) answer(method string, params []interface{}) (interface{}, *jsonrpc.RPCError) {
	switch method {
	case "getGasConfig":
		return mainnetGasConfigResult(n.t), nil
	case "getToken":
		n.lookups++
		if !n.reachable {
			return nil, &jsonrpc.RPCError{Code: -32603, Message: n.lookupError}
		}
		// A live node resolves by id without looking at the symbol; that path is the pre-flight's
		// control, and it answers for the gas token whatever the caller's symbol turns out to be.
		if len(params) == 3 && params[2] != uint64(0) {
			return resp.TokenResult{Symbol: "KCAL", CarbonID: "1"}, nil
		}
		if token, ok := n.tokens[params[0].(string)]; ok {
			return token, nil
		}
		return nil, &jsonrpc.RPCError{Code: -32603, Message: n.lookupError}
	case "sendCarbonTransaction":
		if n.sendError != "" {
			return nil, &jsonrpc.RPCError{Code: -32603, Message: n.sendError}
		}
		n.sent = append(n.sent, params[0].(string))
		return "HASH", nil
	case "getAccountFungibleTokens":
		return resp.CursorPaginatedResult[[]resp.BalanceResult]{Result: n.fungible[params[0].(string)]}, nil
	case "getAccountOwnedTokens":
		var tokens []resp.TokenResult
		for _, held := range n.ownedNfts[params[0].(string)] {
			tokens = append(tokens, held.token)
		}
		return resp.CursorPaginatedResult[[]resp.TokenResult]{Result: tokens}, nil
	case "getTokenBalance":
		for _, held := range n.ownedNfts[params[0].(string)] {
			if held.token.Symbol == params[1].(string) {
				return resp.BalanceResult{Chain: "main", Symbol: held.token.Symbol, Amount: held.instances}, nil
			}
		}
		return resp.BalanceResult{Chain: "main", Symbol: params[1].(string), Amount: "0"}, nil
	default:
		n.t.Fatalf("unexpected RPC method %s", method)
		return nil, nil
	}
}

func (n *cannedNode) CallRaw(context.Context, *jsonrpc.RPCRequest) (*jsonrpc.RPCResponse, error) {
	panic("unexpected CallRaw")
}
func (n *cannedNode) CallFor(context.Context, interface{}, string, ...interface{}) error {
	panic("unexpected CallFor")
}
func (n *cannedNode) CallBatch(context.Context, jsonrpc.RPCRequests) (jsonrpc.RPCResponses, error) {
	panic("unexpected CallBatch")
}
func (n *cannedNode) CallBatchRaw(context.Context, jsonrpc.RPCRequests) (jsonrpc.RPCResponses, error) {
	panic("unexpected CallBatchRaw")
}

func sendTestKeys(t *testing.T) (owner, payer cryptography.PhantasmaKeys) {
	t.Helper()
	var err error
	owner, err = cryptography.FromWIF("KwPpBSByydVKqStGHAnZzQofCqhDmD2bfRgc9BmZqM3ZmsdWJw4d")
	require.NoError(t, err)
	payer, err = cryptography.FromWIF("KwVG94yjfVg1YKFyRxAGtug93wdRbmLnqqrFV6Yd2CiA9KZDAp4H")
	require.NoError(t, err)
	return owner, payer
}

func transferTx(owner, to, gasPayer carbon.Bytes32, maxGas uint64) carbon.TxMsg {
	return carbon.BuildTransferFungibleTx(carbon.TransferFungibleParams{From: owner, To: to, TokenID: 1, Amount: 5, GasPayer: gasPayer, TxLimits: carbon.TxLimits{MaxGas: maxGas}})
}

func createTokenTx(t *testing.T, owner carbon.Bytes32, symbol string) carbon.TxMsg {
	t.Helper()
	info, err := carbon.BuildTokenInfo(symbol, carbon.IntXFromInt64(0), false, 2, owner, carbon.MustBuildTokenMetadata(map[string]string{
		"name":        "Send probe",
		"icon":        "data:image/png;base64,iVBORw0KGgo=",
		"url":         "https://example.invalid/p",
		"description": "x",
	}), nil)
	require.NoError(t, err)
	return carbon.BuildCreateTokenTx(info, owner, carbon.TxLimits{})
}

func registerNameTx(owner carbon.Bytes32, name string) carbon.TxMsg {
	args := carbon.RegisterNameArgs{Address: owner, Name: carbon.MustSmallString(name)}
	return carbon.TxMsg{
		Type:    carbon.TxTypeCall,
		Expiry:  1_787_000_000_000,
		GasFrom: owner,
		Payload: carbon.MustSmallString(""),
		Msg:     &carbon.TxMsgCall{ModuleID: uint32(carbon.ModuleIDGovernance), MethodID: uint32(carbon.GovernanceMethodRegisterName), Args: carbon.Serialize(&args)},
	}
}

func decodeSent(t *testing.T, node *cannedNode) carbon.SignedTxMsg {
	t.Helper()
	require.NotEmpty(t, node.sent)
	raw, err := hex.DecodeString(node.sent[0])
	require.NoError(t, err)
	var signed carbon.SignedTxMsg
	_, err = carbon.Deserialize(raw, &signed)
	require.NoError(t, err)
	return signed
}

func TestSendTransactionPlansAnUnplannedMessageSignsItAndBroadcastsTheEnvelope(t *testing.T) {
	ownerKeys, payerKeys := sendTestKeys(t)
	owner, payer := carbon.MustBytes32(ownerKeys.PublicKey()), carbon.MustBytes32(payerKeys.PublicKey())
	node := newCannedNode(t)
	api := newPhantasmaRPC(node)
	msg := transferTx(owner, payer, carbon.EmptyBytes32, 0)

	hash, err := api.SendTransaction(context.Background(), msg, carbon.KeyPairSigners(ownerKeys), SendTransactionOptions{})
	require.NoError(t, err)
	require.Equal(t, "HASH", hash)
	sent := decodeSent(t, node)
	require.Equal(t, uint64(42_600_000), sent.Msg.MaxGas)
	require.Len(t, sent.Witnesses, 1)
	require.Equal(t, uint64(0), msg.MaxGas, "the input must be left unplanned")
}

func TestSendTransactionSendsAMessageTheCallerAlreadyPlannedAsItIs(t *testing.T) {
	ownerKeys, payerKeys := sendTestKeys(t)
	owner, payer := carbon.MustBytes32(ownerKeys.PublicKey()), carbon.MustBytes32(payerKeys.PublicKey())
	node := newCannedNode(t)
	api := newPhantasmaRPC(node)

	_, err := api.SendTransaction(context.Background(), transferTx(owner, payer, carbon.EmptyBytes32, 55_000_000), carbon.KeyPairSigners(ownerKeys), SendTransactionOptions{})
	require.NoError(t, err)
	require.Equal(t, uint64(55_000_000), decodeSent(t, node).Msg.MaxGas)
}

func TestSendTransactionCollectsEveryWitnessOfAGasPayerTransfer(t *testing.T) {
	ownerKeys, payerKeys := sendTestKeys(t)
	owner, payer := carbon.MustBytes32(ownerKeys.PublicKey()), carbon.MustBytes32(payerKeys.PublicKey())
	node := newCannedNode(t)
	api := newPhantasmaRPC(node)

	_, err := api.SendTransaction(context.Background(), transferTx(owner, payer, payer, 0), carbon.KeyPairSigners(ownerKeys, payerKeys), SendTransactionOptions{})
	require.NoError(t, err)
	sent := decodeSent(t, node)
	require.Equal(t, []carbon.Bytes32{payer, owner}, []carbon.Bytes32{sent.Witnesses[0].Address, sent.Witnesses[1].Address})
	require.Equal(t, (106+32+128)*2, len(node.sent[0]))
}

// CreateToken consumes its policy fee before checking the symbol, so a taken symbol is refused here,
// before anything is signed or sent.
func TestSendTransactionRefusesToCreateATokenWhoseSymbolIsTaken(t *testing.T) {
	ownerKeys, _ := sendTestKeys(t)
	owner := carbon.MustBytes32(ownerKeys.PublicKey())
	node := newCannedNode(t)
	node.tokens["TAKEN"] = resp.TokenResult{Symbol: "TAKEN", CarbonID: "5"}
	api := newPhantasmaRPC(node)

	_, err := api.SendTransaction(context.Background(), createTokenTx(t, owner, "TAKEN"), carbon.KeyPairSigners(ownerKeys), SendTransactionOptions{})
	var preflightErr *PreflightError
	require.ErrorAs(t, err, &preflightErr)
	require.Empty(t, node.sent)

	_, err = api.SendTransaction(context.Background(), createTokenTx(t, owner, "FRESH"), carbon.KeyPairSigners(ownerKeys), SendTransactionOptions{})
	require.NoError(t, err)
	require.Len(t, node.sent, 1)
}

// The pre-flight covers token creation and nothing else. A name registration is sent without a
// lookup: the node reports a free name as an error and a taken one as an address, so there is no
// answer that means "free" to check against.
func TestSendTransactionSendsANameRegistrationWithoutLookingAnythingUp(t *testing.T) {
	ownerKeys, _ := sendTestKeys(t)
	owner := carbon.MustBytes32(ownerKeys.PublicKey())
	node := newCannedNode(t)
	api := newPhantasmaRPC(node)

	_, err := api.SendTransaction(context.Background(), registerNameTx(owner, "alice"), carbon.KeyPairSigners(ownerKeys), SendTransactionOptions{})
	require.NoError(t, err)
	require.Len(t, node.sent, 1)
	require.Equal(t, 0, node.lookups)
}

// A free symbol is established, not inferred from the error text: the node refuses to answer about
// FRESH, so the check asks it for a token that certainly exists. That answer proves the lookup works
// and is being truthful, which is what makes the refusal about FRESH mean "absent". Whatever the
// error says is irrelevant - including "Method not found", the JSON-RPC name of error -32601, which
// contains the words "not found" and means the question was never asked.
func TestSendTransactionEstablishesAFreeSymbolFromAControlLookupNotFromTheErrorText(t *testing.T) {
	ownerKeys, _ := sendTestKeys(t)
	owner := carbon.MustBytes32(ownerKeys.PublicKey())
	node := newCannedNode(t)
	api := newPhantasmaRPC(node)

	for _, text := range []string{"Method not found", "backend unavailable", "Token symbol not found"} {
		node.lookupError = text
		_, err := api.SendTransaction(context.Background(), createTokenTx(t, owner, "FRESH"), carbon.KeyPairSigners(ownerKeys), SendTransactionOptions{})
		require.NoError(t, err, text)
	}
	require.Len(t, node.sent, 3)
}

// And the case the whole check exists for: a node that cannot answer at all. Nothing is established,
// so nothing is signed - the policy fee is not spent on a guess.
func TestSendTransactionRefusesWhenTheLookupCannotAnswerEvenAboutATokenThatExists(t *testing.T) {
	ownerKeys, _ := sendTestKeys(t)
	owner := carbon.MustBytes32(ownerKeys.PublicKey())
	node := newCannedNode(t)
	node.reachable = false
	api := newPhantasmaRPC(node)

	for _, text := range []string{"Method not found", "backend unavailable", "Token symbol not found"} {
		node.lookupError = text
		_, err := api.SendTransaction(context.Background(), createTokenTx(t, owner, "FRESH"), carbon.KeyPairSigners(ownerKeys), SendTransactionOptions{})
		var preflightErr *PreflightError
		require.ErrorAs(t, err, &preflightErr)
		require.Contains(t, err.Error(), "could not establish whether token symbol FRESH is taken")
		require.Contains(t, err.Error(), text)
	}
	require.Empty(t, node.sent)
}

// noControlSource is a pre-flight source that cannot offer a control token.
type noControlSource struct{ node PhantasmaRPC }

func (s noControlSource) GetTokenWithID(ctx context.Context, symbol string, extended bool, carbonTokenID uint64) (resp.TokenResult, error) {
	return s.node.GetTokenWithID(ctx, symbol, extended, carbonTokenID)
}

func (s noControlSource) ControlTokenID(context.Context) (uint64, error) { return 0, nil }

// SendTransaction acts on one verdict only. A caller who wants to stop on the others reads the
// verdict itself and sends separately - which is the whole reason the check reports one instead of
// deciding. This is that path, and it is the one a wallet uses to warn before spending the fee.
func TestPreflightTransactionHandsTheVerdictToACallerWhoWantsToDecideForItself(t *testing.T) {
	ownerKeys, _ := sendTestKeys(t)
	owner := carbon.MustBytes32(ownerKeys.PublicKey())
	node := newCannedNode(t)
	node.lookupError = "Method not found"
	api := newPhantasmaRPC(node)

	check, err := PreflightTransaction(context.Background(), api, createTokenTx(t, owner, "FRESH"))
	require.NoError(t, err)
	require.Equal(t, PreflightResult{Verdict: PreflightFree, Subject: "token symbol FRESH"}, check)

	// A source that cannot offer a control token has nothing to check the refusal against, so it
	// says so rather than picking a side.
	check, err = PreflightTransaction(context.Background(), noControlSource{node: api}, createTokenTx(t, owner, "FRESH"))
	require.NoError(t, err)
	require.Equal(t, PreflightResult{Verdict: PreflightUnknown, Subject: "token symbol FRESH", Reason: "Method not found"}, check)

	check, err = PreflightTransaction(context.Background(), api, registerNameTx(owner, "alice"))
	require.NoError(t, err)
	require.Equal(t, PreflightNotApplicable, check.Verdict)

	_, err = api.SendTransaction(context.Background(), createTokenTx(t, owner, "FRESH"), carbon.KeyPairSigners(ownerKeys), SendTransactionOptions{SkipPreflight: true})
	require.NoError(t, err)
	require.Len(t, node.sent, 1)
}

// A gas-payer envelope always carries two signatures, even when one account pays for its own
// transfer: the number of witness slots comes from the message, never from the signer list.
func TestSendTransactionSendsAGasPayerTransferWhosePayerAndOwnerAreTheSameAccount(t *testing.T) {
	ownerKeys, payerKeys := sendTestKeys(t)
	owner, payer := carbon.MustBytes32(ownerKeys.PublicKey()), carbon.MustBytes32(payerKeys.PublicKey())
	node := newCannedNode(t)
	api := newPhantasmaRPC(node)

	_, err := api.SendTransaction(context.Background(), transferTx(owner, payer, owner, 0), carbon.KeyPairSigners(ownerKeys), SendTransactionOptions{})
	require.NoError(t, err)
	sent := decodeSent(t, node)
	require.Len(t, sent.Witnesses, 2)
	require.Equal(t, sent.Witnesses[0].Signature, sent.Witnesses[1].Signature)
	require.Equal(t, (106+32+128)*2, len(node.sent[0]))
	require.Equal(t, uint64(66_600_000), sent.Msg.MaxGas)
}

// A burn is sent for what the NFT holds: the one-step path reads the NFT address through the account
// queries and prices every returned asset, so the burn is not short by them.
func TestSendTransactionReadsWhatABurnedNftHoldsAndPricesItsReturn(t *testing.T) {
	ownerKeys, _ := sendTestKeys(t)
	owner := carbon.MustBytes32(ownerKeys.PublicKey())
	node := newCannedNode(t)
	kcal := resp.TokenResult{Symbol: "KCAL", CarbonID: "1"}
	gpx := resp.TokenResult{Symbol: "GPX", CarbonID: "97"}
	art := resp.TokenResult{Symbol: "ART", CarbonID: "9"}
	for _, token := range []resp.TokenResult{kcal, gpx, art} {
		node.tokens[token.Symbol] = token
	}
	nftAddress := carbon.GetNFTAddress(9, 5).String()
	node.fungible[nftAddress] = []resp.BalanceResult{
		{Chain: "main", Symbol: "KCAL", Amount: "1", Decimals: 10},
		{Chain: "main", Symbol: "GPX", Amount: "5", Decimals: 8},
	}
	node.ownedNfts[nftAddress] = []heldNft{{token: art, instances: "2"}}
	api := newPhantasmaRPC(node)

	burn := carbon.BuildBurnNonFungibleTx(carbon.BurnNonFungibleParams{From: owner, TokenID: 9, InstanceID: 5})
	_, err := api.SendTransaction(context.Background(), burn, carbon.KeyPairSigners(ownerKeys), SendTransactionOptions{})
	require.NoError(t, err)
	sent := decodeSent(t, node)

	config, err := api.Fees().Config(context.Background(), false)
	require.NoError(t, err)
	expected, err := carbon.PlanFees(burn, &config, carbon.FeePlanOptions{Infusions: []carbon.InfusedAsset{
		{TokenID: 1}, {TokenID: 97}, {TokenID: 9, NonFungible: true, InstanceCount: 2},
	}})
	require.NoError(t, err)
	require.Equal(t, expected.MaxGas, sent.Msg.MaxGas)
	require.Equal(t, expected.MaxData, sent.Msg.MaxData)
	// KCAL and GPX: a transfer and a query each; ART: a query, two transfers, a query - 80 units.
	empty, err := carbon.PlanFees(burn, &config, carbon.FeePlanOptions{Infusions: []carbon.InfusedAsset{}})
	require.NoError(t, err)
	require.Equal(t, uint64(800_000), sent.Msg.MaxGas-empty.MaxGas)

	// The reader itself, as a caller of the planner would use it.
	assets, err := api.InfusedAssets(context.Background(), 9, 5)
	require.NoError(t, err)
	require.Equal(t, []carbon.InfusedAsset{{TokenID: 1}, {TokenID: 97}, {TokenID: 9, NonFungible: true, InstanceCount: 2}}, assets)

	// An NFT the node knows nothing about holds nothing: the plan is the plain burn.
	node.sent = nil
	_, err = api.SendTransaction(context.Background(), carbon.BuildBurnNonFungibleTx(carbon.BurnNonFungibleParams{From: owner, TokenID: 9, InstanceID: 6}), carbon.KeyPairSigners(ownerKeys), SendTransactionOptions{})
	require.NoError(t, err)
	require.Equal(t, empty.MaxGas, decodeSent(t, node).Msg.MaxGas)
}

func TestSendTransactionSurfacesABroadcastRejectionAsAnError(t *testing.T) {
	ownerKeys, payerKeys := sendTestKeys(t)
	owner, payer := carbon.MustBytes32(ownerKeys.PublicKey()), carbon.MustBytes32(payerKeys.PublicKey())
	node := newCannedNode(t)
	node.sendError = "mempool full"
	api := newPhantasmaRPC(node)

	_, err := api.SendTransaction(context.Background(), transferTx(owner, payer, carbon.EmptyBytes32, 0), carbon.KeyPairSigners(ownerKeys), SendTransactionOptions{})
	var rpcErr *jsonrpc.RPCError
	require.True(t, errors.As(err, &rpcErr))
	require.True(t, strings.Contains(err.Error(), "mempool full"))
}
