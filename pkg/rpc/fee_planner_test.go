package rpc

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/phantasma-io/phantasma-sdk-go/pkg/carbon"
	"github.com/phantasma-io/phantasma-sdk-go/pkg/cryptography"
	resp "github.com/phantasma-io/phantasma-sdk-go/pkg/rpc/response"
	"github.com/stretchr/testify/require"
)

// The getGasConfig response of the mainnet gas-model-v2 configuration (special resolution #79).
const mainnetGasConfigJSON = `{
  "gasModelVersion": 2,
  "blockRateTarget": 2000,
  "expiryWindow": 3600000,
  "unitsPerBlockDataByte": 25,
  "gasConfig": {
    "version": 1,
    "maxNameLength": 255,
    "maxTokenSymbolLength": 255,
    "feeShift": 0,
    "maxStructureSize": 1048576,
    "feeMultiplier": "10000",
    "gasTokenId": "1",
    "dataTokenId": "2",
    "minimumGasOffer": "10",
    "dataEscrowPerRow": "200000",
    "gasFeeTransfer": "10",
    "gasFeeQuery": "10",
    "gasFeeCreateTokenBase": "10000000000",
    "gasFeeCreateTokenSymbol": "10000000000",
    "gasFeeCreateTokenSeries": "2500000000",
    "gasFeePerByte": "250000",
    "gasFeeRegisterName": "10000000000000",
    "gasBurnRatioMul": "1",
    "gasBurnRatioShift": 0,
    "minimumGasBill": "10000000",
    "gasProducerRatioMul": "0",
    "gasProducerRatioShift": 0,
    "gasDappRatioMul": "0",
    "gasDappRatioShift": 0,
    "policyFeeCreateTokenBase": "100000000000000",
    "policyFeeCreateTokenSymbol": "100000000000000",
    "policyFeeCreateTokenSeries": "25000000000000",
    "policyFeeRegisterName": "100000000000000000",
    "legacyDataEscrowPerRow": "2"
  }
}`

func mainnetGasConfigResult(t *testing.T) resp.GasConfigResult {
	t.Helper()
	var result resp.GasConfigResult
	require.NoError(t, json.Unmarshal([]byte(mainnetGasConfigJSON), &result))
	return result
}

// stubGasConfigSource answers getGasConfig with the mainnet configuration and counts the reads.
type stubGasConfigSource struct {
	t     *testing.T
	calls int
}

func (s *stubGasConfigSource) GetGasConfig(context.Context) (resp.GasConfigResult, error) {
	s.calls++
	return mainnetGasConfigResult(s.t), nil
}

// holdingsSource also knows what NFTs hold, the way a PhantasmaRPC does. It records the instances
// it was asked about, because a batch must read one address per burned instance.
type holdingsSource struct {
	stubGasConfigSource
	infusionReads int
	asked         []carbon.BurnedInstance
	holdings      []carbon.InfusedAsset
}

func (s *holdingsSource) InfusedAssets(_ context.Context, tokenID, instanceID uint64) ([]carbon.InfusedAsset, error) {
	s.infusionReads++
	s.asked = append(s.asked, carbon.BurnedInstance{TokenID: tokenID, InstanceID: instanceID})
	return s.holdings, nil
}

func plannerTestKey(t *testing.T) cryptography.PhantasmaKeys {
	t.Helper()
	keys, err := cryptography.FromWIF("KwPpBSByydVKqStGHAnZzQofCqhDmD2bfRgc9BmZqM3ZmsdWJw4d")
	require.NoError(t, err)
	return keys
}

func kcalTransfer(t *testing.T) carbon.TxMsg {
	pub := carbon.MustBytes32(plannerTestKey(t).PublicKey())
	return carbon.BuildTransferFungibleTx(carbon.TransferFungibleParams{From: pub, To: pub, TokenID: 1, Amount: 10_000_000, TxLimits: carbon.TxLimits{Expiry: 1_787_000_000_000}})
}

