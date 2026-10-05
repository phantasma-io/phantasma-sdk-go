package carbon

import (
	"context"
	"crypto/ed25519"
	"errors"
	"math"
	"strings"
	"testing"

	"github.com/phantasma-io/phantasma-sdk-go/pkg/cryptography"
)

// Multi-witness signing: the signer set is matched to the envelope slots the message fixes, or
// taken in the caller's order for the witness-array types, and every witness signs the same bytes.

// countingSigner answers through the TxSigner interface the way a hardware wallet or a signing
// service would, and counts how often it was asked.
type countingSigner struct {
	keys  cryptography.PhantasmaKeys
	calls int
}

func (s *countingSigner) PublicKey() []byte { return s.keys.PublicKey() }

func (s *countingSigner) SignMessage(ctx context.Context, message []byte) ([]byte, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	s.calls++
	return ed25519.Sign(ed25519.PrivateKey(s.keys.ExpandedPrivateKey()), message), nil
}

func gasPayerTransfer(payer, owner, to Bytes32) TxMsg {
	return TxMsg{
		Type:    TxTypeTransferFungibleGasPayer,
		Expiry:  1_759_711_416_000,
		MaxGas:  10_000_000,
		GasFrom: payer,
		Payload: MustSmallString(""),
		Msg:     &TxMsgTransferFungibleGasPayer{To: to, From: owner, TokenID: 1, Amount: 5},
	}
}

func callTx(gasFrom Bytes32) TxMsg {
	return TxMsg{
		Type:    TxTypeCall,
		Expiry:  1_759_711_416_000,
		MaxGas:  10_000_000,
		GasFrom: gasFrom,
		Payload: MustSmallString(""),
		Msg:     &TxMsgCall{ModuleID: 1, MethodID: 1, Args: []byte{1, 2, 3}},
	}
}

func TestSignTxMsgOrdersKeysIntoTheEnvelopeOrder(t *testing.T) {
	payerKeys, ownerKeys := envelopeTestKeys(t)
	payer, owner := MustBytes32(payerKeys.PublicKey()), MustBytes32(ownerKeys.PublicKey())
	msg := gasPayerTransfer(payer, owner, repeatedBytes32(0x33))

	// Keys are given owner first; the envelope wants the gas payer first, as the node reads them.
	signed, err := SignTxMsg(msg, ownerKeys, payerKeys)
	if err != nil {
		t.Fatal(err)
	}
	if len(signed.Witnesses) != 2 || signed.Witnesses[0].Address != payer || signed.Witnesses[1].Address != owner {
		t.Fatalf("witnesses = %+v", signed.Witnesses)
	}
	message := Serialize(&msg)
	if !ed25519.Verify(payerKeys.PublicKey(), message, signed.Witnesses[0].Signature[:]) ||
		!ed25519.Verify(ownerKeys.PublicKey(), message, signed.Witnesses[1].Signature[:]) {
		t.Fatalf("signatures do not verify against the serialized message")
	}
	encoded := Serialize(&signed)
	var decoded SignedTxMsg
	decoded.ReadCarbon(NewReader(encoded))
	if string(Serialize(&decoded)) != string(encoded) {
		t.Fatalf("the signed envelope does not round-trip")
	}
}

func TestSignTxMsgWithSignsThroughSigners(t *testing.T) {
	payerKeys, ownerKeys := envelopeTestKeys(t)
	payer, owner := MustBytes32(payerKeys.PublicKey()), MustBytes32(ownerKeys.PublicKey())
	msg := gasPayerTransfer(payer, owner, repeatedBytes32(0x33))
	payerSigner, ownerSigner := &countingSigner{keys: payerKeys}, &countingSigner{keys: ownerKeys}

	got, err := SignAndSerializeTxMsgWith(context.Background(), msg, ownerSigner, payerSigner)
	if err != nil {
		t.Fatal(err)
	}
	want, err := SignAndSerializeTxMsg(msg, payerKeys, ownerKeys)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != string(want) {
		t.Fatalf("signer path and key path produced different envelopes")
	}
	if payerSigner.calls != 1 || ownerSigner.calls != 1 {
		t.Fatalf("each signer must be asked once, got %d and %d", payerSigner.calls, ownerSigner.calls)
	}

	// A cancelled context reaches the signer and its refusal comes back as the error.
	cancelled, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := SignTxMsgWith(cancelled, msg, ownerSigner, payerSigner); !errors.Is(err, context.Canceled) {
		t.Fatalf("expected the signer's context error, got %v", err)
	}
}

