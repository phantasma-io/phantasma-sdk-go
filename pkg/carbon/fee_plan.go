package carbon

import "fmt"

// FeePlanOptions are facts about chain state and signing that a message does not carry but the fee
// depends on. Every state fact is a bool whose zero value is the reading that costs more, so an
// unspecified plan is an upper bound the settlement can only undercut; the facts themselves belong
// to NativeFeeParams, which documents each one, and are not restated here so the two cannot drift
// apart. The one fact without a costlier reading is Infusions: a burned NFT can hold any number of
// assets, so PlanFees demands it instead of assuming, and the RPC-side planner reads it from the
// chain. The facts the message itself carries are absent here: counts, sizes, token ids, the
// NFT-address recipient, the token flags, the metadata keys. PlanFees reads those out of the
// message, and a value from the caller could only contradict it.
//
// A CallMulti performs several operations under one set of options. The state facts describe every
// call in the batch, and Infusions lists what ALL of its burns give back.
//
// Roughly in order of how likely a caller is to know the answer: an ordinary wallet may well know
// RecipientHoldsToken, Int64Balances, TokenBurnedBefore and SupplyRowExists; UniqueSeries,
// RomWithoutMetaID and SeriesWithoutMetaID need the token's schema or the series' metadata, so
// state them only if you read them; the three Script allowances size the budget of a VM script,
// whose cost no formula can predict.
type FeePlanOptions struct {
	// WitnessCount is how many witnesses will sign a Call / CallMulti / Trade / Phantasma message.
	// Required for those types and for them only: their witness set is chosen by the caller,
	// nothing in the message says how large it will be, and each witness adds 96 bytes the chain
	// bills. Every other type fixes its own witness set, so a non-zero count for one of them must
	// agree with it. PhantasmaRPC.SendTransaction fills it in from the signers it was given.
	WitnessCount int
	// RecipientHoldsToken is documented on NativeFeeParams.RecipientHoldsToken.
	RecipientHoldsToken bool
	// Int64Balances is documented on NativeFeeParams.Int64Balances.
	Int64Balances bool
	// TokenBurnedBefore is documented on NativeFeeParams.TokenBurnedBefore.
	TokenBurnedBefore bool
	// SupplyRowExists is documented on NativeFeeParams.SupplyRowExists.
	SupplyRowExists bool
	// UniqueSeries is documented on NativeFeeParams.UniqueSeries.
	UniqueSeries bool
	// RomWithoutMetaID is documented on NativeFeeParams.RomWithoutMetaID.
	RomWithoutMetaID bool
	// SeriesWithoutMetaID is documented on NativeFeeParams.SeriesWithoutMetaID.
	SeriesWithoutMetaID bool
	// Infusions is what the burned NFTs hold. It is required to plan a burn here, and
	// PhantasmaRPC.Fees() reads it from the chain. Nil is unstated. An empty, non-nil slice states
	// that the NFTs hold nothing. See NativeFeeParams.Infusions.
	Infusions []InfusedAsset
	// ScriptUnitsAllowance is documented on NativeFeeParams.ScriptUnitsAllowance.
	ScriptUnitsAllowance uint64
	// ScriptEventBytes is documented on NativeFeeParams.ScriptEventBytes.
	ScriptEventBytes int
	// ScriptStorageQuanta is documented on NativeFeeParams.ScriptStorageQuanta.
	ScriptStorageQuanta int
}

