package carbon

import (
	"crypto/ed25519"
	"encoding/hex"
	"math/big"
	"strings"
	"testing"

	"github.com/phantasma-io/phantasma-sdk-go/pkg/cryptography"
)

// The Build...TxAndSign conveniences plan a freshly built message against the config and sign it;
// a message whose offer the caller fixed is signed as it is.

func TestBuildCreateTokenTxAndSignPlansTheMessageBeforeSigning(t *testing.T) {
	payerKeys, _ := envelopeTestKeys(t)
	payer := MustBytes32(payerKeys.PublicKey())
	config := feeV2Config()
	info := planTokenInfo(t, payer, false, nil)

	expected := plan(t, BuildCreateTokenTx(info, payer, TxLimits{}), config, oneWitness)
	signed, err := BuildCreateTokenTxAndSign(info, payerKeys, &config, PlanAndSignOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if len(signed) != expected.EnvelopeBytes {
		t.Fatalf("signed %d bytes, planned %d", len(signed), expected.EnvelopeBytes)
	}
	var decoded SignedTxMsg
	decoded.ReadCarbon(NewReader(signed))
	if decoded.Msg.MaxGas != expected.MaxGas || decoded.Msg.MaxData != expected.MaxData {
		t.Fatalf("signed limits %d / %d, planned %d / %d", decoded.Msg.MaxGas, decoded.Msg.MaxData, expected.MaxGas, expected.MaxData)
	}
	asHex, err := BuildCreateTokenTxAndSignHex(info, payerKeys, &config, PlanAndSignOptions{TxLimits: TxLimits{Expiry: decoded.Msg.Expiry}})
	if err != nil || len(asHex) != 2*len(signed) {
		t.Fatalf("hex helper: %v (%d chars)", err, len(asHex))
	}
}

func TestBuildTxAndSignKeepsAnOfferTheCallerFixed(t *testing.T) {
	payerKeys, _ := envelopeTestKeys(t)
	payer := MustBytes32(payerKeys.PublicKey())
	info := planTokenInfo(t, payer, false, nil)

	// No config is needed when the caller fixed the offer: nothing is planned.
	signed, err := BuildCreateTokenTxAndSign(info, payerKeys, nil, PlanAndSignOptions{TxLimits: TxLimits{MaxGas: 55_000_000, MaxData: 7}})
	if err != nil {
		t.Fatal(err)
	}
	var decoded SignedTxMsg
	decoded.ReadCarbon(NewReader(signed))
	if decoded.Msg.MaxGas != 55_000_000 || decoded.Msg.MaxData != 7 {
		t.Fatalf("fixed limits were replaced: %d / %d", decoded.Msg.MaxGas, decoded.Msg.MaxData)
	}
}

func TestBuildSeriesAndPhantasmaMintTxAndSignPlanTheirCalls(t *testing.T) {
	payerKeys, ownerKeys := envelopeTestKeys(t)
	payer, owner := MustBytes32(payerKeys.PublicKey()), MustBytes32(ownerKeys.PublicKey())
	config := feeV2Config()

	series, err := BuildSeriesInfo(big.NewInt(7), 0, 0, payer)
	if err != nil {
		t.Fatal(err)
	}
	seriesSigned, err := BuildCreateTokenSeriesTxAndSign(9, series, payerKeys, &config, PlanAndSignOptions{})
	if err != nil {
		t.Fatal(err)
	}
	var decodedSeries SignedTxMsg
	decodedSeries.ReadCarbon(NewReader(seriesSigned))
	if decodedSeries.Msg.MaxGas != plan(t, BuildCreateTokenSeriesTx(9, series, payer, TxLimits{}), config, oneWitness).MaxGas {
		t.Fatalf("series offer differs from the plan")
	}

	schemas := PrepareStandardTokenSchemas(false)
	rom, err := BuildPhantasmaNFTRom(schemas.ROM, standardNFTMetadata())
	if err != nil {
		t.Fatal(err)
	}
	// The two signed mints below are compared byte for byte. A builder that gets no expiry takes one
	// from the clock, so both get the same fixed expiry.
	facts := PlanAndSignOptions{
		FeePlanOptions: FeePlanOptions{UniqueSeries: true, SupplyRowExists: true},
		TxLimits:       TxLimits{Expiry: 1_787_000_000_000},
	}
	mintSigned, err := BuildMintPhantasmaNonFungibleSingleTxAndSign(9, big.NewInt(7), payerKeys, owner, rom, nil, &config, facts)
	if err != nil {
		t.Fatal(err)
	}
	unsigned, err := BuildMintPhantasmaNonFungibleSingleTx(9, big.NewInt(7), payer, owner, rom, nil, TxLimits{})
	if err != nil {
		t.Fatal(err)
	}
	expected := plan(t, unsigned, config, FeePlanOptions{WitnessCount: 1, UniqueSeries: true, SupplyRowExists: true})
	var decodedMint SignedTxMsg
	decodedMint.ReadCarbon(NewReader(mintSigned))
	if decodedMint.Msg.MaxGas != expected.MaxGas || len(mintSigned) != expected.EnvelopeBytes {
		t.Fatalf("mint offer %d / %d bytes, planned %d / %d", decodedMint.Msg.MaxGas, len(mintSigned), expected.MaxGas, expected.EnvelopeBytes)
	}
	multiSigned, err := BuildMintPhantasmaNonFungibleTxAndSign(9, payerKeys, owner, []PhantasmaNFTMintInfo{{PhantasmaSeriesID: IntXFromInt64(7), ROM: rom, RAM: []byte{}}}, &config, facts)
	if err != nil || string(multiSigned) != string(mintSigned) {
		t.Fatalf("the single-instance helper must build the same call as the list helper: %v", err)
	}
	if _, err := BuildMintPhantasmaNonFungibleTx(9, payer, owner, nil, TxLimits{}); err == nil {
		t.Fatalf("a mint without instances must be refused")
	}
}

// The planner has no formula for a metadata update, so the helper signs the script budget, an upper
// bound. The owner's key is the one witness.
func TestBuildUpdateTokenMetadataTxAndSignPlansTheCallAndSignsItWithTheOwnerKey(t *testing.T) {
	ownerKeys, _ := envelopeTestKeys(t)
	owner := MustBytes32(ownerKeys.PublicKey())
	config := feeV2Config()
	// A fixed expiry makes the two helpers sign the same message.
	options := PlanAndSignOptions{TxLimits: TxLimits{Expiry: 1_787_000_000_000}}

	unsigned, err := BuildUpdateTokenMetadataTx(9, BuildContractSealUpdate(), owner, options.TxLimits)
	if err != nil {
		t.Fatal(err)
	}
	expected := plan(t, unsigned, config, oneWitness)
	if onlyKind(t, expected) != NativeFeeScript || expected.Exact {
		t.Fatalf("the update must be planned as the script budget, an upper bound: %v, exact %v", expected.Kinds, expected.Exact)
	}

	signed, err := BuildUpdateTokenMetadataTxAndSign(9, BuildContractSealUpdate(), ownerKeys, &config, options)
	if err != nil {
		t.Fatal(err)
	}
	decoded, err := Deserialize(signed, &SignedTxMsg{})
	if err != nil {
		t.Fatal(err)
	}
	planned := expected.Apply(unsigned)
	if len(signed) != expected.EnvelopeBytes || string(Serialize(&decoded.Msg)) != string(Serialize(&planned)) {
		t.Fatalf("the envelope must carry the planned call: %d bytes, planned %d", len(signed), expected.EnvelopeBytes)
	}
	if len(decoded.Witnesses) != 1 || decoded.Witnesses[0].Address != owner ||
		!ed25519.Verify(ownerKeys.PublicKey(), Serialize(&decoded.Msg), decoded.Witnesses[0].Signature[:]) {
		t.Fatalf("the owner must be the one witness and its signature must verify: %+v", decoded.Witnesses)
	}

	asHex, err := BuildUpdateTokenMetadataTxAndSignHex(9, BuildContractSealUpdate(), ownerKeys, &config, options)
	if err != nil || asHex != hex.EncodeToString(signed) {
		t.Fatalf("hex helper: %v", err)
	}
	// The builder's refusals reach the caller through the helper.
	if _, err := BuildUpdateTokenMetadataTxAndSign(0, BuildContractSealUpdate(), ownerKeys, &config, options); err == nil || !strings.Contains(err.Error(), "no token id 0") {
		t.Fatalf("token id 0 must be refused, got %v", err)
	}
}

// A gas-payer transfer fixes two witness slots: the keys fill them in envelope order, and the plan
// sizes both signatures without being told a count.
func TestPlanAndSignWithKeysSizesAGasPayerTransferFromTheMessage(t *testing.T) {
	payerKeys, ownerKeys := envelopeTestKeys(t)
	payer, owner := MustBytes32(payerKeys.PublicKey()), MustBytes32(ownerKeys.PublicKey())
	config := feeV2Config()
	msg := BuildTransferFungibleTx(TransferFungibleParams{From: owner, To: repeatedBytes32(0x33), TokenID: 1, Amount: 5, GasPayer: payer})

	signed, err := PlanAndSignWithKeys(msg, []cryptography.KeyPair{ownerKeys, payerKeys}, &config, PlanAndSignOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if len(signed) != plan(t, msg, config, FeePlanOptions{}).EnvelopeBytes {
		t.Fatalf("signed %d bytes", len(signed))
	}
	// A call takes its witness count from the keys unless the caller states one.
	info := planTokenInfo(t, payer, false, nil)
	call := BuildCreateTokenTx(info, payer, TxLimits{})
	two, err := PlanAndSignWithKeys(call, []cryptography.KeyPair{payerKeys, ownerKeys}, &config, PlanAndSignOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if len(two) != plan(t, call, config, FeePlanOptions{WitnessCount: 2}).EnvelopeBytes {
		t.Fatalf("two keys must size two witnesses: %d bytes", len(two))
	}
}
