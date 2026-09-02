package carbon

import (
	"fmt"
	"math/bits"
)

// NativeFeeKind enumerates the native operations the fee calculator models exactly, plus Script,
// the budget for everything else.
type NativeFeeKind int

const (
	// NativeFeeTransferFungible is a fungible token transfer (TransferFungible and its gas-payer form).
	NativeFeeTransferFungible NativeFeeKind = iota
	// NativeFeeTransferNonFungible is an NFT transfer of Count instances (the single and multi
	// forms and their gas-payer variants).
	NativeFeeTransferNonFungible
	// NativeFeeMintFungible is a fungible mint (MintFungible).
	NativeFeeMintFungible
	// NativeFeeMintNonFungible is an NFT mint of Count instances with caller-supplied ROM
	// (MintNonFungible). The ROM is stored exactly as submitted, unlike a deterministic Phantasma
	// mint.
	NativeFeeMintNonFungible
	// NativeFeeMintPhantasmaNonFungible is a deterministic Phantasma NFT mint of Count instances
	// (Token.MintPhantasmaNonFungible). The chain stores a canonical ROM: the public ROM plus the
	// derived Phantasma NFT id plus a copy of the public ROM, so storage grows at twice the ROM size.
	NativeFeeMintPhantasmaNonFungible
	// NativeFeeBurnFungible is a fungible burn (BurnFungible and its gas-payer form).
	NativeFeeBurnFungible
	// NativeFeeBurnNonFungible is an NFT burn of Count instances (BurnNonFungible and its gas-payer form).
	NativeFeeBurnNonFungible
	// NativeFeeCreateToken is a Token.CreateToken call; set SymbolLength when a symbol is used.
	NativeFeeCreateToken
	// NativeFeeCreateTokenSeries is a Token.CreateTokenSeries call.
	NativeFeeCreateTokenSeries
	// NativeFeeRegisterName is a Governance.RegisterName call; NameLength is required.
	NativeFeeRegisterName
	// NativeFeeScript is a generic Phantasma VM script transaction (AllowGas/SpendGas pattern:
	// stake, marketplace, custom contract calls). Script opcode costs depend on chain state and are
	// not closed-form; the estimate budgets ScriptUnitsAllowance VM work units and
	// ScriptEventBytes of events on top of the byte fee. For an exact script bill use the
	// node-side estimator (estimateTransaction).
	NativeFeeScript
)

// String names the kind for logs and errors.
func (k NativeFeeKind) String() string {
	switch k {
	case NativeFeeTransferFungible:
		return "TransferFungible"
	case NativeFeeTransferNonFungible:
		return "TransferNonFungible"
	case NativeFeeMintFungible:
		return "MintFungible"
	case NativeFeeMintNonFungible:
		return "MintNonFungible"
	case NativeFeeMintPhantasmaNonFungible:
		return "MintPhantasmaNonFungible"
	case NativeFeeBurnFungible:
		return "BurnFungible"
	case NativeFeeBurnNonFungible:
		return "BurnNonFungible"
	case NativeFeeCreateToken:
		return "CreateToken"
	case NativeFeeCreateTokenSeries:
		return "CreateTokenSeries"
	case NativeFeeRegisterName:
		return "RegisterName"
	case NativeFeeScript:
		return "Script"
	default:
		return fmt.Sprintf("NativeFeeKind(%d)", int(k))
	}
}

// GasModelV2UnitsPerBlockDataByte is the gas-model-v2 price of block-carried bytes, in gas units
// per byte. A versioned consensus constant of the v2 gas model, deliberately not part of the
// on-chain config: it changes only with a new gas model version, so a client can hold it as a
// constant rather than read it per block.
const GasModelV2UnitsPerBlockDataByte = 25

// StorageQuantumBytes is the unit storage is escrowed in: one quantum per 1024 bytes of a row's key
// plus its value.
const StorageQuantumBytes = 1024

// WitnessArrayEntryBytes is the serialized size of one witness-array entry (32-byte address +
// 64-byte signature).
const WitnessArrayEntryBytes = 96

// NativeSignatureBytes is the serialized size of one bare signature (native TxTypes carry no
// witness array).
const NativeSignatureBytes = 64

// Sizes of the token-module rows a native operation writes, in bytes of key plus value. A row costs
// ceil((key + value) / 1024) quanta; the small fixed rows never leave the first quantum, while the
// ROM-bearing rows are computed from the ROM the caller submits.
const (
	nftInstanceRowOverhead = 17 + 32 + 8 + 1 + 4 // key + originator + created + flags + ROM length prefix
	nftRAMRowOverhead      = 17                  // key; the RAM is stored bare
	tokenInfoKeyBytes      = 9
	seriesInfoKeyBytes     = 13
	// The canonical ROM of a deterministic Phantasma mint: the public ROM fields, plus `_i` (int256,
	// 32 bytes), plus a `rom` field holding the public ROM again with a 4-byte length prefix.
	phantasmaCanonicalROMOverhead = 32 + 4
	// Fungible mint / burn calls return the resulting balance as an IntX: 1 header + 8 bytes for
	// int64 balances, up to 1 + 32 for int256 (big-fungible) balances.
	intXSmallResultBytes = 9
	intXBigResultBytes   = 33
	// The longest name or symbol this calculator will price. The chain's length-halved policy fee
	// is defined up to here; past it no offline price exists, so the calculator refuses rather than
	// quote a number the chain may not agree with.
	maxPriceableLength = 64
	// Budgets of the Script kind when the caller states none: a VM work allowance that exceeds
	// every script seen in mainnet history (max 3392 units) with margin, the event bytes a script
	// may emit (Notify payloads count as block data) and the storage rows it may create.
	defaultScriptUnitsAllowance = 5000
	defaultScriptEventBytes     = 512
	defaultScriptStorageQuanta  = 4
)

