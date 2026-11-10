# Carbon

`pkg/carbon` contains Phantasma Phoenix Carbon serialization, transaction, signing, token and VM schema helpers.

## Serialization

Use `Writer` and `Reader` when implementing custom Carbon blobs:

```go
w := carbon.NewWriter()
w.Write8U(42)
symbol, err := carbon.NewSmallString("SOUL")
if err != nil {
    log.Fatal(err)
}
symbol.WriteCarbon(w)
bytes := w.Bytes()

r := carbon.NewReader(bytes)
value := r.Read8U()
```

Supported primitives include fixed-size byte arrays, signed/unsigned integers, Carbon BigInt, `IntX`, `SmallString`, byte arrays, and arrays of Carbon blobs.

## Transactions

Core transaction models:

- `TxMsg`
- `TxMsgCall`
- `TxMsgTransferFungible`
- `TxMsgTransferNonFungible`
- `TxMsgBurnFungible`
- `TxMsgBurnNonFungible`
- `TxMsgTrade`
- `SignedTxMsg`
- `Witness`
- `ChainConfig`
- `GasConfig`
- `TokenListing`
- `MarketConfig`

Signing helpers take one key per witness the message needs - a native transfer takes the sender's
key, a gas-payer transfer the gas payer's and the owner's keys in any order, a call the keys of every
witness it will carry. `SignTxMsgWith` signs through `carbon.TxSigner`s instead (a hardware wallet, a
signing service; `carbon.KeyPairSigner` wraps in-memory keys). A message whose `MaxGas` is zero is
unplanned and is refused: plan it first.

```go
signed, err := carbon.SignTxMsg(tx, keyPair)
if err != nil {
    log.Fatal(err)
}
encoded, err := carbon.SignAndSerializeTxMsg(tx, keyPair)
if err != nil {
    log.Fatal(err)
}
hexEncoded, err := carbon.SignAndSerializeTxMsgHex(tx, keyPair)
if err != nil {
    log.Fatal(err)
}
gasPayerTx, err := carbon.SignTxMsg(tx, payerKeys, ownerKeys)
if err != nil {
    log.Fatal(err)
}
_, _, _, _ = signed, encoded, hexEncoded, gasPayerTx
```

## Token Module

