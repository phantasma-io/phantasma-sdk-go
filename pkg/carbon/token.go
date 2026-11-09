package carbon

import (
	"bytes"
	"encoding/hex"
	"fmt"
	"math/big"
	"strings"

	"github.com/phantasma-io/phantasma-sdk-go/pkg/cryptography"
)

// ModuleID identifies a Carbon chain module.
type ModuleID uint32

// Carbon module ids.
const (
	// ModuleIDGovernance is the governance module id.
	ModuleIDGovernance  ModuleID = 0
	ModuleIDToken       ModuleID = 1
	ModuleIDPhantasma   ModuleID = 2
	ModuleIDPhantasmaVM          = ModuleIDPhantasma
	ModuleIDOrg         ModuleID = 3
	ModuleIDMarket      ModuleID = 4
	ModuleIDInternal    ModuleID = 0xffffffff
)

// TokenContractMethod identifies a method in the Carbon token module.
type TokenContractMethod uint32

// Token module method ids.
const (
	// TokenMethodTransferFungible transfers fungible tokens.
	TokenMethodTransferFungible TokenContractMethod = iota
	TokenMethodTransferNonFungible
	TokenMethodCreateToken
	TokenMethodMintFungible
	TokenMethodBurnFungible
	TokenMethodGetBalance
	TokenMethodCreateTokenSeries
	TokenMethodDeleteTokenSeries
	TokenMethodMintNonFungible
	TokenMethodBurnNonFungible
	TokenMethodGetInstances
	TokenMethodGetNonFungibleInfo
	TokenMethodGetNonFungibleInfoByRomID
	TokenMethodGetSeriesInfo
	TokenMethodGetSeriesInfoByMetaID
	TokenMethodGetTokenInfo
	TokenMethodGetTokenInfoBySymbol
	TokenMethodGetTokenSupply
	TokenMethodGetSeriesSupply
	TokenMethodGetTokenIDBySymbol
	TokenMethodGetBalances
	TokenMethodCreateMintedTokenSeries
	TokenMethodApplyInflation
	TokenMethodUpdateTokenMetadata
	TokenMethodGetNextTokenInflation
	TokenMethodSetTokensConfig
	TokenMethodUpdateSeriesMetadata
	TokenMethodMintPhantasmaNonFungible
)

// TokenFlags describe Carbon token capabilities.
type TokenFlags byte

// Token capability flags.
const (
	// TokenFlagsNone disables token capability flags.
	TokenFlagsNone        TokenFlags = 0
	TokenFlagsBigFungible TokenFlags = 1 << 0
	TokenFlagsNonFungible TokenFlags = 1 << 1
)

// TokensConfigFlags describe token module policy requirements.
type TokensConfigFlags byte

// Token module configuration flags.
const (
	// TokensConfigFlagsNone disables token config flags.
	TokensConfigFlagsNone                       TokensConfigFlags = 0
	TokensConfigFlagsRequireMetadata            TokensConfigFlags = 1 << 0
	TokensConfigFlagsRequireSymbol              TokensConfigFlags = 1 << 1
	TokensConfigFlagsRequireNFTMetaID           TokensConfigFlags = 1 << 2
	TokensConfigFlagsRequireNFTStandard         TokensConfigFlags = 1 << 3
	TokensConfigFlagsAllowExplicitNFTMetaIDMint TokensConfigFlags = 1 << 4
)

// TokensConfig stores token module configuration flags.
type TokensConfig struct {
	Flags TokensConfigFlags
}

// WriteCarbon writes token config to w.
func (c *TokensConfig) WriteCarbon(w *Writer) {
	w.Write1(byte(c.Flags))
}

// ReadCarbon reads token config from r.
func (c *TokensConfig) ReadCarbon(r *Reader) {
	c.Flags = TokensConfigFlags(r.Read1())
}

// TokenInfo describes a token definition submitted to the token module.
type TokenInfo struct {
	MaxSupply    IntX
	Flags        TokenFlags
	Decimals     byte
	Owner        Bytes32
	Symbol       SmallString
	Metadata     []byte
	TokenSchemas []byte
}

