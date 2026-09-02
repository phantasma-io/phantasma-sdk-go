package carbon

import (
	"strings"
	"testing"
)

// Fee calculator tests. Every v2 expectation below is a bill a real transaction was actually
// charged on a gas-model-v2 network, read back from its settlement: a failure here means the SDK
// disagrees with the chain, not that a number was chosen badly. The same fixtures and expectations
// exist in every SDK, so a divergence between SDKs shows up as a failure in one of them.

// feeV1Config is the live mainnet v1 configuration: multiplier 10000, shift 0, transfer 10 units,
// byte fee 250000 kcal-base, minimum offer 10, escrow 2 atoms per row.
func feeV1Config() GasConfig {
	return GasConfig{
		Version:                 0,
		MaxNameLength:           32,
		MaxTokenSymbolLength:    10,
		FeeShift:                0,
		FeeMultiplier:           10_000,
		GasTokenID:              1,
		DataTokenID:             2,
		MinimumGasOffer:         10,
		DataEscrowPerRow:        2,
		GasFeeTransfer:          10,
		GasFeeQuery:             10,
		GasFeeCreateTokenBase:   10_000_000_000,
		GasFeeCreateTokenSymbol: 10_000_000_000,
		GasFeeCreateTokenSeries: 2_500_000_000,
		GasFeePerByte:           250_000,
		GasFeeRegisterName:      10_000_000_000_000,
		GasBurnRatioMul:         1,
	}
}

// feeV2Config is the mainnet / testnet gas-model-v2 configuration (special resolutions #79 and #68
// carry the same 29 fields).
func feeV2Config() GasConfig {
	config := feeV1Config()
	config.Version = 1
	config.MaxNameLength = 255
	config.MaxTokenSymbolLength = 255
	config.DataEscrowPerRow = 200_000
	config.LegacyDataEscrowPerRow = 2
	config.MinimumGasBill = 10_000_000
	config.PolicyFeeCreateTokenBase = 100_000_000_000_000
	config.PolicyFeeCreateTokenSymbol = 100_000_000_000_000
	config.PolicyFeeCreateTokenSeries = 25_000_000_000_000
	config.PolicyFeeRegisterName = 100_000_000_000_000_000
	return config
}

// feeLocalnetConfig is the localnet configuration of the 2026-08-28 live run: policy fees at the
// 10 KCAL scale, escrow 50,000 atoms per row, everything else as mainnet.
func feeLocalnetConfig() GasConfig {
	config := feeV2Config()
	config.DataEscrowPerRow = 50_000
	config.PolicyFeeCreateTokenBase = 100_000_000_000
	config.PolicyFeeCreateTokenSymbol = 100_000_000_000
	config.PolicyFeeCreateTokenSeries = 25_000_000_000
	config.PolicyFeeRegisterName = 1_000_000_000_000
	return config
}

func estimate(t *testing.T, kind NativeFeeKind, config GasConfig, params NativeFeeParams) NativeFeeEstimate {
	t.Helper()
	result, err := EstimateNativeFee(kind, &config, params)
	if err != nil {
		t.Fatalf("EstimateNativeFee(%s): %v", kind, err)
	}
	return result
}

func expectEstimate(t *testing.T, got NativeFeeEstimate, bill, maxData uint64, newQuanta int) {
	t.Helper()
	if got.ExpectedGasBill != bill {
		t.Fatalf("expected bill = %d, want %d", got.ExpectedGasBill, bill)
	}
	if got.MaxData != maxData {
		t.Fatalf("maxData = %d, want %d", got.MaxData, maxData)
	}
	if got.NewStorageQuanta != newQuanta {
		t.Fatalf("new quanta = %d, want %d", got.NewStorageQuanta, newQuanta)
	}
}

// A native SOUL or KCAL transfer is 170 signed bytes and escrows nothing, even into an address that
// has never held the token, because the gas and data token balance rows are free.
func TestEstimateBillsANativeGasOrDataTokenTransferForItsEnvelopeAlone(t *testing.T) {
	for _, tokenID := range []uint64{1, 2} {
		got := estimate(t, NativeFeeTransferFungible, feeV2Config(), NativeFeeParams{EnvelopeBytes: 170, TokenID: tokenID})
		expectEstimate(t, got, 42_600_000, 0, 0)
		if got.MaxGas != 42_600_000 {
			t.Fatalf("maxGas = %d, want the bill", got.MaxGas)
		}
	}
}

// The same envelope moving an ordinary token into a fresh holder creates one paid balance row,
// which the chain adds to the byte count and escrows at the row price.
func TestEstimateBillsAndEscrowsTheFreshBalanceRowOfAnOrdinaryTransfer(t *testing.T) {
	fresh := estimate(t, NativeFeeTransferFungible, feeV2Config(), NativeFeeParams{EnvelopeBytes: 170, TokenID: 97})
	expectEstimate(t, fresh, 42_850_000, 200_000, 1)
	held := estimate(t, NativeFeeTransferFungible, feeV2Config(), NativeFeeParams{EnvelopeBytes: 170, TokenID: 97, RecipientHoldsToken: true})
	expectEstimate(t, held, 42_600_000, 0, 0)
}

