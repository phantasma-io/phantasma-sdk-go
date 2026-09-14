package carbon

import (
	"testing"
)

// Batch pricing: the chain runs a CallMulti as a loop over one VM environment and one result
// buffer, so the plan is the sum of the parts with the envelope counted once. These tests pin that
// sum, where the infusions of a batch are counted, and the one call shape that cannot be priced
// from the message at all.

func coverageRecipient(t *testing.T) Bytes32 {
	t.Helper()
	_, owner := planTestKeys(t)
	return MustBytes32FromPublicKey(owner.PublicKey())
}

func burnCall(gasFrom Bytes32, tokenID uint64, instanceIDs ...uint64) TxMsg {
	return tokenCall(gasFrom, TokenMethodBurnNonFungible, &BurnNonFungibleArgs{TokenID: tokenID, From: gasFrom, InstanceIDs: instanceIDs})
}

// TestPlanFeesPricesABatchAsTheSumOfItsCallsWithOneEnvelope pins the batch model: the chain runs a
// CallMulti as a loop over one VM environment and one result buffer, so the bill is the sum of the
// parts with the envelope counted once, and never a flat script budget.
func TestPlanFeesPricesABatchAsTheSumOfItsCallsWithOneEnvelope(t *testing.T) {
	config := feeV2Config()
	payer, _ := planTestKeys(t)
	gasFrom := MustBytes32FromPublicKey(payer.PublicKey())
	single := burnCall(gasFrom, 9, 1)
	batch := planTx(TxTypeCallMulti, gasFrom, &TxMsgCallMulti{Calls: []TxMsgCall{
		*single.Msg.(*TxMsgCall),
		*burnCall(gasFrom, 9, 2).Msg.(*TxMsgCall),
	}})
	options := FeePlanOptions{WitnessCount: 1, Infusions: []InfusedAsset{}}
	one := plan(t, single, config, options)
	two := plan(t, batch, config, options)
	if len(two.Kinds) != 2 || two.Kinds[0] != NativeFeeBurnNonFungible || two.Kinds[1] != NativeFeeBurnNonFungible {
		t.Fatalf("a batch of two burns planned %v", two.Kinds)
	}
	// Each burn charges one transfer and two queries, which is 30 work units at the live prices. The
	// rest of the difference is the envelope, which grows by the second call and is billed once.
	envelopeGrowth := two.EnvelopeBytes - one.EnvelopeBytes
	want := one.ExpectedGasBill + planBill(30, envelopeGrowth, 0) - planBill(0, 0, 0)
	if two.ExpectedGasBill != want {
		t.Fatalf("batch bill %d, want %d", two.ExpectedGasBill, want)
	}
}

// TestPlanFeesPricesWhatTheBatchGivesBackOnce pins where the infusions of a batch are counted. The
// returns cost the same wherever they sit, so the first burn takes the whole list and the burns
// after it take none; counting them per burn would multiply the return of one NFT by the batch size.
func TestPlanFeesPricesWhatTheBatchGivesBackOnce(t *testing.T) {
	config := feeV2Config()
	payer, _ := planTestKeys(t)
	gasFrom := MustBytes32FromPublicKey(payer.PublicKey())
	batch := planTx(TxTypeCallMulti, gasFrom, &TxMsgCallMulti{Calls: []TxMsgCall{
		*burnCall(gasFrom, 9, 1).Msg.(*TxMsgCall),
		*burnCall(gasFrom, 9, 2).Msg.(*TxMsgCall),
	}})
	empty := plan(t, batch, config, FeePlanOptions{WitnessCount: 1, Infusions: []InfusedAsset{}})
	returned := plan(t, batch, config, FeePlanOptions{WitnessCount: 1, Infusions: []InfusedAsset{{TokenID: 7}}})
	// One returned fungible token costs one transfer plus one owner-lookup query, which is 20 work
	// units at these prices. Counting it per burn would double it.
	if returned.ExpectedGasBill-empty.ExpectedGasBill != 20*10_000 {
		t.Fatalf("one returned asset cost %d", returned.ExpectedGasBill-empty.ExpectedGasBill)
	}
	if returned.MaxData-empty.MaxData != config.DataEscrowPerRow {
		t.Fatalf("one returned asset escrowed %d rows", (returned.MaxData-empty.MaxData)/config.DataEscrowPerRow)
	}
}

// TestBurnedInstancesNamesEveryInstanceAMessageBurns pins the helper a planner with a chain uses to
// find the addresses it must read. It answers for the native burns, for a burn call, and for every
// burn inside a batch, and it answers with nothing for a message that burns nothing.
func TestBurnedInstancesNamesEveryInstanceAMessageBurns(t *testing.T) {
	payer, _ := planTestKeys(t)
	gasFrom := MustBytes32FromPublicKey(payer.PublicKey())
	native := planTx(TxTypeBurnNonFungible, gasFrom, &TxMsgBurnNonFungible{TokenID: 9, InstanceID: 4})
	if got := BurnedInstances(native); len(got) != 1 || got[0] != (BurnedInstance{TokenID: 9, InstanceID: 4}) {
		t.Fatalf("native burn named %v", got)
	}
	batch := planTx(TxTypeCallMulti, gasFrom, &TxMsgCallMulti{Calls: []TxMsgCall{
		*burnCall(gasFrom, 9, 1, 2).Msg.(*TxMsgCall),
		*tokenCall(gasFrom, TokenMethodBurnFungible, &BurnFungibleArgs{TokenID: 9, From: gasFrom, Amount: IntXFromInt64(1)}).Msg.(*TxMsgCall),
		*burnCall(gasFrom, 5, 3).Msg.(*TxMsgCall),
	}})
	got := BurnedInstances(batch)
	want := []BurnedInstance{{9, 1}, {9, 2}, {5, 3}}
	if len(got) != len(want) {
		t.Fatalf("batch named %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("batch named %v, want %v", got, want)
		}
	}
	transfer := planTx(TxTypeTransferFungible, gasFrom, &TxMsgTransferFungible{To: gasFrom, TokenID: 9, Amount: 1})
	if got := BurnedInstances(transfer); len(got) != 0 {
		t.Fatalf("a transfer burns nothing, got %v", got)
	}
}

// TestPlanFeesBudgetsACallThatBuildsItsArgumentsAtExecutionTime pins the one call shape that cannot
// be priced from the message: its arguments are assembled from the results of earlier calls, so
// there is nothing to read them from yet.
func TestPlanFeesBudgetsACallThatBuildsItsArgumentsAtExecutionTime(t *testing.T) {
	config := feeV2Config()
	payer, _ := planTestKeys(t)
	gasFrom := MustBytes32FromPublicKey(payer.PublicKey())
	sectioned := planTx(TxTypeCall, gasFrom, &TxMsgCall{
		ModuleID: uint32(ModuleIDToken),
		MethodID: uint32(TokenMethodBurnFungible),
		Sections: &MsgCallArgSections{Sections: []CallArgSection{{RegisterOffset: -1}}},
	})
	if got := plan(t, sectioned, config, oneWitness); onlyKind(t, got) != NativeFeeScript {
		t.Fatalf("a sectioned call planned %s", got.Kinds[0])
	}
}
