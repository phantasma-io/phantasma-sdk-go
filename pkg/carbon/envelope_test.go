package carbon

import (
	"crypto/ed25519"
	"strings"
	"testing"

	"github.com/phantasma-io/phantasma-sdk-go/pkg/cryptography"
)

// Envelope tests: the layout the chain reads for each witness form, and the size prediction the
// gas-model-v2 fee planning is built on (every envelope byte is billed, so the size the planner
// prices must be the size that goes on the wire).

// Deterministic, non-funded keys: the gas payer and the token owner of a gas-payer transaction.
func envelopeTestKeys(t *testing.T) (payer, owner cryptography.PhantasmaKeys) {
	t.Helper()
	var err error
	payer, err = cryptography.FromWIF("KwPpBSByydVKqStGHAnZzQofCqhDmD2bfRgc9BmZqM3ZmsdWJw4d")
	if err != nil {
		t.Fatal(err)
	}
	owner, err = cryptography.FromWIF("KwVG94yjfVg1YKFyRxAGtug93wdRbmLnqqrFV6Yd2CiA9KZDAp4H")
	if err != nil {
		t.Fatal(err)
	}
	return payer, owner
}

func envelopeBaseTx(txType TxType, gasFrom Bytes32) TxMsg {
	return TxMsg{
		Type:    txType,
		Expiry:  1_759_711_416_000,
		MaxGas:  10_000_000,
		MaxData: 1000,
		GasFrom: gasFrom,
		Payload: MustSmallString("p"),
	}
}

// One message of every gas-payer type, each with owner as the token owner and payer paying gas.
func gasPayerMessages(payer, owner, receiver Bytes32) []TxMsg {
	transferFt := envelopeBaseTx(TxTypeTransferFungibleGasPayer, payer)
	transferFt.Msg = &TxMsgTransferFungibleGasPayer{To: receiver, From: owner, TokenID: 1, Amount: 100_000_000}
	transferNftSingle := envelopeBaseTx(TxTypeTransferNonFungibleSingleGasPayer, payer)
	transferNftSingle.Msg = &TxMsgTransferNonFungibleSingleGasPayer{To: receiver, From: owner, TokenID: 7, InstanceID: 42}
	transferNftMulti := envelopeBaseTx(TxTypeTransferNonFungibleMultiGasPayer, payer)
	transferNftMulti.Msg = &TxMsgTransferNonFungibleMultiGasPayer{To: receiver, From: owner, TokenID: 7, InstanceIDs: []uint64{42, 43}}
	burnFt := envelopeBaseTx(TxTypeBurnFungibleGasPayer, payer)
	burnFt.Msg = &TxMsgBurnFungibleGasPayer{TokenID: 1, From: owner, Amount: IntXFromInt64(5)}
	burnNft := envelopeBaseTx(TxTypeBurnNonFungibleGasPayer, payer)
	burnNft.Msg = &TxMsgBurnNonFungibleGasPayer{TokenID: 7, From: owner, InstanceID: 42}
	return []TxMsg{transferFt, transferNftSingle, transferNftMulti, burnFt, burnNft}
}

// rawSignature signs the serialized message the way the chain verifies it: Ed25519 over the bytes.
func rawSignature(keys cryptography.PhantasmaKeys, msg TxMsg) Bytes64 {
	return MustBytes64(ed25519.Sign(ed25519.PrivateKey(keys.ExpandedPrivateKey()), Serialize(&msg)))
}

func panicMessage(t *testing.T, fn func()) string {
	t.Helper()
	var message string
	func() {
		defer func() {
			if recovered := recover(); recovered != nil {
				switch v := recovered.(type) {
				case string:
					message = v
				case error:
					message = v.Error()
				}
				return
			}
			t.Fatalf("expected panic")
		}()
		fn()
	}()
	return message
}

