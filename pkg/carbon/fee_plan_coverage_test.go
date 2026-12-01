package carbon

import (
	"testing"
)

// Coverage of the planner's input space. The closure is taken over what the planner ACCEPTS, not
// over what the chain models: every message type, every fee kind and every modelled call method
// needs a decision here. The live matrix runs against one chain and one build; these tables are what fail on a laptop the moment a branch
// appears with no decision behind it.
//
// Three closures, because no two of them can see the third. A message type says nothing about which
// call method a Call carries, and a call method that maps to an existing fee kind adds nothing to
// the kinds a run has seen. A Script entry in either table is a decision that had to be written
// down, never a default nobody chose.

// typeCase is one row of the message-type table: the type it declares, a message of that type, and
// the operations the planner makes of it. A nil kinds slice says the planner refuses the type.
type typeCase struct {
	txType TxType
	msg    TxMsg
	kinds  []NativeFeeKind
}

func typeCases(t *testing.T) []typeCase {
	t.Helper()
	payer, _ := planTestKeys(t)
	gasFrom := MustBytes32FromPublicKey(payer.PublicKey())
	to := coverageRecipient(t)
	call := tokenCall(gasFrom, TokenMethodBurnFungible, &BurnFungibleArgs{TokenID: 9, From: gasFrom, Amount: IntXFromInt64(1)})
	return []typeCase{
		{TxTypeCall, call, []NativeFeeKind{NativeFeeBurnFungible}},
		{TxTypeCallMulti, planTx(TxTypeCallMulti, gasFrom, &TxMsgCallMulti{Calls: []TxMsgCall{
			*call.Msg.(*TxMsgCall), *call.Msg.(*TxMsgCall),
		}}), []NativeFeeKind{NativeFeeBurnFungible, NativeFeeBurnFungible}},
		// A Trade packs its operations into named arrays and not into calls. Nothing reads them yet,
		// so it takes the script budget, and that is a decision rather than an omission.
		{TxTypeTrade, planTx(TxTypeTrade, gasFrom, &TxMsgTrade{
			TransferF: []TxMsgTransferFungibleGasPayer{},
			TransferN: []TxMsgTransferNonFungibleSingleGasPayer{},
			MintF:     []TxMsgMintFungible{},
			BurnF:     []TxMsgBurnFungibleGasPayer{},
			MintN:     []TxMsgMintNonFungible{},
			BurnN:     []TxMsgBurnNonFungibleGasPayer{},
		}), []NativeFeeKind{NativeFeeScript}},
		{TxTypeTransferFungible, planTx(TxTypeTransferFungible, gasFrom, &TxMsgTransferFungible{To: to, TokenID: 9, Amount: 1}),
			[]NativeFeeKind{NativeFeeTransferFungible}},
		{TxTypeTransferFungibleGasPayer, planTx(TxTypeTransferFungibleGasPayer, gasFrom, &TxMsgTransferFungibleGasPayer{To: to, From: to, TokenID: 9, Amount: 1}),
			[]NativeFeeKind{NativeFeeTransferFungible}},
		{TxTypeTransferNonFungibleSingle, planTx(TxTypeTransferNonFungibleSingle, gasFrom, &TxMsgTransferNonFungibleSingle{To: to, TokenID: 9, InstanceID: 1}),
			[]NativeFeeKind{NativeFeeTransferNonFungible}},
		{TxTypeTransferNonFungibleSingleGasPayer, planTx(TxTypeTransferNonFungibleSingleGasPayer, gasFrom, &TxMsgTransferNonFungibleSingleGasPayer{To: to, From: to, TokenID: 9, InstanceID: 1}),
			[]NativeFeeKind{NativeFeeTransferNonFungible}},
		{TxTypeTransferNonFungibleMulti, planTx(TxTypeTransferNonFungibleMulti, gasFrom, &TxMsgTransferNonFungibleMulti{To: to, TokenID: 9, InstanceIDs: []uint64{1, 2}}),
			[]NativeFeeKind{NativeFeeTransferNonFungible}},
		{TxTypeTransferNonFungibleMultiGasPayer, planTx(TxTypeTransferNonFungibleMultiGasPayer, gasFrom, &TxMsgTransferNonFungibleMultiGasPayer{To: to, From: to, TokenID: 9, InstanceIDs: []uint64{1, 2}}),
			[]NativeFeeKind{NativeFeeTransferNonFungible}},
		{TxTypeMintFungible, planTx(TxTypeMintFungible, gasFrom, &TxMsgMintFungible{TokenID: 9, To: to, Amount: IntXFromInt64(1)}),
			[]NativeFeeKind{NativeFeeMintFungible}},
		{TxTypeBurnFungible, planTx(TxTypeBurnFungible, gasFrom, &TxMsgBurnFungible{TokenID: 9, Amount: IntXFromInt64(1)}),
			[]NativeFeeKind{NativeFeeBurnFungible}},
		{TxTypeBurnFungibleGasPayer, planTx(TxTypeBurnFungibleGasPayer, gasFrom, &TxMsgBurnFungibleGasPayer{TokenID: 9, From: to, Amount: IntXFromInt64(1)}),
			[]NativeFeeKind{NativeFeeBurnFungible}},
		{TxTypeMintNonFungible, planTx(TxTypeMintNonFungible, gasFrom, &TxMsgMintNonFungible{TokenID: 9, To: to, SeriesID: 1, ROM: make([]byte, 8), RAM: []byte{}}),
			[]NativeFeeKind{NativeFeeMintNonFungible}},
		{TxTypeBurnNonFungible, planTx(TxTypeBurnNonFungible, gasFrom, &TxMsgBurnNonFungible{TokenID: 9, InstanceID: 1}),
			[]NativeFeeKind{NativeFeeBurnNonFungible}},
		{TxTypeBurnNonFungibleGasPayer, planTx(TxTypeBurnNonFungibleGasPayer, gasFrom, &TxMsgBurnNonFungibleGasPayer{TokenID: 9, From: to, InstanceID: 1}),
			[]NativeFeeKind{NativeFeeBurnNonFungible}},
		{TxTypePhantasma, planTx(TxTypePhantasma, gasFrom, &TxMsgPhantasma{Nexus: MustSmallString("main"), Chain: MustSmallString("main"), Script: []byte{1, 2, 3}}),
			[]NativeFeeKind{NativeFeeScript}},
		// A raw Phantasma transaction carries a foreign envelope the planner cannot size or read, so
		// it is refused instead of budgeted.
		{TxTypePhantasmaRaw, planTx(TxTypePhantasmaRaw, gasFrom, &TxMsgPhantasmaRaw{Transaction: []byte{1, 2, 3}}), nil},
	}
}

