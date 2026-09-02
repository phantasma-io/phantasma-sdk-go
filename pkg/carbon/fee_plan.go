package carbon

import "fmt"

// FeePlanOptions are facts about chain state and signing that a message does not carry but the fee
// depends on. Every state fact is a bool whose zero value is the reading that costs more, so an
// unspecified plan is an upper bound the settlement can only undercut; the facts themselves belong
// to NativeFeeParams, which documents each one, and are not restated here so the two cannot drift
// apart. The one fact without a costlier reading is Infusions: a burned NFT can hold any number of
// assets, so PlanFees demands it instead of assuming, and the RPC-side planner reads it from the
// chain. The facts the message itself carries - counts, sizes, token ids, the NFT-address
// recipient, the token flags, the metadata keys - are deliberately absent: PlanFees reads those out
// of the message, and a caller-supplied value could only contradict it.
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
	// RecipientHoldsToken - see NativeFeeParams.RecipientHoldsToken.
	RecipientHoldsToken bool
	// Int64Balances - see NativeFeeParams.Int64Balances.
	Int64Balances bool
	// TokenBurnedBefore - see NativeFeeParams.TokenBurnedBefore.
	TokenBurnedBefore bool
	// SupplyRowExists - see NativeFeeParams.SupplyRowExists.
	SupplyRowExists bool
	// UniqueSeries - see NativeFeeParams.UniqueSeries.
	UniqueSeries bool
	// RomWithoutMetaID - see NativeFeeParams.RomWithoutMetaID.
	RomWithoutMetaID bool
	// SeriesWithoutMetaID - see NativeFeeParams.SeriesWithoutMetaID.
	SeriesWithoutMetaID bool
	// Infusions is what a burned NFT holds - required to plan a burn here, read from the chain by
	// PhantasmaRPC.Fees(). Nil is unstated; an empty, non-nil slice states that the NFT holds
	// nothing. See NativeFeeParams.Infusions.
	Infusions []InfusedAsset
	// ScriptUnitsAllowance - see NativeFeeParams.ScriptUnitsAllowance.
	ScriptUnitsAllowance uint64
	// ScriptEventBytes - see NativeFeeParams.ScriptEventBytes.
	ScriptEventBytes int
	// ScriptStorageQuanta - see NativeFeeParams.ScriptStorageQuanta.
	ScriptStorageQuanta int
}

// FeePlan is a fee plan for one message: the estimate, what it was computed from, and how to apply it.
type FeePlan struct {
	NativeFeeEstimate
	// Kind is the operation the message was recognised as, which is also what the bill was
	// computed from. Every kind but NativeFeeScript is priced with the chain's own formula for that
	// operation; Script covers VM scripts and unmodelled calls, whose work depends on execution and
	// can only be budgeted (see ScriptUnitsAllowance and its neighbours).
	//
	// A formula-priced bill is exact for the facts it was given and an upper bound for the ones it
	// had to assume: a state fact left unspecified is filled with its costlier default.
	Kind NativeFeeKind
	// EnvelopeBytes is the signed size the plan was computed for - the bytes the block will carry.
	EnvelopeBytes int
}

// Apply returns a copy of msg with MaxGas and MaxData set to the plan. The input is left untouched;
// the payload is shared between the two, as it is between any two copies of a TxMsg.
func (p FeePlan) Apply(msg TxMsg) TxMsg {
	msg.MaxGas = p.MaxGas
	msg.MaxData = p.MaxData
	return msg
}

// PlanFees plans the gas offer and storage ceiling of a message from the message itself: its type
// and contents decide the operation model, its signed size is computed with placeholder witnesses,
// and the chain config supplies the prices. Pure - fetch the config with PhantasmaRPC.Fees() or
// GetGasConfig and pass it in.
func PlanFees(msg TxMsg, config *GasConfig, options FeePlanOptions) (FeePlan, error) {
	if config == nil {
		return FeePlan{}, fmt.Errorf("PlanFees: config is nil")
	}
	// A witness-array message does not say how many signatures it will carry, and each one is 96
	// billed bytes. Assuming a single witness would under-offer every multi-party transaction by 96
	// bytes each and get it rejected, so the count is demanded rather than guessed - the same
	// stance EstimateNativeFee takes on a missing envelope size.
	if _, fixed := RequiredWitnesses(msg); !fixed && options.WitnessCount == 0 {
		return FeePlan{}, fmt.Errorf("PlanFees: %s transactions choose their own witnesses: set WitnessCount to plan one", msg.Type)
	}
	kind, params, err := describe(msg, options)
	if err != nil {
		return FeePlan{}, err
	}
	envelopeBytes, err := EnvelopeBytes(msg, options.WitnessCount)
	if err != nil {
		return FeePlan{}, fmt.Errorf("PlanFees: %w", err)
	}
	params.EnvelopeBytes = envelopeBytes
	estimate, err := EstimateNativeFee(kind, config, params)
	if err != nil {
		return FeePlan{}, err
	}
	return FeePlan{NativeFeeEstimate: estimate, Kind: kind, EnvelopeBytes: envelopeBytes}, nil
}