// Mainnet tx 6C1A6412... (block 9,075,820): a PoltergeistLite transfer of 178 bytes was billed
// 44,600,000 - the figure the node printed in its "gas fees" abort.
func TestEstimateReproducesTheFirstLiveMainnetBill(t *testing.T) {
	got := estimate(t, NativeFeeTransferFungible, feeV2Config(), NativeFeeParams{EnvelopeBytes: 178, TokenID: 1})
	if got.ExpectedGasBill != 44_600_000 {
		t.Fatalf("expected bill = %d, want 44600000", got.ExpectedGasBill)
	}
}

// A native MintFungible of 171 bytes into a fresh holder of a token whose supply row is in place.
// The call returns the new balance, and a call result is block data exactly like the envelope. The
// result's size depends on the balance it reports: 9 bytes while it fits int64, up to 33 beyond -
// so stating Int64Balances prices the 9-byte result exactly, and leaving it unstated prices the
// 33-byte maximum, 24 bytes of block data more.
func TestEstimateBillsAFungibleMintWithItsNineByteResultWhenTheTokenIsInt64(t *testing.T) {
	exact := estimate(t, NativeFeeMintFungible, feeV2Config(), NativeFeeParams{EnvelopeBytes: 171, TokenID: 97, Int64Balances: true, SupplyRowExists: true})
	expectEstimate(t, exact, 45_350_000, 200_000, 1)
	defaulted := estimate(t, NativeFeeMintFungible, feeV2Config(), NativeFeeParams{EnvelopeBytes: 171, TokenID: 97, SupplyRowExists: true})
	if defaulted.ExpectedGasBill-exact.ExpectedGasBill != 24*25*10_000 {
		t.Fatalf("the unstated result size must price 24 more bytes, got %d", defaulted.ExpectedGasBill-exact.ExpectedGasBill)
	}
}

// An NFT transfer of 170 bytes into a fresh holder. The owner's lookup row is deleted and the
// recipient's created (net zero), the fresh balance row is the one net quantum; both new rows are
// escrowed, the deleted row's deposit comes back at its own price.
func TestEstimateBillsAnNftTransferForItsNetRowsAndEscrowsItsNewOnes(t *testing.T) {
	got := estimate(t, NativeFeeTransferNonFungible, feeV2Config(), NativeFeeParams{EnvelopeBytes: 170, TokenID: 7})
	expectEstimate(t, got, 42_850_000, 400_000, 2)
	if got.DeletedStorageQuanta != 1 {
		t.Fatalf("deleted quanta = %d, want 1", got.DeletedStorageQuanta)
	}
}

// The same transfer into an NFT-derived address (an infusion) pays one query fee more for the
// owner check of the target; every mint kind pays the same lookup once per call.
func TestEstimateAddsTheQueryFeeOfAnInfusionTarget(t *testing.T) {
	got := estimate(t, NativeFeeTransferNonFungible, feeV2Config(), NativeFeeParams{EnvelopeBytes: 170, TokenID: 7, ToIsNFTAddress: true})
	if got.ExpectedGasBill != 42_950_000 {
		t.Fatalf("expected bill = %d, want 42950000", got.ExpectedGasBill)
	}
	for _, kind := range []NativeFeeKind{NativeFeeMintFungible, NativeFeeMintNonFungible, NativeFeeMintPhantasmaNonFungible} {
		params := NativeFeeParams{EnvelopeBytes: 200, TokenID: 7, ROMBytes: []int{10}}
		plain := estimate(t, kind, feeV2Config(), params)
		params.ToIsNFTAddress = true
		infused := estimate(t, kind, feeV2Config(), params)
		if infused.ExpectedGasBill-plain.ExpectedGasBill != 100_000 {
			t.Fatalf("%s: infusion target must add one query fee, got %d", kind, infused.ExpectedGasBill-plain.ExpectedGasBill)
		}
	}
}

// A native NFT burn of 138 bytes; the mint's ten quanta are deleted and refunded, no net block
// data, the token had been burned before and its supply row was in place.
func TestEstimateBillsAnNftBurnForItsWorkAndEnvelopeOnly(t *testing.T) {
	got := estimate(t, NativeFeeBurnNonFungible, feeV2Config(), NativeFeeParams{
		EnvelopeBytes: 138, TokenID: 7, ROMBytes: []int{3067*2 + 36}, TokenBurnedBefore: true, SupplyRowExists: true,
	})
	expectEstimate(t, got, 34_800_000, 0, 0)
	if got.DeletedStorageQuanta != 10 {
		t.Fatalf("deleted quanta = %d, want 10", got.DeletedStorageQuanta)
	}
}

