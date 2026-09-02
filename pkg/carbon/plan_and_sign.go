package carbon

import "github.com/phantasma-io/phantasma-sdk-go/pkg/cryptography"

// PlanAndSignOptions are the options of the Build...TxAndSign conveniences: how to plan the fee, or
// what to write instead.
type PlanAndSignOptions struct {
	FeePlanOptions
	TxLimits
}

// PlanAndSignWithKeys plans a freshly built message against config and signs it with in-memory
// keys. A message whose MaxGas the caller already fixed is signed as it is.
//
// This is the function behind every Build...TxAndSign helper. A wallet with an external signer plans
// with PlanFees and signs with SignTxMsgWith.
func PlanAndSignWithKeys(msg TxMsg, keys []cryptography.KeyPair, config *GasConfig, options PlanAndSignOptions) ([]byte, error) {
	// Whether the fee is already settled is read from the MESSAGE. The builders write the caller's
	// limits into it, so the message is the one place that is right for every helper.
	// PhantasmaRPC.SendTransaction follows the same rule.
	if msg.MaxGas != 0 {
		return SignAndSerializeTxMsg(msg, keys...)
	}
	// Only the witness-array types take their witness count from the caller, and these keys are
	// that caller's answer; for every other type the message fixes its own slots and one key may
	// fill two of them, so passing a count would contradict the message.
	planOptions := options.FeePlanOptions
	if _, fixed := RequiredWitnesses(msg); !fixed && planOptions.WitnessCount == 0 {
		planOptions.WitnessCount = len(keys)
	}
	plan, err := PlanFees(msg, config, planOptions)
	if err != nil {
		return nil, err
	}
	return SignAndSerializeTxMsg(plan.Apply(msg), keys...)
}