// describe recognises the operation a message performs and reads its facts out of the message.
// Whether the recipient is an NFT-derived address is NOT taken from the options: the address form
// decides it, and the message carries the address, so each branch reads it out.
func describe(msg TxMsg, options FeePlanOptions) (NativeFeeKind, NativeFeeParams, error) {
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
		return NativeFeeTransferFungible, params, nil
	case *TxMsgTransferFungibleGasPayer:
		params.TokenID, params.ToIsNFTAddress = payload.TokenID, IsNFTAddress(payload.To)
		return NativeFeeTransferFungible, params, nil
	case *TxMsgTransferNonFungibleSingle:
		params.TokenID, params.Count, params.ToIsNFTAddress = payload.TokenID, 1, IsNFTAddress(payload.To)
		return NativeFeeTransferNonFungible, params, nil
	case *TxMsgTransferNonFungibleSingleGasPayer:
		params.TokenID, params.Count, params.ToIsNFTAddress = payload.TokenID, 1, IsNFTAddress(payload.To)
		return NativeFeeTransferNonFungible, params, nil
	case *TxMsgTransferNonFungibleMulti:
		if len(payload.InstanceIDs) == 0 {
			return 0, params, fmt.Errorf("PlanFees: a multi-instance transfer must carry at least one instance")
		}
		params.TokenID, params.Count, params.ToIsNFTAddress = payload.TokenID, len(payload.InstanceIDs), IsNFTAddress(payload.To)
		return NativeFeeTransferNonFungible, params, nil
	case *TxMsgTransferNonFungibleMultiGasPayer:
		if len(payload.InstanceIDs) == 0 {
			return 0, params, fmt.Errorf("PlanFees: a multi-instance transfer must carry at least one instance")
		}
		params.TokenID, params.Count, params.ToIsNFTAddress = payload.TokenID, len(payload.InstanceIDs), IsNFTAddress(payload.To)
		return NativeFeeTransferNonFungible, params, nil
	case *TxMsgMintFungible:
		params.TokenID, params.ToIsNFTAddress = payload.TokenID, IsNFTAddress(payload.To)
		return NativeFeeMintFungible, params, nil
	case *TxMsgBurnFungible:
		params.TokenID = payload.TokenID
		return NativeFeeBurnFungible, params, nil
	case *TxMsgBurnFungibleGasPayer:
		params.TokenID = payload.TokenID
		return NativeFeeBurnFungible, params, nil
	case *TxMsgMintNonFungible:
		params.TokenID, params.ToIsNFTAddress = payload.TokenID, IsNFTAddress(payload.To)
		params.ROMBytes, params.RAMBytes = []int{len(payload.ROM)}, []int{len(payload.RAM)}
		return NativeFeeMintNonFungible, params, nil
	case *TxMsgBurnNonFungible:
		return describeBurn(payload.TokenID, params, options)
	case *TxMsgBurnNonFungibleGasPayer:
		return describeBurn(payload.TokenID, params, options)
	case *TxMsgCall:
		return describeCall(payload, params, options)
	case *TxMsgCallMulti, *TxMsgTrade, *TxMsgPhantasma:
		return scriptPlan(options)
	default:
		return 0, params, fmt.Errorf("PlanFees: cannot plan fees for a %s transaction", msg.Type)
	}
}

