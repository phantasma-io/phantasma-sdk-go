package carbon

import (
	"strconv"

	"github.com/phantasma-io/phantasma-sdk-go/pkg/util"
)

// Decimals of the chain's gas and data tokens, which a fee plan is summarised in.
const (
	// KCALDecimals is the number of decimals of the gas token: 1 KCAL = 1e10 kcal-base.
	KCALDecimals = 10
	// SOULDecimals is the number of decimals of the data token: 1 SOUL = 1e8 atoms.
	SOULDecimals = 8
)

// FeePlanSummary is a fee plan in the units a person reads: KCAL for gas, SOUL for the storage deposit.
type FeePlanSummary struct {
	// GasBill is what the transaction will cost in gas, as a decimal amount.
	GasBill string
	// GasOffer is the gas offer written into the transaction; the difference to GasBill is refunded.
	GasOffer string
	// StorageCeiling is the storage deposit the transaction may take, as a decimal amount. It is
	// escrowed while the transaction settles and refunded when the rows it paid for are deleted; a
	// wallet shows it separately from the fee, as a refundable deposit.
	StorageCeiling string
}

// SummarizeFeePlan renders a plan for display in KCAL and SOUL.
func SummarizeFeePlan(plan FeePlan) FeePlanSummary {
	return SummarizeFeePlanWithDecimals(plan, KCALDecimals, SOULDecimals)
}

// SummarizeFeePlanWithDecimals renders a plan for display on a chain whose gas or data token has
// other decimals.
func SummarizeFeePlanWithDecimals(plan FeePlan, gasDecimals, dataDecimals int) FeePlanSummary {
	return FeePlanSummary{
		GasBill:        util.ConvertDecimalsEx(strconv.FormatUint(plan.ExpectedGasBill, 10), gasDecimals, "."),
		GasOffer:       util.ConvertDecimalsEx(strconv.FormatUint(plan.MaxGas, 10), gasDecimals, "."),
		StorageCeiling: util.ConvertDecimalsEx(strconv.FormatUint(plan.MaxData, 10), dataDecimals, "."),
	}
}