// WriteCarbon writes token info to w.
func (t *TokenInfo) WriteCarbon(w *Writer) {
	t.MaxSupply.WriteCarbon(w)
	w.Write1(byte(t.Flags))
	w.Write1(t.Decimals)
	w.Write32(t.Owner)
	t.Symbol.WriteCarbon(w)
	w.WriteByteArray(t.Metadata)
	if t.Flags&TokenFlagsNonFungible != 0 {
		w.WriteByteArray(t.TokenSchemas)
	}
}

// ReadCarbon reads token info from r.
func (t *TokenInfo) ReadCarbon(r *Reader) {
	t.MaxSupply.ReadCarbon(r)
	t.Flags = TokenFlags(r.Read1())
	t.Decimals = r.Read1()
	t.Owner = r.Read32()
	t.Symbol.ReadCarbon(r)
	t.Metadata = r.ReadByteArray()
	if t.Flags&TokenFlagsNonFungible != 0 {
		t.TokenSchemas = r.ReadByteArray()
	} else {
		t.TokenSchemas = nil
	}
}

// SeriesInfo describes one NFT series definition.
type SeriesInfo struct {
	MaxMint   uint32
	MaxSupply uint32
	Owner     Bytes32
	Metadata  []byte
	ROM       VMStructSchema
	RAM       VMStructSchema
}

// WriteCarbon writes series info to w.
func (s *SeriesInfo) WriteCarbon(w *Writer) {
	w.Write4U(s.MaxMint)
	w.Write4U(s.MaxSupply)
	w.Write32(s.Owner)
	w.WriteByteArray(s.Metadata)
	s.ROM.WriteCarbon(w)
	s.RAM.WriteCarbon(w)
}

// ReadCarbon reads series info from r.
func (s *SeriesInfo) ReadCarbon(r *Reader) {
	s.MaxMint = r.Read4U()
	s.MaxSupply = r.Read4U()
	s.Owner = r.Read32()
	s.Metadata = r.ReadByteArray()
	s.ROM.ReadCarbon(r)
	s.RAM.ReadCarbon(r)
}

// TokenSchemas stores token, ROM and RAM metadata schemas.
type TokenSchemas struct {
	SeriesMetadata VMStructSchema
	ROM            VMStructSchema
	RAM            VMStructSchema
}

// WriteCarbon writes token schemas to w.
func (s *TokenSchemas) WriteCarbon(w *Writer) {
	s.SeriesMetadata.WriteCarbon(w)
	s.ROM.WriteCarbon(w)
	s.RAM.WriteCarbon(w)
}

// ReadCarbon reads token schemas from r.
func (s *TokenSchemas) ReadCarbon(r *Reader) {
	s.SeriesMetadata.ReadCarbon(r)
	s.ROM.ReadCarbon(r)
	s.RAM.ReadCarbon(r)
}

// BuildCreateTokenTx builds the Token.CreateToken call. Fees are planned from the message afterwards
// (PlanFees, PhantasmaRPC.Fees()); unless limits carry a MaxGas the message is unplanned.
func BuildCreateTokenTx(tokenInfo TokenInfo, creator Bytes32, limits TxLimits) TxMsg {
	return applyTxLimits(TxMsg{
		Type:    TxTypeCall,
		GasFrom: creator,
		Payload: MustSmallString(""),
		Msg: &TxMsgCall{
			ModuleID: uint32(ModuleIDToken),
			MethodID: uint32(TokenMethodCreateToken),
			Args:     Serialize(&tokenInfo),
		},
	}, limits)
}

// BuildCreateTokenTxAndSign builds, plans against config and signs with in-memory keys, returning
// the envelope bytes. See PlanAndSignWithKeys.
func BuildCreateTokenTxAndSign(tokenInfo TokenInfo, signer cryptography.KeyPair, config *GasConfig, options PlanAndSignOptions) ([]byte, error) {
	creator, err := publicKeyFromSigner(signer)
	if err != nil {
		return nil, err
	}
	return PlanAndSignWithKeys(BuildCreateTokenTx(tokenInfo, creator, options.TxLimits), []cryptography.KeyPair{signer}, config, options)
}

// BuildCreateTokenTxAndSignHex builds, plans, signs and hex-encodes a create-token transaction.
func BuildCreateTokenTxAndSignHex(tokenInfo TokenInfo, signer cryptography.KeyPair, config *GasConfig, options PlanAndSignOptions) (string, error) {
	return signAndSerializeHex(BuildCreateTokenTxAndSign(tokenInfo, signer, config, options))
}