// The same account pays the gas and owns the tokens: two envelope slots, one signature.
func TestSignTxMsgWithAsksADoubleSlotSignerOnce(t *testing.T) {
	payerKeys, _ := envelopeTestKeys(t)
	payer := MustBytes32(payerKeys.PublicKey())
	msg := gasPayerTransfer(payer, payer, repeatedBytes32(0x33))
	signer := &countingSigner{keys: payerKeys}

	signed, err := SignTxMsgWith(context.Background(), msg, signer)
	if err != nil {
		t.Fatal(err)
	}
	if signer.calls != 1 {
		t.Fatalf("signer asked %d times, want 1", signer.calls)
	}
	if len(signed.Witnesses) != 2 || signed.Witnesses[0].Signature != signed.Witnesses[1].Signature {
		t.Fatalf("both slots must carry the one signature: %+v", signed.Witnesses)
	}
}

func TestSignTxMsgRefusesSignerSetsThatDoNotMatchTheMessage(t *testing.T) {
	payerKeys, ownerKeys := envelopeTestKeys(t)
	stranger, err := cryptography.GeneratePhantasmaKeys()
	if err != nil {
		t.Fatal(err)
	}
	payer, owner := MustBytes32(payerKeys.PublicKey()), MustBytes32(ownerKeys.PublicKey())
	msg := gasPayerTransfer(payer, owner, repeatedBytes32(0x33))

	cases := []struct {
		name string
		keys []cryptography.KeyPair
		want string
	}{
		{"missing owner", []cryptography.KeyPair{payerKeys}, "no signer for witness " + owner.String()},
		{"stray key", []cryptography.KeyPair{payerKeys, ownerKeys, stranger}, "is not a witness of this transaction"},
		{"nil key", []cryptography.KeyPair{payerKeys, nil}, "key pair is required"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := SignTxMsg(msg, tc.keys...); err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("err = %v, want %q", err, tc.want)
			}
		})
	}

	native := TxMsg{Type: TxTypeTransferFungible, Expiry: 1, MaxGas: 1, GasFrom: payer, Payload: MustSmallString(""), Msg: &TxMsgTransferFungible{To: owner, TokenID: 1, Amount: 1}}
	if _, err := SignTxMsg(native, ownerKeys); err == nil || !strings.Contains(err.Error(), "no signer for witness") {
		t.Fatalf("the wrong key for a native transfer must be refused, got %v", err)
	}

	// A raw Phantasma transaction carries no witnesses at all.
	raw := TxMsg{Type: TxTypePhantasmaRaw, Expiry: 1, MaxGas: 1, GasFrom: payer, Payload: MustSmallString(""), Msg: &TxMsgPhantasmaRaw{Transaction: []byte{1}}}
	if _, err := SignTxMsg(raw, payerKeys); err == nil || !strings.Contains(err.Error(), "carry no witnesses") {
		t.Fatalf("keys for a raw transaction must be refused, got %v", err)
	}
	if signed, err := SignTxMsg(raw); err != nil || len(signed.Witnesses) != 0 {
		t.Fatalf("a raw transaction signs with no keys: %v %+v", err, signed.Witnesses)
	}
}

func TestSignTxMsgKeepsTheCallerOrderForWitnessArrayTransactions(t *testing.T) {
	payerKeys, ownerKeys := envelopeTestKeys(t)
	stranger, err := cryptography.GeneratePhantasmaKeys()
	if err != nil {
		t.Fatal(err)
	}
	payer, owner := MustBytes32(payerKeys.PublicKey()), MustBytes32(ownerKeys.PublicKey())

	signed, err := SignTxMsg(callTx(payer), ownerKeys, payerKeys, stranger)
	if err != nil {
		t.Fatal(err)
	}
	if len(signed.Witnesses) != 3 || signed.Witnesses[0].Address != owner || signed.Witnesses[1].Address != payer || signed.Witnesses[2].Address != MustBytes32(stranger.PublicKey()) {
		t.Fatalf("witnesses = %+v", signed.Witnesses)
	}
	var decoded SignedTxMsg
	decoded.ReadCarbon(NewReader(Serialize(&signed)))
	if len(decoded.Witnesses) != 3 {
		t.Fatalf("decoded %d witnesses, want 3", len(decoded.Witnesses))
	}

	// The node rejects a call the gas payer did not sign; the SDK refuses to build one.
	if _, err := SignTxMsg(callTx(payer), ownerKeys); err == nil || !strings.Contains(err.Error(), "gas payer") {
		t.Fatalf("a call without the gas payer's signature must be refused, got %v", err)
	}
	if _, err := SignTxMsg(callTx(payer)); err == nil || !strings.Contains(err.Error(), "at least one witness") {
		t.Fatalf("a call without signers must be refused, got %v", err)
	}
}