// FeePlan is a fee plan for one message: the estimate, what it was computed from, and how to apply it.
type FeePlan struct {
	NativeFeeEstimate
	// Kinds are the operations the message was recognised as, in call order. The bill was computed
	// from them. An ordinary message has one entry, and a CallMulti has one entry per inner call.
	//
	// Every kind but NativeFeeScript is priced with the chain's own formula for that operation.
	// Script covers VM scripts and unmodelled calls. Their work depends on execution, so they can
	// only be budgeted (see ScriptUnitsAllowance and its neighbours).
	//
	// This field says what was priced. How firm the number is, Exact answers. That field accounts
	// for both causes: a budgeted part, and a state fact the plan had to assume.
	Kinds []NativeFeeKind
	// Exact is true when this bill is a prediction of the settlement, false when it is an upper
	// bound on it. A wallet showing a fee reads this one field to choose between "0.0073 KCAL" and
	// "up to 0.0073 KCAL".
	//
	// The field is false in two cases. A chain-state fact was left at its costlier reading and that
	// reading decided part of the price. Or some part of the message had to be budgeted.
	//
	// A Go bool cannot say "unstated". Its zero value IS the costlier reading, so a caller that
	// states the costlier value and a caller that states nothing arrive here the same way, and both
	// get a bound. Stating a costlier fact buys nothing, so nothing is lost by that.
	//
	// Int64Balances is the one field whose stated value is also flipped. It claims nothing about
	// chain state: false asks the model to price the widest answer a variable-length balance can
	// have. A plan that rests on it reports false however it was arrived at.
	Exact bool
	// EnvelopeBytes is the signed size the plan was computed for. These are the bytes the block
	// will carry.
	EnvelopeBytes int
}

// Apply returns a copy of msg with MaxGas and MaxData set to the plan. The input is left untouched;
// the payload is shared between the two, as it is between any two copies of a TxMsg.
func (p FeePlan) Apply(msg TxMsg) TxMsg {
	msg.MaxGas = p.MaxGas
	msg.MaxData = p.MaxData
	return msg
}

// BurnedInstance names one NFT instance that a message burns.
type BurnedInstance struct {
	TokenID    uint64
	InstanceID uint64
}

// BurnedInstances returns the NFT instances a message burns. It covers the native burn types, a
// Token.BurnNonFungible call, and every such call inside a CallMulti.
//
// A burn returns whatever the instance's own address holds, and the chain charges for each returned
// asset. A planner with a chain to ask reads those assets per instance and hands the union to
// FeePlanOptions.Infusions.
//
// This function sits beside the decomposition that decides which calls are burns, so the two cannot
// come to disagree.
func BurnedInstances(msg TxMsg) []BurnedInstance {
	switch payload := msg.Msg.(type) {
	case *TxMsgBurnNonFungible:
		return []BurnedInstance{{TokenID: payload.TokenID, InstanceID: payload.InstanceID}}
	case *TxMsgBurnNonFungibleGasPayer:
		return []BurnedInstance{{TokenID: payload.TokenID, InstanceID: payload.InstanceID}}
	case *TxMsgCall:
		return burnedByCall(payload)
	case *TxMsgCallMulti:
		var burned []BurnedInstance
		for i := range payload.Calls {
			burned = append(burned, burnedByCall(&payload.Calls[i])...)
		}
		return burned
	default:
		return nil
	}
}

func burnedByCall(call *TxMsgCall) []BurnedInstance {
	if call.Sections != nil && call.Sections.HasSections() {
		return nil
	}
	if call.ModuleID != uint32(ModuleIDToken) || TokenContractMethod(call.MethodID) != TokenMethodBurnNonFungible {
		return nil
	}
	var args BurnNonFungibleArgs
	if _, err := Deserialize(call.Args, &args); err != nil {
		return nil
	}
	burned := make([]BurnedInstance, 0, len(args.InstanceIDs))
	for _, instanceID := range args.InstanceIDs {
		burned = append(burned, BurnedInstance{TokenID: args.TokenID, InstanceID: instanceID})
	}
	return burned
}