Token builders assemble the message only and carry no prices: they take `TxLimits`, and a message
built without a `MaxGas` is unplanned until `PlanFees` (or the RPC client's fee planner) prices it
from the message. The `...AndSign` helpers plan against a `GasConfig` and sign in one step
(`PlanAndSignOptions`, `PlanAndSignWithKeys`).

- `BuildTransferFungibleTx`
- `BuildTransferNonFungibleTx`
- `BuildMintFungibleTx`
- `BuildBurnFungibleTx`
- `BuildBurnNonFungibleTx`
- `BuildCreateTokenTx`
- `BuildCreateTokenTxAndSign`
- `BuildCreateTokenTxAndSignHex`
- `BuildCreateTokenSeriesTx`
- `BuildCreateTokenSeriesTxAndSign`
- `BuildCreateTokenSeriesTxAndSignHex`
- `BuildUpdateTokenMetadataTx`
- `BuildUpdateTokenMetadataTxAndSign`
- `BuildUpdateTokenMetadataTxAndSignHex`
- `BuildMintPhantasmaNonFungibleTx`
- `BuildMintPhantasmaNonFungibleTxAndSign`
- `BuildMintPhantasmaNonFungibleTxAndSignHex`
- `BuildMintPhantasmaNonFungibleSingleTx`
- `BuildMintPhantasmaNonFungibleSingleTxAndSign`
- `BuildMintPhantasmaNonFungibleSingleTxAndSignHex`

Argument/result blobs:

- `MintFungibleArgs`
- `MintNonFungibleArgs`
- `MintPhantasmaNonFungibleArgs`
- `TransferFungibleArgs`
- `TransferNonFungibleArgs`
- `BurnFungibleArgs`
- `BurnNonFungibleArgs`
- `CreateTokenSeriesArgs`
- `CreateMintedTokenSeriesArgs`
- `UpdateTokenMetadataArgs`
- `UpdateSeriesMetadataArgs`
- `MintNonFungibleResult`
- `PhantasmaNFTMintResult`
- `ParseCreateTokenResult`
- `ParseCreateTokenSeriesResult`
- `ParseMintNonFungibleResult`
- `ParseMintPhantasmaNonFungibleResult`

Metadata helpers:

- `PrepareStandardTokenSchemas`
- `BuildTokenSchemasFromFields`
- `ParseTokenSchemasJSON`
- `TokenSchemasFromJSON`
- `SerializeTokenSchemas`
- `SerializeTokenSchemasHex`
- `BuildAndSerializeTokenSchemas`
- `VerifyTokenSchemas`
- `BuildTokenMetadata`
- `MustBuildTokenMetadata`
- `BuildTokenMetadataWithOptions` (`TokenMetadataOptions`)
- `MustBuildTokenMetadataWithOptions`
- `BuildContractSealUpdate`
- `BuildTokenSeriesMetadata`
- `MustBuildTokenSeriesMetadata`
- `BuildNFTRom`
- `MustBuildNFTRom`
- `BuildPhantasmaNFTPublicMintSchema`
- `BuildPhantasmaNFTRom`
- `MustBuildPhantasmaNFTRom`
- `BuildTokenInfo`
- `BuildSeriesInfo`
- `MustBuildSeriesInfo`

`Build...` helpers return validation errors for user-supplied metadata and schema mismatches. `MustBuild...` helpers are for constants/tests and panic on the same invalid input.

The README section "NFT token schemas and metadata values" describes the schemas JSON, the fields of a struct field included, and the value each type takes (`MetadataDynamicValue` for a Dynamic field). The README sections "Changing token metadata", "Sealing a token against contracts" and "Reserved metadata keys" describe the metadata update, the seal and the `_` keys that belong to the chain.

Address helpers:

- `Bytes32FromPublicKey`
- `Bytes32FromPhantasmaAddress`
- `Bytes32FromPhantasmaAddressText`
- `MustBytes32FromPhantasmaAddressText`
- `GetNFTAddress`
- `UnpackNFTInstanceID`

## Fee Planning

Fee planning computes the gas offer and storage ceiling of a message from the message itself and the
chain's gas config; see the README section "Fee planning: build, plan, sign, send" for the flow.

- `PlanFees(msg, &config, FeePlanOptions{})` recognises the operation, reads every message fact out of
  the message (counts, sizes, token ids, an NFT-address recipient, the token flags and metadata keys
  of a creation) and prices it; `FeePlan.Apply(msg)` writes the plan into a copy of the message.
- `FeePlanOptions` carry the chain-state facts the message does not (`RecipientHoldsToken`,
  `Int64Balances`, `TokenBurnedBefore`, `SupplyRowExists`, `UniqueSeries`, `RomWithoutMetaID`,
  `SeriesWithoutMetaID`); the zero value of each is the costlier reading. `Infusions` - what a burned
  NFT holds - has no costlier reading and is required to plan a burn here; the RPC client's planner
  reads it from the chain. `WitnessCount` is required for the witness-array types.
- `EstimateNativeFee(kind, &config, NativeFeeParams{})` is the calculator underneath, for callers that
  hold sizes rather than a message; `NativeFeeKind` lists the modelled operations.
- `RequiredWitnesses(msg)` and `EnvelopeBytes(msg, witnessCount)` size the signed envelope without a key.
- `TxSigner`, `KeyPairSigner`, `KeyPairSigners`, `SignTxMsgWith`: multi-witness signing through any
  signer; `PlanAndSignWithKeys` and the `Build...TxAndSign` helpers plan and sign in one step.
- `TxLimits`, `DefaultTxExpiry`, `DefaultExpiry`, `ExpiryWithin`: the limits a builder writes.
- `SummarizeFeePlan` / `SummarizeFeePlanWithDecimals`: a plan in KCAL and SOUL for display.
- `IsNFTAddress`, `UnpackNFTAddress`: the NFT-derived address form the planner reads recipients by.

## Example

```go
schemas := carbon.PrepareStandardTokenSchemas(false)
serializedSchemas := carbon.SerializeTokenSchemas(schemas)

metadata, err := carbon.BuildTokenMetadata(map[string]string{
    "name": "Example Art",
    "icon": "data:image/png;base64,iVBORw0KGgo=",
    "url": "https://example.com",
    "description": "Example Carbon NFT token",
})
if err != nil {
    log.Fatal(err)
}

owner, err := carbon.Bytes32FromPublicKey(keyPair.PublicKey())
if err != nil {
    log.Fatal(err)
}

tokenInfo, err := carbon.BuildTokenInfo(
    "ART",
    carbon.NewIntX(big.NewInt(1000)),
    true,
    0,
    owner,
    metadata,
    serializedSchemas,
)
if err != nil {
    log.Fatal(err)
}

gasConfig, err := client.GetGasConfig(ctx)
if err != nil {
    log.Fatal(err)
}
config, err := gasConfig.ToGasConfig()
if err != nil {
    log.Fatal(err)
}

signedTx, err := carbon.BuildCreateTokenTxAndSign(tokenInfo, keyPair, &config, carbon.PlanAndSignOptions{})
```

For deterministic Phantasma NFT mints, build the public ROM without chain-owned `_i` and nested `rom` fields:

```go
publicRom, err := carbon.BuildPhantasmaNFTRom(schemas.ROM, []carbon.MetadataField{
    {Name: "name", Value: "My NFT #1"},
    {Name: "description", Value: "This is my first NFT!"},
    {Name: "imageURL", Value: "https://example.com/nft.png"},
    {Name: "infoURL", Value: "https://example.com/nft"},
    {Name: "royalties", Value: int32(0)},
})
if err != nil {
    log.Fatal(err)
}

receiver, err := carbon.Bytes32FromPhantasmaAddressText("put receiver address here")
if err != nil {
    log.Fatal(err)
}

signedTx, err := carbon.BuildMintPhantasmaNonFungibleSingleTxAndSign(
    42,
    big.NewInt(777),
    keyPair,
    receiver,
    publicRom,
    nil,
    &config,
    carbon.PlanAndSignOptions{},
)
```

Chain-state facts the message does not carry (whether the series is unique, whether the token's supply
row exists) are priced at their covering reading unless stated in `PlanAndSignOptions.FeePlanOptions`;
the unused part of the offer is refunded.