// NativeFeeParams are the inputs of EstimateNativeFee. Under gas model v2 every byte the
// transaction puts in the block is billed and every new storage row is escrowed, so the inputs are
// the sizes the chain will see: the signed envelope, the serialized structures the operation
// stores, and the facts about existing state that decide whether a row is new.
//
// The inputs are of two kinds, and they are defaulted differently:
//
//   - Facts the CALLER CANNOT KNOW without reading chain state - whether the recipient already holds
//     the token, whether a ROM carries an `_i` id, which mode a series mints in. Each is a bool
//     whose ZERO VALUE is the reading that costs MORE, so an estimate built from the zero value is
//     an upper bound the settlement can only undercut, never a short offer. Where the cheaper
//     reading is the exception the field names that reading (Int64Balances, UniqueSeries,
//     RomWithoutMetaID, SeriesWithoutMetaID) so that false still covers.
//   - Facts carried by the MESSAGE ITSELF - the instance count, the serialized sizes, whether the
//     token being created is non-fungible or carries `pre_burn`. These have no safe default because
//     they are not guesses: pass them. PlanFees reads every one of them out of the message.
type NativeFeeParams struct {
	// EnvelopeBytes is the full signed transaction size in bytes - the envelope carried in the
	// block. Required under gas model v2 (see EnvelopeBytes and EnvelopeBytesFor); ignored under
	// v1, which billed only the payload note.
	EnvelopeBytes int
	// Count is the instance count for NFT kinds (transferred / minted / burned instances). 0 means 1.
	Count int
	// TokenID is the token moved by a transfer / mint / burn. Balance rows of the chain's gas and
	// data tokens are free, so with the token id known the estimate escrows nothing for them. 0 =
	// unknown, which prices the rows as paid.
	TokenID uint64
	// RecipientHoldsToken: the recipient already holds this token, so its balance row exists and
	// costs nothing. False (the default) prices a fresh row.
	RecipientHoldsToken bool
	// ToIsNFTAddress: the recipient is an NFT-derived address (an infusion): the chain reads that
	// NFT's owner - one extra query fee. Transfers and every mint kind pay it; a burn has no
	// recipient. This is a fact of the recipient's address form, not of chain state - PlanFees
	// derives it from the message's own recipient (IsNFTAddress) - so only direct callers of this
	// calculator pass it.
	ToIsNFTAddress bool
	// Int64Balances: the token's balances fit int64 - it is not a big-fungible token. A fungible
	// mint or burn answers with the RESULTING balance as a variable-length integer - 9 bytes while
	// it fits int64, up to 33 for an int256 balance - and the resulting balance is chain state, so
	// the default (false) prices the 33-byte maximum: a covering bound, refunded down. True prices
	// the 9-byte result exactly. (The other SDKs call the opposite reading `bigFungible`.)
	Int64Balances bool
	// TokenBurnedBefore: the token has been burned before, so its burnt counter row exists. False
	// (the default) prices the row the first burn creates.
	TokenBurnedBefore bool
	// SupplyRowExists: the token's supply-tracking row exists. The chain drops that row when its
	// balance reaches exactly zero, so this is chain state with two absent-row edges: a
	// limited-supply token whose entire supply is in circulation (the next burn recreates the row)
	// and an unlimited token with nothing outstanding (the next mint recreates it). Unstated, every
	// mint and burn prices the recreation - one more storage quantum in the bill and the escrow
	// ceiling - so the default covers both edges; pass true for the exact quote whenever the token
	// is not at one of them. Rows of the chain's gas and data tokens are free either way.
	SupplyRowExists bool
	// Infusions is what the burned NFTs hold at their own addresses (BurnNonFungible), one entry
	// per asset per burned instance. The burn returns every one of them to the burner, and the
	// chain charges for each: a transfer fee plus the owner-lookup query of the NFT-address source
	// per fungible token, an instance query plus a transfer per instance plus that lookup per NFT
	// token, and the burner's balance row of a returned token the burner does not hold. This is
	// chain state the message does not carry, and it has no costlier bound - an NFT can hold any
	// number of assets - so nothing is assumed: nil prices an empty address (direct callers of this
	// calculator state what they know), while PlanFees demands the list and the RPC-side planner
	// reads it from the chain.
	Infusions []InfusedAsset
	// SymbolLength is the token symbol length in characters (CreateToken). 0 = no symbol.
	SymbolLength int
	// TokenInfoBytes is the serialized TokenInfo length (CreateToken) - the Call arguments; it
	// becomes the token-info row.
	TokenInfoBytes int
	// NonFungible: the token being created is non-fungible (CreateToken): one more row, the series counter.
	NonFungible bool
	// HasPreBurn: the token metadata carries `pre_burn` (CreateToken): the burnt counter row is created at once.
	HasPreBurn bool
	// HasInflationSchedule: the token metadata carries an inflation schedule (CreateToken): the
	// next-inflation row is created.
	HasInflationSchedule bool
	// HasStakingOrganisation: the token metadata names a staking organisation (CreateToken): the
	// creation looks the organisation up, one query fee.
	HasStakingOrganisation bool
	// HasStakingRewardToken: the token metadata names a staking reward token (CreateToken): the
	// creation reads that token's info, one query fee.
	HasStakingRewardToken bool
	// SeriesInfoBytes is the serialized SeriesInfo length (CreateTokenSeries) - the Call arguments
	// after the token id.
	SeriesInfoBytes int
	// SeriesWithoutMetaID: the series metadata carries no `_i` id (CreateTokenSeries), so no
	// meta-id lookup row is created. Schema-encoded like the ROM, so the default (false) prices the
	// row that may be billed. (The other SDKs call the opposite reading `seriesHasMetaId`.)
	SeriesWithoutMetaID bool
	// NameLength is the registered name length in characters (RegisterName). Required for that kind.
	NameLength int
	// ROMBytes is the ROM size per minted or burned instance (MintNonFungible / BurnNonFungible: as
	// stored; MintPhantasmaNonFungible: the public ROM): one entry per instance, or a single entry
	// that applies to every instance. Nil = 0 bytes.
	ROMBytes []int
	// RAMBytes is the RAM size per instance, in the same shape as ROMBytes. Nil = no RAM row.
	RAMBytes []int
	// RomWithoutMetaID: the raw ROM carries no `_i` id, so the chain indexes no meta-id row
	// (MintNonFungible / BurnNonFungible). The ROM is schema-encoded, so a caller holding only the
	// bytes cannot tell, and the default (false) assumes the id - on a mint that is the reading
	// which escrows for the row, and on a burn it is the reading that mirrors what the mint
	// created. The burn does not PRICE on it either way (see
	// NativeFeeEstimate.DeletedStorageQuanta); a Phantasma mint always has one and ignores this
	// input. (The other SDKs call the opposite reading `romHasMetaId`.)
	RomWithoutMetaID bool
	// UniqueSeries: the series mints unique NFTs (MintPhantasmaNonFungible). A duplicated series
	// costs one more query fee per instance than a unique one, plus one per distinct series (see
	// DistinctSeriesCount). A call whose instances mix duplicated and unique series is priced as if
	// every instance were duplicated.
	//
	// The default (false) prices the duplicated mode: a series' mode is chain state the message
	// does not carry, so the costlier reading is the only safe one - a duplicated mint priced as
	// unique is short by exactly those query fees, and the planner offers the bill with no
	// headroom, so it aborts. Set true only when the series is known to be unique - the saving is a
	// few query fees. (The other SDKs call the opposite reading `duplicatedSeries`.)
	UniqueSeries bool
	// DistinctSeriesCount is how many distinct series a duplicated Phantasma mint writes into
	// (MintPhantasmaNonFungible, duplicated mode). The chain reads each series' supply once per
	// transaction, not once per instance, so this is the count of distinct series ids in the call -
	// never more than Count. 0 means 1. Ignored for a unique series, which does not read the
	// supply at all.
	DistinctSeriesCount int
	// PayloadBytes is the user payload attached to the tx (billed under gas model v1 only).
	PayloadBytes int
	// ScriptUnitsAllowance is the VM work-unit allowance for the Script kind. 0 means the default
	// of 5000, which exceeds every script seen in mainnet history (max 3392 units) with margin.
	ScriptUnitsAllowance uint64
	// ScriptEventBytes is the event-bytes allowance for the Script kind (Notify payloads count as
	// block data). 0 means the default of 512.
	ScriptEventBytes int
	// ScriptStorageQuanta is the new-storage allowance for the Script kind. 0 means the default of 4.
	ScriptStorageQuanta int
}

