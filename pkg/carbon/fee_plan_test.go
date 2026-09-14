package carbon

import (
	"math/big"
	"strings"
	"testing"

	"github.com/phantasma-io/phantasma-sdk-go/pkg/cryptography"
)

// Planner tests: the operation is recognised from the message and every message fact is read out
// of it, so the plan is priced with the calculator's live-pinned model. The configuration is the
// mainnet gas-model-v2 one (special resolution #79); bills are written as the formula so that a
// wrong row count or envelope size is visible as such.

// planBill is the v2 bill: (work + 25 * blockData) * 10000, plus the policy fee.
func planBill(work uint64, blockData int, policy uint64) uint64 {
	return (work+25*uint64(blockData))*10_000 + policy
}

func planTestKeys(t *testing.T) (payer, owner cryptography.PhantasmaKeys) {
	return envelopeTestKeys(t)
}

func planTx(txType TxType, gasFrom Bytes32, payload TxPayload) TxMsg {
	return TxMsg{Type: txType, Expiry: 1_787_000_000_000, GasFrom: gasFrom, Payload: MustSmallString(""), Msg: payload}
}

func tokenCall(gasFrom Bytes32, method TokenContractMethod, args Blob) TxMsg {
	return planTx(TxTypeCall, gasFrom, &TxMsgCall{ModuleID: uint32(ModuleIDToken), MethodID: uint32(method), Args: Serialize(args)})
}

func planTokenInfo(t *testing.T, owner Bytes32, nonFungible bool, metadata []byte) TokenInfo {
	t.Helper()
	if metadata == nil {
		metadata = MustBuildTokenMetadata(map[string]string{
			"name":        "Plan probe",
			"icon":        samplePNGIconDataURI,
			"url":         "https://example.invalid/p",
			"description": "x",
		})
	}
	var schemas []byte
	decimals := byte(2)
	if nonFungible {
		schemas = SerializeTokenSchemas(PrepareStandardTokenSchemas(false))
		decimals = 0
	}
	info, err := BuildTokenInfo("GPX", IntXFromInt64(0), nonFungible, decimals, owner, metadata, schemas)
	if err != nil {
		t.Fatal(err)
	}
	return info
}

func phantasmaMintInfo(seriesID int64, romBytes int) PhantasmaNFTMintInfo {
	return PhantasmaNFTMintInfo{PhantasmaSeriesID: IntXFromInt64(seriesID), ROM: make([]byte, romBytes), RAM: []byte{}}
}

// The mint call is assembled directly rather than through the builder: what is under test is the
// planner reading the call arguments, and a test through a builder would not say which broke.
func phantasmaMintCall(gasFrom, recipient Bytes32, tokens ...PhantasmaNFTMintInfo) TxMsg {
	return tokenCall(gasFrom, TokenMethodMintPhantasmaNonFungible, &MintPhantasmaNonFungibleArgs{TokenID: 9, Address: recipient, Tokens: tokens})
}

// onlyKind returns the single operation a plan priced. A plan that priced none or several is a
// test that asked the wrong question, so it fails here rather than further down.
func onlyKind(t *testing.T, plan FeePlan) NativeFeeKind {
	t.Helper()
	if len(plan.Kinds) != 1 {
		t.Fatalf("expected one priced operation, got %v", plan.Kinds)
	}
	return plan.Kinds[0]
}

func plan(t *testing.T, msg TxMsg, config GasConfig, options FeePlanOptions) FeePlan {
	t.Helper()
	result, err := PlanFees(msg, &config, options)
	if err != nil {
		t.Fatalf("PlanFees: %v", err)
	}
	return result
}

func TestPlanFeesPlansAGasTokenTransferForItsEnvelopeAloneAndAppliesItWithoutTouchingTheInput(t *testing.T) {
	payerKeys, ownerKeys := planTestKeys(t)
	payer, owner := MustBytes32(payerKeys.PublicKey()), MustBytes32(ownerKeys.PublicKey())
	config := feeV2Config()
	msg := planTx(TxTypeTransferFungible, payer, &TxMsgTransferFungible{To: owner, TokenID: config.GasTokenID, Amount: 10_000_000})

	got := plan(t, msg, config, FeePlanOptions{})
	if onlyKind(t, got) != NativeFeeTransferFungible || got.EnvelopeBytes != 170 || got.ExpectedGasBill != 42_600_000 || got.MaxGas != 42_600_000 || got.MaxData != 0 {
		t.Fatalf("plan = %+v", got)
	}
	planned := got.Apply(msg)
	if planned.MaxGas != 42_600_000 || msg.MaxGas != 0 {
		t.Fatalf("Apply must set the copy and leave the input: %d / %d", planned.MaxGas, msg.MaxGas)
	}
	// The size the plan was priced for is the size the signed transaction really has.
	signed, err := SignAndSerializeTxMsg(planned, payerKeys)
	if err != nil {
		t.Fatal(err)
	}
	if len(signed) != got.EnvelopeBytes {
		t.Fatalf("signed %d bytes, planned %d", len(signed), got.EnvelopeBytes)
	}
}