// Burning an NFT returns whatever its own address holds, and the chain charges for each returned
// asset as the transfers it performs: a transfer fee plus the owner lookup of the NFT-address
// source per fungible token; an instance query, a transfer per instance and that lookup per NFT
// token. The returned rows never add block data - a burn refunds more than the returns create - so
// the bill moves by the work alone, while the escrow ceiling covers a balance row the burner lacks
// and the moved lookup rows. Measured live 2026-09-02: +200,000 for one infused KCAL atom, +700,000
// for KCAL, a custom token and an NFT together.
func TestEstimatePricesTheAssetsABurnedNftReturns(t *testing.T) {
	burn := func(infusions ...InfusedAsset) NativeFeeEstimate {
		return estimate(t, NativeFeeBurnNonFungible, feeV2Config(), NativeFeeParams{
			EnvelopeBytes: 138, TokenID: 7, ROMBytes: []int{3067*2 + 36}, TokenBurnedBefore: true, SupplyRowExists: true, Infusions: infusions,
		})
	}
	empty := burn()
	if empty.ExpectedGasBill != 34_800_000 {
		t.Fatalf("empty burn bill = %d", empty.ExpectedGasBill)
	}

	// One fungible token: a transfer and a query. The gas token's rows are free, so nothing else.
	kcal := burn(InfusedAsset{TokenID: 1})
	if kcal.ExpectedGasBill-empty.ExpectedGasBill != 20*10_000 || kcal.NewStorageQuanta != empty.NewStorageQuanta || kcal.DeletedStorageQuanta != empty.DeletedStorageQuanta {
		t.Fatalf("returned KCAL: %+v vs %+v", kcal, empty)
	}

	// A custom token the burner does not hold: the same work, plus the balance row the return
	// creates - and the NFT address's own row, which the return deletes.
	custom := burn(InfusedAsset{TokenID: 97})
	if custom.ExpectedGasBill-empty.ExpectedGasBill != 20*10_000 || custom.NewStorageQuanta != empty.NewStorageQuanta+1 || custom.DeletedStorageQuanta != empty.DeletedStorageQuanta+1 {
		t.Fatalf("returned custom token: %+v vs %+v", custom, empty)
	}
	if custom.MaxData != empty.MaxData+feeV2Config().DataEscrowPerRow {
		t.Fatalf("the returned token's balance row must move the ceiling: %d vs %d", custom.MaxData, empty.MaxData)
	}
	if burn(InfusedAsset{TokenID: 97, BurnerHoldsToken: true}).NewStorageQuanta != empty.NewStorageQuanta {
		t.Fatalf("a held token creates no balance row")
	}
	// An id the reader could not resolve is priced as a paid row: over-covering, never short.
	if burn(InfusedAsset{}).NewStorageQuanta != empty.NewStorageQuanta+1 {
		t.Fatalf("an unknown token id must be priced as a paid row")
	}

	// Two instances of an NFT token: the instance query, two transfers, the lookup; a balance row
	// plus two moved lookup rows created, the NFT address's balance row and two lookups deleted.
	nft := burn(InfusedAsset{TokenID: 9, NonFungible: true, InstanceCount: 2})
	if nft.ExpectedGasBill-empty.ExpectedGasBill != 40*10_000 || nft.NewStorageQuanta != empty.NewStorageQuanta+3 || nft.DeletedStorageQuanta != empty.DeletedStorageQuanta+3 {
		t.Fatalf("returned NFT token: %+v vs %+v", nft, empty)
	}

	// The live combination: KCAL, a held custom token and one NFT - seventy units.
	all := burn(InfusedAsset{TokenID: 1}, InfusedAsset{TokenID: 97, BurnerHoldsToken: true}, InfusedAsset{TokenID: 9, NonFungible: true, InstanceCount: 1, BurnerHoldsToken: true})
	if all.ExpectedGasBill-empty.ExpectedGasBill != 70*10_000 {
		t.Fatalf("the live combination must add 70 units, got %d", all.ExpectedGasBill-empty.ExpectedGasBill)
	}

	config := feeV2Config()
	if _, err := EstimateNativeFee(NativeFeeBurnNonFungible, &config, NativeFeeParams{
		EnvelopeBytes: 138, Infusions: []InfusedAsset{{TokenID: 9, NonFungible: true, InstanceCount: -1}},
	}); err == nil || !strings.Contains(err.Error(), "InstanceCount") {
		t.Fatalf("a negative instance count must be refused, got %v", err)
	}
}

// Two settled CreateToken bills with 7-character symbols. The fungible one is 374 signed bytes and
// writes the symbol, token-info and null-balance rows and returns the u64 token id; the
// NFT-capable one (466 bytes) adds the series counter. Policy fee 10 KCAL + 10 KCAL >> 6.
func TestEstimateReproducesTheTwoLocalnetCreateTokenBillsToTheAtom(t *testing.T) {
	// The Call arguments ARE the serialized TokenInfo, so their length is the envelope minus the
	// 100-byte transaction header and the 58 bytes the Call header and witness array add.
	fungible := estimate(t, NativeFeeCreateToken, feeLocalnetConfig(), NativeFeeParams{EnvelopeBytes: 374, SymbolLength: 7, TokenInfoBytes: 374 - 100 - 58})
	expectEstimate(t, fungible, 101_658_750_000, 150_000, 3)
	nft := estimate(t, NativeFeeCreateToken, feeLocalnetConfig(), NativeFeeParams{EnvelopeBytes: 466, SymbolLength: 7, TokenInfoBytes: 466 - 100 - 58, NonFungible: true})
	expectEstimate(t, nft, 101_682_000_000, 200_000, 4)
}