// InfusedAsset is an asset held at a burned NFT's own address, which the burn returns to the
// burner. See NativeFeeParams.Infusions.
type InfusedAsset struct {
	// TokenID is the token's id. Rows of the chain's gas and data tokens are free, which only the
	// id can tell; 0 (unknown) prices the rows as paid, which can only over-cover the escrow ceiling.
	TokenID uint64
	// NonFungible marks an NFT token: the burn returns every instance the address holds (InstanceCount).
	NonFungible bool
	// InstanceCount is how many instances of an NFT token the address holds; each is a transfer
	// and a moved lookup row. 0 means 1.
	InstanceCount int
	// BurnerHoldsToken: the burner already holds this token, so no balance row is created when it
	// comes back. False (the default) is the costlier reading, which moves the escrow ceiling and
	// never the bill: a burn refunds more rows than the return creates.
	BurnerHoldsToken bool
}

// FeeQuote is a fee quote for one transaction, from the offline calculator or from the node's own
// estimator. Gas values are kcal-base (1 KCAL = 1e10 kcal-base); escrow is in data-token atoms
// (1 SOUL = 1e8 atoms).
type FeeQuote struct {
	// MaxGas is the gas offer that covers the bill (TxMsg.MaxGas). From the offline calculator it
	// is the bill itself, floored at the chain's minimum offer; unused gas is refunded, so callers
	// wanting headroom add it on top.
	MaxGas uint64
	// MaxData is the storage-escrow ceiling (TxMsg.MaxData): every new row priced at the current
	// row price.
	MaxData uint64
	// ExpectedGasBill is the bill the chain formula yields for exactly the provided inputs - exact
	// for every native operation when the inputs describe the transaction and the state facts are
	// right. For the Script kind it is the budgeted allowance, not a prediction.
	//
	// One caveat on "exact": the chain scales each charge as it is made and adds the results, while
	// this calculator scales their sum. The two agree while FeeShift is zero, which is the case on
	// every network running the v2 model today; under a non-zero shift the rounding differs, always
	// in the direction of this calculator quoting a few units MORE than the chain settles, so the
	// offer stays covering.
	ExpectedGasBill uint64
}