func TestPlanFeesEscrowsTheFreshBalanceRowOfAnOrdinaryTokenUnlessTheRecipientHoldsIt(t *testing.T) {
	payerKeys, ownerKeys := planTestKeys(t)
	payer, owner := MustBytes32(payerKeys.PublicKey()), MustBytes32(ownerKeys.PublicKey())
	config := feeV2Config()
	msg := planTx(TxTypeTransferFungible, payer, &TxMsgTransferFungible{To: owner, TokenID: 97, Amount: 10_000_000})

	fresh := plan(t, msg, config, FeePlanOptions{})
	if fresh.MaxData != 200_000 || fresh.ExpectedGasBill != planBill(10, 171, 0) {
		t.Fatalf("fresh row plan = %+v", fresh)
	}
	held := plan(t, msg, config, FeePlanOptions{RecipientHoldsToken: true})
	if held.MaxData != 0 || held.ExpectedGasBill != planBill(10, 170, 0) {
		t.Fatalf("held row plan = %+v", held)
	}
}

func TestPlanFeesSizesAGasPayerTransferWithBothSignatures(t *testing.T) {
	payerKeys, ownerKeys := planTestKeys(t)
	payer, owner := MustBytes32(payerKeys.PublicKey()), MustBytes32(ownerKeys.PublicKey())
	config := feeV2Config()
	msg := planTx(TxTypeTransferFungibleGasPayer, payer, &TxMsgTransferFungibleGasPayer{To: payer, From: owner, TokenID: config.GasTokenID, Amount: 5})

	got := plan(t, msg, config, FeePlanOptions{})
	if got.EnvelopeBytes != 106+32+128 || got.ExpectedGasBill != planBill(10, got.EnvelopeBytes, 0) {
		t.Fatalf("gas-payer plan = %+v", got)
	}
	signed, err := SignAndSerializeTxMsg(got.Apply(msg), payerKeys, ownerKeys)
	if err != nil {
		t.Fatal(err)
	}
	if len(signed) != got.EnvelopeBytes {
		t.Fatalf("signed %d bytes, planned %d", len(signed), got.EnvelopeBytes)
	}
}

// Every call below is a witness-array type, so each plan states how many signatures the envelope
// will carry; the planner refuses to assume a number that decides the size of the bill.
var oneWitness = FeePlanOptions{WitnessCount: 1}

func TestPlanFeesRefusesToGuessHowManyWitnessesACallWillCarry(t *testing.T) {
	payerKeys, _ := planTestKeys(t)
	payer := MustBytes32(payerKeys.PublicKey())
	config := feeV2Config()
	info := planTokenInfo(t, payer, false, nil)
	if _, err := PlanFees(tokenCall(payer, TokenMethodCreateToken, &info), &config, FeePlanOptions{}); err == nil || !strings.Contains(err.Error(), "WitnessCount") {
		t.Fatalf("expected a WitnessCount error, got %v", err)
	}
}

func TestPlanFeesReadsTheTokenBeingCreatedOutOfTheCall(t *testing.T) {
	payerKeys, _ := planTestKeys(t)
	payer := MustBytes32(payerKeys.PublicKey())
	config := feeV2Config()
	policy := uint64(100_000_000_000_000 + 100_000_000_000_000>>2) // 3-char symbol

	info := planTokenInfo(t, payer, false, nil)
	fungible := plan(t, tokenCall(payer, TokenMethodCreateToken, &info), config, oneWitness)
	if onlyKind(t, fungible) != NativeFeeCreateToken || fungible.NewStorageQuanta != 3 || fungible.MaxData != 600_000 {
		t.Fatalf("fungible creation = %+v", fungible)
	}
	if fungible.ExpectedGasBill != planBill(0, fungible.EnvelopeBytes+3+8, policy) {
		t.Fatalf("fungible bill = %d", fungible.ExpectedGasBill)
	}
	nftInfo := planTokenInfo(t, payer, true, nil)
	nft := plan(t, tokenCall(payer, TokenMethodCreateToken, &nftInfo), config, oneWitness)
	if nft.NewStorageQuanta != 4 || nft.EnvelopeBytes <= fungible.EnvelopeBytes {
		t.Fatalf("nft creation = %+v", nft)
	}
}