// describeBurn prices an NFT burn. What the NFT holds is chain state with no costlier bound, so it
// is demanded, not assumed: a burn planned as if the address were empty is short by every returned
// asset and aborts, billed, on every retry. The stored ROM is chain state the message does not
// carry, so the deleted quanta are a lower bound; that does not touch the offer - a burn deletes
// more than it creates, and only the rows it creates are escrowed.
func describeBurn(tokenID uint64, params NativeFeeParams, options FeePlanOptions) (NativeFeeKind, NativeFeeParams, error) {
	if options.Infusions == nil {
		return 0, params, fmt.Errorf("PlanFees: a burn returns whatever the NFT holds: set Infusions (empty when it holds nothing) or plan through PhantasmaRPC.Fees(), which reads them from the chain")
	}
	params.TokenID, params.Count, params.Infusions = tokenID, 1, options.Infusions
	return NativeFeeBurnNonFungible, params, nil
}

func describeCall(call *TxMsgCall, params NativeFeeParams, options FeePlanOptions) (NativeFeeKind, NativeFeeParams, error) {
	if call.ModuleID == uint32(ModuleIDToken) {
		switch TokenContractMethod(call.MethodID) {
		case TokenMethodCreateToken:
			var info TokenInfo
			if _, err := Deserialize(call.Args, &info); err != nil {
				return 0, params, fmt.Errorf("PlanFees: CreateToken arguments: %w", err)
			}
			// The token-info row is the Call arguments as submitted: the chain stores the TokenInfo
			// it was given, metadata included, and measured bills confirm the row equals the
			// arguments. Which extra rows the creation writes, and which lookups validating it
			// costs, is decided by the metadata, which is a named struct the plan can read.
			var metadata VMDynamicStruct
			if len(info.Metadata) > 0 {
				if _, err := Deserialize(info.Metadata, &metadata); err != nil {
					return 0, params, fmt.Errorf("PlanFees: CreateToken metadata: %w", err)
				}
			}
			return NativeFeeCreateToken, NativeFeeParams{
				SymbolLength:           len(info.Symbol.Bytes()),
				TokenInfoBytes:         len(call.Args),
				NonFungible:            info.Flags&TokenFlagsNonFungible != 0,
				HasPreBurn:             metadata.Get(StandardMetaTokenPreBurn) != nil,
				HasInflationSchedule:   metadata.Get(StandardMetaTokenInflationPeriod) != nil,
				HasStakingOrganisation: metadata.Get(StandardMetaTokenStakingOrgID) != nil,
				HasStakingRewardToken:  metadata.Get(StandardMetaTokenStakingRewardToken) != nil,
			}, nil
		case TokenMethodCreateTokenSeries:
			// The arguments are the u64 token id followed by the SeriesInfo, which becomes the row.
			seriesInfoBytes := len(call.Args) - 8
			if seriesInfoBytes < 0 {
				seriesInfoBytes = 0
			}
			return NativeFeeCreateTokenSeries, NativeFeeParams{
				SeriesInfoBytes:     seriesInfoBytes,
				SeriesWithoutMetaID: options.SeriesWithoutMetaID,
			}, nil
		case TokenMethodMintPhantasmaNonFungible:
			var args MintPhantasmaNonFungibleArgs
			if _, err := Deserialize(call.Args, &args); err != nil {
				return 0, params, fmt.Errorf("PlanFees: MintPhantasmaNonFungible arguments: %w", err)
			}
			if len(args.Tokens) == 0 {
				return 0, params, fmt.Errorf("PlanFees: a Phantasma mint must carry at least one instance")
			}
			// Each instance names the series it is minted into, so the number of distinct series a
			// duplicated mint touches - which is what the chain's per-series supply read costs
			// follow - is readable from the call and never has to be supplied by the caller.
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
			return NativeFeeMintPhantasmaNonFungible, params, nil
		default:
			return scriptPlan(options)
		}
	}
	if call.ModuleID == uint32(ModuleIDGovernance) && GovernanceContractMethod(call.MethodID) == GovernanceMethodRegisterName {
		var args RegisterNameArgs
		if _, err := Deserialize(call.Args, &args); err != nil {
			return 0, params, fmt.Errorf("PlanFees: RegisterName arguments: %w", err)
		}
		return NativeFeeRegisterName, NativeFeeParams{NameLength: len(args.Name.Bytes())}, nil
	}
	return scriptPlan(options)
}

func scriptPlan(options FeePlanOptions) (NativeFeeKind, NativeFeeParams, error) {
	return NativeFeeScript, NativeFeeParams{
		ScriptUnitsAllowance: options.ScriptUnitsAllowance,
		ScriptEventBytes:     options.ScriptEventBytes,
		ScriptStorageQuanta:  options.ScriptStorageQuanta,
	}, nil
}