// NativeFeeEstimate is the result of an offline fee estimate: the quote plus the storage rows it
// was computed from.
type NativeFeeEstimate struct {
	FeeQuote
	// NewStorageQuanta is the storage the operation creates (1024-byte units per new paid row).
	NewStorageQuanta int
	// DeletedStorageQuanta is the storage the operation deletes; its escrow is refunded at each
	// row's own price.
	//
	// Informational. It does not enter the bill: MaxData covers the rows an operation CREATES, and
	// the block-data term uses the net growth, which an operation that deletes more than it creates
	// floors at zero either way. A burn's figure is therefore a lower bound - the stored ROM is
	// chain state the message does not carry - and nothing depends on tightening it.
	DeletedStorageQuanta int
}

// operationModel is the work units, policy fee, result bytes and row changes of one operation.
type operationModel struct {
	workUnits uint64
	policyFee uint64
	// resultBytes are the bytes the Call returns; they are block data like the envelope.
	resultBytes   int
	newQuanta     int
	deletedQuanta int
}

// EstimateNativeFee is the offline fee calculator: the exact gas bill and storage escrow of a
// native operation under both gas models (selected by GasConfig.Version), reproducing the chain's
// own settlement arithmetic and the gas each contract path charges. Any change to those formulas
// ships as a new gas-model version, never silently, which is what makes an offline calculation safe.
func EstimateNativeFee(kind NativeFeeKind, config *GasConfig, params NativeFeeParams) (NativeFeeEstimate, error) {
	if config == nil {
		return NativeFeeEstimate{}, fmt.Errorf("EstimateNativeFee: config is nil")
	}
	count := params.Count
	if count == 0 {
		count = 1
	}
	if count < 0 {
		return NativeFeeEstimate{}, fmt.Errorf("EstimateNativeFee: Count must be a positive integer")
	}
	v2 := config.HasGasModelV2()
	model, err := operationModelFor(kind, config, params, count)
	if err != nil {
		return NativeFeeEstimate{}, err
	}
	// Only the net growth of paid storage is block data; deleted rows are refunded, not billed.
	netQuanta := model.newQuanta - model.deletedQuanta
	if netQuanta < 0 {
		netQuanta = 0
	}

	var expected, maxGas uint64
	if v2 {
		if params.EnvelopeBytes == 0 {
			return NativeFeeEstimate{}, fmt.Errorf("EstimateNativeFee: EnvelopeBytes is required under gas model v2")
		}
		if params.EnvelopeBytes < 0 {
			return NativeFeeEstimate{}, fmt.Errorf("EstimateNativeFee: EnvelopeBytes must not be negative")
		}
		// v2: bill = mulShift(work + blockData * 25, mult, shift) + policyFee, floored at
		// MinimumGasBill, where blockData = envelope + net storage quanta + Call result bytes.
		blockData := uint64(params.EnvelopeBytes + netQuanta + model.resultBytes)
		byteUnits := saturatingMul(blockData, GasModelV2UnitsPerBlockDataByte)
		bill := mulShift(saturatingAdd(model.workUnits, byteUnits), config.FeeMultiplier, config.FeeShift)
		bill = saturatingAdd(bill, model.policyFee)
		expected = bill
		if expected < config.MinimumGasBill {
			expected = config.MinimumGasBill
		}
		maxGas = expected
		if maxGas < config.MinimumGasOffer {
			maxGas = config.MinimumGasOffer
		}
	} else {
		if params.PayloadBytes < 0 {
			return NativeFeeEstimate{}, fmt.Errorf("EstimateNativeFee: PayloadBytes must not be negative")
		}
		// v1: bill = (work * mult >> shift) + blockData * GasFeePerByte, where blockData = payload +
		// Call result bytes + net storage quanta; no envelope term, no floor. The v1 product prices
		// ride the work term (see operationModelFor).
		work := mulShift(model.workUnits, config.FeeMultiplier, config.FeeShift)
		blockData := uint64(params.PayloadBytes + model.resultBytes + netQuanta)
		expected = saturatingAdd(work, saturatingMul(blockData, config.GasFeePerByte))
		// Offer shape mirrors the node's own test agent: a 2x minimum-offer pad plus a flat 1 KiB
		// block-data allowance on top of the work term.
		byteAllowance := blockData
		if byteAllowance < 1024 {
			byteAllowance = 1024
		}
		maxGas = saturatingAdd(saturatingAdd(saturatingMul(config.MinimumGasOffer, 2), work),
			saturatingMul(byteAllowance, config.GasFeePerByte))
	}

	return NativeFeeEstimate{
		FeeQuote: FeeQuote{
			MaxGas:          maxGas,
			MaxData:         saturatingMul(uint64(model.newQuanta), config.DataEscrowPerRow),
			ExpectedGasBill: expected,
		},
		NewStorageQuanta:     model.newQuanta,
		DeletedStorageQuanta: model.deletedQuanta,
	}, nil
}

