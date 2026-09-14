package carbon

import (
	"strings"
	"testing"
	"time"
)

// Native builders assemble the message only: the fee is planned afterwards from the message, and
// the form (plain or gas-payer) follows from whether a GasPayer was named.

func TestBuildTransferFungibleTxBuildsAPlainTransferPaidByTheSenderUnplannedUntilFeesAreSet(t *testing.T) {
	ownerKeys, payerKeys := envelopeTestKeys(t)
	owner, receiver := MustBytes32(ownerKeys.PublicKey()), MustBytes32(payerKeys.PublicKey())
	config := feeV2Config()

	msg := BuildTransferFungibleTx(TransferFungibleParams{From: owner, To: receiver, TokenID: 1, Amount: 5})
	if msg.Type != TxTypeTransferFungible || msg.GasFrom != owner || msg.MaxGas != 0 || msg.MaxData != 0 {
		t.Fatalf("plain transfer = %+v", msg)
	}
	if msg.Expiry <= time.Now().UnixMilli() {
		t.Fatalf("the default expiry must be in the future")
	}
	inner, ok := msg.Msg.(*TxMsgTransferFungible)
	if !ok || inner.To != receiver || inner.Amount != 5 {
		t.Fatalf("payload = %#v", msg.Msg)
	}
	// A zero offer can never be admitted, so signing an unplanned message is refused.
	if _, err := SignTxMsg(msg, ownerKeys); err == nil || !strings.Contains(err.Error(), "no gas offer") {
		t.Fatalf("an unplanned message must be refused, got %v", err)
	}
	planned := plan(t, msg, config, FeePlanOptions{}).Apply(msg)
	if planned.MaxGas != 42_600_000 {
		t.Fatalf("planned offer = %d", planned.MaxGas)
	}
	signed, err := SignTxMsg(planned, ownerKeys)
	if err != nil || len(signed.Witnesses) != 1 {
		t.Fatalf("signing the planned message: %v %+v", err, signed.Witnesses)
	}
}

func TestBuildTransferFungibleTxSwitchesToTheGasPayerFormWhenAnotherAccountPays(t *testing.T) {
	ownerKeys, payerKeys := envelopeTestKeys(t)
	owner, payer := MustBytes32(ownerKeys.PublicKey()), MustBytes32(payerKeys.PublicKey())
	receiver := repeatedBytes32(0x33)

	msg := BuildTransferFungibleTx(TransferFungibleParams{From: owner, To: receiver, TokenID: 1, Amount: 5, GasPayer: payer, TxLimits: TxLimits{MaxGas: 60_000_000}})
	if msg.Type != TxTypeTransferFungibleGasPayer || msg.GasFrom != payer {
		t.Fatalf("gas-payer transfer = %+v", msg)
	}
	if inner, ok := msg.Msg.(*TxMsgTransferFungibleGasPayer); !ok || inner.From != owner {
		t.Fatalf("payload = %#v", msg.Msg)
	}
	// Both sign: the payer first, the owner second, as the node reads them.
	signed, err := SignTxMsg(msg, ownerKeys, payerKeys)
	if err != nil {
		t.Fatal(err)
	}
	if len(signed.Witnesses) != 2 || signed.Witnesses[0].Address != payer || signed.Witnesses[1].Address != owner {
		t.Fatalf("witnesses = %+v", signed.Witnesses)
	}
	if onlyKind(t, plan(t, msg, feeV2Config(), FeePlanOptions{})) != NativeFeeTransferFungible {
		t.Fatalf("a gas-payer transfer is the same fee kind")
	}
}