// Validating token metadata that names a staking organisation looks the organisation up, and
// metadata that names a reward token reads that token: one query fee each, on top of the policy
// fee and the rows.
func TestEstimateChargesTheLookupsThatStakingMetadataCostsATokenCreation(t *testing.T) {
	create := func(org, reward bool) NativeFeeEstimate {
		return estimate(t, NativeFeeCreateToken, feeLocalnetConfig(), NativeFeeParams{
			EnvelopeBytes: 374, SymbolLength: 7, TokenInfoBytes: 374 - 100 - 58, HasStakingOrganisation: org, HasStakingRewardToken: reward,
		})
	}
	plain := create(false, false)
	if create(true, false).ExpectedGasBill-plain.ExpectedGasBill != 100_000 || create(false, true).ExpectedGasBill-plain.ExpectedGasBill != 100_000 {
		t.Fatalf("each staking key must add one query fee")
	}
	both := create(true, true)
	if both.ExpectedGasBill-plain.ExpectedGasBill != 200_000 || both.NewStorageQuanta != plain.NewStorageQuanta {
		t.Fatalf("both keys: %+v vs %+v", both, plain)
	}
}

// A settled CreateTokenSeries of 246 bytes with a `_i` in its metadata writes the series info, its
// supply and the meta-id lookup and returns the u32 series id.
func TestEstimateReproducesTheLocalnetCreateTokenSeriesBill(t *testing.T) {
	// As above, less the 8-byte token id that precedes the SeriesInfo in the Call arguments.
	got := estimate(t, NativeFeeCreateTokenSeries, feeLocalnetConfig(), NativeFeeParams{EnvelopeBytes: 246, SeriesInfoBytes: 246 - 100 - 58 - 8})
	if got.ExpectedGasBill != 25_063_250_000 || got.NewStorageQuanta != 3 {
		t.Fatalf("series creation = %+v", got)
	}
}

// Two settled deterministic Phantasma mints. The 182-byte public ROM was the token's first mint to
// that owner (fresh balance row, 5 quanta); the 3,083-byte one found the balance row in place and
// its canonical ROM alone took seven quanta (10 in total). Each instance pays the mint plus two
// query fees and returns 40 bytes after the 4-byte count.
//
// Both were minted into a UNIQUE series of a token whose supply row was in place, and every
// settled-bill case says both explicitly: the series mode and the supply row are chain state the
// message does not carry, so the calculator assumes the costlier reading of each when nobody tells
// it. Leaving either out here would compare the chain's receipt against a deliberate over-estimate.
func TestEstimateReproducesTheTwoLocalnetPhantasmaNftMintBills(t *testing.T) {
	small := estimate(t, NativeFeeMintPhantasmaNonFungible, feeLocalnetConfig(), NativeFeeParams{EnvelopeBytes: 413, TokenID: 9, ROMBytes: []int{182}, UniqueSeries: true, SupplyRowExists: true})
	expectEstimate(t, small, 115_800_000, 250_000, 5)
	large := estimate(t, NativeFeeMintPhantasmaNonFungible, feeLocalnetConfig(), NativeFeeParams{EnvelopeBytes: 3314, TokenID: 9, ROMBytes: []int{3083}, RecipientHoldsToken: true, UniqueSeries: true, SupplyRowExists: true})
	expectEstimate(t, large, 842_300_000, 500_000, 10)
}

// The same model at a different network's prices, including two 166-byte mints of the same size
// where only the first paid for the owner's balance row.
func TestEstimateReproducesTheFourTestnetPhantasmaNftMintBills(t *testing.T) {
	cases := []struct {
		envelope, rom int
		held          bool
		bill          uint64
		quanta        int
	}{
		{398, 167, false, 112_050_000, 5},
		{3298, 3067, true, 838_300_000, 10},
		{397, 166, false, 111_800_000, 5},
		{397, 166, true, 111_550_000, 4},
	}
	for _, tc := range cases {
		got := estimate(t, NativeFeeMintPhantasmaNonFungible, feeV2Config(), NativeFeeParams{
			EnvelopeBytes: tc.envelope, TokenID: 9, ROMBytes: []int{tc.rom}, RecipientHoldsToken: tc.held, UniqueSeries: true, SupplyRowExists: true,
		})
		if got.ExpectedGasBill != tc.bill || got.NewStorageQuanta != tc.quanta {
			t.Fatalf("mint %+v = %+v", tc, got)
		}
	}
}

// A sweep of settled mints across the quantum boundary (public ROM bytes -> quanta, the first mint
// also paying for the balance row): 268 -> 5, 968 -> 5, 1168 -> 6, 3068 -> 10, 5068 -> 13. 968 and
// 1168 straddle the 1024-byte boundary, which is where a wrong ROM model shows up.
func TestEstimateReproducesTheRomSizeSweepQuanta(t *testing.T) {
	sweep := []struct {
		rom    int
		held   bool
		quanta int
	}{{268, false, 5}, {968, true, 5}, {1168, true, 6}, {3068, true, 10}, {5068, true, 13}}
	for _, tc := range sweep {
		got := estimate(t, NativeFeeMintPhantasmaNonFungible, feeV2Config(), NativeFeeParams{EnvelopeBytes: 1000, ROMBytes: []int{tc.rom}, RecipientHoldsToken: tc.held, SupplyRowExists: true})
		if got.NewStorageQuanta != tc.quanta {
			t.Fatalf("ROM %d: quanta = %d, want %d", tc.rom, got.NewStorageQuanta, tc.quanta)
		}
	}
}

