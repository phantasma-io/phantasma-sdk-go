package carbon

import (
	"testing"
	"time"
)

// The default expiry is DefaultTxExpiry from now, in milliseconds - the unit the chain reads.
func TestDefaultExpiryIsTheDefaultLifetimeFromNow(t *testing.T) {
	before := time.Now().UnixMilli()
	expiry := DefaultExpiry()
	after := time.Now().UnixMilli()
	if expiry < before+DefaultTxExpiry.Milliseconds() || expiry > after+DefaultTxExpiry.Milliseconds() {
		t.Fatalf("expiry %d is not %v from now", expiry, DefaultTxExpiry)
	}
	msg := applyTxLimits(TxMsg{}, TxLimits{})
	if msg.MaxGas != 0 || msg.MaxData != 0 || msg.Expiry < before+DefaultTxExpiry.Milliseconds() {
		t.Fatalf("zero limits = %+v", msg)
	}
	explicit := applyTxLimits(TxMsg{}, TxLimits{MaxGas: 1, MaxData: 2, Expiry: 3})
	if explicit.MaxGas != 1 || explicit.MaxData != 2 || explicit.Expiry != 3 {
		t.Fatalf("explicit limits = %+v", explicit)
	}
}

// ExpiryWithin uses the whole of the chain's window less a margin for the node's clock.
func TestExpiryWithinUsesTheChainsWindowLessAMargin(t *testing.T) {
	before := time.Now().UnixMilli()
	expiry, err := ExpiryWithin(time.Hour, 0)
	if err != nil {
		t.Fatal(err)
	}
	lifetime := (time.Hour - 5*time.Second).Milliseconds()
	if expiry < before+lifetime || expiry > time.Now().UnixMilli()+lifetime {
		t.Fatalf("expiry %d is not an hour less five seconds from now", expiry)
	}
	custom, err := ExpiryWithin(time.Minute, 10*time.Second)
	if err != nil || custom-before < 49_000 || custom-before > 51_000 {
		t.Fatalf("custom margin: %d %v", custom-before, err)
	}
	if _, err := ExpiryWithin(10*time.Second, 10*time.Second); err == nil {
		t.Fatalf("a margin that eats the window must be refused")
	}
	if _, err := ExpiryWithin(0, 0); err == nil {
		t.Fatalf("an empty window must be refused")
	}
	if _, err := ExpiryWithin(time.Minute, -time.Second); err == nil {
		t.Fatalf("a negative margin must be refused")
	}
}