// EnvelopeBytesFor computes the envelope size (signed tx bytes as carried in the block) from an
// already serialized unsigned message length and the number of signers, for callers that hold bytes
// rather than a message. With the message in hand prefer EnvelopeBytes, which reads the witness
// count out of the message instead of taking it on trust. Witness layout: the native transaction
// types append bare 64-byte signatures, while the call, trade and script types append a
// length-prefixed array of 32-byte address plus 64-byte signature entries.
//
// witnessCount has no default on purpose. A fee kind does not distinguish a gas-payer message,
// which carries two signatures, from the plain form that carries one - both are the same kind - so
// a default of one would silently size a two-signature envelope as a one-signature envelope and
// under-offer the transaction by 64 bytes.
func EnvelopeBytesFor(kind NativeFeeKind, serializedMessageLength int, witnessCount int) (int, error) {
	if serializedMessageLength < 0 {
		return 0, fmt.Errorf("EnvelopeBytesFor: serializedMessageLength must not be negative")
	}
	if witnessCount < 0 {
		return 0, fmt.Errorf("EnvelopeBytesFor: witnessCount must not be negative")
	}
	switch kind {
	case NativeFeeTransferFungible, NativeFeeTransferNonFungible, NativeFeeMintFungible,
		NativeFeeMintNonFungible, NativeFeeBurnFungible, NativeFeeBurnNonFungible:
		return serializedMessageLength + NativeSignatureBytes*witnessCount, nil
	default:
		// CreateToken / CreateTokenSeries / MintPhantasmaNonFungible / RegisterName ride
		// TxTypeCall; Script rides TxTypePhantasma - both carry the witness array form.
		return serializedMessageLength + 4 + WitnessArrayEntryBytes*witnessCount, nil
	}
}

// StorageQuantaFor is the storage quanta of one row: ceil((key + value) / 1024).
func StorageQuantaFor(rowBytes int) (int, error) {
	if rowBytes < 0 {
		return 0, fmt.Errorf("StorageQuantaFor: rowBytes must not be negative")
	}
	return (rowBytes + StorageQuantumBytes - 1) / StorageQuantumBytes, nil
}

// PhantasmaCanonicalROMBytes is the size of the NFT ROM the chain stores for a deterministic
// Phantasma mint, from the public ROM the caller submits: the chain builds a canonical ROM out of
// the public fields, the derived Phantasma NFT id and a second copy of the public ROM, so storage
// grows at roughly twice the submitted size.
func PhantasmaCanonicalROMBytes(publicROMBytes int) (int, error) {
	if publicROMBytes < 0 {
		return 0, fmt.Errorf("PhantasmaCanonicalROMBytes: publicROMBytes must not be negative")
	}
	return publicROMBytes*2 + phantasmaCanonicalROMOverhead, nil
}