// BuildCreateTokenSeriesTx builds the Token.CreateTokenSeries call. Fees are planned from the
// message afterwards.
func BuildCreateTokenSeriesTx(tokenID uint64, seriesInfo SeriesInfo, creator Bytes32, limits TxLimits) TxMsg {
	args := CreateTokenSeriesArgs{TokenID: tokenID, Info: seriesInfo}
	return applyTxLimits(TxMsg{
		Type:    TxTypeCall,
		GasFrom: creator,
		Payload: MustSmallString(""),
		Msg: &TxMsgCall{
			ModuleID: uint32(ModuleIDToken),
			MethodID: uint32(TokenMethodCreateTokenSeries),
			Args:     Serialize(&args),
		},
	}, limits)
}

// BuildCreateTokenSeriesTxAndSign builds, plans against config and signs with in-memory keys,
// returning the envelope bytes. See PlanAndSignWithKeys.
func BuildCreateTokenSeriesTxAndSign(tokenID uint64, seriesInfo SeriesInfo, signer cryptography.KeyPair, config *GasConfig, options PlanAndSignOptions) ([]byte, error) {
	creator, err := publicKeyFromSigner(signer)
	if err != nil {
		return nil, err
	}
	return PlanAndSignWithKeys(BuildCreateTokenSeriesTx(tokenID, seriesInfo, creator, options.TxLimits), []cryptography.KeyPair{signer}, config, options)
}

// BuildCreateTokenSeriesTxAndSignHex builds, plans, signs and hex-encodes a create-series transaction.
func BuildCreateTokenSeriesTxAndSignHex(tokenID uint64, seriesInfo SeriesInfo, signer cryptography.KeyPair, config *GasConfig, options PlanAndSignOptions) (string, error) {
	return signAndSerializeHex(BuildCreateTokenSeriesTxAndSign(tokenID, seriesInfo, signer, config, options))
}

// updatableChainKeys are the _ keys an update may set: the chain's own settings, and _ifr, the
// inflation reset that the chain applies and does not store. _brn is not among them, because only
// genesis sets it.
var updatableChainKeys = map[string]bool{
	StandardMetaTokenStakingOrgID:          true,
	StandardMetaTokenStakingOrgThreshold:   true,
	StandardMetaTokenStakingRewardToken:    true,
	StandardMetaTokenStakingRewardPeriod:   true,
	StandardMetaTokenStakingRewardMul:      true,
	StandardMetaTokenStakingRewardDiv:      true,
	StandardMetaTokenStakingLock:           true,
	StandardMetaTokenStakingBoosterToken:   true,
	StandardMetaTokenStakingBoosterMul:     true,
	StandardMetaTokenStakingBoosterDiv:     true,
	StandardMetaTokenStakingBoosterLimit:   true,
	StandardMetaTokenInflationPeriod:       true,
	StandardMetaTokenInflationAmounts:      true,
	StandardMetaTokenInflationInitialBegin: true,
	StandardMetaTokenInflationInitialEnd:   true,
	StandardMetaTokenInflationForceReset:   true,
	StandardMetaTokenSealedContract:        true,
}

