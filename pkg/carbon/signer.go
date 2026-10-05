package carbon

import (
	"context"
	"crypto/ed25519"
	"encoding/hex"
	"fmt"
	"math"

	"github.com/phantasma-io/phantasma-sdk-go/pkg/cryptography"
)

// TxSigner produces one witness of a Carbon transaction: keys held in memory, a hardware wallet, a
// remote signing service. Every signer signs the same serialized message, and the SDK pairs each
// one with the envelope slot its public key owns.
type TxSigner interface {
	// PublicKey is the 32-byte Ed25519 public key that becomes the witness address.
	PublicKey() []byte
	// SignMessage returns the raw 64-byte Ed25519 signature of the serialized message. The context
	// is the caller's: a hardware wallet or a signing service may take a while or be cancelled.
	SignMessage(ctx context.Context, message []byte) ([]byte, error)
}

// KeyPairSigner is the TxSigner of an in-memory key pair.
type KeyPairSigner struct {
	Keys cryptography.KeyPair
}

// PublicKey returns the key pair's public key, or nil when no key pair is set.
func (s KeyPairSigner) PublicKey() []byte {
	if s.Keys == nil {
		return nil
	}
	return s.Keys.PublicKey()
}

// SignMessage signs message with the key pair's expanded Ed25519 private key.
func (s KeyPairSigner) SignMessage(_ context.Context, message []byte) ([]byte, error) {
	if s.Keys == nil {
		return nil, fmt.Errorf("key pair is required")
	}
	privateKey := s.Keys.ExpandedPrivateKey()
	if len(privateKey) != ed25519.PrivateKeySize {
		return nil, fmt.Errorf("expanded private key length must be %d, got %d", ed25519.PrivateKeySize, len(privateKey))
	}
	return ed25519.Sign(ed25519.PrivateKey(privateKey), message), nil
}

// KeyPairSigners wraps in-memory key pairs as TxSigners, one per witness, for the signing and
// sending functions that take signers.
func KeyPairSigners(keys ...cryptography.KeyPair) []TxSigner {
	signers := make([]TxSigner, len(keys))
	for i, key := range keys {
		signers[i] = KeyPairSigner{Keys: key}
	}
	return signers
}

// SignTxMsg signs a message with in-memory keys, one per witness the message needs. It works for
// every transaction type: a native transfer takes the sender's key, a gas-payer transfer takes the
// gas payer's and the owner's keys in any order, a Call takes the keys of every witness the
// contract will check, in the order they are to appear.
func SignTxMsg(msg TxMsg, keys ...cryptography.KeyPair) (SignedTxMsg, error) {
	for _, key := range keys {
		if key == nil {
			return SignedTxMsg{}, fmt.Errorf("key pair is required")
		}
	}
	return SignTxMsgWith(context.Background(), msg, KeyPairSigners(keys...)...)
}

// SignAndSerializeTxMsg signs msg and returns the serialized signed transaction bytes.
func SignAndSerializeTxMsg(msg TxMsg, keys ...cryptography.KeyPair) ([]byte, error) {
	signed, err := SignTxMsg(msg, keys...)
	if err != nil {
		return nil, err
	}
	return serializeBlobChecked(&signed)
}

// SignAndSerializeTxMsgHex signs msg and returns the serialized signed transaction as hex.
func SignAndSerializeTxMsgHex(msg TxMsg, keys ...cryptography.KeyPair) (string, error) {
	signed, err := SignAndSerializeTxMsg(msg, keys...)
	if err != nil {
		return "", err
	}
	return hex.EncodeToString(signed), nil
}