// TestPlanFeesOverEveryTransactionType names every TxType the SDK carries and what the planner makes
// of it, and fails when the table stops being exhaustive. A new transaction type therefore fails
// this test until someone states its fee.
func TestPlanFeesOverEveryTransactionType(t *testing.T) {
	config := feeV2Config()
	cases := typeCases(t)
	seen := map[TxType]bool{}
	for _, c := range cases {
		if seen[c.txType] {
			t.Fatalf("%s is in the table twice", c.txType)
		}
		seen[c.txType] = true
		// The row must plan the type it declares, or the exhaustiveness check below means nothing.
		if c.msg.Type != c.txType {
			t.Fatalf("%s row carries a %s message", c.txType, c.msg.Type)
		}
		// Only the witness-array types take a count from the caller. Every other type fixes its own
		// witness set in the message, and a count that disagrees with it is refused.
		options := FeePlanOptions{Infusions: []InfusedAsset{}}
		if _, fixed := RequiredWitnesses(c.msg); !fixed {
			options.WitnessCount = 1
		}
		got, err := PlanFees(c.msg, &config, options)
		if c.kinds == nil {
			if err == nil {
				t.Fatalf("%s must be refused, got %v", c.txType, got.Kinds)
			}
			continue
		}
		if err != nil {
			t.Fatalf("%s: %v", c.txType, err)
		}
		if len(got.Kinds) != len(c.kinds) {
			t.Fatalf("%s planned %v, want %v", c.txType, got.Kinds, c.kinds)
		}
		for i := range c.kinds {
			if got.Kinds[i] != c.kinds[i] {
				t.Fatalf("%s planned %v, want %v", c.txType, got.Kinds, c.kinds)
			}
		}
	}
	// The type is one byte on the wire, so the loop walks all 256 values, and every type the SDK
	// reads needs a row. So a new type cannot be added without one.
	for raw := 0; raw <= 0xFF; raw++ {
		txType := TxType(raw)
		if readsTxType(txType) && !seen[txType] {
			t.Fatalf("%s has no row: state what the planner makes of it", txType)
		}
	}
}