// BuildUpdateTokenMetadataTx builds the Token.UpdateTokenMetadata call, which the token owner or
// governance sends to change a token's metadata. The chain merges the update into the stored
// metadata field by field, so a field the update leaves out keeps its value.
// BuildContractSealUpdate returns the update that seals a token against VM contracts.
//
// A field is removed by sending it as an empty Array_Dynamic: VMTypeArrayDynamic holding an empty
// []VMDynamicVariable. It is the only value the chain reads as a removal. A Dynamic value without
// data is stored like any other value.
//
// The keys that start with _ belong to the chain. An update may set the chain's own settings: the
// staking keys, _ip, _ia, _iib, _iie and _sealed_c. It may also set _ifr, the inflation reset that
// the chain applies and does not store. It may name any other such key only to remove it. It may
// not name _brn at all.
//
// The planner has no formula for this call and prices it with the script budget, so the plan is
// an upper bound (FeePlan.Exact is false). Fees are planned from the message afterwards.
func BuildUpdateTokenMetadataTx(tokenID uint64, metadata VMDynamicStruct, owner Bytes32, limits TxLimits) (TxMsg, error) {
	if tokenID == 0 {
		return TxMsg{}, fmt.Errorf("tokenID must be between 1 and 2^64 - 1: the chain assigns no token id 0")
	}
	if len(metadata.Fields) == 0 {
		return TxMsg{}, fmt.Errorf("a metadata update needs at least one field")
	}
	// The chain takes the seal only as the Int64 1, and a seal cannot be removed.
	if seal := metadata.Get(StandardMetaTokenSealedContract); seal != nil && !isContractSeal(*seal) {
		return TxMsg{}, fmt.Errorf("_sealed_c must be the Int64 1: build it with BuildContractSealUpdate")
	}
	// Only genesis sets _brn, so the chain refuses an update that names it, a removal included.
	if metadata.Get(StandardMetaTokenPreBurn) != nil {
		return TxMsg{}, fmt.Errorf("_brn is set at genesis only")
	}
	// The chain refuses metadata that keeps a _ key it does not define. A token may hold such a
	// key from before the chain reserved these keys. Only an update that removes the key can then
	// succeed.
	for _, field := range metadata.Fields {
		key := field.Name.String()
		if strings.HasPrefix(key, "_") && !updatableChainKeys[key] && !removesField(field.Value) {
			return TxMsg{}, fmt.Errorf("%s is reserved for the chain: an update can only remove it", key)
		}
	}
	// The writer sorts the fields in place. The copy keeps the caller's order as it was.
	args := UpdateTokenMetadataArgs{
		TokenID:  tokenID,
		Metadata: VMDynamicStruct{Fields: append([]VMNamedDynamicVariable(nil), metadata.Fields...)},
	}
	argsBytes, err := serializeBlobChecked(&args)
	if err != nil {
		return TxMsg{}, err
	}
	return applyTxLimits(TxMsg{
		Type:    TxTypeCall,
		GasFrom: owner,
		Payload: MustSmallString(""),
		Msg: &TxMsgCall{
			ModuleID: uint32(ModuleIDToken),
			MethodID: uint32(TokenMethodUpdateTokenMetadata),
			Args:     argsBytes,
		},
	}, limits), nil
}

// BuildUpdateTokenMetadataTxAndSign builds, plans against config and signs with in-memory keys,
// returning the envelope bytes. See PlanAndSignWithKeys.
func BuildUpdateTokenMetadataTxAndSign(tokenID uint64, metadata VMDynamicStruct, signer cryptography.KeyPair, config *GasConfig, options PlanAndSignOptions) ([]byte, error) {
	owner, err := publicKeyFromSigner(signer)
	if err != nil {
		return nil, err
	}
	msg, err := BuildUpdateTokenMetadataTx(tokenID, metadata, owner, options.TxLimits)
	if err != nil {
		return nil, err
	}
	return PlanAndSignWithKeys(msg, []cryptography.KeyPair{signer}, config, options)
}

// BuildUpdateTokenMetadataTxAndSignHex builds, plans, signs and hex-encodes a token metadata update.
func BuildUpdateTokenMetadataTxAndSignHex(tokenID uint64, metadata VMDynamicStruct, signer cryptography.KeyPair, config *GasConfig, options PlanAndSignOptions) (string, error) {
	return signAndSerializeHex(BuildUpdateTokenMetadataTxAndSign(tokenID, metadata, signer, config, options))
}

// isContractSeal returns true if the value is written as the Int64 1, the only form of the seal
// the chain takes. The written bytes are compared, because the writer turns every Go integer type
// it takes for an Int64 into the same eight bytes.
func isContractSeal(value VMDynamicVariable) bool {
	written, err := serializeBlobChecked(&value)
	seal := contractSealField().Value
	return err == nil && bytes.Equal(written, Serialize(&seal))
}

// removesField returns true if the value removes its field. The chain reads only an empty
// Array_Dynamic as null.
func removesField(value VMDynamicVariable) bool {
	items, ok := value.Data.([]VMDynamicVariable)
	return value.Type == VMTypeArrayDynamic && ok && len(items) == 0
}