// operationModelFor is the work units, policy fee, result bytes and row changes of each operation.
// Query fees (GasFeeQuery) are charged by the state lookups a contract path makes internally, so
// they are part of the bill even though nothing in the message mentions them.
func operationModelFor(kind NativeFeeKind, config *GasConfig, params NativeFeeParams, count int) (operationModel, error) {
	v2 := config.HasGasModelV2()
	countU := uint64(count)
	freeBalanceRows := params.TokenID != 0 && (params.TokenID == config.GasTokenID || params.TokenID == config.DataTokenID)
	recipientRow := boolQuantum(!params.RecipientHoldsToken && !freeBalanceRows)
	burntRow := boolQuantum(!params.TokenBurnedBefore && !freeBalanceRows)
	// The supply-tracking row a mint or burn may have to recreate (see NativeFeeParams). Transfers
	// never touch it, and a creation writes it unconditionally, so only mints and burns price it.
	supplyRow := boolQuantum(!params.SupplyRowExists && !freeBalanceRows)
	balanceResultBytes := intXBigResultBytes
	if params.Int64Balances {
		balanceResultBytes = intXSmallResultBytes
	}
	var infusionQuery uint64
	if params.ToIsNFTAddress {
		infusionQuery = config.GasFeeQuery
	}

	switch kind {
	case NativeFeeTransferFungible:
		return operationModel{
			workUnits: saturatingAdd(config.GasFeeTransfer, infusionQuery),
			newQuanta: recipientRow,
		}, nil
	case NativeFeeTransferNonFungible:
		// Per instance the owner's lookup row is deleted and the recipient's created; the
		// recipient's balance row may be new as well.
		return operationModel{
			workUnits:     saturatingAdd(saturatingMul(config.GasFeeTransfer, countU), infusionQuery),
			newQuanta:     count + recipientRow,
			deletedQuanta: count,
		}, nil
	case NativeFeeMintFungible:
		return operationModel{
			workUnits:   saturatingAdd(config.GasFeeTransfer, infusionQuery),
			resultBytes: balanceResultBytes,
			newQuanta:   recipientRow + supplyRow,
		}, nil
	case NativeFeeBurnFungible:
		return operationModel{
			workUnits:   config.GasFeeTransfer,
			resultBytes: balanceResultBytes,
			newQuanta:   burntRow + supplyRow,
		}, nil
	case NativeFeeMintNonFungible:
		roms, err := perInstance(params.ROMBytes, count, "ROMBytes")
		if err != nil {
			return operationModel{}, err
		}
		rams, err := perInstance(params.RAMBytes, count, "RAMBytes")
		if err != nil {
			return operationModel{}, err
		}
		// Per instance: the instance row (ROM), the owner row, the lookup row, the RAM row when
		// RAM is given, the meta-id row when the ROM carries `_i`; plus the recipient's balance row
		// and the supply row when it must be recreated.
		quanta := recipientRow + supplyRow
		for i := 0; i < count; i++ {
			quanta += quantaOf(nftInstanceRowOverhead+roms[i]) + 2
			if rams[i] > 0 {
				quanta += quantaOf(nftRAMRowOverhead + rams[i])
			}
			if !params.RomWithoutMetaID {
				quanta++
			}
		}
		return operationModel{
			workUnits:   saturatingAdd(saturatingMul(config.GasFeeTransfer, countU), infusionQuery),
			resultBytes: 4 + 8*count, // instance count + one u64 instance id each
			newQuanta:   quanta,
		}, nil
	case NativeFeeMintPhantasmaNonFungible:
		roms, err := perInstance(params.ROMBytes, count, "ROMBytes")
		if err != nil {
			return operationModel{}, err
		}
		rams, err := perInstance(params.RAMBytes, count, "RAMBytes")
		if err != nil {
			return operationModel{}, err
		}
		// As MintNonFungible, with the canonical ROM stored and the meta-id row always present.
		quanta := recipientRow + supplyRow
		for i := 0; i < count; i++ {
			quanta += quantaOf(nftInstanceRowOverhead+roms[i]*2+phantasmaCanonicalROMOverhead) + 3
			if rams[i] > 0 {
				quanta += quantaOf(nftRAMRowOverhead + rams[i])
			}
		}
		// Per instance: the mint itself, the series lookup by meta id, and the token-info read the
		// series-mode check performs. A duplicated series reads the token info a SECOND time per
		// instance, to pick up the series' shared ROM, and reads that series' supply once per
		// distinct series in the call - the chain remembers the supply it already read, so the
		// supply fee does not scale with the instance count the way the other three do.
		queriesPerInstance := uint64(3)
		var seriesSupplyQueries uint64
		if params.UniqueSeries {
			queriesPerInstance = 2
		} else {
			distinct, err := distinctSeries(params, count)
			if err != nil {
				return operationModel{}, err
			}
			seriesSupplyQueries = uint64(distinct)
		}
		work := saturatingMul(saturatingAdd(config.GasFeeTransfer, saturatingMul(config.GasFeeQuery, queriesPerInstance)), countU)
		work = saturatingAdd(work, saturatingMul(config.GasFeeQuery, seriesSupplyQueries))
		return operationModel{
			workUnits:   saturatingAdd(work, infusionQuery),
			resultBytes: 4 + 40*count, // instance count + (32-byte Phantasma id + u64 instance id) each
			newQuanta:   quanta,
		}, nil
	case NativeFeeBurnNonFungible:
		roms, err := perInstance(params.ROMBytes, count, "ROMBytes")
		if err != nil {
			return operationModel{}, err
		}
		rams, err := perInstance(params.RAMBytes, count, "RAMBytes")
		if err != nil {
			return operationModel{}, err
		}
		// The instance, owner, lookup (and RAM, meta-id) rows are deleted and refunded; the burnt
		// counter row is created on the token's first burn, and the supply row when it must be
		// recreated. Each instance's infusion sweep reads the NFT address balances twice, and
		// whatever the sweep finds is returned to the burner and charged as the transfers it takes
		// (see returnedAssets). The deleted rows mirror what the mint created, which is why the
		// meta-id row is counted the same way here - but see DeletedStorageQuanta: on a burn this
		// total is reported, never billed.
		deleted := 0
		for i := 0; i < count; i++ {
			deleted += quantaOf(nftInstanceRowOverhead+roms[i]) + 2
			if rams[i] > 0 {
				deleted += quantaOf(nftRAMRowOverhead + rams[i])
			}
			if !params.RomWithoutMetaID {
				deleted++
			}
		}
		returned, err := returnedAssets(params, config)
		if err != nil {
			return operationModel{}, err
		}
		perInstanceWork := saturatingAdd(config.GasFeeTransfer, saturatingMul(config.GasFeeQuery, 2))
		return operationModel{
			workUnits:     saturatingAdd(saturatingMul(perInstanceWork, countU), returned.workUnits),
			newQuanta:     burntRow + supplyRow + returned.newQuanta,
			deletedQuanta: deleted + returned.deletedQuanta,
		}, nil
	case NativeFeeCreateToken:
		shift, err := symbolShift(params.SymbolLength, config.MaxTokenSymbolLength, "SymbolLength")
		if err != nil {
			return operationModel{}, err
		}
		if params.TokenInfoBytes < 0 {
			return operationModel{}, fmt.Errorf("EstimateNativeFee: TokenInfoBytes must not be negative")
		}
		hasSymbol := params.SymbolLength > 0
		// Rows: the symbol lookup, the token info, the null-address supply row, the series counter
		// for NFT tokens, the burnt counter with pre_burn, the next-inflation row with a schedule.
		quanta := boolQuantum(hasSymbol) + quantaOf(tokenInfoKeyBytes+params.TokenInfoBytes) + 1 +
			boolQuantum(params.NonFungible) + boolQuantum(params.HasPreBurn) + boolQuantum(params.HasInflationSchedule)
		base, symbol := config.GasFeeCreateTokenBase, config.GasFeeCreateTokenSymbol
		if v2 {
			base, symbol = config.PolicyFeeCreateTokenBase, config.PolicyFeeCreateTokenSymbol
		}
		if hasSymbol {
			symbol >>= shift
		} else {
			symbol = 0
		}
		// Validating the metadata looks up a staking organisation it names and reads a reward token
		// it names: one query fee each, on top of the policy fee.
		metadataQueries := saturatingMul(config.GasFeeQuery, uint64(boolQuantum(params.HasStakingOrganisation)+boolQuantum(params.HasStakingRewardToken)))
		model := operationModel{
			workUnits:   metadataQueries,
			resultBytes: 8, // the new token id, u64
			newQuanta:   quanta,
		}
		if v2 {
			model.policyFee = saturatingAdd(base, symbol)
		} else {
			model.workUnits = saturatingAdd(saturatingAdd(base, symbol), metadataQueries)
		}
		return model, nil
	case NativeFeeCreateTokenSeries:
		if params.SeriesInfoBytes < 0 {
			return operationModel{}, fmt.Errorf("EstimateNativeFee: SeriesInfoBytes must not be negative")
		}
		// Rows: the series info, the series supply, the meta-id lookup when the metadata has `_i`.
		model := operationModel{
			resultBytes: 4, // the new series id, u32
			newQuanta:   quantaOf(seriesInfoKeyBytes+params.SeriesInfoBytes) + 1 + boolQuantum(!params.SeriesWithoutMetaID),
		}
		if v2 {
			model.policyFee = config.PolicyFeeCreateTokenSeries
		} else {
			model.workUnits = config.GasFeeCreateTokenSeries
		}
		return model, nil
	case NativeFeeRegisterName:
		if params.NameLength <= 0 {
			return operationModel{}, fmt.Errorf("EstimateNativeFee: NameLength is required for RegisterName")
		}
		shift, err := symbolShift(params.NameLength, config.MaxNameLength, "NameLength")
		if err != nil {
			return operationModel{}, err
		}
		// Governance-module rows are free data: the two name rows escrow nothing.
		if v2 {
			return operationModel{policyFee: config.PolicyFeeRegisterName >> shift}, nil
		}
		return operationModel{workUnits: config.GasFeeRegisterName >> shift}, nil
	case NativeFeeScript:
		quanta := params.ScriptStorageQuanta
		if quanta == 0 {
			quanta = defaultScriptStorageQuanta
		}
		if quanta < 0 {
			return operationModel{}, fmt.Errorf("EstimateNativeFee: ScriptStorageQuanta must not be negative")
		}
		eventBytes := params.ScriptEventBytes
		if eventBytes == 0 {
			eventBytes = defaultScriptEventBytes
		}
		if eventBytes < 0 {
			return operationModel{}, fmt.Errorf("EstimateNativeFee: ScriptEventBytes must not be negative")
		}
		units := params.ScriptUnitsAllowance
		if units == 0 {
			units = defaultScriptUnitsAllowance
		}
		return operationModel{
			workUnits:   units,
			resultBytes: eventBytes,
			newQuanta:   quanta,
		}, nil
	default:
		return operationModel{}, fmt.Errorf("EstimateNativeFee: unknown fee kind %d", int(kind))
	}
}