// readsTxType reports whether the SDK reads a message of this type. newPayloadForType has a payload
// for each such type and panics for any other.
func readsTxType(txType TxType) (reads bool) {
	defer func() {
		if recover() != nil {
			reads = false
		}
	}()
	newPayloadForType(txType)
	return true
}

// methodCase is one row of a module-method table: the method, the arguments a caller would send,
// and the operation the planner makes of the call.
type methodCase struct {
	method uint32
	args   []byte
	kind   NativeFeeKind
}

// probeArgs are arbitrary bytes. A method the planner does not model reads none of its arguments,
// so these are enough for it; a modelled method would fail to read them, which is what makes the
// distinction visible.
var probeArgs = []byte{1, 2, 3, 4, 5, 6, 7, 8}

func tokenMethodCases(t *testing.T) []methodCase {
	t.Helper()
	payer, _ := planTestKeys(t)
	gasFrom := MustBytes32FromPublicKey(payer.PublicKey())
	to := coverageRecipient(t)
	info := planTokenInfo(t, gasFrom, false, nil)
	named := []methodCase{
		{uint32(TokenMethodTransferFungible), Serialize(&TransferFungibleArgs{To: to, From: gasFrom, TokenID: 9, Amount: IntXFromInt64(1)}), NativeFeeTransferFungible},
		{uint32(TokenMethodTransferNonFungible), Serialize(&TransferNonFungibleArgs{To: to, From: gasFrom, TokenID: 9, InstanceIDs: []uint64{1}}), NativeFeeTransferNonFungible},
		{uint32(TokenMethodCreateToken), Serialize(&info), NativeFeeCreateToken},
		{uint32(TokenMethodMintFungible), Serialize(&MintFungibleArgs{TokenID: 9, To: to, Amount: IntXFromInt64(1)}), NativeFeeMintFungible},
		{uint32(TokenMethodBurnFungible), Serialize(&BurnFungibleArgs{TokenID: 9, From: gasFrom, Amount: IntXFromInt64(1)}), NativeFeeBurnFungible},
		{uint32(TokenMethodCreateTokenSeries), Serialize(&CreateTokenSeriesArgs{TokenID: 9, Info: seriesInfoForCoverage()}), NativeFeeCreateTokenSeries},
		{uint32(TokenMethodBurnNonFungible), Serialize(&BurnNonFungibleArgs{TokenID: 9, From: gasFrom, InstanceIDs: []uint64{1}}), NativeFeeBurnNonFungible},
		{uint32(TokenMethodMintPhantasmaNonFungible), Serialize(&MintPhantasmaNonFungibleArgs{TokenID: 9, Address: to, Tokens: []PhantasmaNFTMintInfo{phantasmaMintInfo(1, 8)}}), NativeFeeMintPhantasmaNonFungible},
		// The planner has no formula for UpdateTokenMetadata and prices it with the script budget.
		// The SDK builds this call itself (BuildUpdateTokenMetadataTx), so the decision is written
		// out here, with the arguments that builder sends.
		{uint32(TokenMethodUpdateTokenMetadata), Serialize(&UpdateTokenMetadataArgs{TokenID: 9, Metadata: BuildContractSealUpdate()}), NativeFeeScript},
	}
	// Every other method of the module is budgeted. TokenMethodMintNonFungible is among them on
	// purpose: the chain refuses an explicit NFT mint where governance has not allowed
	// caller-supplied ROM ids, whichever way it arrives, so there is nothing to price.
	return withBudgetedRest(named)
}