func metadataStruct(fields ...VMNamedDynamicVariable) []byte {
	s := VMDynamicStruct{Fields: fields}
	return Serialize(&s)
}

// The burnt-counter and next-inflation rows exist only when the metadata asks for them, and the
// metadata is a named struct the plan can read.
func TestPlanFeesCountsTheRowsTheTokenMetadataAdds(t *testing.T) {
	payerKeys, _ := planTestKeys(t)
	payer := MustBytes32(payerKeys.PublicKey())
	metadata := metadataStruct(
		MustVMNamedDynamicVariable("name", VMTypeString, "Plan probe"),
		MustVMNamedDynamicVariable(StandardMetaTokenPreBurn, VMTypeInt64, int64(5)),
		MustVMNamedDynamicVariable(StandardMetaTokenInflationPeriod, VMTypeInt64, int64(86_400_000)),
	)
	info := planTokenInfo(t, payer, false, metadata)
	if got := plan(t, tokenCall(payer, TokenMethodCreateToken, &info), feeV2Config(), oneWitness); got.NewStorageQuanta != 5 {
		t.Fatalf("quanta = %d, want 5", got.NewStorageQuanta)
	}
}

// Staking metadata costs a token creation lookups the plan reads out of the same struct: a staking
// organisation is looked up and a reward token is read, one query fee each.
func TestPlanFeesCountsTheLookupsTheStakingMetadataCosts(t *testing.T) {
	payerKeys, _ := planTestKeys(t)
	payer := MustBytes32(payerKeys.PublicKey())
	config := feeV2Config()
	policy := uint64(100_000_000_000_000 + 100_000_000_000_000>>2)
	planOf := func(extra ...VMNamedDynamicVariable) FeePlan {
		fields := append([]VMNamedDynamicVariable{
			MustVMNamedDynamicVariable("name", VMTypeString, "Plan probe"),
			MustVMNamedDynamicVariable("icon", VMTypeString, samplePNGIconDataURI),
			MustVMNamedDynamicVariable("url", VMTypeString, "https://example.invalid/p"),
			MustVMNamedDynamicVariable("description", VMTypeString, "x"),
		}, extra...)
		info := planTokenInfo(t, payer, false, metadataStruct(fields...))
		return plan(t, tokenCall(payer, TokenMethodCreateToken, &info), config, oneWitness)
	}
	org := MustVMNamedDynamicVariable(StandardMetaTokenStakingOrgID, VMTypeInt64, int64(3))
	reward := MustVMNamedDynamicVariable(StandardMetaTokenStakingRewardToken, VMTypeInt64, int64(97))

	plain := planOf()
	if plain.ExpectedGasBill != planBill(0, plain.EnvelopeBytes+3+8, policy) {
		t.Fatalf("plain bill = %d", plain.ExpectedGasBill)
	}
	if got := planOf(org); got.ExpectedGasBill != planBill(10, got.EnvelopeBytes+3+8, policy) {
		t.Fatalf("organisation bill = %d", got.ExpectedGasBill)
	}
	if got := planOf(reward); got.ExpectedGasBill != planBill(10, got.EnvelopeBytes+3+8, policy) {
		t.Fatalf("reward token bill = %d", got.ExpectedGasBill)
	}
	if got := planOf(org, reward); got.ExpectedGasBill != planBill(20, got.EnvelopeBytes+3+8, policy) {
		t.Fatalf("both bill = %d", got.ExpectedGasBill)
	}
}

