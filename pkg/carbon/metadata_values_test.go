package carbon

import (
	"fmt"
	"math/big"
	"testing"
)

// These tests check metadata values against the type of their field. An Int256 field takes the
// signed or the unsigned range of 256 bits, as the narrower integer fields take theirs.

// romOf returns the NFT data of one field named x of the given type that holds value.
func romOf(vmType VMType, value any) ([]byte, error) {
	schema := VMStructSchema{Fields: []VMNamedVariableSchema{MustVMNamedVariableSchema("x", vmType)}}
	return BuildPhantasmaNFTRom(schema, []MetadataField{{Name: "x", Value: value}})
}

// The ends of the signed Int256 range and the unsigned maximum, as the range messages print them.
var (
	int256MinText  = new(big.Int).Neg(new(big.Int).Lsh(big.NewInt(1), 255)).String()
	int256MaxText  = new(big.Int).Sub(new(big.Int).Lsh(big.NewInt(1), 255), big.NewInt(1)).String()
	uint256MaxText = new(big.Int).Sub(new(big.Int).Lsh(big.NewInt(1), 256), big.NewInt(1)).String()
)

// A big integer outside both ranges is refused with the range in the message. The writer would store
// a number below -2^255 as another number, and it cannot write one from 2^256 up. An item is named by
// its index.
func TestMetadataInt256ValuesOutsideTheirRangeAreRefused(t *testing.T) {
	int256Range := fmt.Sprintf("between %s and %s or between 0 and %s", int256MinText, int256MaxText, uint256MaxText)
	twoTo256 := new(big.Int).Lsh(big.NewInt(1), 256)
	belowMin := new(big.Int).Neg(new(big.Int).Add(new(big.Int).Lsh(big.NewInt(1), 255), big.NewInt(1)))
	cases := []struct {
		vmType VMType
		value  any
		want   string
	}{
		{VMTypeInt256, twoTo256, `metadata field "x" must be ` + int256Range},
		{VMTypeInt256, *belowMin, `metadata field "x" must be ` + int256Range},
		{VMTypeArrayInt256, []*big.Int{big.NewInt(1), twoTo256}, `metadata field "x[1]" must be ` + int256Range},
	}
	for _, c := range cases {
		if _, err := romOf(c.vmType, c.value); err == nil || err.Error() != c.want {
			t.Fatalf("%v: got %v, want %q", c.value, err, c.want)
		}
	}
}

// The ends of both ranges are stored. The writer stores the unsigned maximum as all ones, the same
// bits as -1.
func TestMetadataInt256ValuesAtTheEdgesOfTheirRangeAreStored(t *testing.T) {
	low, _ := new(big.Int).SetString(int256MinText, 10)
	high, _ := new(big.Int).SetString(uint256MaxText, 10)
	rom, err := romOf(VMTypeArrayInt256, []*big.Int{low, high})
	if err != nil {
		t.Fatal(err)
	}
	// The count, then -2^255: a header byte (negative, 32 bytes) and the bytes; then the header byte
	// of -1.
	want := "02000000" + "A0" + "0000000000000000000000000000000000000000000000000000000000000080" + "80"
	if got := hexString(rom); got != want {
		t.Fatalf("NFT data:\nwant %s\n got %s", want, got)
	}
}

// An Int256 takes every Go integer type and the big integer types its writer takes, and each of them
// writes the same bytes for the same number.
func TestMetadataInt256TakesEveryIntegerTypeAlike(t *testing.T) {
	values := []any{
		int(7), int8(7), int16(7), int32(7), int64(7),
		uint(7), uint8(7), uint16(7), uint32(7), uint64(7),
		big.NewInt(7), *big.NewInt(7), IntXFromInt64(7),
	}
	for _, value := range values {
		rom, err := romOf(VMTypeInt256, value)
		if err != nil {
			t.Fatalf("%T: %v", value, err)
		}
		// A one-byte header and the byte 7.
		if got := hexString(rom); got != "0107" {
			t.Fatalf("%T 7 written as %s", value, got)
		}
	}
}
