package carbon

import "testing"

// A settled transfer of an ordinary token into a fresh holder - 0.004285 KCAL of gas and one row of
// 0.002 SOUL escrowed - is what a wallet must show, in those units.
func TestSummarizeFeePlanRendersThePlanInKcalAndSoul(t *testing.T) {
	owner := repeatedBytes32(0x11)
	msg := BuildTransferFungibleTx(TransferFungibleParams{From: owner, To: owner, TokenID: 97, Amount: 1})
	summary := SummarizeFeePlan(plan(t, msg, feeV2Config(), FeePlanOptions{}))
	want := FeePlanSummary{GasBill: "0.004285", GasOffer: "0.004285", StorageCeiling: "0.002"}
	if summary != want {
		t.Fatalf("summary = %+v, want %+v", summary, want)
	}
}

func TestSummarizeFeePlanTakesTheDecimalsOfAChainWhoseTokensDiffer(t *testing.T) {
	owner := repeatedBytes32(0x11)
	msg := BuildTransferFungibleTx(TransferFungibleParams{From: owner, To: owner, TokenID: 1, Amount: 1})
	summary := SummarizeFeePlanWithDecimals(plan(t, msg, feeV2Config(), FeePlanOptions{}), 8, 8)
	if summary.GasBill != "0.426" || summary.StorageCeiling != "0" {
		t.Fatalf("summary = %+v", summary)
	}
}