func TestPlanFeesReadsTheSeriesBeingCreatedOutOfTheCall(t *testing.T) {
	payerKeys, _ := planTestKeys(t)
	payer := MustBytes32(payerKeys.PublicKey())
	config := feeV2Config()
	series, err := BuildSeriesInfo(big.NewInt(7), 0, 0, payer)
	if err != nil {
		t.Fatal(err)
	}
	msg := tokenCall(payer, TokenMethodCreateTokenSeries, &CreateTokenSeriesArgs{TokenID: 9, Info: series})

	got := plan(t, msg, config, oneWitness)
	if onlyKind(t, got) != NativeFeeCreateTokenSeries || got.NewStorageQuanta != 3 || got.ExpectedGasBill != planBill(0, got.EnvelopeBytes+3+4, 25_000_000_000_000) {
		t.Fatalf("series plan = %+v", got)
	}
	if plan(t, msg, config, FeePlanOptions{WitnessCount: 1, SeriesWithoutMetaID: true}).NewStorageQuanta != 2 {
		t.Fatalf("a series without `_i` writes one row less")
	}
}

// UniqueSeries is stated because the bill below is the unique-series one: the mode is chain state
// no message carries, so an unspecified plan takes the costlier duplicated reading.
func TestPlanFeesReadsEveryMintedInstanceOutOfAPhantasmaMintCall(t *testing.T) {
	payerKeys, ownerKeys := planTestKeys(t)
	payer, owner := MustBytes32(payerKeys.PublicKey()), MustBytes32(ownerKeys.PublicKey())
	config := feeV2Config()
	got := plan(t, phantasmaMintCall(payer, owner, phantasmaMintInfo(7, 182)), config, FeePlanOptions{WitnessCount: 1, UniqueSeries: true, SupplyRowExists: true})
	if onlyKind(t, got) != NativeFeeMintPhantasmaNonFungible || got.NewStorageQuanta != 5 || got.MaxData != 1_000_000 {
		t.Fatalf("mint plan = %+v", got)
	}
	if got.ExpectedGasBill != planBill(30, got.EnvelopeBytes+5+44, 0) {
		t.Fatalf("mint bill = %d", got.ExpectedGasBill)
	}
}

// A multi-instance mint prices every instance: the work and the two query fees each one costs, the
// 40 result bytes it returns, and its own storage rows - while the recipient's balance row is paid
// for once. Reading the count out of the call is what makes that possible, so a planner that
// silently priced one instance would show up here as a third of the bill.
func TestPlanFeesPricesEveryInstanceOfAMultiInstancePhantasmaMint(t *testing.T) {
	payerKeys, ownerKeys := planTestKeys(t)
	payer, owner := MustBytes32(payerKeys.PublicKey()), MustBytes32(ownerKeys.PublicKey())
	config := feeV2Config()
	msg := phantasmaMintCall(payer, owner, phantasmaMintInfo(7, 182), phantasmaMintInfo(7, 182), phantasmaMintInfo(7, 182))
	got := plan(t, msg, config, FeePlanOptions{WitnessCount: 1, UniqueSeries: true, SupplyRowExists: true})
	// One balance row plus, per instance, its ROM row and the three fixed rows a deterministic mint
	// writes; the single-instance plan above needs five of those same quanta.
	if got.NewStorageQuanta != 1+3*4 || got.MaxData != 13*config.DataEscrowPerRow {
		t.Fatalf("multi mint plan = %+v", got)
	}
	if got.ExpectedGasBill != planBill(30*3, got.EnvelopeBytes+13+4+40*3, 0) {
		t.Fatalf("multi mint bill = %d", got.ExpectedGasBill)
	}
}

// A duplicated series costs one query more per instance than a unique one, and one more for the
// series itself: the chain reads that series' supply once per transaction, not once per instance,
// because it remembers the number it already read. Pricing the supply read per instance would
// over-offer; leaving it out entirely under-offers and the chain rejects the mint.
func TestPlanFeesPricesADuplicatedSeriesPerInstanceAndItsSupplyOnce(t *testing.T) {
	payerKeys, ownerKeys := planTestKeys(t)
	payer, owner := MustBytes32(payerKeys.PublicKey()), MustBytes32(ownerKeys.PublicKey())
	config := feeV2Config()
	facts := FeePlanOptions{WitnessCount: 1, SupplyRowExists: true}
	one := plan(t, phantasmaMintCall(payer, owner, phantasmaMintInfo(7, 182), phantasmaMintInfo(7, 182), phantasmaMintInfo(7, 182)), config, facts)
	// (transfer + 3 queries) per instance, plus one query for the single series they share.
	if one.ExpectedGasBill != planBill(40*3+10, one.EnvelopeBytes+13+4+40*3, 0) {
		t.Fatalf("one-series bill = %d", one.ExpectedGasBill)
	}
	// The same three instances spread over three series pay the supply read three times.
	spread := plan(t, phantasmaMintCall(payer, owner, phantasmaMintInfo(7, 182), phantasmaMintInfo(8, 182), phantasmaMintInfo(9, 182)), config, facts)
	if spread.ExpectedGasBill-one.ExpectedGasBill != 20*10_000 {
		t.Fatalf("three series - one series = %d", spread.ExpectedGasBill-one.ExpectedGasBill)
	}
}

