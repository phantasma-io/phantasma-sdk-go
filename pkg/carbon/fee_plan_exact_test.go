package carbon

import (
	"testing"
)

// The Exact flag: whether the number a plan carries is a prediction of the settlement or an upper
// bound on it. A wallet reads this one field to choose between "0.0073 KCAL" and "up to 0.0073
// KCAL".

// TestPlanFeesSaysWhetherTheNumberIsAPredictionOrACeiling pins the Exact flag. A gas-token transfer
// is exact with nothing stated, because the chain's own rows are free and no state fact can move its
// price. An ordinary token's transfer is a ceiling until the recipient's row is stated.
func TestPlanFeesSaysWhetherTheNumberIsAPredictionOrACeiling(t *testing.T) {
	config := feeV2Config()
	payer, _ := planTestKeys(t)
	gasFrom := MustBytes32FromPublicKey(payer.PublicKey())
	to := coverageRecipient(t)

	gasToken := planTx(TxTypeTransferFungible, gasFrom, &TxMsgTransferFungible{To: to, TokenID: config.GasTokenID, Amount: 1})
	if got := plan(t, gasToken, config, FeePlanOptions{}); !got.Exact {
		t.Fatal("a gas-token transfer reads no state fact, so its plan is a prediction")
	}

	ordinary := planTx(TxTypeTransferFungible, gasFrom, &TxMsgTransferFungible{To: to, TokenID: 9, Amount: 1})
	if got := plan(t, ordinary, config, FeePlanOptions{}); got.Exact {
		t.Fatal("an unstated recipient row decides the price, so the plan is a ceiling")
	}
	if got := plan(t, ordinary, config, FeePlanOptions{RecipientHoldsToken: true}); !got.Exact {
		t.Fatal("with the recipient row stated the plan is a prediction")
	}

	// A budgeted part makes the whole plan a ceiling, whatever the facts say.
	script := planTx(TxTypePhantasma, gasFrom, &TxMsgPhantasma{Nexus: MustSmallString("main"), Chain: MustSmallString("main"), Script: []byte{1}})
	if got := plan(t, script, config, oneWitness); got.Exact {
		t.Fatal("a budgeted script is never a prediction")
	}
}
