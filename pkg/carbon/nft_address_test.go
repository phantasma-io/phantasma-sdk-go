package carbon

import (
	"testing"

	"github.com/phantasma-io/phantasma-sdk-go/pkg/cryptography"
)

// IsNFTAddress is the chain's own syntactic test: fifteen zero bytes, a 0x01 marker, a nonzero
// token id and a nonzero instance id. The planner prices an owner lookup on it, so a false
// positive over-offers a query fee and a false negative under-offers one and aborts the transfer.
func TestIsNFTAddressAppliesTheChainsSyntacticTest(t *testing.T) {
	if !IsNFTAddress(GetNFTAddress(9, 1)) {
		t.Fatalf("a derived address with nonzero ids must be recognised")
	}
	if IsNFTAddress(GetNFTAddress(9, 0)) || IsNFTAddress(GetNFTAddress(0, 1)) {
		t.Fatalf("a zero token or instance id is not an NFT address")
	}
	keys, err := cryptography.FromWIF("KwPpBSByydVKqStGHAnZzQofCqhDmD2bfRgc9BmZqM3ZmsdWJw4d")
	if err != nil {
		t.Fatal(err)
	}
	if IsNFTAddress(MustBytes32(keys.PublicKey())) {
		t.Fatalf("a user public key is not an NFT address")
	}
	noMarker := GetNFTAddress(9, 1)
	noMarker[15] = 0
	if IsNFTAddress(noMarker) {
		t.Fatalf("the 0x01 marker is required")
	}
	dirtyPrefix := GetNFTAddress(9, 1)
	dirtyPrefix[3] = 1
	if IsNFTAddress(dirtyPrefix) {
		t.Fatalf("the fifteen leading bytes must be zero")
	}
	tokenID, instanceID := UnpackNFTAddress(GetNFTAddress(9, 0x0000000800000007))
	if tokenID != 9 || instanceID != 0x0000000800000007 {
		t.Fatalf("unpacked %d / %d", tokenID, instanceID)
	}
}