// BuildMintPhantasmaNonFungibleTx builds the Token.MintPhantasmaNonFungible call: one call, one
// recipient, one entry per minted instance, each naming the Phantasma series it is minted into and
// carrying the public ROM. Instances of several series may share one call. Fees are planned from
// the message afterwards.
func BuildMintPhantasmaNonFungibleTx(tokenID uint64, sender Bytes32, receiver Bytes32, tokens []PhantasmaNFTMintInfo, limits TxLimits) (TxMsg, error) {
	if len(tokens) == 0 {
		return TxMsg{}, fmt.Errorf("tokens must not be empty")
	}
	args := MintPhantasmaNonFungibleArgs{
		TokenID: tokenID,
		Address: receiver,
		Tokens:  append([]PhantasmaNFTMintInfo(nil), tokens...),
	}
	return applyTxLimits(TxMsg{
		Type:    TxTypeCall,
		GasFrom: sender,
		Payload: MustSmallString(""),
		Msg: &TxMsgCall{
			ModuleID: uint32(ModuleIDToken),
			MethodID: uint32(TokenMethodMintPhantasmaNonFungible),
			Args:     Serialize(&args),
		},
	}, limits), nil
}

// BuildMintPhantasmaNonFungibleSingleTx builds a single-instance Phantasma NFT mint.
func BuildMintPhantasmaNonFungibleSingleTx(tokenID uint64, phantasmaSeriesID *big.Int, sender Bytes32, receiver Bytes32, publicRom []byte, ram []byte, limits TxLimits) (TxMsg, error) {
	if err := requireBigInt("phantasmaSeriesID", phantasmaSeriesID); err != nil {
		return TxMsg{}, err
	}
	if ram == nil {
		ram = []byte{}
	}
	return BuildMintPhantasmaNonFungibleTx(
		tokenID,
		sender,
		receiver,
		[]PhantasmaNFTMintInfo{
			{
				PhantasmaSeriesID: NewIntX(phantasmaSeriesID),
				ROM:               publicRom,
				RAM:               ram,
			},
		},
		limits,
	)
}

// MustBuildMintPhantasmaNonFungibleSingleTx builds a single-instance Phantasma NFT mint and panics on validation errors.
func MustBuildMintPhantasmaNonFungibleSingleTx(tokenID uint64, phantasmaSeriesID *big.Int, sender Bytes32, receiver Bytes32, publicRom []byte, ram []byte, limits TxLimits) TxMsg {
	out, err := BuildMintPhantasmaNonFungibleSingleTx(tokenID, phantasmaSeriesID, sender, receiver, publicRom, ram, limits)
	if err != nil {
		panic(err)
	}
	return out
}

// BuildMintPhantasmaNonFungibleSingleTxAndSign builds, plans against config and signs a
// single-instance Phantasma NFT mint, returning the envelope bytes. See PlanAndSignWithKeys.
func BuildMintPhantasmaNonFungibleSingleTxAndSign(tokenID uint64, phantasmaSeriesID *big.Int, signer cryptography.KeyPair, receiver Bytes32, publicRom []byte, ram []byte, config *GasConfig, options PlanAndSignOptions) ([]byte, error) {
	sender, err := publicKeyFromSigner(signer)
	if err != nil {
		return nil, err
	}
	msg, err := BuildMintPhantasmaNonFungibleSingleTx(tokenID, phantasmaSeriesID, sender, receiver, publicRom, ram, options.TxLimits)
	if err != nil {
		return nil, err
	}
	return PlanAndSignWithKeys(msg, []cryptography.KeyPair{signer}, config, options)
}

// BuildMintPhantasmaNonFungibleSingleTxAndSignHex builds, plans, signs and hex-encodes a single-instance Phantasma NFT mint.
func BuildMintPhantasmaNonFungibleSingleTxAndSignHex(tokenID uint64, phantasmaSeriesID *big.Int, signer cryptography.KeyPair, receiver Bytes32, publicRom []byte, ram []byte, config *GasConfig, options PlanAndSignOptions) (string, error) {
	return signAndSerializeHex(BuildMintPhantasmaNonFungibleSingleTxAndSign(tokenID, phantasmaSeriesID, signer, receiver, publicRom, ram, config, options))
}

