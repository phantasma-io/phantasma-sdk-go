package carbon

// Standard metadata keys the chain recognises in token, series and chain metadata. The fee planner
// reads the token keys that change a creation's bill (`_brn`, `_ip`, `_soi`, `_srt`) out of the
// CreateToken call; the builders write `_i` into series metadata and NFT ROMs. The token keys that
// start with `_` belong to the chain, and BuildUpdateTokenMetadataTx says which of them an update
// may set.
const (
	// StandardMetaID is the reserved Carbon metadata field for Phantasma IDs.
	StandardMetaID = "_i"

	StandardMetaChainAddress    = "_a"
	StandardMetaChainName       = "_n"
	StandardMetaChainNexus      = "_x"
	StandardMetaChainTokenomics = "_t"

	StandardMetaTokenStakingOrgID        = "_soi"
	StandardMetaTokenStakingOrgThreshold = "_sot"
	StandardMetaTokenStakingRewardToken  = "_srt"
	StandardMetaTokenStakingRewardPeriod = "_srp"
	StandardMetaTokenStakingRewardMul    = "_srm"
	StandardMetaTokenStakingRewardDiv    = "_srd"
	StandardMetaTokenStakingLock         = "_sl"
	StandardMetaTokenStakingBoosterToken = "_sbt"
	StandardMetaTokenStakingBoosterMul   = "_sbm"
	StandardMetaTokenStakingBoosterDiv   = "_sbd"
	StandardMetaTokenStakingBoosterLimit = "_sbl"
	StandardMetaTokenPhantasmaScript     = "_phs"
	StandardMetaTokenPhantasmaABI        = "_phb"
	StandardMetaTokenPreBurn             = "_brn"
	StandardMetaTokenInflationPeriod     = "_ip"

	StandardMetaTokenInflationAmounts      = "_ia"
	StandardMetaTokenInflationInitialBegin = "_iib"
	StandardMetaTokenInflationInitialEnd   = "_iie"
	// StandardMetaTokenInflationForceReset is the inflation reset, the Int64 0 or 1. The chain
	// applies it and does not store it.
	StandardMetaTokenInflationForceReset = "_ifr"
	// StandardMetaTokenSealedContract seals a token against VM contracts. It holds the Int64 1.
	StandardMetaTokenSealedContract = "_sealed_c"
)