// The series mode is not in the message and the planner offers the bill with no headroom, so an
// unspecified plan has to assume the mode that costs more. Assuming "unique" made a duplicated
// mint short by exactly those query fees, and the chain aborts a short offer.
func TestPlanFeesPlansAPhantasmaMintAsDuplicatedWhenTheSeriesModeIsNotStated(t *testing.T) {
	payerKeys, ownerKeys := planTestKeys(t)
	payer, owner := MustBytes32(payerKeys.PublicKey()), MustBytes32(ownerKeys.PublicKey())
	config := feeV2Config()
	msg := phantasmaMintCall(payer, owner, phantasmaMintInfo(7, 182), phantasmaMintInfo(7, 182), phantasmaMintInfo(7, 182))
	assumed := plan(t, msg, config, oneWitness)
	unique := plan(t, msg, config, FeePlanOptions{WitnessCount: 1, UniqueSeries: true})
	if assumed.ExpectedGasBill <= unique.ExpectedGasBill {
		t.Fatalf("the unstated mode must price the duplicated reading: %d vs %d", assumed.ExpectedGasBill, unique.ExpectedGasBill)
	}
}

// The supply row is chain state with two absent-row edges and the transaction that hits an edge
// recreates the row. An unstated plan covers that quantum in the offer and the escrow ceiling;
// saying the row exists gives the exact quote.
func TestPlanFeesPlansAMintOrBurnToCoverTheSupplyRowUnlessItIsSaidToExist(t *testing.T) {
	payerKeys, _ := planTestKeys(t)
	payer := MustBytes32(payerKeys.PublicKey())
	config := feeV2Config()
	burn := planTx(TxTypeBurnFungible, payer, &TxMsgBurnFungible{TokenID: 97, Amount: IntXFromInt64(5)})
	assumed := plan(t, burn, config, FeePlanOptions{})
	inPlace := plan(t, burn, config, FeePlanOptions{SupplyRowExists: true})
	if assumed.NewStorageQuanta != inPlace.NewStorageQuanta+1 || assumed.MaxData-inPlace.MaxData != config.DataEscrowPerRow {
		t.Fatalf("assumed = %+v, in place = %+v", assumed, inPlace)
	}
}

// What a burned NFT holds is chain state with no costlier reading - it can hold anything - so the
// planner demands the list instead of assuming an empty address; an empty list is the statement
// that nothing is infused. The RPC-side planner fills it in from the chain.
func TestPlanFeesDemandsWhatABurnedNftHoldsAndPricesItsReturn(t *testing.T) {
	payerKeys, _ := planTestKeys(t)
	payer := MustBytes32(payerKeys.PublicKey())
	config := feeV2Config()
	burn := planTx(TxTypeBurnNonFungible, payer, &TxMsgBurnNonFungible{TokenID: 9, InstanceID: 5})
	if _, err := PlanFees(burn, &config, FeePlanOptions{}); err == nil || !strings.Contains(err.Error(), "Infusions") {
		t.Fatalf("expected an Infusions error, got %v", err)
	}

	empty := plan(t, burn, config, FeePlanOptions{TokenBurnedBefore: true, SupplyRowExists: true, Infusions: []InfusedAsset{}})
	if onlyKind(t, empty) != NativeFeeBurnNonFungible || empty.ExpectedGasBill != planBill(30, empty.EnvelopeBytes, 0) {
		t.Fatalf("empty burn = %+v", empty)
	}
	returned := plan(t, burn, config, FeePlanOptions{TokenBurnedBefore: true, SupplyRowExists: true, Infusions: []InfusedAsset{
		{TokenID: 1}, {TokenID: 97}, {TokenID: 9, NonFungible: true, InstanceCount: 2},
	}})
	// KCAL and the custom token: a transfer and a query each; the NFT: a query, two transfers, a query.
	if returned.ExpectedGasBill-empty.ExpectedGasBill != 80*10_000 {
		t.Fatalf("returned assets added %d, want 800000", returned.ExpectedGasBill-empty.ExpectedGasBill)
	}
	// The custom token's balance row, the NFT token's balance row and its two moved lookups.
	if returned.MaxData-empty.MaxData != 4*config.DataEscrowPerRow {
		t.Fatalf("returned assets moved the ceiling by %d", returned.MaxData-empty.MaxData)
	}
	// The gas-payer form is planned the same way.
	gasPayerBurn := planTx(TxTypeBurnNonFungibleGasPayer, payer, &TxMsgBurnNonFungibleGasPayer{TokenID: 9, From: payer, InstanceID: 5})
	if _, err := PlanFees(gasPayerBurn, &config, FeePlanOptions{}); err == nil || !strings.Contains(err.Error(), "Infusions") {
		t.Fatalf("expected an Infusions error for the gas-payer burn, got %v", err)
	}
}