// PlanFees plans the gas offer and storage ceiling of a message from the message itself: its type
// and contents decide the operation model, its signed size is computed with placeholder witnesses,
// and the chain config supplies the prices. It touches no network: fetch the config with
// PhantasmaRPC.Fees() or GetGasConfig and pass it in.
func PlanFees(msg TxMsg, config *GasConfig, options FeePlanOptions) (FeePlan, error) {
	if config == nil {
		return FeePlan{}, fmt.Errorf("PlanFees: config is nil")
	}
	// A witness-array message does not say how many signatures it will carry, and each one is 96
	// billed bytes. An assumed single witness would under-offer every multi-party transaction by 96
	// bytes per extra signature, and the chain would reject it. So the count is demanded here.
	// EstimateNativeFee takes the same stance on a missing envelope size.
	if _, fixed := RequiredWitnesses(msg); !fixed && options.WitnessCount == 0 {
		return FeePlan{}, fmt.Errorf("PlanFees: %s transactions choose their own witnesses: set WitnessCount to plan one", msg.Type)
	}
	parts, err := describe(msg, options)
	if err != nil {
		return FeePlan{}, err
	}
	envelopeBytes, err := EnvelopeBytes(msg, options.WitnessCount)
	if err != nil {
		return FeePlan{}, fmt.Errorf("PlanFees: %w", err)
	}
	transaction := NativeFeeTransactionParams{EnvelopeBytes: envelopeBytes}
	estimate, err := EstimateNativeFeeBatch(parts, config, transaction)
	if err != nil {
		return FeePlan{}, err
	}
	kinds := make([]NativeFeeKind, len(parts))
	budgeted := false
	for i, part := range parts {
		kinds[i] = part.Kind
		if part.Kind == NativeFeeScript {
			budgeted = true
		}
	}
	exact := !budgeted
	if exact {
		assumed, err := assumptionsMattered(msg, config, options, transaction, estimate)
		if err != nil {
			return FeePlan{}, err
		}
		exact = !assumed
	}
	return FeePlan{
		NativeFeeEstimate: estimate,
		Kinds:             kinds,
		Exact:             exact,
		EnvelopeBytes:     envelopeBytes,
	}, nil
}

// assumptionsMattered reports whether a fact left at its costlier reading changed this quote.
//
// The message is priced a second time, with every state fact at its CHEAPER reading. The two quotes
// are then compared. If they agree, the costlier readings decided nothing and the bill is a
// prediction.
//
// The question is asked this way to keep ONE definition of which facts an operation reads: the
// operation models themselves. A list written here would drift from them as the models change.
//
// The answer is also per message, not per kind. That matters. A gas-token transfer does not depend
// on RecipientHoldsToken at all, because the chain's own rows are free. A plan that reported the
// fact as assumed would send every ordinary transfer to the "up to" branch.
//
// Infusions is not flipped. It has no cheaper reading, and the planner demands it.
func assumptionsMattered(msg TxMsg, config *GasConfig, options FeePlanOptions, transaction NativeFeeTransactionParams, quoted NativeFeeEstimate) (bool, error) {
	cheapest := options
	cheapest.RecipientHoldsToken = true
	cheapest.TokenBurnedBefore = true
	cheapest.SupplyRowExists = true
	cheapest.Int64Balances = true
	cheapest.RomWithoutMetaID = true
	cheapest.SeriesWithoutMetaID = true
	cheapest.UniqueSeries = true
	parts, err := describe(msg, cheapest)
	if err != nil {
		return false, err
	}
	cheaper, err := EstimateNativeFeeBatch(parts, config, transaction)
	if err != nil {
		return false, err
	}
	return cheaper.ExpectedGasBill != quoted.ExpectedGasBill ||
		cheaper.MaxGas != quoted.MaxGas ||
		cheaper.MaxData != quoted.MaxData, nil
}

