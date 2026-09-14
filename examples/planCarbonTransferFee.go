package main

import (
	"fmt"
	"strings"

	"github.com/phantasma-io/phantasma-sdk-go/pkg/carbon"
	"github.com/phantasma-io/phantasma-sdk-go/pkg/rpc"
)

// planCarbonTransferFee builds a one-atom transfer of the chain's gas token from the wallet to the
// given address and prices it from the message, without signing or sending anything: the plan is
// what a wallet shows before asking for confirmation. Read-only - it costs nothing to run.
func planCarbonTransferFee(to string) {
	recipient, err := carbon.Bytes32FromPhantasmaAddressText(to)
	if err != nil {
		fmt.Println("Invalid destination address:", err)
		return
	}
	config, err := client.Fees().Config(rpcContext, false)
	if err != nil {
		fmt.Println("Reading the gas config failed:", err)
		return
	}
	msg := carbon.BuildTransferFungibleTx(carbon.TransferFungibleParams{
		From:    carbon.MustBytes32FromPublicKey(keyPair.PublicKey()),
		To:      recipient,
		TokenID: config.GasTokenID,
		Amount:  1,
	})
	// Every fact this plan needs is in the message: a gas-token transfer escrows no rows, so the
	// options stay empty. A plan of an ordinary token would state RecipientHoldsToken when known.
	plan, err := client.Fees().Plan(rpcContext, msg, rpc.PlanRequestOptions{})
	if err != nil {
		fmt.Println("Planning failed:", err)
		return
	}
	summary := carbon.SummarizeFeePlan(plan)
	operations := make([]string, len(plan.Kinds))
	for i, kind := range plan.Kinds {
		operations[i] = kind.String()
	}
	fmt.Printf("Operations: %s, signed size %d bytes\n", strings.Join(operations, ", "), plan.EnvelopeBytes)
	if plan.Exact {
		fmt.Printf("Gas bill: %s KCAL (offer %s KCAL)\n", summary.GasBill, summary.GasOffer)
	} else {
		fmt.Printf("Gas bill: up to %s KCAL (offer %s KCAL)\n", summary.GasBill, summary.GasOffer)
	}
	fmt.Printf("Storage deposit ceiling: %s SOUL (%d new rows)\n", summary.StorageCeiling, plan.NewStorageQuanta)
	fmt.Println("Nothing was signed or sent.")
}