// Whether the recipient is an NFT-derived address decides one query fee, and the address is in the
// message, so the planner reads it there instead of asking. A user address adds nothing; the NFT
// form does; a zero instance id is not an NFT address, exactly as the chain reads it.
func TestPlanFeesReadsTheNftAddressRecipientOutOfTheMessageAndPricesItsOwnerLookup(t *testing.T) {
	payerKeys, ownerKeys := planTestKeys(t)
	payer, owner := MustBytes32(payerKeys.PublicKey()), MustBytes32(ownerKeys.PublicKey())
	config := feeV2Config()
	toAddress := func(to Bytes32) uint64 {
		return plan(t, planTx(TxTypeTransferFungible, payer, &TxMsgTransferFungible{To: to, TokenID: config.GasTokenID, Amount: 10}), config, FeePlanOptions{}).ExpectedGasBill
	}
	plain := toAddress(owner)
	if toAddress(GetNFTAddress(9, 1))-plain != 100_000 {
		t.Fatalf("an NFT-address recipient must add one query fee")
	}
	if toAddress(GetNFTAddress(9, 0)) != plain {
		t.Fatalf("a zero instance id is not an NFT address")
	}
	// Every mint kind pays the same owner lookup once per call; the Phantasma call carries its
	// recipient in the arguments and the planner reads it out of there just the same.
	facts := FeePlanOptions{WitnessCount: 1, UniqueSeries: true}
	infused := plan(t, phantasmaMintCall(payer, GetNFTAddress(9, 1), phantasmaMintInfo(7, 182)), config, facts)
	normal := plan(t, phantasmaMintCall(payer, owner, phantasmaMintInfo(7, 182)), config, facts)
	if infused.ExpectedGasBill-normal.ExpectedGasBill != 100_000 {
		t.Fatalf("a Phantasma mint into an NFT address must add one query fee")
	}
}

// The multi-instance NFT transfer is the mirror case: each instance deletes the sender's lookup row
// and creates the recipient's, so only the recipient's new balance row is billed, while the escrow
// ceiling still has to cover every row the transaction may create.
func TestPlanFeesPricesEveryInstanceOfAMultiInstanceNftTransfer(t *testing.T) {
	payerKeys, ownerKeys := planTestKeys(t)
	payer, owner := MustBytes32(payerKeys.PublicKey()), MustBytes32(ownerKeys.PublicKey())
	config := feeV2Config()
	msg := planTx(TxTypeTransferNonFungibleMulti, payer, &TxMsgTransferNonFungibleMulti{To: owner, TokenID: 97, InstanceIDs: []uint64{11, 12}})
	got := plan(t, msg, config, FeePlanOptions{})
	if onlyKind(t, got) != NativeFeeTransferNonFungible || got.NewStorageQuanta != 3 || got.DeletedStorageQuanta != 2 || got.MaxData != 3*config.DataEscrowPerRow {
		t.Fatalf("multi transfer plan = %+v", got)
	}
	if got.ExpectedGasBill != planBill(20, got.EnvelopeBytes+1, 0) {
		t.Fatalf("multi transfer bill = %d", got.ExpectedGasBill)
	}
	empty := planTx(TxTypeTransferNonFungibleMulti, payer, &TxMsgTransferNonFungibleMulti{To: owner, TokenID: 97})
	if _, err := PlanFees(empty, &config, FeePlanOptions{}); err == nil {
		t.Fatalf("a multi-instance transfer without instances must be refused")
	}
}