// Several instances in one transaction: the work units, the per-instance query fees, the call
// result bytes and the per-instance storage all scale with the count, while the recipient's balance
// row is paid for exactly once. A settled three-instance Phantasma mint of 75-byte public ROMs, 490
// signed bytes: 13 quanta are one balance row plus, per instance, one ROM row and the three fixed
// rows a deterministic mint writes.
func TestEstimateScalesAMultiInstancePhantasmaMintByItsInstanceCount(t *testing.T) {
	three := estimate(t, NativeFeeMintPhantasmaNonFungible, feeLocalnetConfig(), NativeFeeParams{EnvelopeBytes: 490, Count: 3, ROMBytes: []int{75}, UniqueSeries: true, SupplyRowExists: true})
	expectEstimate(t, three, 157_650_000, 650_000, 13)
	single := estimate(t, NativeFeeMintPhantasmaNonFungible, feeLocalnetConfig(), NativeFeeParams{EnvelopeBytes: 490, Count: 1, ROMBytes: []int{75}, UniqueSeries: true, SupplyRowExists: true})
	if single.NewStorageQuanta != 5 {
		t.Fatalf("single instance quanta = %d, want 5", single.NewStorageQuanta)
	}
}

// A duplicated series is read twice per instance rather than once - the mode check and the shared
// ROM each read the token info - and its supply is read once per series for the whole transaction,
// because the chain reuses the number it already read. The counts therefore scale differently and
// the model has to keep them apart.
func TestEstimateChargesADuplicatedSeriesThreeQueriesAnInstanceAndOneForTheSeries(t *testing.T) {
	shared := NativeFeeParams{EnvelopeBytes: 490, Count: 3, ROMBytes: []int{75}}
	oneSeries := estimate(t, NativeFeeMintPhantasmaNonFungible, feeLocalnetConfig(), shared)
	unique := shared
	unique.UniqueSeries = true
	uniqueBill := estimate(t, NativeFeeMintPhantasmaNonFungible, feeLocalnetConfig(), unique)
	// Three extra instance queries and one supply query over the unique-series bill.
	if oneSeries.ExpectedGasBill-uniqueBill.ExpectedGasBill != 40*10_000 {
		t.Fatalf("duplicated - unique = %d, want 400000", oneSeries.ExpectedGasBill-uniqueBill.ExpectedGasBill)
	}
	spread := shared
	spread.DistinctSeriesCount = 3
	threeSeries := estimate(t, NativeFeeMintPhantasmaNonFungible, feeLocalnetConfig(), spread)
	if threeSeries.ExpectedGasBill-oneSeries.ExpectedGasBill != 20*10_000 {
		t.Fatalf("three series - one series = %d, want 200000", threeSeries.ExpectedGasBill-oneSeries.ExpectedGasBill)
	}
	// A series count nobody could have minted is a bookkeeping error, not a price.
	impossible := shared
	impossible.DistinctSeriesCount = 4
	config := feeLocalnetConfig()
	if _, err := EstimateNativeFee(NativeFeeMintPhantasmaNonFungible, &config, impossible); err == nil || !strings.Contains(err.Error(), "DistinctSeriesCount") {
		t.Fatalf("expected a DistinctSeriesCount error, got %v", err)
	}
}

// A settled two-instance NFT transfer of 182 signed bytes: each instance deletes the owner's lookup
// row and creates the recipient's, so only the recipient's new balance row is billed, while the
// escrow ceiling still covers all three rows the transaction may create.
func TestEstimateScalesAMultiInstanceNftTransferByItsInstanceCount(t *testing.T) {
	got := estimate(t, NativeFeeTransferNonFungible, feeLocalnetConfig(), NativeFeeParams{EnvelopeBytes: 182, Count: 2, TokenID: 181})
	expectEstimate(t, got, 45_950_000, 150_000, 3)
	if got.DeletedStorageQuanta != 2 {
		t.Fatalf("deleted quanta = %d, want 2", got.DeletedStorageQuanta)
	}
}

// A settled RegisterName of a 10-character name, 213 signed bytes. Governance rows are free data,
// so the bill is the policy fee (10,000,000 KCAL >> 9) plus the envelope and nothing else.
func TestEstimateReproducesTheTestnetRegisterNameBill(t *testing.T) {
	got := estimate(t, NativeFeeRegisterName, feeV2Config(), NativeFeeParams{EnvelopeBytes: 213, NameLength: 10})
	expectEstimate(t, got, 195_312_553_250_000, 0, 0)
}

// A tiny v2 tx can never bill below the consensus floor; the offer must also respect the admission
// check maxGas >= minimumGasBill.
func TestEstimateAppliesTheMinimumBillFloor(t *testing.T) {
	config := feeV2Config()
	config.MinimumGasBill = 10_000_000_000
	got := estimate(t, NativeFeeTransferFungible, config, NativeFeeParams{EnvelopeBytes: 170, TokenID: 1})
	if got.ExpectedGasBill != 10_000_000_000 || got.MaxGas != 10_000_000_000 {
		t.Fatalf("floor not applied: %+v", got)
	}
}