// distinctSeries is the number of distinct series a duplicated mint touches, defaulting to one.
// More series than instances is impossible - every series in the call is written into by at least
// one instance - and catching it here turns a caller's bookkeeping slip into an error instead of
// an over-offer nobody notices.
func distinctSeries(params NativeFeeParams, count int) (int, error) {
	distinct := params.DistinctSeriesCount
	if distinct == 0 {
		distinct = 1
	}
	if distinct < 1 || distinct > count {
		return 0, fmt.Errorf("EstimateNativeFee: DistinctSeriesCount must be between 1 and %d", count)
	}
	return distinct, nil
}

// returnedAssets is what burning the NFTs gives back to the burner, priced as the transfers the
// chain performs: per fungible token one transfer plus the owner lookup of the NFT-address source;
// per NFT token one instance query, one transfer per instance and that same lookup. Rows: a balance
// row of a token the burner does not hold is created (paid unless the token is the gas or data
// token, which only the id can tell - an unknown id is priced as paid), every returned instance
// moves its lookup row, and the NFT address's own rows are deleted. The deletions always match or
// exceed the creations, so the returns never add block data; they add work, and rows to the escrow
// ceiling.
func returnedAssets(params NativeFeeParams, config *GasConfig) (operationModel, error) {
	var model operationModel
	for _, asset := range params.Infusions {
		freeRows := asset.TokenID != 0 && (asset.TokenID == config.GasTokenID || asset.TokenID == config.DataTokenID)
		balanceRow := boolQuantum(!asset.BurnerHoldsToken && !freeRows)
		if asset.NonFungible {
			instances := asset.InstanceCount
			if instances == 0 {
				instances = 1
			}
			if instances < 0 {
				return operationModel{}, fmt.Errorf("EstimateNativeFee: InstanceCount of a returned NFT token must be a positive integer")
			}
			work := saturatingAdd(saturatingMul(config.GasFeeQuery, 2), saturatingMul(config.GasFeeTransfer, uint64(instances)))
			model.workUnits = saturatingAdd(model.workUnits, work)
			model.newQuanta += balanceRow + instances
			model.deletedQuanta += 1 + instances
		} else {
			model.workUnits = saturatingAdd(model.workUnits, saturatingAdd(config.GasFeeTransfer, config.GasFeeQuery))
			model.newQuanta += balanceRow
			if !freeRows {
				model.deletedQuanta++
			}
		}
	}
	return model, nil
}