func nftBurn(t *testing.T) carbon.TxMsg {
	pub := carbon.MustBytes32(plannerTestKey(t).PublicKey())
	return carbon.BuildBurnNonFungibleTx(carbon.BurnNonFungibleParams{From: pub, TokenID: 9, InstanceID: 5, TxLimits: carbon.TxLimits{Expiry: 1_787_000_000_000}})
}

func TestFeePlannerReadsTheGasConfigOnceAndPricesMessagesWithIt(t *testing.T) {
	source := &stubGasConfigSource{t: t}
	planner := NewFeePlanner(source, FeePlannerOptions{})

	first, err := planner.Plan(context.Background(), kcalTransfer(t), PlanRequestOptions{})
	require.NoError(t, err)
	second, err := planner.Plan(context.Background(), kcalTransfer(t), PlanRequestOptions{})
	require.NoError(t, err)
	require.Equal(t, uint64(42_600_000), first.ExpectedGasBill)
	require.Equal(t, uint64(42_600_000), second.MaxGas)
	require.Equal(t, 1, source.calls)

	params, err := planner.ChainParams(context.Background(), false)
	require.NoError(t, err)
	require.Equal(t, ChainFeeParams{ExpiryWindow: time.Hour, BlockRateTarget: 2 * time.Second, GasModelVersion: 2}, params)
	require.Equal(t, 1, source.calls)
}

func TestFeePlannerReadsTheConfigAgainWhenAskedWhenInvalidatedAndWhenTheCacheExpires(t *testing.T) {
	source := &stubGasConfigSource{t: t}
	planner := NewFeePlanner(source, FeePlannerOptions{ConfigTTL: time.Second})
	now := time.Date(2026, 8, 28, 12, 0, 0, 0, time.UTC)
	planner.now = func() time.Time { return now }

	_, err := planner.Config(context.Background(), false)
	require.NoError(t, err)
	_, err = planner.Config(context.Background(), false)
	require.NoError(t, err)
	require.Equal(t, 1, source.calls)

	_, err = planner.Plan(context.Background(), kcalTransfer(t), PlanRequestOptions{RefreshConfig: true})
	require.NoError(t, err)
	require.Equal(t, 2, source.calls)

	planner.Invalidate()
	_, err = planner.Config(context.Background(), false)
	require.NoError(t, err)
	require.Equal(t, 3, source.calls)

	now = now.Add(2 * time.Second)
	_, err = planner.Config(context.Background(), false)
	require.NoError(t, err)
	require.Equal(t, 4, source.calls)
}

func TestFeePlannerPlansAgainstAConfigTheCallerHoldsWithoutTouchingTheSource(t *testing.T) {
	source := &stubGasConfigSource{t: t}
	planner := NewFeePlanner(source, FeePlannerOptions{})
	config, err := planner.Config(context.Background(), false)
	require.NoError(t, err)
	plan, err := planner.PlanWith(&config, kcalTransfer(t), carbon.FeePlanOptions{})
	require.NoError(t, err)
	require.Equal(t, uint64(42_600_000), plan.ExpectedGasBill)
	require.Equal(t, 1, source.calls)
}

// A burn is planned for what the NFT holds: read from the source unless the caller stated it.
func TestFeePlannerReadsWhatABurnedNftHoldsUnlessTheCallerStatesIt(t *testing.T) {
	source := &holdingsSource{stubGasConfigSource: stubGasConfigSource{t: t}, holdings: []carbon.InfusedAsset{{TokenID: 1}, {TokenID: 97}}}
	planner := NewFeePlanner(source, FeePlannerOptions{})

	read, err := planner.Plan(context.Background(), nftBurn(t), PlanRequestOptions{})
	require.NoError(t, err)
	require.Equal(t, 1, source.infusionReads)
	config, err := planner.Config(context.Background(), false)
	require.NoError(t, err)
	stated, err := planner.PlanWith(&config, nftBurn(t), carbon.FeePlanOptions{Infusions: source.holdings})
	require.NoError(t, err)
	require.Equal(t, stated.ExpectedGasBill, read.ExpectedGasBill)

	empty, err := planner.Plan(context.Background(), nftBurn(t), PlanRequestOptions{FeePlanOptions: carbon.FeePlanOptions{Infusions: []carbon.InfusedAsset{}}})
	require.NoError(t, err)
	require.Equal(t, 1, source.infusionReads)
	require.Equal(t, uint64(40*10_000), read.ExpectedGasBill-empty.ExpectedGasBill)

	// A source that cannot read holdings still plans everything but an unstated burn.
	blind := NewFeePlanner(&stubGasConfigSource{t: t}, FeePlannerOptions{})
	transfer, err := blind.Plan(context.Background(), kcalTransfer(t), PlanRequestOptions{})
	require.NoError(t, err)
	require.Equal(t, uint64(42_600_000), transfer.ExpectedGasBill)
	_, err = blind.Plan(context.Background(), nftBurn(t), PlanRequestOptions{})
	require.Error(t, err)
	require.True(t, strings.Contains(err.Error(), "Infusions"), err.Error())
}