// describe recognises the operations a message performs and reads their facts out of the message.
// An ordinary message gives one part, and a CallMulti gives one part per inner call. That is what
// lets a batch be priced.
//
// Whether the recipient is an NFT-derived address is NOT taken from the options: the address form
// decides it, and the message carries the address, so each branch reads it out.
func describe(msg TxMsg, options FeePlanOptions) ([]NativeFeePart, error) {
	// Passed through as they are: the calculator owns every default, so no default is decided in
	// two places.
	params := NativeFeeParams{
		RecipientHoldsToken: options.RecipientHoldsToken,
		Int64Balances:       options.Int64Balances,
		TokenBurnedBefore:   options.TokenBurnedBefore,
		SupplyRowExists:     options.SupplyRowExists,
		RomWithoutMetaID:    options.RomWithoutMetaID,
	}
	switch payload := msg.Msg.(type) {
	case *TxMsgTransferFungible:
		params.TokenID, params.ToIsNFTAddress = payload.TokenID, IsNFTAddress(payload.To)
		return onePart(NativeFeeTransferFungible, params), nil
	case *TxMsgTransferFungibleGasPayer:
		params.TokenID, params.ToIsNFTAddress = payload.TokenID, IsNFTAddress(payload.To)
		return onePart(NativeFeeTransferFungible, params), nil
	case *TxMsgTransferNonFungibleSingle:
		params.TokenID, params.Count, params.ToIsNFTAddress = payload.TokenID, 1, IsNFTAddress(payload.To)
		return onePart(NativeFeeTransferNonFungible, params), nil
	case *TxMsgTransferNonFungibleSingleGasPayer:
		params.TokenID, params.Count, params.ToIsNFTAddress = payload.TokenID, 1, IsNFTAddress(payload.To)
		return onePart(NativeFeeTransferNonFungible, params), nil
	case *TxMsgTransferNonFungibleMulti:
		if len(payload.InstanceIDs) == 0 {
			return nil, fmt.Errorf("PlanFees: a multi-instance transfer must carry at least one instance")
		}
		params.TokenID, params.Count, params.ToIsNFTAddress = payload.TokenID, len(payload.InstanceIDs), IsNFTAddress(payload.To)
		return onePart(NativeFeeTransferNonFungible, params), nil
	case *TxMsgTransferNonFungibleMultiGasPayer:
		if len(payload.InstanceIDs) == 0 {
			return nil, fmt.Errorf("PlanFees: a multi-instance transfer must carry at least one instance")
		}
		params.TokenID, params.Count, params.ToIsNFTAddress = payload.TokenID, len(payload.InstanceIDs), IsNFTAddress(payload.To)
		return onePart(NativeFeeTransferNonFungible, params), nil
	case *TxMsgMintFungible:
		params.TokenID, params.ToIsNFTAddress = payload.TokenID, IsNFTAddress(payload.To)
		return onePart(NativeFeeMintFungible, params), nil
	case *TxMsgBurnFungible:
		params.TokenID = payload.TokenID
		return onePart(NativeFeeBurnFungible, params), nil
	case *TxMsgBurnFungibleGasPayer:
		params.TokenID = payload.TokenID
		return onePart(NativeFeeBurnFungible, params), nil
	case *TxMsgMintNonFungible:
		params.TokenID, params.ToIsNFTAddress = payload.TokenID, IsNFTAddress(payload.To)
		params.ROMBytes, params.RAMBytes = []int{len(payload.ROM)}, []int{len(payload.RAM)}
		return onePart(NativeFeeMintNonFungible, params), nil
	case *TxMsgBurnNonFungible:
		return describeBurn(payload.TokenID, 1, params, options.Infusions)
	case *TxMsgBurnNonFungibleGasPayer:
		return describeBurn(payload.TokenID, 1, params, options.Infusions)
	case *TxMsgCall:
		part, err := describeCall(payload, params, options, options.Infusions)
		if err != nil {
			return nil, err
		}
		return []NativeFeePart{part}, nil
	case *TxMsgCallMulti:
		// The chain runs the calls in a loop and bills their sum, so the plan is the sum of their
		// models. Infusions covers every burn in the batch. The returns cost the same wherever they
		// are counted, so the first burn takes the whole list and the burns after it take none.
		parts := make([]NativeFeePart, 0, len(payload.Calls))
		returns := options.Infusions
		for i := range payload.Calls {
			part, err := describeCall(&payload.Calls[i], params, options, returns)
			if err != nil {
				return nil, err
			}
			if part.Kind == NativeFeeBurnNonFungible {
				returns = []InfusedAsset{}
			}
			parts = append(parts, part)
		}
		return parts, nil
	case *TxMsgTrade, *TxMsgPhantasma:
		return []NativeFeePart{scriptPart(options)}, nil
	default:
		return nil, fmt.Errorf("PlanFees: cannot plan fees for a %s transaction", msg.Type)
	}
}

// describeBurn prices an NFT burn. What the NFTs hold is chain state with no costlier bound, so it
// is demanded, not assumed: a burn planned as if the addresses were empty is short by every returned
// asset and aborts, billed, on every retry. The stored ROM is chain state the message does not
// carry, so the deleted quanta are a lower bound. That does not touch the offer, because a burn
// deletes more rows than it creates and only the rows it creates are escrowed.
func describeBurn(tokenID uint64, count int, params NativeFeeParams, infusions []InfusedAsset) ([]NativeFeePart, error) {
	if infusions == nil {
		return nil, fmt.Errorf("PlanFees: a burn returns whatever the NFT holds: set Infusions (empty when it holds nothing) or plan through PhantasmaRPC.Fees(), which reads them from the chain")
	}
	params.TokenID, params.Count, params.Infusions = tokenID, count, infusions
	return onePart(NativeFeeBurnNonFungible, params), nil
}