// Facts about chain state that the message cannot carry are defaulted to the case that COSTS MORE,
// because the offer is spent against the real bill and a short one aborts the transaction while an
// over-offer is refunded. The zero value of every state fact is that reading; each case below fails
// if a default flips back.
func TestEstimateAssumesAPhantasmaSeriesIsDuplicatedUntilToldOtherwise(t *testing.T) {
	shared := NativeFeeParams{EnvelopeBytes: 490, Count: 3, ROMBytes: []int{75}}
	assumed := estimate(t, NativeFeeMintPhantasmaNonFungible, feeLocalnetConfig(), shared)
	unique := shared
	unique.UniqueSeries = true
	uniqueBill := estimate(t, NativeFeeMintPhantasmaNonFungible, feeLocalnetConfig(), unique)
	// Three extra instance queries plus one supply query: 40 units at this config's multiplier.
	if assumed.ExpectedGasBill-uniqueBill.ExpectedGasBill != 40*10_000 {
		t.Fatalf("the unstated series mode must price the duplicated reading")
	}
}

func TestEstimateAssumesAMintedRomCarriesAMetaIDWhichIsARowItMustEscrowFor(t *testing.T) {
	shared := NativeFeeParams{EnvelopeBytes: 300, TokenID: 97, ROMBytes: []int{64}}
	assumed := estimate(t, NativeFeeMintNonFungible, feeV2Config(), shared)
	without := shared
	without.RomWithoutMetaID = true
	withoutRow := estimate(t, NativeFeeMintNonFungible, feeV2Config(), without)
	if assumed.NewStorageQuanta != withoutRow.NewStorageQuanta+1 {
		t.Fatalf("the meta-id row must be assumed: %d vs %d", assumed.NewStorageQuanta, withoutRow.NewStorageQuanta)
	}
	// maxData is the one that has to be right: the chain aborts a transaction whose escrow exceeds
	// it, so a row assumed away is not an under-offer but a failed transaction.
	if assumed.MaxData-withoutRow.MaxData != feeV2Config().DataEscrowPerRow {
		t.Fatalf("the assumed row must move the ceiling by one row price")
	}
}

// Same flag, same default on a burn - it keeps the deleted rows mirroring what the mint wrote - but
// there it moves a reported number and nothing else. Deleted rows are refunded, MaxData covers only
// the rows an operation CREATES, and a burn always deletes more than it creates, so the block-data
// term floors at zero whichever way the flag goes. This pins both halves: the count follows the
// flag, the price does not.
func TestEstimateCountsABurnedMetaIDRowButDoesNotPriceOnIt(t *testing.T) {
	shared := NativeFeeParams{EnvelopeBytes: 300, TokenID: 97, ROMBytes: []int{64}}
	assumed := estimate(t, NativeFeeBurnNonFungible, feeV2Config(), shared)
	without := shared
	without.RomWithoutMetaID = true
	withoutRow := estimate(t, NativeFeeBurnNonFungible, feeV2Config(), without)
	if assumed.DeletedStorageQuanta != withoutRow.DeletedStorageQuanta+1 {
		t.Fatalf("the deleted count must follow the flag")
	}
	if assumed.FeeQuote != withoutRow.FeeQuote {
		t.Fatalf("the quote must not move with a burned meta-id row: %+v vs %+v", assumed.FeeQuote, withoutRow.FeeQuote)
	}
}

func TestEstimateAssumesACreatedSeriesCarriesAMetaIDWhichIsOneMoreRow(t *testing.T) {
	shared := NativeFeeParams{EnvelopeBytes: 300, SeriesInfoBytes: 100}
	assumed := estimate(t, NativeFeeCreateTokenSeries, feeV2Config(), shared)
	without := shared
	without.SeriesWithoutMetaID = true
	if assumed.NewStorageQuanta != estimate(t, NativeFeeCreateTokenSeries, feeV2Config(), without).NewStorageQuanta+1 {
		t.Fatalf("the series meta-id row must be assumed")
	}
}

// The supply row disappears when its balance reaches exactly zero - a limited token fully in
// circulation, an unlimited one with nothing outstanding - and the next mint or burn recreates it.
// Unstated, every mint and burn prices that recreation: one quantum in the bill and the escrow
// ceiling. Transfers never touch the row, and the chain's own gas and data tokens are free rows, so
// neither moves with the flag.
func TestEstimateAssumesTheSupplyRowMustBeRecreatedOnMintsAndBurns(t *testing.T) {
	kinds := []NativeFeeKind{NativeFeeMintFungible, NativeFeeBurnFungible, NativeFeeMintNonFungible, NativeFeeMintPhantasmaNonFungible, NativeFeeBurnNonFungible}
	for _, kind := range kinds {
		shared := NativeFeeParams{EnvelopeBytes: 300, TokenID: 97, ROMBytes: []int{64}}
		assumed := estimate(t, kind, feeV2Config(), shared)
		inPlace := shared
		inPlace.SupplyRowExists = true
		exact := estimate(t, kind, feeV2Config(), inPlace)
		if assumed.NewStorageQuanta != exact.NewStorageQuanta+1 || assumed.MaxData-exact.MaxData != feeV2Config().DataEscrowPerRow {
			t.Fatalf("%s: the supply row must be assumed: %+v vs %+v", kind, assumed, exact)
		}
		// An NFT burn deletes more quanta than it creates, so its block-data term floors at zero
		// either way and only the escrow ceiling moves; everywhere else the bill moves too.
		want := uint64(25 * 10_000)
		if kind == NativeFeeBurnNonFungible {
			want = 0
		}
		if assumed.ExpectedGasBill-exact.ExpectedGasBill != want {
			t.Fatalf("%s: bill difference = %d, want %d", kind, assumed.ExpectedGasBill-exact.ExpectedGasBill, want)
		}
	}

	transfer := NativeFeeParams{EnvelopeBytes: 300, TokenID: 97}
	withRow := transfer
	withRow.SupplyRowExists = true
	if estimate(t, NativeFeeTransferFungible, feeV2Config(), transfer) != estimate(t, NativeFeeTransferFungible, feeV2Config(), withRow) {
		t.Fatalf("a transfer must not move with the supply row")
	}
	gasToken := NativeFeeParams{EnvelopeBytes: 300, TokenID: 1}
	gasTokenRow := gasToken
	gasTokenRow.SupplyRowExists = true
	if estimate(t, NativeFeeBurnFungible, feeV2Config(), gasToken) != estimate(t, NativeFeeBurnFungible, feeV2Config(), gasTokenRow) {
		t.Fatalf("the gas token's supply row is free either way")
	}
}