func TestFeePlannerIsOwnedByTheClientOnePerClient(t *testing.T) {
	api := NewRPC("http://127.0.0.1:1/rpc")
	other := NewRPC("http://127.0.0.1:2/rpc")
	require.NotNil(t, api.Fees())
	require.Same(t, api.Fees(), api.Fees())
	require.NotSame(t, api.Fees(), other.Fees())
	copied := api
	require.Same(t, api.Fees(), copied.Fees())
}

// A batch of burns is planned for what EVERY burned NFT holds. The planner reads one address per
// instance, because the fee follows each returned asset separately, and it hands the union to the
// pure planner.
func TestFeePlannerReadsOneAddressPerBurnedInstanceOfABatch(t *testing.T) {
	source := &holdingsSource{stubGasConfigSource: stubGasConfigSource{t: t}, holdings: []carbon.InfusedAsset{{TokenID: 1}}}
	planner := NewFeePlanner(source, FeePlannerOptions{})
	pub := carbon.MustBytes32(plannerTestKey(t).PublicKey())
	burn := func(tokenID uint64, instanceIDs ...uint64) carbon.TxMsgCall {
		return carbon.TxMsgCall{
			ModuleID: uint32(carbon.ModuleIDToken),
			MethodID: uint32(carbon.TokenMethodBurnNonFungible),
			Args:     carbon.Serialize(&carbon.BurnNonFungibleArgs{TokenID: tokenID, From: pub, InstanceIDs: instanceIDs}),
		}
	}
	batch := carbon.TxMsg{
		Type:    carbon.TxTypeCallMulti,
		Expiry:  1_787_000_000_000,
		GasFrom: pub,
		Payload: carbon.MustSmallString(""),
		Msg:     &carbon.TxMsgCallMulti{Calls: []carbon.TxMsgCall{burn(9, 1, 2), burn(5, 3)}},
	}

	plan, err := planner.Plan(context.Background(), batch, PlanRequestOptions{FeePlanOptions: carbon.FeePlanOptions{WitnessCount: 1}})
	require.NoError(t, err)
	require.Equal(t, 3, source.infusionReads)
	require.Equal(t, []carbon.BurnedInstance{{TokenID: 9, InstanceID: 1}, {TokenID: 9, InstanceID: 2}, {TokenID: 5, InstanceID: 3}}, source.asked)
	require.Equal(t, []carbon.NativeFeeKind{carbon.NativeFeeBurnNonFungible, carbon.NativeFeeBurnNonFungible}, plan.Kinds)

	// The three returned assets are priced once for the batch, on its first burn: one transfer plus
	// one owner-lookup query each, which is 20 work units apiece.
	config, err := planner.Config(context.Background(), false)
	require.NoError(t, err)
	empty, err := planner.PlanWith(&config, batch, carbon.FeePlanOptions{WitnessCount: 1, Infusions: []carbon.InfusedAsset{}})
	require.NoError(t, err)
	require.Equal(t, uint64(3*20*10_000), plan.ExpectedGasBill-empty.ExpectedGasBill)
}