// withBudgetedRest adds a row planned as the script budget for every method id up to 0xFF that the
// named rows leave out. Method ids count up from 0, so the ids are walked far past the last method
// of a module: a method that gets a model and no row here plans as that model and fails.
func withBudgetedRest(named []methodCase) []methodCase {
	byMethod := map[uint32]bool{}
	for _, c := range named {
		byMethod[c.method] = true
	}
	cases := named
	for method := uint32(0); method <= 0xFF; method++ {
		if !byMethod[method] {
			cases = append(cases, methodCase{method, probeArgs, NativeFeeScript})
		}
	}
	return cases
}

func seriesInfoForCoverage() SeriesInfo {
	return SeriesInfo{MaxMint: 1, MaxSupply: 10, Metadata: []byte{}}
}

// TestPlanFeesOverEveryTokenContractMethod plans a call for each row of the token-module table, which
// holds every method id up to 0xFF, and compares the plan with the row. A method that grows a model,
// or loses one, fails here.
func TestPlanFeesOverEveryTokenContractMethod(t *testing.T) {
	config := feeV2Config()
	payer, _ := planTestKeys(t)
	gasFrom := MustBytes32FromPublicKey(payer.PublicKey())
	seen := map[uint32]bool{}
	for _, c := range tokenMethodCases(t) {
		if seen[c.method] {
			t.Fatalf("token method %d is in the table twice", c.method)
		}
		seen[c.method] = true
		msg := planTx(TxTypeCall, gasFrom, &TxMsgCall{ModuleID: uint32(ModuleIDToken), MethodID: c.method, Args: c.args})
		got, err := PlanFees(msg, &config, FeePlanOptions{WitnessCount: 1, Infusions: []InfusedAsset{}})
		if err != nil {
			t.Fatalf("token method %d: %v", c.method, err)
		}
		if onlyKind(t, got) != c.kind {
			t.Fatalf("token method %d planned %s, want %s", c.method, got.Kinds[0], c.kind)
		}
	}
}

// TestPlanFeesOverEveryGovernanceContractMethod does the same for the governance module, and adds a
// module the planner does not dispatch on at all.
func TestPlanFeesOverEveryGovernanceContractMethod(t *testing.T) {
	config := feeV2Config()
	payer, _ := planTestKeys(t)
	gasFrom := MustBytes32FromPublicKey(payer.PublicKey())
	cases := withBudgetedRest([]methodCase{
		{uint32(GovernanceMethodRegisterName), Serialize(&RegisterNameArgs{Address: gasFrom, Name: MustSmallString("probe")}), NativeFeeRegisterName},
		{uint32(GovernanceMethodSetGasConfig), probeArgs, NativeFeeScript},
	})
	for _, c := range cases {
		msg := planTx(TxTypeCall, gasFrom, &TxMsgCall{ModuleID: uint32(ModuleIDGovernance), MethodID: c.method, Args: c.args})
		got, err := PlanFees(msg, &config, FeePlanOptions{WitnessCount: 1})
		if err != nil {
			t.Fatalf("governance method %d: %v", c.method, err)
		}
		if onlyKind(t, got) != c.kind {
			t.Fatalf("governance method %d planned %s, want %s", c.method, got.Kinds[0], c.kind)
		}
	}
	// A module the planner does not dispatch on at all takes the script budget.
	market := planTx(TxTypeCall, gasFrom, &TxMsgCall{ModuleID: uint32(ModuleIDMarket), MethodID: 1, Args: probeArgs})
	if got := plan(t, market, config, oneWitness); onlyKind(t, got) != NativeFeeScript {
		t.Fatalf("a call to an unmodelled module planned %s", got.Kinds[0])
	}
}
