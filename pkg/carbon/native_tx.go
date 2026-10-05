package carbon

import "fmt"

// The native transaction types come in pairs: the plain form, where the account moving the tokens
// also pays the gas and signs alone, and the gas-payer form, where a second account pays the gas
// and both sign. Naming a GasPayer in the parameters selects the second form. The builders assemble
// the message only: fees are planned afterwards from the message itself (PhantasmaRPC.Fees().Plan,
// PlanFees) and the witnesses sign with SignTxMsg / SignTxMsgWith. Unless a MaxGas is passed the
// message carries a zero offer and cannot be signed until it is planned.

// TransferFungibleParams describe a fungible transfer.
type TransferFungibleParams struct {
	TxLimits
	// From is the account whose tokens move; always a witness.
	From Bytes32
	// GasPayer is a different account that pays the gas and becomes the first witness. Zero = the
	// sender pays.
	GasPayer Bytes32
	To       Bytes32
	TokenID  uint64
	// Amount in the token's atoms. A big-fungible token moves this way too. The chain reads the amount
	// as a signed 64-bit value, so it refuses zero and anything above the int64 maximum. A larger
	// amount needs a Token.TransferFungible module call or a script transfer, whose amounts are big
	// integers.
	Amount uint64
}

// TransferNonFungibleParams describe an NFT transfer.
type TransferNonFungibleParams struct {
	TxLimits
	From     Bytes32
	GasPayer Bytes32
	To       Bytes32
	TokenID  uint64
	// InstanceIDs: one instance uses the single-instance type, several the multi-instance type.
	InstanceIDs []uint64
}

// MintFungibleParams describe a fungible mint.
type MintFungibleParams struct {
	TxLimits
	// Owner is the token owner: pays the gas and signs.
	Owner   Bytes32
	To      Bytes32
	TokenID uint64
	// Amount in the token's atoms. Mint and burn carry an IntX because they also serve
	// big-fungible tokens, whose balances do not fit a u64; IntXFromInt64 wraps an ordinary amount.
	Amount IntX
}

// BurnFungibleParams describe a fungible burn.
type BurnFungibleParams struct {
	TxLimits
	From     Bytes32
	GasPayer Bytes32
	TokenID  uint64
	// Amount in the token's atoms, as an IntX for the same reason as a mint.
	Amount IntX
}

// BurnNonFungibleParams describe an NFT burn.
type BurnNonFungibleParams struct {
	TxLimits
	From       Bytes32
	GasPayer   Bytes32
	TokenID    uint64
	InstanceID uint64
}

// BuildTransferFungibleTx builds a fungible transfer: the plain type, or the gas-payer type when
// GasPayer is set.
func BuildTransferFungibleTx(p TransferFungibleParams) TxMsg {
	if p.GasPayer != EmptyBytes32 {
		return nativeTx(TxTypeTransferFungibleGasPayer, p.GasPayer, p.TxLimits,
			&TxMsgTransferFungibleGasPayer{To: p.To, From: p.From, TokenID: p.TokenID, Amount: p.Amount})
	}
	return nativeTx(TxTypeTransferFungible, p.From, p.TxLimits,
		&TxMsgTransferFungible{To: p.To, TokenID: p.TokenID, Amount: p.Amount})
}

// BuildTransferNonFungibleTx builds an NFT transfer: the single- or multi-instance type by the
// instance count, in the plain or the gas-payer form.
func BuildTransferNonFungibleTx(p TransferNonFungibleParams) (TxMsg, error) {
	if len(p.InstanceIDs) == 0 {
		return TxMsg{}, fmt.Errorf("InstanceIDs must not be empty")
	}
	ids := append([]uint64(nil), p.InstanceIDs...)
	single := len(ids) == 1
	if p.GasPayer != EmptyBytes32 {
		if single {
			return nativeTx(TxTypeTransferNonFungibleSingleGasPayer, p.GasPayer, p.TxLimits,
				&TxMsgTransferNonFungibleSingleGasPayer{To: p.To, From: p.From, TokenID: p.TokenID, InstanceID: ids[0]}), nil
		}
		return nativeTx(TxTypeTransferNonFungibleMultiGasPayer, p.GasPayer, p.TxLimits,
			&TxMsgTransferNonFungibleMultiGasPayer{To: p.To, From: p.From, TokenID: p.TokenID, InstanceIDs: ids}), nil
	}
	if single {
		return nativeTx(TxTypeTransferNonFungibleSingle, p.From, p.TxLimits,
			&TxMsgTransferNonFungibleSingle{To: p.To, TokenID: p.TokenID, InstanceID: ids[0]}), nil
	}
	return nativeTx(TxTypeTransferNonFungibleMulti, p.From, p.TxLimits,
		&TxMsgTransferNonFungibleMulti{To: p.To, TokenID: p.TokenID, InstanceIDs: ids}), nil
}

// BuildMintFungibleTx builds a fungible mint, paid and signed by the token owner.
func BuildMintFungibleTx(p MintFungibleParams) TxMsg {
	return nativeTx(TxTypeMintFungible, p.Owner, p.TxLimits,
		&TxMsgMintFungible{TokenID: p.TokenID, To: p.To, Amount: p.Amount})
}

// BuildBurnFungibleTx builds a fungible burn in the plain or the gas-payer form.
func BuildBurnFungibleTx(p BurnFungibleParams) TxMsg {
	if p.GasPayer != EmptyBytes32 {
		return nativeTx(TxTypeBurnFungibleGasPayer, p.GasPayer, p.TxLimits,
			&TxMsgBurnFungibleGasPayer{TokenID: p.TokenID, From: p.From, Amount: p.Amount})
	}
	return nativeTx(TxTypeBurnFungible, p.From, p.TxLimits,
		&TxMsgBurnFungible{TokenID: p.TokenID, Amount: p.Amount})
}

// BuildBurnNonFungibleTx builds an NFT burn in the plain or the gas-payer form.
func BuildBurnNonFungibleTx(p BurnNonFungibleParams) TxMsg {
	if p.GasPayer != EmptyBytes32 {
		return nativeTx(TxTypeBurnNonFungibleGasPayer, p.GasPayer, p.TxLimits,
			&TxMsgBurnNonFungibleGasPayer{TokenID: p.TokenID, From: p.From, InstanceID: p.InstanceID})
	}
	return nativeTx(TxTypeBurnNonFungible, p.From, p.TxLimits,
		&TxMsgBurnNonFungible{TokenID: p.TokenID, InstanceID: p.InstanceID})
}

func nativeTx(txType TxType, gasFrom Bytes32, limits TxLimits, payload TxPayload) TxMsg {
	return applyTxLimits(TxMsg{Type: txType, GasFrom: gasFrom, Payload: MustSmallString(""), Msg: payload}, limits)
}