// Built as the raw wire message: the chain still admits the type where its token config allows it,
// but the SDK no longer ships a builder for it.
func TestPlanFeesPlansARawNftMintWithItsRomAsStored(t *testing.T) {
	payerKeys, ownerKeys := planTestKeys(t)
	payer, owner := MustBytes32(payerKeys.PublicKey()), MustBytes32(ownerKeys.PublicKey())
	config := feeV2Config()
	msg := planTx(TxTypeMintNonFungible, payer, &TxMsgMintNonFungible{TokenID: 9, To: owner, SeriesID: 1, ROM: make([]byte, 100), RAM: []byte{}})
	got := plan(t, msg, config, FeePlanOptions{SupplyRowExists: true})
	if onlyKind(t, got) != NativeFeeMintNonFungible || got.NewStorageQuanta != 5 || got.ExpectedGasBill != planBill(10, got.EnvelopeBytes+5+12, 0) {
		t.Fatalf("raw mint plan = %+v", got)
	}
	if plan(t, msg, config, FeePlanOptions{SupplyRowExists: true, RomWithoutMetaID: true}).NewStorageQuanta != 4 {
		t.Fatalf("a ROM without `_i` writes one row less")
	}
}

func TestPlanFeesRecognisesANameRegistration(t *testing.T) {
	payerKeys, _ := planTestKeys(t)
	payer := MustBytes32(payerKeys.PublicKey())
	config := feeV2Config()
	args := RegisterNameArgs{Address: payer, Name: MustSmallString("alice")}
	msg := planTx(TxTypeCall, payer, &TxMsgCall{ModuleID: uint32(ModuleIDGovernance), MethodID: uint32(GovernanceMethodRegisterName), Args: Serialize(&args)})
	got := plan(t, msg, config, oneWitness)
	if onlyKind(t, got) != NativeFeeRegisterName || got.MaxData != 0 || got.ExpectedGasBill != planBill(0, got.EnvelopeBytes, 100_000_000_000_000_000>>4) {
		t.Fatalf("name registration plan = %+v", got)
	}
}

func TestPlanFeesBudgetsAnAllowanceForScriptsAndUnmodelledCallsInsteadOfGuessing(t *testing.T) {
	payerKeys, _ := planTestKeys(t)
	payer := MustBytes32(payerKeys.PublicKey())
	config := feeV2Config()
	script := planTx(TxTypePhantasma, payer, &TxMsgPhantasma{Nexus: MustSmallString("simnet"), Chain: MustSmallString("main"), Script: make([]byte, 40)})
	if got := plan(t, script, config, oneWitness); onlyKind(t, got) != NativeFeeScript {
		t.Fatalf("a script must be budgeted, got %s", onlyKind(t, got))
	}
	query := planTx(TxTypeCall, payer, &TxMsgCall{ModuleID: uint32(ModuleIDToken), MethodID: uint32(TokenMethodGetBalance), Args: make([]byte, 40)})
	got := plan(t, query, config, FeePlanOptions{WitnessCount: 1, ScriptUnitsAllowance: 100})
	if onlyKind(t, got) != NativeFeeScript || got.ExpectedGasBill != planBill(100, got.EnvelopeBytes+4+512, 0) {
		t.Fatalf("unmodelled call plan = %+v", got)
	}
	// A raw Phantasma transaction has no price the planner can put on it.
	raw := planTx(TxTypePhantasmaRaw, payer, &TxMsgPhantasmaRaw{Transaction: []byte{1}})
	if _, err := PlanFees(raw, &config, FeePlanOptions{}); err == nil {
		t.Fatalf("a raw Phantasma transaction must be refused")
	}
}

func TestPlanFeesSizesACallForTheNumberOfWitnessesThatWillSignIt(t *testing.T) {
	payerKeys, _ := planTestKeys(t)
	payer := MustBytes32(payerKeys.PublicKey())
	config := feeV2Config()
	info := planTokenInfo(t, payer, false, nil)
	msg := tokenCall(payer, TokenMethodCreateToken, &info)
	one := plan(t, msg, config, oneWitness)
	two := plan(t, msg, config, FeePlanOptions{WitnessCount: 2})
	if two.EnvelopeBytes != one.EnvelopeBytes+96 {
		t.Fatalf("two witnesses = %d bytes, one = %d", two.EnvelopeBytes, one.EnvelopeBytes)
	}
}