// perInstance expands a per-instance size list: nil means zero bytes for every instance, a single
// entry applies to every instance, otherwise one entry per instance is required.
func perInstance(values []int, count int, name string) ([]int, error) {
	out := make([]int, count)
	switch {
	case len(values) == 0:
		return out, nil
	case len(values) == 1:
		if values[0] < 0 {
			return nil, fmt.Errorf("EstimateNativeFee: %s must not be negative", name)
		}
		for i := range out {
			out[i] = values[0]
		}
		return out, nil
	case len(values) != count:
		return nil, fmt.Errorf("EstimateNativeFee: %s must have one entry per instance (%d)", name, count)
	}
	for i, v := range values {
		if v < 0 {
			return nil, fmt.Errorf("EstimateNativeFee: %s must not be negative", name)
		}
		out[i] = v
	}
	return out, nil
}

// quantaOf is StorageQuantaFor for row sizes the model computed itself, which are never negative.
func quantaOf(rowBytes int) int {
	return (rowBytes + StorageQuantumBytes - 1) / StorageQuantumBytes
}

func boolQuantum(value bool) int {
	if value {
		return 1
	}
	return 0
}

// mulShift is the chain fee scaling: (value * FeeMultiplier) >> FeeShift with a 128-bit
// intermediate, saturating to uint64. Saturation is what the chain does under gas model v2, so a
// hostile config cannot wrap a bill; under v1 the live values never approach 64 bits, so the same
// expression is bit-identical to the v1 arithmetic.
func mulShift(value, multiplier uint64, shift byte) uint64 {
	if shift >= 64 {
		return 0 // the chain clamps oversized shifts to a zero delta
	}
	hi, lo := bits.Mul64(value, multiplier)
	if shift == 0 {
		if hi != 0 {
			return ^uint64(0)
		}
		return lo
	}
	if hi>>shift != 0 {
		return ^uint64(0)
	}
	return hi<<(64-shift) | lo>>shift
}

func symbolShift(length int, maxLength byte, paramName string) (uint, error) {
	if length < 0 {
		return 0, fmt.Errorf("EstimateNativeFee: %s must not be negative", paramName)
	}
	if length == 0 {
		return 0, nil
	}
	shift := length - 1
	// The chain asserts shift < MaxNameLength / MaxTokenSymbolLength; a longer input could never
	// be admitted, so reject it here instead of quoting a fee for an impossible tx.
	if maxLength != 0 && shift >= int(maxLength) {
		return 0, fmt.Errorf("EstimateNativeFee: %s %d exceeds the chain maximum %d", paramName, length, maxLength)
	}
	// Refusing beats guessing: see maxPriceableLength. The transaction may well be admitted - this
	// says only that no honest price can be quoted for it offline.
	if length > maxPriceableLength {
		return 0, fmt.Errorf("EstimateNativeFee: %s %d is longer than %d and cannot be priced offline", paramName, length, maxPriceableLength)
	}
	return uint(shift), nil
}

func saturatingAdd(a, b uint64) uint64 {
	if a > ^uint64(0)-b {
		return ^uint64(0)
	}
	return a + b
}

func saturatingMul(a, b uint64) uint64 {
	if a == 0 || b == 0 {
		return 0
	}
	if a > ^uint64(0)/b {
		return ^uint64(0)
	}
	return a * b
}