func TestEstimateRequiresTheEnvelopeSizeUnderGasModelV2(t *testing.T) {
	config := feeV2Config()
	if _, err := EstimateNativeFee(NativeFeeTransferFungible, &config, NativeFeeParams{}); err == nil || !strings.Contains(err.Error(), "EnvelopeBytes is required") {
		t.Fatalf("expected an EnvelopeBytes error, got %v", err)
	}
}

// v1 transfer with an existing recipient row: bill is the pure work term 10 * 10000.
func TestEstimateV1BillsWorkOnlyForATransferToAnExistingRecipient(t *testing.T) {
	got := estimate(t, NativeFeeTransferFungible, feeV1Config(), NativeFeeParams{RecipientHoldsToken: true})
	// stdFee shape: 2x min offer + work + flat 1 KiB byte allowance.
	if got.ExpectedGasBill != 100_000 || got.MaxGas != 10*2+100_000+1024*250_000 || got.MaxData != 0 {
		t.Fatalf("v1 transfer = %+v", got)
	}
}

// v1 transfer default (worst case: 1 fresh row): the row quantum joins the byte fee and the escrow
// shows up in maxData at the v1 price.
func TestEstimateV1IncludesOneFreshRowByDefault(t *testing.T) {
	got := estimate(t, NativeFeeTransferFungible, feeV1Config(), NativeFeeParams{})
	if got.ExpectedGasBill != 100_000+250_000 || got.MaxData != 2 {
		t.Fatalf("v1 default transfer = %+v", got)
	}
}

// CreateToken under v1 charges unit-priced product fees through the multiplier; the 8-byte result
// and the rows are block data at the v1 byte price.
func TestEstimateV1PricesTokenCreationThroughTheMultiplier(t *testing.T) {
	got := estimate(t, NativeFeeCreateToken, feeV1Config(), NativeFeeParams{SymbolLength: 4, TokenInfoBytes: 200})
	work := uint64(10_000_000_000+1_250_000_000) * 10_000
	if got.ExpectedGasBill != work+(8+3)*250_000 {
		t.Fatalf("v1 create token = %d", got.ExpectedGasBill)
	}
}

// RegisterName halves the price per character after the first, under both models.
func TestEstimateHalvesTheNamePricePerCharacterUnderBothModels(t *testing.T) {
	v1 := estimate(t, NativeFeeRegisterName, feeV1Config(), NativeFeeParams{NameLength: 8})
	v2 := estimate(t, NativeFeeRegisterName, feeV2Config(), NativeFeeParams{NameLength: 8, EnvelopeBytes: 300})
	if v1.ExpectedGasBill != (10_000_000_000_000>>7)*10_000 {
		t.Fatalf("v1 name = %d", v1.ExpectedGasBill)
	}
	if v2.ExpectedGasBill != (100_000_000_000_000_000>>7)+300*25*10_000 {
		t.Fatalf("v2 name = %d", v2.ExpectedGasBill)
	}
}

// feeShift semantics: the chain clamps shifts >= 64 to a zero work delta; the estimator must match
// rather than undercharge/overcharge.
func TestEstimateZeroesScaledTermsOnAnOversizedFeeShift(t *testing.T) {
	config := feeV1Config()
	config.FeeShift = 64
	if got := estimate(t, NativeFeeTransferFungible, config, NativeFeeParams{RecipientHoldsToken: true}); got.ExpectedGasBill != 0 {
		t.Fatalf("expected bill = %d, want 0", got.ExpectedGasBill)
	}
}