// The chain reads the gas payer's signature first and the owner's second, so the envelope is the
// unsigned message followed by exactly those two bare signatures in that order. A wrong order is
// not a decoding error - both signatures verify against addresses the chain resolves itself - so
// only the byte layout can catch it.
func TestSignedTxMsgWritesGasSignatureBeforeFromSignature(t *testing.T) {
	payerKeys, ownerKeys := envelopeTestKeys(t)
	payer, owner := MustBytes32(payerKeys.PublicKey()), MustBytes32(ownerKeys.PublicKey())
	for _, msg := range gasPayerMessages(payer, owner, repeatedBytes32(0x33)) {
		t.Run(msg.Type.String(), func(t *testing.T) {
			unsigned := Serialize(&msg)
			gasSig, fromSig := rawSignature(payerKeys, msg), rawSignature(ownerKeys, msg)
			signed := SignedTxMsg{Msg: msg, Witnesses: []Witness{{Address: payer, Signature: gasSig}, {Address: owner, Signature: fromSig}}}
			encoded := Serialize(&signed)

			if len(encoded) != len(unsigned)+128 {
				t.Fatalf("signed length = %d, want %d", len(encoded), len(unsigned)+128)
			}
			if string(encoded[:len(unsigned)]) != string(unsigned) {
				t.Fatalf("the envelope must start with the unsigned message")
			}
			if string(encoded[len(unsigned):len(unsigned)+64]) != string(gasSig[:]) || string(encoded[len(unsigned)+64:]) != string(fromSig[:]) {
				t.Fatalf("signatures are not in gas-payer, owner order")
			}
			if !ed25519.Verify(payerKeys.PublicKey(), unsigned, gasSig[:]) || !ed25519.Verify(ownerKeys.PublicKey(), unsigned, fromSig[:]) {
				t.Fatalf("signatures do not verify against the unsigned message")
			}

			// The envelope does not carry the second witness's address; the reader must recover
			// it from the payload's From, exactly as the node does.
			var decoded SignedTxMsg
			decoded.ReadCarbon(NewReader(encoded))
			if len(decoded.Witnesses) != 2 || decoded.Witnesses[0].Address != payer || decoded.Witnesses[1].Address != owner {
				t.Fatalf("decoded witnesses = %+v", decoded.Witnesses)
			}
			if string(Serialize(&decoded)) != string(encoded) {
				t.Fatalf("re-serialized envelope differs")
			}
		})
	}
}

func TestSignedTxMsgRefusesWitnessSetsThatDoNotMatchTheMessage(t *testing.T) {
	payerKeys, ownerKeys := envelopeTestKeys(t)
	payer, owner := MustBytes32(payerKeys.PublicKey()), MustBytes32(ownerKeys.PublicKey())
	msg := gasPayerMessages(payer, owner, repeatedBytes32(0x33))[0]
	gas := Witness{Address: payer, Signature: rawSignature(payerKeys, msg)}
	from := Witness{Address: owner, Signature: rawSignature(ownerKeys, msg)}

	cases := []struct {
		name      string
		witnesses []Witness
		want      string
	}{
		{"one witness", []Witness{gas}, "expected 2 witnesses"},
		{"swapped", []Witness{from, gas}, "gas witness address mismatch"},
		{"payer twice", []Witness{gas, gas}, "from witness address mismatch"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			signed := SignedTxMsg{Msg: msg, Witnesses: tc.witnesses}
			if got := panicMessage(t, func() { Serialize(&signed) }); !strings.Contains(got, tc.want) {
				t.Fatalf("panic = %q, want %q", got, tc.want)
			}
		})
	}

	// A witness-array envelope that omits the gas payer would be rejected by the node as "not
	// signed by gas payer"; the SDK refuses to produce it.
	call := envelopeBaseTx(TxTypeCall, payer)
	call.Msg = &TxMsgCall{ModuleID: 1, MethodID: 2, Args: make([]byte, 10)}
	without := SignedTxMsg{Msg: call, Witnesses: []Witness{{Address: owner, Signature: rawSignature(ownerKeys, call)}}}
	if got := panicMessage(t, func() { Serialize(&without) }); !strings.Contains(got, "gas payer must be one of the witnesses") {
		t.Fatalf("panic = %q", got)
	}
}

