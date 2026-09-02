package rpc

import (
	"context"
	"encoding/hex"
	"fmt"
	"strconv"

	"github.com/phantasma-io/phantasma-sdk-go/pkg/carbon"
	resp "github.com/phantasma-io/phantasma-sdk-go/pkg/rpc/response"
)

// SendTransactionOptions are the options of PhantasmaRPC.SendTransaction.
type SendTransactionOptions struct {
	PlanRequestOptions
	// SkipPreflight sends a token creation without asking the chain whether its symbol is taken.
	// By default the creation is refused unless the chain answered that the symbol is free (see
	// PreflightTransaction); every other message is unaffected either way.
	//
	// The pre-flight refuses a lookup that did not answer, not only one that answered "taken": the
	// policy fee is spent before the contract looks at the symbol, so sending on an unestablished
	// state is exactly the outcome worth paying a round trip to avoid.
	SkipPreflight bool
}

// Fees is the fee planner of the chain this client talks to: it reads the chain's gas config through
// this client, caches it briefly, and prices messages with it (client.Fees().Plan(ctx, msg, ...)).
// Every client made by NewRPC or NewRPCWithApiKey owns one.
func (rpc PhantasmaRPC) Fees() *FeePlanner {
	return rpc.fees
}

// ControlTokenID is the gas token's id, which the pre-flight uses as its control lookup: it
// certainly exists on any live chain. It comes from the same cached gas config the planner reads,
// so asking costs a round trip only once a minute. An error means this client cannot read that
// config; the pre-flight then reports unknown rather than guessing.
func (rpc PhantasmaRPC) ControlTokenID(ctx context.Context) (uint64, error) {
	config, err := rpc.Fees().Config(ctx, false)
	if err != nil {
		return 0, err
	}
	return config.GasTokenID, nil
}

// InfusedAssets is what NFT instanceID of token tokenID holds at its own address, in the form the fee
// planner prices: a burn of that NFT returns every one of these to the burner and pays for each. Read
// through the account queries with the address in its Carbon form; fungible balances are resolved to
// token ids so the free rows of the gas and data tokens are recognised. Whether the burner already
// holds a returned token is left at the costlier reading, which moves only the escrow ceiling.
func (rpc PhantasmaRPC) InfusedAssets(ctx context.Context, tokenID, instanceID uint64) ([]carbon.InfusedAsset, error) {
	address := carbon.GetNFTAddress(tokenID, instanceID).String()
	assets := []carbon.InfusedAsset{}
	balances, err := readAllPages(func(cursor string) (resp.CursorPaginatedResult[[]resp.BalanceResult], error) {
		return rpc.GetAccountFungibleTokensWithAddressType(ctx, address, "", 0, 100, cursor, false, AddressTypeCarbon)
	})
	if err != nil {
		return nil, err
	}
	for _, balance := range balances {
		token, err := rpc.GetToken(ctx, balance.Symbol, false)
		if err != nil {
			return nil, fmt.Errorf("resolving infused token %s: %w", balance.Symbol, err)
		}
		id, err := parseCarbonID(token.CarbonID, balance.Symbol)
		if err != nil {
			return nil, err
		}
		assets = append(assets, carbon.InfusedAsset{TokenID: id})
	}
	owned, err := readAllPages(func(cursor string) (resp.CursorPaginatedResult[[]resp.TokenResult], error) {
		return rpc.GetAccountOwnedTokensWithAddressType(ctx, address, "", 0, 100, cursor, false, AddressTypeCarbon)
	})
	if err != nil {
		return nil, err
	}
	for _, token := range owned {
		balance, err := rpc.GetTokenBalanceWithAddressType(ctx, address, token.Symbol, "main", false, AddressTypeCarbon)
		if err != nil {
			return nil, fmt.Errorf("reading infused %s instances: %w", token.Symbol, err)
		}
		id, err := parseCarbonID(token.CarbonID, token.Symbol)
		if err != nil {
			return nil, err
		}
		instances, err := strconv.Atoi(balance.Amount)
		if err != nil {
			return nil, fmt.Errorf("infused %s instance count %q: %w", token.Symbol, balance.Amount, err)
		}
		assets = append(assets, carbon.InfusedAsset{TokenID: id, NonFungible: true, InstanceCount: instances})
	}
	return assets, nil
}

func parseCarbonID(value, symbol string) (uint64, error) {
	id, err := strconv.ParseUint(value, 10, 64)
	if err != nil {
		return 0, fmt.Errorf("token %s has no Carbon id: %q", symbol, value)
	}
	return id, nil
}

// readAllPages walks a cursor-paginated query to the end. The loop is driven by the cursor the node
// returns, never by an item count, and stops on a cursor it has already seen or past a page cap so a
// misbehaving node cannot keep it going forever.
func readAllPages[T any](page func(cursor string) (resp.CursorPaginatedResult[[]T], error)) ([]T, error) {
	const maxPages = 1000
	var items []T
	seen := make(map[string]struct{})
	cursor := ""
	for i := 0; i < maxPages; i++ {
		result, err := page(cursor)
		if err != nil {
			return nil, err
		}
		items = append(items, result.Result...)
		if result.Cursor == nil || *result.Cursor == "" {
			return items, nil
		}
		if _, repeated := seen[*result.Cursor]; repeated {
			return items, nil
		}
		seen[*result.Cursor] = struct{}{}
		cursor = *result.Cursor
	}
	return nil, fmt.Errorf("the node kept returning pages past %d", maxPages)
}

// SendTransaction sends a message in one step. The steps are pre-flight, fee plan, signatures and
// broadcast. It returns the transaction hash.
//
// A message whose MaxGas is still zero is planned against this chain's prices with Fees(). A message
// the caller already planned is sent as it is. Every witness signs through its carbon.TxSigner,
// which can hold keys (carbon.KeyPairSigners), drive hardware or call a remote service.
//
// The pre-flight refuses a token creation whose symbol the chain says is taken. It also refuses one
// it could establish nothing about. See SendTransactionOptions.SkipPreflight.
func (rpc PhantasmaRPC) SendTransaction(ctx context.Context, msg carbon.TxMsg, signers []carbon.TxSigner, options SendTransactionOptions) (string, error) {
	if !options.SkipPreflight {
		check, err := PreflightTransaction(ctx, rpc, msg)
		if err != nil {
			return "", err
		}
		switch check.Verdict {
		case PreflightTaken:
			return "", &PreflightError{Message: check.Subject + " is already taken"}
		case PreflightUnknown:
			return "", &PreflightError{Message: fmt.Sprintf("could not establish whether %s is taken: %s", check.Subject, check.Reason)}
		}
	}
	if msg.MaxGas == 0 {
		// Only the witness-array types take their witness count from the caller; for every other
		// type the message itself fixes the slots, and one signer may legitimately fill two of them.
		planOptions := options.PlanRequestOptions
		if _, fixed := carbon.RequiredWitnesses(msg); !fixed && planOptions.WitnessCount == 0 {
			planOptions.WitnessCount = len(signers)
		}
		plan, err := rpc.Fees().Plan(ctx, msg, planOptions)
		if err != nil {
			return "", err
		}
		msg = plan.Apply(msg)
	}
	envelope, err := carbon.SignAndSerializeTxMsgWith(ctx, msg, signers...)
	if err != nil {
		return "", err
	}
	return rpc.SendCarbonTransaction(ctx, hex.EncodeToString(envelope))
}