func TestBuildTransferNonFungibleTxPicksTheSingleOrMultiInstanceTypeByTheInstanceCount(t *testing.T) {
	ownerKeys, payerKeys := envelopeTestKeys(t)
	owner, payer := MustBytes32(ownerKeys.PublicKey()), MustBytes32(payerKeys.PublicKey())
	receiver := repeatedBytes32(0x33)

	single, err := BuildTransferNonFungibleTx(TransferNonFungibleParams{From: owner, To: receiver, TokenID: 7, InstanceIDs: []uint64{42}, GasPayer: payer})
	if err != nil {
		t.Fatal(err)
	}
	if single.Type != TxTypeTransferNonFungibleSingleGasPayer {
		t.Fatalf("single type = %s", single.Type)
	}
	if inner, ok := single.Msg.(*TxMsgTransferNonFungibleSingleGasPayer); !ok || inner.InstanceID != 42 {
		t.Fatalf("single payload = %#v", single.Msg)
	}

	multi, err := BuildTransferNonFungibleTx(TransferNonFungibleParams{From: owner, To: receiver, TokenID: 7, InstanceIDs: []uint64{42, 43}})
	if err != nil {
		t.Fatal(err)
	}
	if multi.Type != TxTypeTransferNonFungibleMulti {
		t.Fatalf("multi type = %s", multi.Type)
	}
	if inner, ok := multi.Msg.(*TxMsgTransferNonFungibleMulti); !ok || len(inner.InstanceIDs) != 2 || inner.InstanceIDs[1] != 43 {
		t.Fatalf("multi payload = %#v", multi.Msg)
	}
	if plan(t, multi, feeV2Config(), FeePlanOptions{}).NewStorageQuanta != 3 {
		t.Fatalf("a two-instance transfer prices three rows")
	}

	if _, err := BuildTransferNonFungibleTx(TransferNonFungibleParams{From: owner, To: receiver, TokenID: 7}); err == nil || !strings.Contains(err.Error(), "InstanceIDs must not be empty") {
		t.Fatalf("an empty instance list must be refused, got %v", err)
	}
}

func TestBuildMintAndBurnTxsWithTheLimitsGiven(t *testing.T) {
	ownerKeys, payerKeys := envelopeTestKeys(t)
	owner, payer := MustBytes32(ownerKeys.PublicKey()), MustBytes32(payerKeys.PublicKey())
	receiver := repeatedBytes32(0x33)

	mint := BuildMintFungibleTx(MintFungibleParams{Owner: owner, To: receiver, TokenID: 9, Amount: IntXFromInt64(1000), TxLimits: TxLimits{MaxGas: 1, MaxData: 2, Expiry: 3}})
	if mint.Type != TxTypeMintFungible || mint.GasFrom != owner || mint.MaxGas != 1 || mint.MaxData != 2 || mint.Expiry != 3 {
		t.Fatalf("mint = %+v", mint)
	}
	if inner, ok := mint.Msg.(*TxMsgMintFungible); !ok || inner.Amount.String() != "1000" {
		t.Fatalf("mint payload = %#v", mint.Msg)
	}

	burn := BuildBurnFungibleTx(BurnFungibleParams{From: owner, TokenID: 9, Amount: IntXFromInt64(1), GasPayer: payer})
	if burn.Type != TxTypeBurnFungibleGasPayer {
		t.Fatalf("burn type = %s", burn.Type)
	}
	if inner, ok := burn.Msg.(*TxMsgBurnFungibleGasPayer); !ok || inner.From != owner {
		t.Fatalf("burn payload = %#v", burn.Msg)
	}
	plainBurn := BuildBurnFungibleTx(BurnFungibleParams{From: owner, TokenID: 9, Amount: IntXFromInt64(1)})
	if plainBurn.Type != TxTypeBurnFungible {
		t.Fatalf("plain burn type = %s", plainBurn.Type)
	}

	burnNft := BuildBurnNonFungibleTx(BurnNonFungibleParams{From: owner, TokenID: 7, InstanceID: 42})
	if burnNft.Type != TxTypeBurnNonFungible {
		t.Fatalf("NFT burn type = %s", burnNft.Type)
	}
	if inner, ok := burnNft.Msg.(*TxMsgBurnNonFungible); !ok || inner.InstanceID != 42 {
		t.Fatalf("NFT burn payload = %#v", burnNft.Msg)
	}
	// A burn is planned for what the NFT holds; this one holds nothing.
	if onlyKind(t, plan(t, burnNft, feeV2Config(), FeePlanOptions{Infusions: []InfusedAsset{}})) != NativeFeeBurnNonFungible {
		t.Fatalf("an NFT burn is planned as a burn")
	}
	gasPayerBurn := BuildBurnNonFungibleTx(BurnNonFungibleParams{From: owner, TokenID: 7, InstanceID: 42, GasPayer: payer})
	if gasPayerBurn.Type != TxTypeBurnNonFungibleGasPayer || gasPayerBurn.GasFrom != payer {
		t.Fatalf("gas-payer NFT burn = %+v", gasPayerBurn)
	}
}