// BuildMintPhantasmaNonFungibleTxAndSign builds, plans against config and signs a Phantasma NFT
// mint, returning the envelope bytes. See PlanAndSignWithKeys.
func BuildMintPhantasmaNonFungibleTxAndSign(tokenID uint64, signer cryptography.KeyPair, receiver Bytes32, tokens []PhantasmaNFTMintInfo, config *GasConfig, options PlanAndSignOptions) ([]byte, error) {
	sender, err := publicKeyFromSigner(signer)
	if err != nil {
		return nil, err
	}
	msg, err := BuildMintPhantasmaNonFungibleTx(tokenID, sender, receiver, tokens, options.TxLimits)
	if err != nil {
		return nil, err
	}
	return PlanAndSignWithKeys(msg, []cryptography.KeyPair{signer}, config, options)
}

// BuildMintPhantasmaNonFungibleTxAndSignHex builds, plans, signs and hex-encodes a Phantasma NFT mint.
func BuildMintPhantasmaNonFungibleTxAndSignHex(tokenID uint64, signer cryptography.KeyPair, receiver Bytes32, tokens []PhantasmaNFTMintInfo, config *GasConfig, options PlanAndSignOptions) (string, error) {
	return signAndSerializeHex(BuildMintPhantasmaNonFungibleTxAndSign(tokenID, signer, receiver, tokens, config, options))
}

// GetNFTAddress derives a Carbon NFT address from token and instance ids.
func GetNFTAddress(carbonTokenID uint64, instanceID uint64) Bytes32 {
	var address Bytes32
	address[15] = 1
	putUint64LE(address[16:24], carbonTokenID)
	putUint64LE(address[24:32], instanceID)
	return address
}

// UnpackNFTAddress splits a Carbon NFT address into the token id and instance id it was derived
// from. It does not check the address form; see IsNFTAddress.
func UnpackNFTAddress(address Bytes32) (carbonTokenID uint64, instanceID uint64) {
	return uint64LE(address[16:24]), uint64LE(address[24:32])
}

// IsNFTAddress reports whether a 32-byte address is an NFT-derived address - the address every
// minted instance owns, which assets are sent to when they are infused into that NFT. The form is
// syntactic, the same test the chain applies: fifteen zero bytes, a 0x01 marker, then a nonzero
// token id and a nonzero instance id. PlanFees uses it to price the recipient's owner lookup.
func IsNFTAddress(address Bytes32) bool {
	if address[15] != 1 {
		return false
	}
	for i := 0; i < 15; i++ {
		if address[i] != 0 {
			return false
		}
	}
	tokenID, instanceID := UnpackNFTAddress(address)
	return tokenID != 0 && instanceID != 0
}

// UnpackNFTInstanceID splits a Carbon instance id into series id and mint number.
func UnpackNFTInstanceID(instanceID uint64) (seriesID uint32, mintNumber uint32) {
	return uint32(instanceID & 0xffffffff), uint32((instanceID >> 32) & 0xffffffff)
}

// ParseCreateTokenResult parses a create-token result into the Carbon token id.
func ParseCreateTokenResult(resultHex string) (uint64, error) {
	return parseCarbonResult(resultHex, func(r *Reader) (uint64, error) {
		return r.Read8U(), nil
	})
}

// MustParseCreateTokenResult parses a create-token result and panics on error.
func MustParseCreateTokenResult(resultHex string) uint64 {
	out, err := ParseCreateTokenResult(resultHex)
	if err != nil {
		panic(err)
	}
	return out
}

// ParseCreateTokenSeriesResult parses a create-series result into the Carbon series id.
func ParseCreateTokenSeriesResult(resultHex string) (uint32, error) {
	return parseCarbonResult(resultHex, func(r *Reader) (uint32, error) {
		return r.Read4U(), nil
	})
}

// MustParseCreateTokenSeriesResult parses a create-series result and panics on error.
func MustParseCreateTokenSeriesResult(resultHex string) uint32 {
	out, err := ParseCreateTokenSeriesResult(resultHex)
	if err != nil {
		panic(err)
	}
	return out
}

// ParseMintNonFungibleResult parses a Carbon NFT mint result into NFT addresses.
func ParseMintNonFungibleResult(carbonTokenID uint64, resultHex string) ([]Bytes32, error) {
	return parseCarbonResult(resultHex, func(r *Reader) ([]Bytes32, error) {
		count := r.ReadLengthFor(8)
		out := make([]Bytes32, count)
		for i := range out {
			out[i] = GetNFTAddress(carbonTokenID, r.Read8U())
		}
		return out, nil
	})
}

