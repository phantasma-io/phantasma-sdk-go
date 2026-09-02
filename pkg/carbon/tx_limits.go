package carbon

import (
	"fmt"
	"time"
)

// TxLimits are the explicit transaction limits a builder writes into the message. Builders carry no
// prices: a message built without MaxGas has a zero gas offer, which marks it as not yet planned -
// plan it with PhantasmaRPC.Fees().Plan / PlanFees before signing, or pass the offer here.
type TxLimits struct {
	// MaxGas is the gas offer in kcal-base (TxMsg.MaxGas). 0 = unplanned.
	MaxGas uint64
	// MaxData is the storage-escrow ceiling in data-token atoms (TxMsg.MaxData).
	MaxData uint64
	// Expiry is the expiry as a millisecond timestamp (TxMsg.Expiry). 0 = DefaultTxExpiry from now.
	// A flow with a person in it should
	// set this from the chain's own window instead; see ExpiryWithin.
	Expiry int64
}

// DefaultTxExpiry is the default lifetime of a message a builder stamps.
//
// The chain reads Expiry in milliseconds and refuses anything at or beyond now + expiryWindow,
// where expiryWindow is a chain setting whose node default is 60,000 ms. A default has to hold on
// the shortest window a chain may run, and it is compared against the NODE's clock, so it also has
// to survive the two clocks disagreeing, so it keeps a quarter of a minute of headroom and not the
// whole minute. Chains that allow longer report it as expiryWindow in getGasConfig, reachable as
// PhantasmaRPC.Fees().ChainParams().
const DefaultTxExpiry = 45 * time.Second

// DefaultExpiry is the expiry for a message built to be signed and sent now.
func DefaultExpiry() int64 {
	return time.Now().UnixMilli() + DefaultTxExpiry.Milliseconds()
}

// ExpiryWithin is the latest expiry a chain with this window will still admit, less a margin for
// the clock the node compares it against. Use it when a person sits between building a transaction
// and signing it: the chain's window is usually far longer than DefaultTxExpiry, and the whole of
// it is available.
//
// expiryWindow is the chain's window, from PhantasmaRPC.Fees().ChainParams(). margin is the
// headroom for clock skew and the trip to the node; 0 means 5 seconds.
func ExpiryWithin(expiryWindow, margin time.Duration) (int64, error) {
	if expiryWindow <= 0 {
		return 0, fmt.Errorf("ExpiryWithin: expiryWindow must be positive")
	}
	if margin < 0 {
		return 0, fmt.Errorf("ExpiryWithin: margin must not be negative")
	}
	if margin == 0 {
		margin = 5 * time.Second
	}
	lifetime := expiryWindow - margin
	if lifetime <= 0 {
		return 0, fmt.Errorf("ExpiryWithin: a margin of %v leaves nothing of a %v window", margin, expiryWindow)
	}
	return time.Now().UnixMilli() + lifetime.Milliseconds(), nil
}

// applyTxLimits writes the limits into a message the builders assemble.
func applyTxLimits(msg TxMsg, limits TxLimits) TxMsg {
	msg.MaxGas = limits.MaxGas
	msg.MaxData = limits.MaxData
	msg.Expiry = limits.Expiry
	if msg.Expiry == 0 {
		msg.Expiry = DefaultExpiry()
	}
	return msg
}