// A zero offer can never be admitted, so it marks a message that was built but not planned;
// signing it would only produce a rejection.
func TestSignTxMsgRefusesAnUnplannedMessage(t *testing.T) {
	payerKeys, ownerKeys := envelopeTestKeys(t)
	payer, owner := MustBytes32(payerKeys.PublicKey()), MustBytes32(ownerKeys.PublicKey())
	msg := gasPayerTransfer(payer, owner, repeatedBytes32(0x33))
	msg.MaxGas = 0
	if _, err := SignTxMsg(msg, payerKeys, ownerKeys); err == nil || !strings.Contains(err.Error(), "no gas offer") {
		t.Fatalf("an unplanned message must be refused, got %v", err)
	}
}

// The chain reads a native transfer amount as a signed 64-bit value that must be above zero, so zero
// and 2^63 fail on chain while 1 and the int64 maximum do not. Both transfer types are checked, and
// the refusal comes before anything is signed.
func TestSignTxMsgRefusesANativeTransferAmountTheChainRefuses(t *testing.T) {
	payerKeys, ownerKeys := envelopeTestKeys(t)
	payer, owner := MustBytes32(payerKeys.PublicKey()), MustBytes32(ownerKeys.PublicKey())
	plain := func(amount uint64) TxMsg {
		return BuildTransferFungibleTx(TransferFungibleParams{From: payer, To: owner, TokenID: 1, Amount: amount, TxLimits: TxLimits{MaxGas: 42_600_000}})
	}
	withGasPayer := func(amount uint64) TxMsg {
		msg := gasPayerTransfer(payer, owner, repeatedBytes32(0x33))
		msg.Msg.(*TxMsgTransferFungibleGasPayer).Amount = amount
		return msg
	}
	const int64Max = uint64(math.MaxInt64)

	if _, err := SignTxMsg(plain(int64Max+1), payerKeys); err == nil || !strings.Contains(err.Error(), "int64 maximum") {
		t.Fatalf("a native transfer of 2^63 must be refused, got %v", err)
	}
	if _, err := SignTxMsg(withGasPayer(int64Max+1), payerKeys, ownerKeys); err == nil || !strings.Contains(err.Error(), "int64 maximum") {
		t.Fatalf("a gas-payer transfer of 2^63 must be refused, got %v", err)
	}
	if _, err := SignTxMsg(plain(int64Max), payerKeys); err != nil {
		t.Fatalf("a native transfer of the int64 maximum must be signed, got %v", err)
	}
	if _, err := SignTxMsg(withGasPayer(int64Max), payerKeys, ownerKeys); err != nil {
		t.Fatalf("a gas-payer transfer of the int64 maximum must be signed, got %v", err)
	}
	if _, err := SignTxMsg(plain(0), payerKeys); err == nil || !strings.Contains(err.Error(), "above zero") {
		t.Fatalf("a native transfer of zero must be refused, got %v", err)
	}
	if _, err := SignTxMsg(withGasPayer(0), payerKeys, ownerKeys); err == nil || !strings.Contains(err.Error(), "above zero") {
		t.Fatalf("a gas-payer transfer of zero must be refused, got %v", err)
	}
	if _, err := SignTxMsg(plain(1), payerKeys); err != nil {
		t.Fatalf("a native transfer of one atom must be signed, got %v", err)
	}
	if _, err := SignTxMsg(withGasPayer(1), payerKeys, ownerKeys); err != nil {
		t.Fatalf("a gas-payer transfer of one atom must be signed, got %v", err)
	}
}

// The single-witness path keeps its historical behaviour and is the same signature the signer
// interface produces.
func TestSignTxMsgStillSignsASingleWitnessMessageTheHistoricalWay(t *testing.T) {
	payerKeys, ownerKeys := envelopeTestKeys(t)
	payer, owner := MustBytes32(payerKeys.PublicKey()), MustBytes32(ownerKeys.PublicKey())
	native := TxMsg{Type: TxTypeTransferFungible, Expiry: 1, MaxGas: 1, GasFrom: payer, Payload: MustSmallString(""), Msg: &TxMsgTransferFungible{To: owner, TokenID: 1, Amount: 1}}

	viaKeys, err := SignAndSerializeTxMsg(native, payerKeys)
	if err != nil {
		t.Fatal(err)
	}
	viaSigner, err := SignAndSerializeTxMsgWith(context.Background(), native, KeyPairSigner{Keys: payerKeys})
	if err != nil {
		t.Fatal(err)
	}
	if string(viaKeys) != string(viaSigner) {
		t.Fatalf("key path and signer path differ")
	}
	if _, err := (KeyPairSigner{}).SignMessage(context.Background(), []byte{1}); err == nil {
		t.Fatalf("an empty KeyPairSigner must refuse to sign")
	}
}
