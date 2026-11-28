<p align="center">
<img src="./.github/phantasma-sdk-go.jpg" width="300px" alt="logo">
</p>
<p align="center">
  <b>Go</b> SDK for the <a href="https://phantasma.io">Phantasma</a> blockchain.
</p>

<hr />

![License](https://img.shields.io/github/license/phantasma-io/phantasma-sdk-go.svg?style=popout)

# Overview

This project aims to be an easy to use SDK for the Phantasma blockchain.

# Documentation

## Installation

Requires Go 1.25 or newer. The module is developed with the Go 1.26 toolchain.

`phantasma-sdk-go` is distributed as a library that includes all SDK functionality.

```
go get -u github.com/phantasma-io/phantasma-sdk-go
```

## Getting started
To start interacting with Phantasma blockchain you need to choose the network and create an RPC client. All typed RPC methods take `context.Context` as their first argument so callers can set deadlines and cancellation.

```go
ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
defer cancel()

client := rpc.NewRPCTestnet()
// client := rpc.NewRPCMainnet()
```

To create a new key pair structure from private key in WIF format use following code:
```go
keyPair, err := cryptography.FromWIF("put WIF here")
if err != nil {
    log.Fatalf("creating key pair: %v", err)
}
```

To get detailed description of tokens deployed on the chain and read token characteristics you can use following code:

```go
chainTokens, err := client.GetTokens(ctx, false)
if err != nil {
    log.Fatal(err)
}

for _, token := range chainTokens {
    if token.Symbol == "SOUL" && token.IsFungible() {
        fmt.Println("Token SOUL is fungible")
        break
    }
}
```

Code samples in the following sections of this documentation use `client` and `keyPair` structures which should be initialized in advance.

## Carbon transactions and token builders

The SDK includes `pkg/carbon` for Phantasma Phoenix Carbon transaction serialization and token-module calls. This package mirrors the C#/TS/C++ SDK model:

- fixed-width Carbon types: `Bytes16`, `Bytes32`, `Bytes64`, `SmallString`, `IntX`;
- `TxMsg`, `SignedTxMsg`, witnesses, call sections, and trade payloads;
- VM schema structures used by token metadata;
- token-module argument/result blobs for create token, create series, mint, transfer, burn and metadata update calls;
- high-level helpers for token metadata, NFT ROM/RAM, standard NFT schemas, transaction signing, and NFT address/instance-id conversion.

Example: build, plan and sign a Phantasma NFT mint transaction:

```go
signer, err := cryptography.FromWIF("put WIF here")
if err != nil {
    log.Fatal(err)
}

receiver, err := carbon.Bytes32FromPhantasmaAddressText("put receiver address here")
if err != nil {
    log.Fatal(err)
}

schemas := carbon.PrepareStandardTokenSchemas(false)
publicRom, err := carbon.BuildPhantasmaNFTRom(schemas.ROM, []carbon.MetadataField{
    {Name: "name", Value: "Example NFT"},
    {Name: "description", Value: "Minted with phantasma-sdk-go Carbon helpers"},
    {Name: "imageURL", Value: "https://example.com/nft.png"},
    {Name: "infoURL", Value: "https://example.com/nft"},
    {Name: "royalties", Value: int32(0)},
})
if err != nil {
    log.Fatal(err)
}

// Builders carry no prices: the mint is planned against the chain's gas config from the message.
gasConfig, err := client.GetGasConfig(ctx)
if err != nil {
    log.Fatal(err)
}
config, err := gasConfig.ToGasConfig()
if err != nil {
    log.Fatal(err)
}

signedTx, err := carbon.BuildMintPhantasmaNonFungibleSingleTxAndSignHex(
    42,                 // Carbon token id
    big.NewInt(1),      // Phantasma series id
    signer,
    receiver,
    publicRom,
    nil,                // RAM
    &config,
    carbon.PlanAndSignOptions{},
)
if err != nil {
    log.Fatal(err)
}

txHash, err := client.SendCarbonTransaction(ctx, signedTx)
if err != nil {
    log.Fatal(err)
}
fmt.Println("Carbon tx hash:", txHash)
```

See `docs/carbon.md` for the package-level API map.
Carbon `Build...` helpers return validation errors for user input; `MustBuild...` variants are available only when panic-on-invalid-input is intentional.

## Fee planning: build, plan, sign, send

Under gas model v2 the chain bills every byte a transaction puts in the block, and it escrows every
new storage row. The fee of a native operation is therefore a function of the message and the chain's
prices, and the SDK computes it from the message. Builders carry no prices. A message built without a
`MaxGas` has a zero offer, which marks it as unplanned and refuses to sign. The steps are:

1. **Build** the message with a builder (`carbon.BuildTransferFungibleTx`, `carbon.BuildCreateTokenTx`,
   `carbon.BuildMintPhantasmaNonFungibleTx`, ...). The builders write only the limits you pass
   (`carbon.TxLimits`).
2. **Plan** it against the chain: `client.Fees().Plan(ctx, msg, rpc.PlanRequestOptions{})` reads the
   chain's gas config through the client (cached for a minute), recognises the operation and prices it.
   For every operation the SDK models, the bill is exact for the facts it was given. Some of the
   price depends on chain state the message does not carry. Examples are whether the recipient
   already holds the token, and which mode a series mints in. Each such fact is taken at the value
   that costs MORE, so an unstated plan is an upper bound the settlement can only undercut, and the
   unused part of the offer is refunded. State what you know in `PlanRequestOptions` to get the exact
   quote. A burn of an NFT is planned for what the NFT holds: the client reads the NFT's address for
   you, and the pure `carbon.PlanFees` demands the list.
3. **Sign** with every witness the message needs: `carbon.SignTxMsg(planned, keys...)` for in-memory
   keys, `carbon.SignTxMsgWith(ctx, planned, signers...)` for a `carbon.TxSigner` such as a hardware
   wallet. A gas-payer transfer takes the payer's and the owner's keys; the SDK puts them in the order
   the chain reads.
4. **Send** the envelope with `client.SendCarbonTransaction(ctx, hex)`.

`client.SendTransaction(ctx, msg, signers, rpc.SendTransactionOptions{})` does all four in one step,
plus a pre-flight. A token creation pays its policy fee before the chain looks at the symbol, so the
client asks whether the symbol is taken and refuses to send unless the chain answered that it is free.
`rpc.PreflightTransaction` reports that verdict to callers that want to decide for themselves.

```go
owner := carbon.MustBytes32FromPublicKey(keyPair.PublicKey())
msg := carbon.BuildTransferFungibleTx(carbon.TransferFungibleParams{
    From:    owner,
    To:      receiver,
    TokenID: 1, // KCAL
    Amount:  100_000_000,
})

plan, err := client.Fees().Plan(ctx, msg, rpc.PlanRequestOptions{})
if err != nil {
    log.Fatal(err)
}
summary := carbon.SummarizeFeePlan(plan)
fmt.Printf("gas %s KCAL, storage deposit up to %s SOUL\n", summary.GasBill, summary.StorageCeiling)

// The wallet shows the summary and asks; then:
hash, err := client.SendTransaction(ctx, msg, carbon.KeyPairSigners(keyPair), rpc.SendTransactionOptions{})
if err != nil {
    log.Fatal(err)
}
```

### Which fact each operation reads

Only the facts an operation reads can move its price, so this table is the whole of what is worth
stating. Every option is a `bool` whose zero value is the reading that costs MORE, so the defaults
below are what an empty `FeePlanOptions` assumes. One storage quantum is `DataEscrowPerRow` of escrow
plus 25 gas units of block data, and the chain's `FeeMultiplier` scales both. Balance rows of the gas
and data tokens are free, so for those tokens `RecipientHoldsToken` changes nothing.

| `NativeFeeKind` | facts it reads | what the default assumes | what the default costs |
|---|---|---|---|
| `NativeFeeTransferFungible` | `RecipientHoldsToken` | the recipient has no row for this token | 1 quantum |
| `NativeFeeTransferNonFungible` | `RecipientHoldsToken` | the recipient has no row for this token | 1 quantum |
| `NativeFeeMintFungible` | `RecipientHoldsToken`, `SupplyRowExists`, `Int64Balances` | no recipient row; the supply row was dropped and must be recreated; the resulting balance needs the widest answer | 1 quantum each, and 24 more result bytes (33 against 9) |
| `NativeFeeBurnFungible` | `TokenBurnedBefore`, `SupplyRowExists`, `Int64Balances` | the token's burnt counter does not exist yet; the supply row must be recreated; widest answer | 1 quantum each, and 24 more result bytes |
| `NativeFeeMintNonFungible` | `RecipientHoldsToken`, `SupplyRowExists`, `RomWithoutMetaID` | as above, plus: the ROM carries an `_i` id, which is indexed in one more row | 1 quantum each, and 1 quantum per instance for the id |
| `NativeFeeMintPhantasmaNonFungible` | `RecipientHoldsToken`, `SupplyRowExists`, `UniqueSeries` | as above, plus: the series mints duplicates | 1 quantum each, and one query fee per instance plus one per distinct series |
| `NativeFeeBurnNonFungible` | `TokenBurnedBefore`, `SupplyRowExists`, **`Infusions` (required)** | burnt counter does not exist; supply row must be recreated | 1 quantum each. `Infusions` has no default at all. A burn returns whatever the NFT holds, and there is no upper bound on that, so the plan demands the list and `client.Fees()` reads it from the chain. `RomWithoutMetaID` is read here too but cannot move the bill: a burn deletes more rows than it creates, so its net storage growth is zero either way |
| `NativeFeeCreateToken` | none | nothing is assumed | the price comes entirely from the message: the symbol length, the serialized `TokenInfo`, and which keys its metadata carries |
| `NativeFeeCreateTokenSeries` | `SeriesWithoutMetaID` | the series metadata carries an `_i` id | 1 quantum |
| `NativeFeeRegisterName` | none | nothing is assumed | governance rows are free data; the price is the length-shifted policy fee and the envelope |
| `NativeFeeScript` | none | 5000 work units, 512 event bytes and 4 storage quanta, per unmodelled call | a budget and never a prediction. `plan.Exact` is `false` whenever one is present |

Notes:

- `plan.Kinds` says which operations were priced. A `CallMulti` performs several, and each one is
  priced and then summed, because the chain bills a batch as the sum of its calls with the envelope
  counted once. One kind is a budget and not a formula: `carbon.NativeFeeScript`, which covers VM
  scripts and calls the SDK does not model. Their work depends on execution.
- `plan.Exact` says whether the number is a prediction or a ceiling. It is `true` when nothing the
  plan had to assume could have changed it. It is `false` when a costlier reading decided part of the
  price, or when a part of the message had to be budgeted. A wallet shows the amount when the flag is
  `true`, and "up to" in front of the amount when it is `false`. The flag is answered by pricing the
  message a second time with every fact at its cheaper reading, so it is about THIS message and not
  about which options you set. A KCAL transfer is exact with nothing stated, because the chain's own
  token rows are free and `RecipientHoldsToken` cannot move its price.
- `carbon.BurnedInstances(msg)` names the NFT instances a message burns, in any shape. It covers the
  native burn types, a `Token.BurnNonFungible` call, and every such call inside a `CallMulti`. Use it
  to tell whether `Infusions` is required. An empty answer means the list is not required.
- `carbon.SummarizeFeePlan` renders a plan in KCAL and SOUL. `plan.Apply(msg)` returns the message
  with the plan written in when you sign yourself.
- A message keeps a default lifetime of 45 seconds. When a person sits between building and signing,
  set `TxLimits.Expiry` from the chain's own window with `carbon.ExpiryWithin(params.ExpiryWindow, 0)`,
  where `params, _ := client.Fees().ChainParams(ctx, false)`.
- Calls whose witness set the caller chooses (token creation, series creation, Phantasma mints, name
  registration, and every batch) need `WitnessCount` in the plan options. `SendTransaction` and the
  `Build...TxAndSign` helpers fill it in from the signers they are given.
- The node's `EstimateTransaction` gives the exact bill of a script, which the SDK can only budget.
- A node that refuses a request with an HTTP error and a JSON-RPC body surfaces the body as a
  `*jsonrpc.RPCError`, so `errors.As` tells the node's refusal from a transport failure.

The `examples` application has a read-only "plan a Carbon transfer fee" entry in its wallet menu.

## NFT token schemas and metadata values

An NFT token is created with three schemas: `seriesMetadata` (the data a series shares), `rom` (the
data an NFT gets at its mint and keeps) and `ram` (the data of an NFT that can change). The schemas of
a token cannot change after it is created. `carbon.TokenSchemasFromJSON` builds them from JSON. A
field is `{ "name": ..., "type": ... }`, and the type is a VM type name such as `String`, `Int32`,
`Bytes32` or `Array_Int64`. A `Struct` or `Array_Struct` field also lists the fields of its struct, in
the same form:

```json
{
  "seriesMetadata": [],
  "rom": [
    { "name": "name", "type": "String" },
    { "name": "description", "type": "String" },
    { "name": "imageURL", "type": "String" },
    { "name": "infoURL", "type": "String" },
    { "name": "royalties", "type": "Int32" },
    {
      "name": "stats",
      "type": "Struct",
      "fields": [
        { "name": "level", "type": "Int32" },
        { "name": "class", "type": "String" }
      ]
    }
  ],
  "ram": []
}
```

The SDK adds its own fields: `_i` and `rom` to the `rom` schema, and `_i`, `mode` and `rom` to the
`seriesMetadata` schema. The fields `name`, `description`, `imageURL`, `infoURL` and `royalties` must
be in `rom` or in `seriesMetadata`.

The builders of NFT data and series metadata (`carbon.BuildPhantasmaNFTRom`, `carbon.BuildNFTRom`,
`carbon.BuildTokenSeriesMetadata`) take each value as `MetadataField.Value` and check it against the
field's type:

| Type | Value |
|---|---|
| `String` | a `string` that is not blank |
| `Int8`, `Int16`, `Int32` | a value of a Go integer type |
| `Int64` | the same, or a string of decimal digits such as `"-12"` or `"9007199254740993"` |
| `Int256` | the same, or a `*big.Int`, a `big.Int` or a `carbon.IntX` |
| `Bytes` | a `[]byte` |
| `Bytes16`, `Bytes32`, `Bytes64` | a `carbon.Bytes16`, `carbon.Bytes32` or `carbon.Bytes64` |
| `Struct` | a `carbon.VMDynamicStruct` with every field of the struct and no other; each value is checked as for a field of its type |
| `Dynamic` | a `carbon.MetadataDynamicValue`: the type and the value |
| `Array_Int64` | an `[]int64`, or a `[]string` or an `[]any` of values given as for `Int64` |
| `Array_Int256` | a `[]*big.Int`, a `[]string` or an `[]any` of values given as for `Int256` |
| `Array_Dynamic` | a `[]carbon.MetadataDynamicValue` |
| `Array_Struct` | a `carbon.VMStructArray`; each struct is checked as a `Struct` value |
| other `Array_...` types | a slice of the item type, such as `[]string`, `[]int32` or `[][]byte` |

```go
schemas, err := carbon.TokenSchemasFromJSON(schemasJSON)
if err != nil {
    log.Fatal(err)
}
publicRom, err := carbon.BuildPhantasmaNFTRom(schemas.ROM, []carbon.MetadataField{
    {Name: "name", Value: "Hero"},
    {Name: "description", Value: "An NFT with a struct field"},
    {Name: "imageURL", Value: "https://example.com/hero.png"},
    {Name: "infoURL", Value: "https://example.com/hero"},
    {Name: "royalties", Value: int32(0)},
    {Name: "stats", Value: carbon.VMDynamicStruct{Fields: []carbon.VMNamedDynamicVariable{
        carbon.MustVMNamedDynamicVariable("level", carbon.VMTypeInt32, int32(3)),
        carbon.MustVMNamedDynamicVariable("class", carbon.VMTypeString, "mage"),
    }}},
})
if err != nil {
    log.Fatal(err)
}
```

The chain stores a value of any type in a `Dynamic` field, together with that type. The SDK takes
such a value as a `carbon.MetadataDynamicValue`, whose `Value` is given as for a field of its `Type`.
The `Type` cannot be `Dynamic`, `Array_Dynamic`, `Struct` or `Array_Struct`. A `Dynamic` field also
takes a `carbon.VMDynamicVariable`, and an `Array_Dynamic` field a `[]carbon.VMDynamicVariable`, which
are stored as they are given. Read back by its schema, a `Dynamic` field is a `VMDynamicVariable` of
type `Dynamic` whose `Data` is the stored value, a `VMDynamicVariable` of that value's own type.

## Changing token metadata

`carbon.BuildUpdateTokenMetadataTx` builds `Token.UpdateTokenMetadata`, signed by the token owner. The
chain merges an update into the stored metadata field by field, so a field the update does not name
keeps its value. A field is removed by sending it as an empty `Array_Dynamic`. This is the only value
the chain reads as a removal:

```go
owner := carbon.MustBytes32FromPublicKey(keyPair.PublicKey())
update := carbon.VMDynamicStruct{Fields: []carbon.VMNamedDynamicVariable{
    carbon.MustVMNamedDynamicVariable("description", carbon.VMTypeString, "A new description"),
    carbon.MustVMNamedDynamicVariable("website", carbon.VMTypeArrayDynamic, []carbon.VMDynamicVariable{}),
}}
msg, err := carbon.BuildUpdateTokenMetadataTx(tokenID, update, owner, carbon.TxLimits{})
if err != nil {
    log.Fatal(err)
}
hash, err := client.SendTransaction(ctx, msg, carbon.KeyPairSigners(keyPair), rpc.SendTransactionOptions{})
if err != nil {
    log.Fatal(err)
}
```

The planner prices `Token.UpdateTokenMetadata` with the script budget, so its plan is an upper bound
(`plan.Exact` is `false`). The chain charges the transfer fee and the storage the update adds.

## Sealing a token against contracts

A sealed token never gets a VM contract, from its owner or from governance. Only a token without a
contract can be sealed, and the seal cannot be removed.

The seal blocks VM contracts only. A sealed token can be minted, transferred and burned, and it can
get new NFT series and NFT mints. Its other metadata fields can be changed.

The seal is the metadata field `_sealed_c` (`carbon.StandardMetaTokenSealedContract`) holding the
Int64 value 1.

Seal a token when it is created:

```go
metadata, err := carbon.BuildTokenMetadataWithOptions(fields, carbon.TokenMetadataOptions{SealContract: true})
```

Seal a token that already exists:

```go
msg, err := carbon.BuildUpdateTokenMetadataTx(tokenID, carbon.BuildContractSealUpdate(), owner, carbon.TxLimits{})
if err != nil {
    log.Fatal(err)
}
hash, err := client.SendTransaction(ctx, msg, carbon.KeyPairSigners(keyPair), rpc.SendTransactionOptions{})
```

## Reserved metadata keys

Token metadata keys that start with `_` belong to the chain: the staking settings, the inflation
settings, the contract seal and `_brn`, the burned supply that genesis recorded for a token. The chain
refuses any other key that starts with `_`. It refuses `_brn` in an update, because only genesis sets
it.

The SDK refuses these keys before anything is signed. `carbon.BuildTokenMetadata` takes no key that
starts with `_` among its string fields, because the chain's own keys are typed values.
`carbon.BuildUpdateTokenMetadataTx` lets an update set the chain's own keys. It lets an update name
any other `_` key only to remove it.

## Carbon RPC wrappers

The RPC client now exposes the Carbon endpoints used by the current C#/TS SDKs. Important additions include:

- chain/block lookup: `GetChains`, `GetChain`, `GetNexus`, `GetBlockByHash`, `GetLatestBlock`, `GetTransactionByBlockHashAndIndex`;
- contract/organization lookup: `GetContracts`, `GetContractByName`, `GetContractByAddress`, `GetOrganization`, `GetOrganizations`, `GetOrganizationMembers`, `GetOrganizationMember`;
- Carbon token views: `GetTokensByOwner`, `GetTokenWithID`, `GetTokenSeries`, `GetTokenSeriesByID`, `GetTokenNFTs`, `GetAccountFungibleTokens`, `GetAccountNFTs`, `GetAccountOwnedTokens`, `GetAccountOwnedTokenSeries`;
- archive and auction helpers: `GetArchive`, `ReadArchive`, `WriteArchive`, `GetAuctionsCount`, `GetAuctions`, `GetAuction`;
- transaction broadcast: `SendCarbonTransaction`, and `SendTransaction`, which plans, pre-flights, signs and sends in one step.

Cursor-paginated endpoints return `response.CursorPaginatedResult[T]`.
Carbon token id filters use `uint64`, Carbon series id filters use `uint32`, and `0` means no Carbon id filter. `GetTokenNFTsWithSeriesID` accepts the Phantasma Series ID string filter exposed by current RPC nodes.
Use `client.Call(ctx, method, params...)` for low-level calls that need request cancellation or deadlines.

## Public package surface

Prefer the high-level packages for application code:

- `pkg/rpc` and `pkg/rpc/response` for node calls and typed RPC results;
- `pkg/carbon` for Carbon transactions, serialization, token builders, and signing;
- `pkg/vm/script_builder` for classic VM scripts;
- `pkg/cryptography` for keys, addresses, signatures, and WIF handling;
- `pkg/blockchain` for classic VM transaction objects.

Lower-level packages such as `pkg/io`, `pkg/jsonrpc`, `pkg/domain`, and `pkg/vm` remain available for advanced serialization and migration work, but application code should avoid depending on their internals unless it needs that wire-level control.

## Script Builder

Building a script is the main entry point for transaction and contract interactions. The script must match the target contract or interop ABI.

The `CallContract` and `CallInterop` methods are the primary entry points for creating scripts.

```
func (s ScriptBuilder) CallContract(contractName, method string, args ...interface{}) ScriptBuilder
```

```
func (s ScriptBuilder) CallInterop(method string, args ...interface{}) ScriptBuilder
```

The available `CallInterop` functions are listed below.

For `CallContract`, inspect the ABIs of the smart contracts currently deployed on Phantasma mainnet: [Explorer contract list](https://explorer.phantasma.info/en/nexus?tab=contracts). To see all methods of a contract, for example `stake`, check the contract methods view: [stake contract methods](https://explorer.phantasma.info/en/contract?id=stake&tab=methods).

The Go builder now resolves labels per instance, emits integer values as VM `Number` payloads, supports array arguments, and matches the C#/TS/C++ shared script vectors.
Address arguments are intentionally typed as `cryptography.Address` in high-level helpers. Raw `string` arguments passed to `CallContract` or `CallInterop` are emitted as VM strings; use `cryptography.MustAddressFromString(text)` or the `*Text` helpers when the ABI expects a Phantasma address.

### Examples

Following code generates script to transfer `tokenAmount` amount of token `tokenSymbol` from wallet `from` to wallet `to`
```
from := cryptography.MustAddressFromString("put sender address here") // Phantasma address, starting with capital 'P'
to := cryptography.MustAddressFromString("put recipient address here") // Phantasma address, starting with capital 'P'
tokenAmount := big.NewInt(1000000000) // Token amount in the form of big integer
tokenSymbol := "SOUL"

sb := scriptbuilder.BeginScript()
script := sb.CallContract("gas", "AllowGas", from, cryptography.NullAddress(), big.NewInt(100000), big.NewInt(21000)).
    CallInterop("Runtime.TransferTokens", from, to, tokenSymbol, tokenAmount).
    CallContract("gas", "SpendGas", from).
    EndScript()
```

And here we generate script to make a call which does not require transaction, for this we use `CallContract` method:

```
address := cryptography.MustAddressFromString("put caller address here") // Phantasma address, starting with capital 'P'
tokenAmount := big.NewInt(1000000000) // Token amount in the form of big integer

sb := scriptbuilder.BeginScript().
    CallContract("gas", "AllowGas", address, cryptography.NullAddress(), big.NewInt(100000), big.NewInt(21000)).
    CallContract("stake", "Stake", address, tokenAmount).
    CallContract("gas", "SpendGas", address)
script := sb.EndScript()
```

## Script Builder Extensions

For some widely used contract calls SDK has special extension methods which make code more compact. The typed-address helpers are `AllowGas`, `SpendGas`, `MintTokens`, `Stake`, `Unstake`, `TransferTokens`, `TransferBalance`, `TransferNFT`, `CrossTransferToken`, `CrossTransferNFT`, and `CallNFT`.

String-address convenience helpers are `AllowGasText`, `SpendGasText`, `MintTokensText`, `StakeText`, `UnstakeText`, `TransferTokensText`, `TransferBalanceText`, `TransferNFTText`, `CrossTransferTokenText`, and `CrossTransferNFTText`.

The ordinary `*Text` helpers parse Phantasma address text before emitting VM address bytes. Cross-chain text helpers parse the Phantasma destination-chain/sender addresses and keep the destination account as a VM string for non-Phantasma destination formats.

### Examples

We can rewrite examples from previous section using `AllowGas()` and `SpendGas()` extensions:

```
sb := scriptbuilder.BeginScript()
script := sb.AllowGas(from, cryptography.NullAddress(), big.NewInt(100000), big.NewInt(21000)).
    CallInterop("Runtime.TransferTokens", from, to, tokenSymbol, tokenAmount).
    SpendGas(from).
    EndScript()
```
```
sb := scriptbuilder.BeginScript().
    AllowGas(address, cryptography.NullAddress(), big.NewInt(100000), big.NewInt(21000)).
    CallContract("stake", "Stake", address, tokenAmount).
    SpendGas(address)
script := sb.EndScript()
```

We can also rewrite main contract calls in these examples:

```
sb := scriptbuilder.BeginScript()
script := sb.AllowGas(from, cryptography.NullAddress(), big.NewInt(100000), big.NewInt(21000)).
    TransferTokens(tokenSymbol, from, to, tokenAmount).
    SpendGas(from).
    EndScript()
```
```
sb := scriptbuilder.BeginScript().
    AllowGas(address, cryptography.NullAddress(), big.NewInt(100000), big.NewInt(21000)).
    Stake(address, tokenAmount).
    SpendGas(address)
script := sb.EndScript()
```

## InvokeRawScript and decoding the result

Scripts that do not require a transaction can be sent to the chain directly using `InvokeRawScript()`.

Here's a read-only example that gets SOUL token decimals from the chain:

```go
// Build script
sb := scriptbuilder.BeginScript().
    CallInterop("Runtime.GetTokenDecimals", "SOUL")
script := sb.EndScript()

// Before sending script to the chain we need to encode it into Base16 encoding (HEX)
encodedScript := fmt.Sprintf("%x", script)

// Make the call itself
result, err := client.InvokeRawScript(ctx, "main", encodedScript)

if err != nil {
    log.Fatalf("script invocation failed: %v", err)
}

value, err := result.DecodeResultWithError()
if err != nil {
    log.Fatalf("script result decoding failed: %v", err)
}
fmt.Println("SOUL decimals:", value.AsNumber().String())
```

## Building and sending transaction

### Building transaction
To build a transaction you will first need to build a script.

Note, building a transaction is for transactional scripts only. Non transactional scripts should use the RPC function `InvokeRawScript()`.

```
// Build script
sb := scriptbuilder.BeginScript()
script := sb.AllowGas(keyPair.Address(), cryptography.NullAddress(), big.NewInt(100000), big.NewInt(21000)).
    TransferTokens(tokenSymbol, keyPair.Address(), to, tokenAmount).
    SpendGas(keyPair.Address()).
    EndScript()

// Build transaction
expire := time.Now().UTC().Add(time.Second * time.Duration(30)).Unix()
tx := blockchain.NewTransaction(netSelected, "main", script, uint32(expire), domain.SDKPayload)

// Sign transaction
if err := tx.Sign(keyPair); err != nil {
    log.Fatal(err)
}

// Before sending script to the chain we need to encode it into Base16 encoding (HEX)
txHex := hex.EncodeToString(tx.Bytes())
```

### Sending transaction

Broadcasting requires a funded key and sends a transaction to the selected network. Keep broadcast examples separate from read-only examples and only run them intentionally.

```
txHash, err := client.SendRawTransaction(ctx, txHex)
if err != nil {
    log.Fatalf("broadcasting tx failed: %v", err)
} else {
    if util.ErrorDetect(txHash) {
        log.Fatalf("broadcasting tx failed: %s", txHash)
    } else {
        fmt.Println("Tx successfully broadcasted! Tx hash: " + txHash)
    }
}
```

### Waiting for transaction execution result

We need to wait for transaction to be minted on the chain to get its status:

```
for {
    txResult, _ := client.GetTransaction(ctx, txHash)

    if txResult.StateIsSuccess() {
        fmt.Println("Transaction was successfully minted, tx hash: " + fmt.Sprint(txResult.Hash))
        break // Funds were transferred successfully
    }
    if txResult.StateIsFault() {
        fmt.Println("Transaction failed, tx hash: " + fmt.Sprint(txResult.Hash))
        break // Funds were not transferred, transaction failed
    }

    time.Sleep(200 * time.Millisecond)
}
```

## Staking SOUL token

Following code shows how to stake SOUL token:

```
// Build script
sb := scriptbuilder.BeginScript().
    AllowGas(address, cryptography.NullAddress(), big.NewInt(100000), big.NewInt(21000)).
    Stake(address, tokenAmount).
    SpendGas(address)
script := sb.EndScript()

// Build transaction
expire := time.Now().UTC().Add(time.Second * time.Duration(30)).Unix()
tx := chain.NewTransaction(netSelected, "main", script, uint32(expire), domain.SDKPayload)

// Sign transaction
if err := tx.Sign(keyPair); err != nil {
    log.Fatal(err)
}

// Before sending script to the chain we need to encode it into Base16 encoding (HEX)
txHex := hex.EncodeToString(tx.Bytes())

txHash, err := client.SendRawTransaction(ctx, txHex)
if err != nil {
    log.Fatalf("broadcasting tx failed: %v", err)
} else {
    if util.ErrorDetect(txHash) {
        log.Fatalf("broadcasting tx failed: %s", txHash)
    } else {
        fmt.Println("Tx successfully broadcasted! Tx hash: " + txHash)
    }
}

for {
    txResult, _ := client.GetTransaction(ctx, txHash)

    if txResult.StateIsSuccess() {
        fmt.Println("Transaction was successfully minted, tx hash: " + fmt.Sprint(txResult.Hash))
        break // Funds were transferred successfully
    }
    if txResult.StateIsFault() {
        fmt.Println("Transaction failed, tx hash: " + fmt.Sprint(txResult.Hash))
        break // Funds were not transferred, transaction failed
    }

    time.Sleep(200 * time.Millisecond)
}
```

## Scanning the blockchain for incoming transactions

In the following code we monitor the blockchain by checking all the new blocks minted on the blockchain and waiting for `TokenReceive` event for given address. This event for address means that address has received some tokens.

```
func onTransactionReceived(address, symbol, amount string) {
    fmt.Printf("Address %s received %s %s\n", address, amount, symbol)
}

func waitForIncomingTransfers(address string) {
    // Get current block height
    height, _ := client.GetBlockHeight(ctx, "main")

    for {
        // Get block's data by its height
        block, err := client.GetBlockByHeight(ctx, "main", height.String())
        if err != nil {
            log.Fatalf("GetBlockByHeight failed: %v", err)
        }

        // Iterate throough all transactions in the block
        for _, tx := range block.Txs {
            // Skip failed trasactions
            if !tx.StateIsSuccess() {
                continue
            }

            // Iterate throough all events in the transaction
            for _, e := range tx.Events {

                if e.Kind == event.TokenReceive.String() && e.Address == address {
                    // We found TokenReceive event for given address

                    // Decode event data into event.TokenEventData structure
                    decoded, _ := hex.DecodeString(e.Data)
                    data := io.Deserialize[*event.TokenEventData](decoded, &event.TokenEventData{})

                    // Apply decimals to the token amount
                    t, ok := getChainToken(data.Symbol)
                    if !ok {
                        log.Fatalf("token %s not found", data.Symbol)
                    }
                    tokenAmount := util.ConvertDecimals(data.Value, int(t.Decimals))

                    // Call our callback function
                    onTransactionReceived(e.Address, data.Symbol, tokenAmount)
                }
            }
        }

        // Wait for next block to appear on the blockchain
        for {
            newHeight, _ := client.GetBlockHeight(ctx, "main")
            if newHeight.Cmp(height) == 1 {
                // New block was minted (at least 1 new block)
                height = height.Add(height, big.NewInt(1))
                break
            }

            // Wait 200 milliseconds before making next RPC call
            time.Sleep(200 * time.Millisecond)
        }
    }
}
```

## Examples

This repository has `examples` folder with some code which can be easily reused. Examples are grouped into a single console application.

To run this application switch to `examples` folder and run:

```
go run .
```

or

```
sh run.sh
```

Application entry point is `main()` function in `main.go` source file. Once launched it will display the following menu:

![image](https://github.com/user-attachments/assets/42c7f5a5-41ea-4dfa-9a05-45028c563be6)

Wallet submenu:

![image](https://github.com/user-attachments/assets/c6484554-3be8-415d-a8a0-1d885d0f9a37)

Chain stats submenu:

![image](https://github.com/user-attachments/assets/7a1c0fec-9b92-4a8a-8e16-cd54f42b066f)


# Contributing

Feel free to contribute to this project after reading the
[contributing guidelines](CONTRIBUTING.md).

Before starting to work on a certain topic, create an new issue first,
describing the feature/topic you are going to implement.

# Contact

- Get in contact with us on the [Phantasma Discord](https://discord.gg/JzSnmFZCcD)

# License

- Open-source [MIT](LICENSE.md)