// MustParseMintNonFungibleResult parses a Carbon NFT mint result and panics on error.
func MustParseMintNonFungibleResult(carbonTokenID uint64, resultHex string) []Bytes32 {
	out, err := ParseMintNonFungibleResult(carbonTokenID, resultHex)
	if err != nil {
		panic(err)
	}
	return out
}

// ParseMintPhantasmaNonFungibleResult parses a Phantasma NFT mint result.
func ParseMintPhantasmaNonFungibleResult(resultHex string) ([]PhantasmaNFTMintResult, error) {
	return parseCarbonResult(resultHex, func(r *Reader) ([]PhantasmaNFTMintResult, error) {
		count := r.ReadLengthFor(40)
		out := make([]PhantasmaNFTMintResult, count)
		for i := range out {
			out[i].ReadCarbon(r)
		}
		return out, nil
	})
}

// MustParseMintPhantasmaNonFungibleResult parses a Phantasma NFT mint result and panics on error.
func MustParseMintPhantasmaNonFungibleResult(resultHex string) []PhantasmaNFTMintResult {
	out, err := ParseMintPhantasmaNonFungibleResult(resultHex)
	if err != nil {
		panic(err)
	}
	return out
}

// BuildTokenInfo validates inputs and builds a Carbon token definition.
func BuildTokenInfo(symbol string, maxSupply IntX, isNFT bool, decimals byte, owner Bytes32, metadata []byte, schemas []byte) (TokenInfo, error) {
	if err := CheckTokenSymbol(symbol); err != nil {
		return TokenInfo{}, err
	}
	if metadata == nil {
		return TokenInfo{}, fmt.Errorf("metadata is required for all tokens")
	}

	flags := TokenFlagsNone
	if isNFT {
		if !maxSupply.Is8ByteSafe() {
			return TokenInfo{}, fmt.Errorf("NFT maximum supply must fit into Int64")
		}
		if schemas == nil {
			return TokenInfo{}, fmt.Errorf("token schemas are required for NFTs")
		}
		flags = TokenFlagsNonFungible
	} else if maxSupply.BigInt().Sign() == 0 || !maxSupply.Is8ByteSafe() {
		flags = TokenFlagsBigFungible
	}

	symbolValue, err := NewSmallString(symbol)
	if err != nil {
		return TokenInfo{}, err
	}

	return TokenInfo{
		MaxSupply:    maxSupply,
		Flags:        flags,
		Decimals:     decimals,
		Owner:        owner,
		Symbol:       symbolValue,
		Metadata:     metadata,
		TokenSchemas: schemas,
	}, nil
}

// CheckTokenSymbol validates the Carbon token symbol format.
func CheckTokenSymbol(symbol string) error {
	if symbol == "" {
		return fmt.Errorf("symbol validation error: empty string is invalid")
	}
	if len(symbol) > 255 {
		return fmt.Errorf("symbol validation error: too long")
	}
	for i := 0; i < len(symbol); i++ {
		if symbol[i] < 'A' || symbol[i] > 'Z' {
			return fmt.Errorf("symbol validation error: only A-Z uppercase ASCII letters are allowed")
		}
	}
	return nil
}

func signAndSerializeHex(data []byte, err error) (string, error) {
	if err != nil {
		return "", err
	}
	return hex.EncodeToString(data), nil
}

func parseCarbonResult[T any](resultHex string, read func(*Reader) (T, error)) (out T, err error) {
	defer func() {
		if recovered := recover(); recovered != nil {
			err = fmt.Errorf("carbon result parse failed: %v", recovered)
		}
	}()

	data, err := DecodeHex(resultHex)
	if err != nil {
		return out, err
	}
	r := NewReader(data)
	out, err = read(r)
	if err != nil {
		return out, err
	}
	r.AssertEOF()
	return out, nil
}

func uint64LE(src []byte) uint64 {
	var value uint64
	for i := 0; i < 8; i++ {
		value |= uint64(src[i]) << (8 * i)
	}
	return value
}

func putUint64LE(dst []byte, value uint64) {
	for i := 0; i < 8; i++ {
		dst[i] = byte(value >> (8 * i))
	}
}

func publicKeyFromSigner(signer cryptography.KeyPair) (Bytes32, error) {
	if signer == nil {
		return Bytes32{}, fmt.Errorf("key pair is required")
	}
	return Bytes32FromPublicKey(signer.PublicKey())
}
