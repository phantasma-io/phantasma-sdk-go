package rpc

import (
	"context"
	"errors"
	"fmt"

	"github.com/phantasma-io/phantasma-sdk-go/pkg/carbon"
	"github.com/phantasma-io/phantasma-sdk-go/pkg/jsonrpc"
	resp "github.com/phantasma-io/phantasma-sdk-go/pkg/rpc/response"
)

// PreflightError is a transaction the chain would reject after charging for it, caught before signing.
type PreflightError struct {
	Message string
}

func (e *PreflightError) Error() string { return e.Message }

// PreflightSource is the lookups a pre-flight needs - a PhantasmaRPC, or anything shaped like one.
type PreflightSource interface {
	GetTokenWithID(ctx context.Context, symbol string, extended bool, carbonTokenID uint64) (resp.TokenResult, error)
	// ControlTokenID is the id of a token that certainly exists on this chain - the gas token. The
	// symbol lookup needs it as a CONTROL (see PreflightTransaction); a source that cannot supply
	// one returns 0 or an error and still works, but then a free symbol can only be reported
	// PreflightUnknown.
	ControlTokenID(ctx context.Context) (uint64, error)
}

// PreflightVerdict is what a pre-flight established.
type PreflightVerdict int

const (
	// PreflightNotApplicable: the message is not a token creation, so there is nothing to check.
	PreflightNotApplicable PreflightVerdict = iota
	// PreflightTaken: the chain answered that the symbol is in use.
	PreflightTaken
	// PreflightFree: the chain answered, through the control, that it is not.
	PreflightFree
	// PreflightUnknown: the lookup did not answer. Nothing follows from it; in particular it is not free.
	PreflightUnknown
)

func (v PreflightVerdict) String() string {
	switch v {
	case PreflightNotApplicable:
		return "not-applicable"
	case PreflightTaken:
		return "taken"
	case PreflightFree:
		return "free"
	case PreflightUnknown:
		return "unknown"
	default:
		return fmt.Sprintf("PreflightVerdict(%d)", int(v))
	}
}

// PreflightResult is the outcome of PreflightTransaction.
type PreflightResult struct {
	Verdict PreflightVerdict
	// Subject is what was being checked, e.g. "token symbol GPX". Empty when nothing was.
	Subject string
	// Reason is why the lookup established nothing, in the node's own words. Only on PreflightUnknown.
	Reason string
}

// PreflightTransaction asks the chain whether the symbol a CreateToken claims is already in use. The
// call consumes its policy fee - the largest single price in the protocol, set by governance and
// readable from getGasConfig - before the contract looks at the symbol, so sending one that is taken
// pays that fee for nothing. One lookup answers it.
//
// A symbol that resolves to a token is PreflightTaken. A symbol that does not is reported by the node
// as an ordinary RPC error, the same way it reports a missing method or a failed backend, and nothing
// in the answer separates those: every one of them arrives as the same internal error code with
// prose for a message. So an error alone is never read as absence. Instead the check asks a second
// question it already knows the answer to - fetch the CONTROL token by its id, which the node
// resolves without touching the symbol at all. A node that answers that is a node that is answering,
// so its refusal about the caller's symbol is a real absence and the verdict is PreflightFree; a node
// that does not answer it has established nothing and the verdict is PreflightUnknown. Without a
// control every absent symbol is unknown.
//
// The control proves the node is serving token lookups. It does not exercise symbol resolution
// itself, so a node whose token rows read while its symbol index does not would still be believed.
// That is the residual, and it is a far narrower one than trusting an error message.
//
// The verdict is reported rather than acted on; PhantasmaRPC.SendTransaction refuses on taken and on
// unknown. The message's own validity - flags, metadata, schemas - is enforced by the builders; this
// is the part only the chain can answer.
func PreflightTransaction(ctx context.Context, source PreflightSource, msg carbon.TxMsg) (PreflightResult, error) {
	call, ok := msg.Msg.(*carbon.TxMsgCall)
	if !ok || msg.Type != carbon.TxTypeCall || call.ModuleID != uint32(carbon.ModuleIDToken) || carbon.TokenContractMethod(call.MethodID) != carbon.TokenMethodCreateToken {
		return PreflightResult{Verdict: PreflightNotApplicable}, nil
	}
	var info carbon.TokenInfo
	if _, err := carbon.Deserialize(call.Args, &info); err != nil {
		return PreflightResult{}, fmt.Errorf("preflight: CreateToken arguments: %w", err)
	}
	symbol := info.Symbol.String()
	if symbol == "" {
		return PreflightResult{Verdict: PreflightNotApplicable}, nil
	}
	subject := "token symbol " + symbol

	// A token came back, so the symbol resolves to one. Nothing else is read from it: the question
	// was only whether it exists.
	if _, err := source.GetTokenWithID(ctx, symbol, false, 0); err == nil {
		return PreflightResult{Verdict: PreflightTaken, Subject: subject}, nil
	} else if control, controlErr := source.ControlTokenID(ctx); controlErr != nil || control == 0 {
		return PreflightResult{Verdict: PreflightUnknown, Subject: subject, Reason: lookupReason(err)}, nil
	} else if _, probeErr := source.GetTokenWithID(ctx, "", false, control); probeErr != nil {
		return PreflightResult{Verdict: PreflightUnknown, Subject: subject, Reason: lookupReason(probeErr)}, nil
	}
	return PreflightResult{Verdict: PreflightFree, Subject: subject}, nil
}

// lookupReason is the node's own words when it answered with a JSON-RPC error, or the transport
// failure otherwise. Neither is inspected further: nothing in either distinguishes "there is no such
// symbol" from "this node could not tell you".
func lookupReason(err error) string {
	var rpcErr *jsonrpc.RPCError
	if errors.As(err, &rpcErr) && rpcErr.Message != "" {
		return rpcErr.Message
	}
	if err == nil || err.Error() == "" {
		return "the lookup failed"
	}
	return err.Error()
}