// The Script kind budgets a generous VM unit allowance (default 5000 exceeds every script in
// mainnet history), event bytes and storage rows instead of pretending opcode costs are closed-form.
func TestEstimateBudgetsAVmAllowanceForScripts(t *testing.T) {
	got := estimate(t, NativeFeeScript, feeV2Config(), NativeFeeParams{EnvelopeBytes: 568})
	// (5000 vm units + (568 + 512 events + 4 rows) * 25) * 10000
	if got.ExpectedGasBill != (5000+1084*25)*10_000 || got.NewStorageQuanta != 4 {
		t.Fatalf("script budget = %+v", got)
	}
	stated := estimate(t, NativeFeeScript, feeV2Config(), NativeFeeParams{EnvelopeBytes: 568, ScriptUnitsAllowance: 100, ScriptEventBytes: 16, ScriptStorageQuanta: 1})
	if stated.ExpectedGasBill != (100+(568+16+1)*25)*10_000 || stated.NewStorageQuanta != 1 {
		t.Fatalf("stated script budget = %+v", stated)
	}
}

// Envelope arithmetic mirrors SignedTxMsg: native kinds append bare 64-byte signatures, call/script
// kinds append a length-prefixed 96-byte witness array. The witness count is always stated: a fee
// kind cannot tell a two-signature gas-payer transfer from its one-signature form.
func TestEnvelopeBytesForFollowsTheWitnessLayout(t *testing.T) {
	cases := []struct {
		kind    NativeFeeKind
		msgLen  int
		signers int
		want    int
	}{
		{NativeFeeTransferFungible, 150, 1, 150 + 64},
		{NativeFeeTransferFungible, 150, 2, 150 + 128},
		{NativeFeeCreateToken, 900, 1, 900 + 4 + 96},
		{NativeFeeScript, 500, 2, 500 + 4 + 192},
	}
	for _, tc := range cases {
		got, err := EnvelopeBytesFor(tc.kind, tc.msgLen, tc.signers)
		if err != nil || got != tc.want {
			t.Fatalf("EnvelopeBytesFor(%s, %d, %d) = %d, %v; want %d", tc.kind, tc.msgLen, tc.signers, got, err, tc.want)
		}
	}
	if _, err := EnvelopeBytesFor(NativeFeeScript, 500, -1); err == nil {
		t.Fatalf("a negative witness count must be refused")
	}
}

func TestStorageQuantaAndTheCanonicalRomSize(t *testing.T) {
	for rowBytes, want := range map[int]int{0: 0, 1024: 1, 1025: 2} {
		if got, err := StorageQuantaFor(rowBytes); err != nil || got != want {
			t.Fatalf("StorageQuantaFor(%d) = %d, %v; want %d", rowBytes, got, err, want)
		}
	}
	if got, err := PhantasmaCanonicalROMBytes(182); err != nil || got != 400 {
		t.Fatalf("PhantasmaCanonicalROMBytes(182) = %d, %v; want 400", got, err)
	}
	if _, err := StorageQuantaFor(-1); err == nil {
		t.Fatalf("a negative row size must be refused")
	}
}

// The chain's length-halved fee is defined up to 64 characters, and the calculator refuses to price
// anything longer. A 64-character name is the longest priceable one and must still price.
func TestEstimateRefusesToPriceANameOrSymbolPastTheLengthTheChainCanShift(t *testing.T) {
	config := feeV2Config()
	if longest := estimate(t, NativeFeeRegisterName, config, NativeFeeParams{EnvelopeBytes: 300, NameLength: 64}); longest.ExpectedGasBill == 0 {
		t.Fatalf("a 64-character name must price")
	}
	if _, err := EstimateNativeFee(NativeFeeRegisterName, &config, NativeFeeParams{EnvelopeBytes: 300, NameLength: 65}); err == nil || !strings.Contains(err.Error(), "cannot be priced offline") {
		t.Fatalf("a 65-character name must be refused, got %v", err)
	}
	if _, err := EstimateNativeFee(NativeFeeCreateToken, &config, NativeFeeParams{EnvelopeBytes: 300, SymbolLength: 65, TokenInfoBytes: 100}); err == nil || !strings.Contains(err.Error(), "cannot be priced offline") {
		t.Fatalf("a 65-character symbol must be refused, got %v", err)
	}
}

// Impossible inputs are rejected instead of quoting fees for txs the chain would never admit.
func TestEstimateRejectsInvalidInputs(t *testing.T) {
	v1 := feeV1Config()
	v2 := feeV2Config()
	if _, err := EstimateNativeFee(NativeFeeTransferFungible, &v1, NativeFeeParams{Count: -1}); err == nil {
		t.Fatalf("a negative count must be refused")
	}
	if _, err := EstimateNativeFee(NativeFeeRegisterName, &v1, NativeFeeParams{}); err == nil {
		t.Fatalf("RegisterName without NameLength must fail")
	}
	// MaxTokenSymbolLength is 10 on the v1 config.
	if _, err := EstimateNativeFee(NativeFeeCreateToken, &v1, NativeFeeParams{SymbolLength: 11}); err == nil {
		t.Fatalf("an oversized symbol must fail")
	}
	if _, err := EstimateNativeFee(NativeFeeMintNonFungible, &v2, NativeFeeParams{EnvelopeBytes: 300, Count: 2, ROMBytes: []int{10, 20, 30}}); err == nil || !strings.Contains(err.Error(), "one entry per instance") {
		t.Fatalf("a ROM list that does not match the count must fail, got %v", err)
	}
	if _, err := EstimateNativeFee(NativeFeeTransferFungible, nil, NativeFeeParams{}); err == nil {
		t.Fatalf("a nil config must fail")
	}
}