func describeCall(call *TxMsgCall, params NativeFeeParams, options FeePlanOptions, infusions []InfusedAsset) (NativeFeePart, error) {
	// A call can build its arguments at execution time from the results of earlier calls. Such a
	// call carries none of them yet. There is nothing to read a price from, so it takes the script
	// budget.
	if call.Sections != nil && call.Sections.HasSections() {
		return scriptPart(options), nil
	}
	if call.ModuleID == uint32(ModuleIDToken) {
		switch TokenContractMethod(call.MethodID) {
		// The five token movements below cost exactly what they cost as native transaction types.
		// Both paths enter the same contract method. They arrive as module calls because a wallet
		// batched them.
		//
		// TokenMethodMintNonFungible is absent on purpose. The chain refuses it where governance
		// has not allowed caller-supplied ROM ids, whichever way it arrives, so there is nothing to
		// price.
		case TokenMethodTransferFungible:
			var args TransferFungibleArgs
			if _, err := Deserialize(call.Args, &args); err != nil {
				return NativeFeePart{}, fmt.Errorf("PlanFees: TransferFungible arguments: %w", err)
			}
			params.TokenID, params.ToIsNFTAddress = args.TokenID, IsNFTAddress(args.To)
			return NativeFeePart{Kind: NativeFeeTransferFungible, Params: params}, nil
		case TokenMethodTransferNonFungible:
			var args TransferNonFungibleArgs
			if _, err := Deserialize(call.Args, &args); err != nil {
				return NativeFeePart{}, fmt.Errorf("PlanFees: TransferNonFungible arguments: %w", err)
			}
			if len(args.InstanceIDs) == 0 {
				return NativeFeePart{}, fmt.Errorf("PlanFees: a multi-instance transfer must carry at least one instance")
			}
			params.TokenID, params.Count, params.ToIsNFTAddress = args.TokenID, len(args.InstanceIDs), IsNFTAddress(args.To)
			return NativeFeePart{Kind: NativeFeeTransferNonFungible, Params: params}, nil
		case TokenMethodMintFungible:
			var args MintFungibleArgs
			if _, err := Deserialize(call.Args, &args); err != nil {
				return NativeFeePart{}, fmt.Errorf("PlanFees: MintFungible arguments: %w", err)
			}
			params.TokenID, params.ToIsNFTAddress = args.TokenID, IsNFTAddress(args.To)
			return NativeFeePart{Kind: NativeFeeMintFungible, Params: params}, nil
		case TokenMethodBurnFungible:
			var args BurnFungibleArgs
			if _, err := Deserialize(call.Args, &args); err != nil {
				return NativeFeePart{}, fmt.Errorf("PlanFees: BurnFungible arguments: %w", err)
			}
			params.TokenID = args.TokenID
			return NativeFeePart{Kind: NativeFeeBurnFungible, Params: params}, nil
		case TokenMethodBurnNonFungible:
			var args BurnNonFungibleArgs
			if _, err := Deserialize(call.Args, &args); err != nil {
				return NativeFeePart{}, fmt.Errorf("PlanFees: BurnNonFungible arguments: %w", err)
			}
			if len(args.InstanceIDs) == 0 {
				return NativeFeePart{}, fmt.Errorf("PlanFees: an NFT burn must carry at least one instance")
			}
			parts, err := describeBurn(args.TokenID, len(args.InstanceIDs), params, infusions)
			if err != nil {
				return NativeFeePart{}, err
			}
			return parts[0], nil
		case TokenMethodCreateToken:
			var info TokenInfo
			if _, err := Deserialize(call.Args, &info); err != nil {
				return NativeFeePart{}, fmt.Errorf("PlanFees: CreateToken arguments: %w", err)
			}
			// The token-info row is the Call arguments as submitted: the chain stores the TokenInfo
			// it was given, metadata included, and measured bills confirm the row equals the
			// arguments. Which extra rows the creation writes, and which lookups validating it
			// costs, is decided by the metadata, which is a named struct the plan can read.
			var metadata VMDynamicStruct
			if len(info.Metadata) > 0 {
				if _, err := Deserialize(info.Metadata, &metadata); err != nil {
					return NativeFeePart{}, fmt.Errorf("PlanFees: CreateToken metadata: %w", err)
				}
			}
			return NativeFeePart{Kind: NativeFeeCreateToken, Params: NativeFeeParams{
				SymbolLength:           len(info.Symbol.Bytes()),
				TokenInfoBytes:         len(call.Args),
				NonFungible:            info.Flags&TokenFlagsNonFungible != 0,
				HasPreBurn:             metadata.Get(StandardMetaTokenPreBurn) != nil,
				HasInflationSchedule:   metadata.Get(StandardMetaTokenInflationPeriod) != nil,
				HasStakingOrganisation: metadata.Get(StandardMetaTokenStakingOrgID) != nil,
				HasStakingRewardToken:  metadata.Get(StandardMetaTokenStakingRewardToken) != nil,
			}}, nil
		case TokenMethodCreateTokenSeries:
			// The arguments are the u64 token id followed by the SeriesInfo, which becomes the row.
			seriesInfoBytes := len(call.Args) - 8
			if seriesInfoBytes < 0 {
				seriesInfoBytes = 0
			}
			return NativeFeePart{Kind: NativeFeeCreateTokenSeries, Params: NativeFeeParams{
				SeriesInfoBytes:     seriesInfoBytes,
				SeriesWithoutMetaID: options.SeriesWithoutMetaID,
			}}, nil
		case TokenMethodMintPhantasmaNonFungible:
			var args MintPhantasmaNonFungibleArgs
			if _, err := Deserialize(call.Args, &args); err != nil {
				return NativeFeePart{}, fmt.Errorf("PlanFees: MintPhantasmaNonFungible arguments: %w", err)
			}
			if len(args.Tokens) == 0 {
				return NativeFeePart{}, fmt.Errorf("PlanFees: a Phantasma mint must carry at least one instance")
			}
			// Each instance names the series it is minted into, so the number of distinct series a
			// duplicated mint touches is therefore readable from the call, and the caller never has
			// to supply it. The chain's per-series supply reads are charged per distinct series.
			series := make(map[string]struct{}, len(args.Tokens))
			roms := make([]int, len(args.Tokens))
			rams := make([]int, len(args.Tokens))
			for i, token := range args.Tokens {
				series[token.PhantasmaSeriesID.String()] = struct{}{}
				roms[i], rams[i] = len(token.ROM), len(token.RAM)
			}
			params.TokenID, params.Count, params.ToIsNFTAddress = args.TokenID, len(args.Tokens), IsNFTAddress(args.Address)
			params.ROMBytes, params.RAMBytes = roms, rams
			params.UniqueSeries, params.DistinctSeriesCount = options.UniqueSeries, len(series)
			return NativeFeePart{Kind: NativeFeeMintPhantasmaNonFungible, Params: params}, nil
		default:
			return scriptPart(options), nil
		}
	}
	if call.ModuleID == uint32(ModuleIDGovernance) && GovernanceContractMethod(call.MethodID) == GovernanceMethodRegisterName {
		var args RegisterNameArgs
		if _, err := Deserialize(call.Args, &args); err != nil {
			return NativeFeePart{}, fmt.Errorf("PlanFees: RegisterName arguments: %w", err)
		}
		return NativeFeePart{Kind: NativeFeeRegisterName, Params: NativeFeeParams{NameLength: len(args.Name.Bytes())}}, nil
	}
	return scriptPart(options), nil
}

func onePart(kind NativeFeeKind, params NativeFeeParams) []NativeFeePart {
	return []NativeFeePart{{Kind: kind, Params: params}}
}

func scriptPart(options FeePlanOptions) NativeFeePart {
	return NativeFeePart{Kind: NativeFeeScript, Params: NativeFeeParams{
		ScriptUnitsAllowance: options.ScriptUnitsAllowance,
		ScriptEventBytes:     options.ScriptEventBytes,
		ScriptStorageQuanta:  options.ScriptStorageQuanta,
	}}
}