// SignTxMsgWith signs a message with any TxSigners, one per witness. A signer can hold keys, drive a
// hardware wallet or call a remote service. Every signer signs the same serialized message.
//
// One account can fill two witness slots, when it pays the gas and owns the tokens. Such a signer is
// asked once and its signature is reused.
func SignTxMsgWith(ctx context.Context, msg TxMsg, signers ...TxSigner) (SignedTxMsg, error) {
	// A zero gas offer is never admissible, so it marks a message that was built and not planned.
	// Signing such a message would only produce a rejection. Plan it with PhantasmaRPC.Fees().Plan
	// or PlanFees, or
	// set MaxGas deliberately.
	if msg.MaxGas == 0 {
		return SignedTxMsg{}, fmt.Errorf("transaction has no gas offer: plan its fees or set MaxGas before signing")
	}
	// A native fungible transfer carries its amount as a u64, and the chain reads it as a signed
	// 64-bit value that must be above zero. Zero, and an amount of 2^63 or more, fail on chain for
	// every fungible token, big-fungible ones included, and the failed transaction is billed. A
	// larger amount needs a Token.TransferFungible module call or a script transfer.
	if amount, ok := nativeTransferAmount(msg); ok {
		if amount == 0 {
			return SignedTxMsg{}, fmt.Errorf("transfer amount must be above zero for a native transfer")
		}
		if amount > math.MaxInt64 {
			return SignedTxMsg{}, fmt.Errorf("transfer amount %d is above the int64 maximum the chain accepts in a native transfer", amount)
		}
	}
	slots, err := witnessSlots(msg, signers)
	if err != nil {
		return SignedTxMsg{}, err
	}
	message, err := serializeBlobChecked(&msg)
	if err != nil {
		return SignedTxMsg{}, err
	}
	signatures := make(map[Bytes32]Bytes64, len(slots))
	witnesses := make([]Witness, len(slots))
	for i, slot := range slots {
		signature, signed := signatures[slot.address]
		if !signed {
			raw, err := slot.signer.SignMessage(ctx, message)
			if err != nil {
				return SignedTxMsg{}, fmt.Errorf("witness %s: %w", slot.address, err)
			}
			signature, err = NewBytes64(raw)
			if err != nil {
				return SignedTxMsg{}, fmt.Errorf("witness %s: signature %w", slot.address, err)
			}
			signatures[slot.address] = signature
		}
		witnesses[i] = Witness{Address: slot.address, Signature: signature}
	}
	return SignedTxMsg{Msg: msg, Witnesses: witnesses}, nil
}

// SignAndSerializeTxMsgWith signs msg through signers and returns the serialized signed transaction.
func SignAndSerializeTxMsgWith(ctx context.Context, msg TxMsg, signers ...TxSigner) ([]byte, error) {
	signed, err := SignTxMsgWith(ctx, msg, signers...)
	if err != nil {
		return nil, err
	}
	return serializeBlobChecked(&signed)
}

// witnessSlot is one envelope witness slot and the signer that fills it.
type witnessSlot struct {
	address Bytes32
	signer  TxSigner
}

// witnessSlots pairs every witness slot of the envelope with the signer that owns its address. For
// the types whose witness set the node fixes (native transfers, mints, burns and their gas-payer
// variants) the slots come in envelope order regardless of how the signers were passed, and the
// signer set must match the required addresses exactly. A missing owner key or a stray extra key
// is a caller mistake the node would reject later at a cost. For the witness-array types the
// caller's order is the envelope order, and the gas payer must be among them.
func witnessSlots(msg TxMsg, signers []TxSigner) ([]witnessSlot, error) {
	required, fixed := RequiredWitnesses(msg)
	if !fixed {
		if len(signers) == 0 {
			return nil, fmt.Errorf("%s transactions need at least one witness", msg.Type)
		}
		slots := make([]witnessSlot, len(signers))
		paysGas := false
		for i, signer := range signers {
			address, err := signerAddress(signer)
			if err != nil {
				return nil, err
			}
			slots[i] = witnessSlot{address: address, signer: signer}
			paysGas = paysGas || address == msg.GasFrom
		}
		if !paysGas {
			return nil, fmt.Errorf("the gas payer %s must be one of the witnesses", msg.GasFrom)
		}
		return slots, nil
	}
	if len(required) == 0 {
		if len(signers) != 0 {
			return nil, fmt.Errorf("%s transactions carry no witnesses", msg.Type)
		}
		return nil, nil
	}
	byAddress := make(map[Bytes32]TxSigner, len(signers))
	for _, signer := range signers {
		address, err := signerAddress(signer)
		if err != nil {
			return nil, err
		}
		byAddress[address] = signer
	}
	slots := make([]witnessSlot, len(required))
	for i, address := range required {
		signer, ok := byAddress[address]
		if !ok {
			return nil, fmt.Errorf("no signer for witness %s", address)
		}
		slots[i] = witnessSlot{address: address, signer: signer}
	}
	for address := range byAddress {
		if !containsAddress(required, address) {
			return nil, fmt.Errorf("signer %s is not a witness of this transaction", address)
		}
	}
	return slots, nil
}

// nativeTransferAmount returns the amount of a native fungible transfer, and false for every other
// message.
func nativeTransferAmount(msg TxMsg) (uint64, bool) {
	switch body := msg.Msg.(type) {
	case *TxMsgTransferFungible:
		return body.Amount, msg.Type == TxTypeTransferFungible
	case *TxMsgTransferFungibleGasPayer:
		return body.Amount, msg.Type == TxTypeTransferFungibleGasPayer
	}
	return 0, false
}

func signerAddress(signer TxSigner) (Bytes32, error) {
	if signer == nil {
		return Bytes32{}, fmt.Errorf("signer is required")
	}
	return Bytes32FromPublicKey(signer.PublicKey())
}

func containsAddress(addresses []Bytes32, address Bytes32) bool {
	for _, candidate := range addresses {
		if candidate == address {
			return true
		}
	}
	return false
}