// The envelope size decides the v2 gas bill, and a wallet must know it before anyone signs: the
// placeholder-witness size must equal the size of the really signed transaction.
func TestEnvelopeBytesPredictsTheSignedSize(t *testing.T) {
	payerKeys, ownerKeys := envelopeTestKeys(t)
	payer, owner := MustBytes32(payerKeys.PublicKey()), MustBytes32(ownerKeys.PublicKey())
	receiver := repeatedBytes32(0x33)

	for _, msg := range gasPayerMessages(payer, owner, receiver) {
		signed := SignedTxMsg{Msg: msg, Witnesses: []Witness{
			{Address: payer, Signature: rawSignature(payerKeys, msg)},
			{Address: owner, Signature: rawSignature(ownerKeys, msg)},
		}}
		want := len(Serialize(&signed))
		for _, count := range []int{0, 2} {
			got, err := EnvelopeBytes(msg, count)
			if err != nil || got != want {
				t.Fatalf("%s: EnvelopeBytes(%d) = %d, %v; want %d", msg.Type, count, got, err, want)
			}
		}
		if _, err := EnvelopeBytes(msg, 1); err == nil || !strings.Contains(err.Error(), "carries 2 witness(es)") {
			t.Fatalf("%s: a wrong witness count must be refused, got %v", msg.Type, err)
		}
	}

	native := envelopeBaseTx(TxTypeTransferFungible, payer)
	native.Msg = &TxMsgTransferFungible{To: receiver, TokenID: 1, Amount: 1}
	nativeSigned, err := SignAndSerializeTxMsg(native, payerKeys)
	if err != nil {
		t.Fatal(err)
	}
	if got, err := EnvelopeBytes(native, 0); err != nil || got != len(nativeSigned) {
		t.Fatalf("native EnvelopeBytes = %d, %v; want %d", got, err, len(nativeSigned))
	}

	call := envelopeBaseTx(TxTypeCall, payer)
	call.Msg = &TxMsgCall{ModuleID: 1, MethodID: 2, Args: make([]byte, 10)}
	third, err := cryptography.GeneratePhantasmaKeys()
	if err != nil {
		t.Fatal(err)
	}
	signers := []cryptography.PhantasmaKeys{payerKeys, ownerKeys, third}
	for count := 1; count <= 3; count++ {
		witnesses := make([]Witness, count)
		for i, keys := range signers[:count] {
			witnesses[i] = Witness{Address: MustBytes32(keys.PublicKey()), Signature: rawSignature(keys, call)}
		}
		signed := SignedTxMsg{Msg: call, Witnesses: witnesses}
		want := len(Serialize(&signed))
		if got, err := EnvelopeBytes(call, count); err != nil || got != want {
			t.Fatalf("call EnvelopeBytes(%d) = %d, %v; want %d", count, got, err, want)
		}
	}
	one, _ := EnvelopeBytes(call, 1)
	if unstated, _ := EnvelopeBytes(call, 0); unstated != one {
		t.Fatalf("an unstated count on a call must size one witness: %d != %d", unstated, one)
	}
	if _, err := EnvelopeBytes(call, -1); err == nil {
		t.Fatalf("a negative witness count must be refused")
	}
}

func TestRequiredWitnessesNamesTheEnvelopeOrder(t *testing.T) {
	payerKeys, ownerKeys := envelopeTestKeys(t)
	payer, owner := MustBytes32(payerKeys.PublicKey()), MustBytes32(ownerKeys.PublicKey())
	for _, msg := range gasPayerMessages(payer, owner, repeatedBytes32(0x33)) {
		required, fixed := RequiredWitnesses(msg)
		if !fixed || len(required) != 2 || required[0] != payer || required[1] != owner {
			t.Fatalf("%s: required = %v fixed = %v", msg.Type, required, fixed)
		}
	}

	native := envelopeBaseTx(TxTypeTransferFungible, payer)
	native.Msg = &TxMsgTransferFungible{To: owner, TokenID: 1, Amount: 1}
	if required, fixed := RequiredWitnesses(native); !fixed || len(required) != 1 || required[0] != payer {
		t.Fatalf("native required = %v fixed = %v", required, fixed)
	}

	// Witness-array types leave the witness set to the caller; a raw Phantasma transaction has none.
	if _, fixed := RequiredWitnesses(envelopeBaseTx(TxTypeCall, payer)); fixed {
		t.Fatalf("a Call must not fix its witnesses")
	}
	if required, fixed := RequiredWitnesses(envelopeBaseTx(TxTypePhantasmaRaw, payer)); !fixed || len(required) != 0 {
		t.Fatalf("PhantasmaRaw required = %v fixed = %v", required, fixed)
	}
}
