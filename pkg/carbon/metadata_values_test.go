package carbon

import (
	"fmt"
	"math/big"
	"strings"
	"testing"
)

// These tests check metadata values against the type of their field. An Int256 field takes the
// signed or the unsigned range of 256 bits, as the narrower integer fields take theirs. An Int64 or
// Int256 value can be a string of decimal digits, because JSON keeps a big integer exact only as
// text.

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

// An Int256 takes every Go integer type, the big integer types its writer takes, and text, and each
// of them writes the same bytes for the same number.
func TestMetadataInt256TakesEveryIntegerTypeAlike(t *testing.T) {
	values := []any{
		int(7), int8(7), int16(7), int32(7), int64(7),
		uint(7), uint8(7), uint16(7), uint32(7), uint64(7),
		big.NewInt(7), *big.NewInt(7), IntXFromInt64(7), "7",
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

// The ends of both ranges, given as text, give the bytes the TypeScript SDK writes for them. The
// writer stores the unsigned maximum of a width as all ones, the same bits as -1.
func TestMetadataDigitStringsAtTheEdgesOfTheInt64AndInt256Ranges(t *testing.T) {
	schema := VMStructSchema{Fields: []VMNamedVariableSchema{
		MustVMNamedVariableSchema("low64", VMTypeInt64),
		MustVMNamedVariableSchema("high64", VMTypeInt64),
		MustVMNamedVariableSchema("low256", VMTypeInt256),
		MustVMNamedVariableSchema("high256", VMTypeInt256),
		MustVMNamedVariableSchema("list64", VMTypeArrayInt64),
		MustVMNamedVariableSchema("list256", VMTypeArrayInt256),
	}}
	rom, err := BuildPhantasmaNFTRom(schema, []MetadataField{
		{Name: "low64", Value: "-9223372036854775808"},
		{Name: "high64", Value: "18446744073709551615"},
		{Name: "low256", Value: int256MinText},
		{Name: "high256", Value: uint256MaxText},
		{Name: "list64", Value: []string{"-1", "18446744073709551615"}},
		{Name: "list256", Value: []any{"1", uint256MaxText}},
	})
	if err != nil {
		t.Fatal(err)
	}
	want := "0000000000000080" + // -2^63
		"FFFFFFFFFFFFFFFF" + // 2^64 - 1
		"A0" + strings.Repeat("00", 31) + "80" + // -2^255: a header byte (negative, 32 bytes), then the bytes
		"80" + // 2^256 - 1: the header byte of -1
		"02000000" + "FFFFFFFFFFFFFFFF" + "FFFFFFFFFFFFFFFF" + // -1 and 2^64 - 1
		"02000000" + "0101" + "80" // 1 and 2^256 - 1
	if got := hexString(rom); got != want {
		t.Fatalf("NFT data:\nwant %s\n got %s", want, got)
	}
}

// Text is checked against the range of its field as a number is. An item is named by its index.
func TestMetadataDigitStringsOutsideTheirRangeAreRefused(t *testing.T) {
	int64Range := "between -9223372036854775808 and 9223372036854775807 or between 0 and 18446744073709551615"
	int256Range := fmt.Sprintf("between %s and %s or between 0 and %s", int256MinText, int256MaxText, uint256MaxText)
	cases := []struct {
		vmType VMType
		value  any
		want   string
	}{
		{VMTypeInt64, "18446744073709551616", `metadata field "x" must be ` + int64Range},
		{VMTypeInt64, "-9223372036854775809", `metadata field "x" must be ` + int64Range},
		{VMTypeInt256, new(big.Int).Lsh(big.NewInt(1), 256).String(), `metadata field "x" must be ` + int256Range},
		{VMTypeInt256, "-" + new(big.Int).Add(new(big.Int).Lsh(big.NewInt(1), 255), big.NewInt(1)).String(), `metadata field "x" must be ` + int256Range},
		{VMTypeArrayInt64, []any{"1", "18446744073709551616"}, `metadata field "x[1]" must be ` + int64Range},
	}
	for _, c := range cases {
		if _, err := romOf(c.vmType, c.value); err == nil || err.Error() != c.want {
			t.Fatalf("%v: got %v, want %q", c.value, err, c.want)
		}
	}
}

// Only the whole string of decimal digits with an optional minus sign is a number: no hex, no plus
// sign, no spaces, no line break, no exponent.
func TestMetadataRefusesTextThatIsNotADecimalInteger(t *testing.T) {
	for _, vmType := range []VMType{VMTypeInt64, VMTypeInt256} {
		for _, text := range []string{"0x10", "12\n", " 12", "+12", "1e3", "1_000", "-", ""} {
			if _, err := romOf(vmType, text); err == nil || err.Error() != `metadata field "x" must be an integer or a string of decimal digits` {
				t.Fatalf("%q: got %v", text, err)
			}
		}
		for _, value := range []any{1.5, nil, (*big.Int)(nil), true} {
			if _, err := romOf(vmType, value); err == nil || err.Error() != `metadata field "x" must be an integer or a string of decimal digits` {
				t.Fatalf("%v: got %v", value, err)
			}
		}
	}
	if _, err := romOf(VMTypeArrayInt256, []any{"1", "0x10"}); err == nil || err.Error() != `metadata field "x[1]" must be an integer or a string of decimal digits` {
		t.Fatalf("an item in hex: got %v", err)
	}
}

// Text stays refused where the field is narrower than 64 bits.
func TestMetadataInt8Int16AndInt32StillRefuseText(t *testing.T) {
	for _, vmType := range []VMType{VMTypeInt8, VMTypeInt16, VMTypeInt32} {
		if _, err := romOf(vmType, "5"); err == nil || err.Error() != `metadata field "x" must be an integer` {
			t.Fatalf("type %d: got %v", vmType, err)
		}
	}
}
