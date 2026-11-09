package carbon

import (
	"math/big"
	"strings"
	"testing"
)

// The contract seal of a token is its metadata field _sealed_c holding the Int64 1. The chain refuses
// a VM contract for such a token and any removal of the field, and it refuses _sealed_c with any
// other type or value. These tests hold the builders to that one form, and they check the
// Token.UpdateTokenMetadata call that carries a seal to an existing token.

func sealCreationFields() map[string]string {
	return map[string]string{
		"name":        "Sealed token",
		"icon":        "data:image/png;base64,iVBORw0KGgo=",
		"url":         "https://example.invalid/sealed",
		"description": "A token without a contract",
	}
}

// The metadata of sealCreationFields as the TypeScript SDK writes it, field by field. A field is a
// length-prefixed name, a type byte (String is 0x16, Int64 is 0x0C) and the value. The writer sorts
// the fields by name, and _ sorts before the lowercase letters, so the seal is the first field.
const (
	sealFieldHex = "095F7365616C65645F63" + "0C" + "0100000000000000"

	sealCreationStringFieldsHex = "0B6465736372697074696F6E" + "16" + "4120746F6B656E20776974686F7574206120636F6E747261637400" +
		"0469636F6E" + "16" + "646174613A696D6167652F706E673B6261736536342C6956424F5277304B47676F3D00" +
		"046E616D65" + "16" + "5365616C656420746F6B656E00" +
		"0375726C" + "16" + "68747470733A2F2F6578616D706C652E696E76616C69642F7365616C656400"
)

func TestBuildTokenMetadataWithOptionsWritesTheSealAsTheInt64One(t *testing.T) {
	metadata, err := BuildTokenMetadataWithOptions(sealCreationFields(), TokenMetadataOptions{SealContract: true})
	if err != nil {
		t.Fatal(err)
	}
	if got, want := hexString(metadata), "05000000"+sealFieldHex+sealCreationStringFieldsHex; got != want {
		t.Fatalf("sealed metadata:\nwant %s\n got %s", want, got)
	}

	decoded, err := Deserialize(metadata, &VMDynamicStruct{})
	if err != nil {
		t.Fatal(err)
	}
	seal := decoded.Get("_sealed_c")
	if seal == nil || seal.Type != VMTypeInt64 || seal.Data != int64(1) {
		t.Fatalf("_sealed_c read back as %+v, want the Int64 1", seal)
	}
	if name := decoded.Get("name"); len(decoded.Fields) != 5 || name == nil || name.Type != VMTypeString {
		t.Fatalf("the four string fields must stay next to the seal: %+v", decoded.Fields)
	}
}

// Without the option the metadata holds the string fields alone, and BuildTokenMetadata writes the
// same bytes.
func TestBuildTokenMetadataWritesNoSealWithoutTheOption(t *testing.T) {
	want := "04000000" + sealCreationStringFieldsHex
	plain, err := BuildTokenMetadata(sealCreationFields())
	if err != nil {
		t.Fatal(err)
	}
	unsealed, err := BuildTokenMetadataWithOptions(sealCreationFields(), TokenMetadataOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if hexString(plain) != want || hexString(unsealed) != want {
		t.Fatalf("unsealed metadata:\nwant %s\n got %s\n and %s", want, hexString(plain), hexString(unsealed))
	}
}

// A string _sealed_c is refused with a message that names the option, also when the option is set:
// the chain takes the seal only as the Int64 1.
func TestBuildTokenMetadataRefusesTheSealAsAStringField(t *testing.T) {
	const want = "pass TokenMetadataOptions{SealContract: true} to seal a token against contracts: _sealed_c holds the Int64 1, which a string field cannot carry"
	fields := sealCreationFields()
	fields["_sealed_c"] = "1"

	if _, err := BuildTokenMetadata(fields); err == nil || err.Error() != want {
		t.Fatalf("got %v, want %q", err, want)
	}
	if _, err := BuildTokenMetadataWithOptions(fields, TokenMetadataOptions{SealContract: true}); err == nil || err.Error() != want {
		t.Fatalf("with the option: got %v, want %q", err, want)
	}
}

// The update holds the seal alone, so the chain keeps every other field of the token.
func TestBuildContractSealUpdateHoldsTheSealAlone(t *testing.T) {
	update := BuildContractSealUpdate()
	if len(update.Fields) != 1 {
		t.Fatalf("the seal update has %d fields, want 1", len(update.Fields))
	}
	field := update.Fields[0]
	if field.Name.String() != "_sealed_c" || field.Value.Type != VMTypeInt64 || field.Value.Data != int64(1) {
		t.Fatalf("the seal update holds %+v, want _sealed_c = Int64 1", field)
	}
}

// The chain reads the arguments as a u64 token id, then a dynamic struct: a u32 field count and the
// fields. The arguments are the bytes the C# SDK pins for the same call, and the whole message is
// what the TypeScript SDK writes for it.
func TestBuildUpdateTokenMetadataTxWritesTheTokenIDThenTheUpdate(t *testing.T) {
	owner := repeatedBytes32(3)
	msg, err := BuildUpdateTokenMetadataTx(42, BuildContractSealUpdate(), owner, TxLimits{MaxGas: 10_000_000, MaxData: 1000, Expiry: 1_759_711_416_000})
	if err != nil {
		t.Fatal(err)
	}
	assertSerializedHex(t, "00"+ // a Call
		"C04EF9B699010000"+ // expiry
		"8096980000000000"+ // max gas
		"E803000000000000"+ // max data
		strings.Repeat("03", 32)+ // gas from: the owner
		"00"+ // empty payload
		"01000000"+ // the Token module
		"17000000"+ // UpdateTokenMetadata, method 23
		"1F000000"+ // 31 bytes of arguments
		"2A00000000000000"+"01000000"+sealFieldHex, &msg)
}

func TestBuildUpdateTokenMetadataTxRefusesTokenIDZero(t *testing.T) {
	const want = "tokenID must be between 1 and 2^64 - 1: the chain assigns no token id 0"
	if _, err := BuildUpdateTokenMetadataTx(0, BuildContractSealUpdate(), repeatedBytes32(3), TxLimits{}); err == nil || err.Error() != want {
		t.Fatalf("got %v, want %q", err, want)
	}
}

// An update without fields would change nothing and still pay the fee.
func TestBuildUpdateTokenMetadataTxRefusesAnUpdateWithoutFields(t *testing.T) {
	const want = "a metadata update needs at least one field"
	for _, update := range []VMDynamicStruct{{}, {Fields: []VMNamedDynamicVariable{}}} {
		if _, err := BuildUpdateTokenMetadataTx(42, update, repeatedBytes32(3), TxLimits{}); err == nil || err.Error() != want {
			t.Fatalf("got %v, want %q", err, want)
		}
	}
}

// Any other type or value of _sealed_c is refused. So is its removal, an empty Array_Dynamic: the
// chain refuses it for a sealed token, and a token without a seal has nothing to remove.
func TestBuildUpdateTokenMetadataTxRefusesASealOtherThanTheInt64One(t *testing.T) {
	const want = "_sealed_c must be the Int64 1: build it with BuildContractSealUpdate"
	values := map[string]VMDynamicVariable{
		"the text 1":                          NewVMDynamicVariable(VMTypeString, "1"),
		"the Int64 2":                         NewVMDynamicVariable(VMTypeInt64, int64(2)),
		"the Int32 1":                         NewVMDynamicVariable(VMTypeInt32, int32(1)),
		"the Int256 1":                        NewVMDynamicVariable(VMTypeInt256, big.NewInt(1)),
		"a Dynamic around the Int64 1":        NewVMDynamicVariable(VMTypeDynamic, NewVMDynamicVariable(VMTypeInt64, int64(1))),
		"the removal, an empty Array_Dynamic": NewVMDynamicVariable(VMTypeArrayDynamic, []VMDynamicVariable{}),
	}
	for name, value := range values {
		update := VMDynamicStruct{Fields: []VMNamedDynamicVariable{{Name: MustSmallString("_sealed_c"), Value: value}}}
		if _, err := BuildUpdateTokenMetadataTx(42, update, repeatedBytes32(3), TxLimits{}); err == nil || err.Error() != want {
			t.Fatalf("%s: got %v, want %q", name, err, want)
		}
	}
}

// The writer stores the Int64 1 alike from every Go integer type it takes, and the chain reads only
// the bytes. So each of them is the seal, and the call is the one BuildContractSealUpdate gives.
func TestBuildUpdateTokenMetadataTxTakesTheSealFromEveryIntegerTypeTheWriterTakes(t *testing.T) {
	owner := repeatedBytes32(3)
	expected, err := BuildUpdateTokenMetadataTx(42, BuildContractSealUpdate(), owner, TxLimits{Expiry: 1})
	if err != nil {
		t.Fatal(err)
	}
	for _, one := range []any{int(1), int8(1), int16(1), int32(1), int64(1), uint8(1), uint16(1), uint32(1), uint64(1)} {
		update := VMDynamicStruct{Fields: []VMNamedDynamicVariable{MustVMNamedDynamicVariable("_sealed_c", VMTypeInt64, one)}}
		msg, err := BuildUpdateTokenMetadataTx(42, update, owner, TxLimits{Expiry: 1})
		if err != nil {
			t.Fatalf("%T 1 must be the seal, got %v", one, err)
		}
		if hexString(Serialize(&msg)) != hexString(Serialize(&expected)) {
			t.Fatalf("%T 1 must build the same call as BuildContractSealUpdate", one)
		}
	}
}

// The refusals come in a fixed order: the token id, the field count, the seal, _brn, then the other
// _ keys. An update that breaks several rules gets the message of the first.
func TestBuildUpdateTokenMetadataTxNamesTheFirstRuleAnUpdateBreaks(t *testing.T) {
	brn := MustVMNamedDynamicVariable("_brn", VMTypeInt64, int64(5))
	note := MustVMNamedDynamicVariable("_note", VMTypeString, "x")
	badSeal := MustVMNamedDynamicVariable("_sealed_c", VMTypeInt64, int64(2))
	cases := []struct {
		tokenID uint64
		fields  []VMNamedDynamicVariable
		want    string
	}{
		{0, nil, "tokenID must be between 1 and 2^64 - 1: the chain assigns no token id 0"},
		{42, []VMNamedDynamicVariable{note, brn, badSeal}, "_sealed_c must be the Int64 1: build it with BuildContractSealUpdate"},
		{42, []VMNamedDynamicVariable{note, brn}, "_brn is set at genesis only"},
	}
	for _, c := range cases {
		_, err := BuildUpdateTokenMetadataTx(c.tokenID, VMDynamicStruct{Fields: c.fields}, repeatedBytes32(3), TxLimits{})
		if err == nil || err.Error() != c.want {
			t.Fatalf("got %v, want %q", err, c.want)
		}
	}
}

// A value the writer cannot store comes back as an error, as every other refusal does.
func TestBuildUpdateTokenMetadataTxReturnsAnErrorForAValueTheWriterCannotStore(t *testing.T) {
	updates := map[string]VMDynamicStruct{
		"a number in a String": {Fields: []VMNamedDynamicVariable{{Name: MustSmallString("description"), Value: VMDynamicVariable{Type: VMTypeString, Data: 5}}}},
		"a name of 256 bytes":  {Fields: []VMNamedDynamicVariable{{Name: SmallString(strings.Repeat("n", 256)), Value: NewVMDynamicVariable(VMTypeString, "x")}}},
	}
	for name, update := range updates {
		if _, err := BuildUpdateTokenMetadataTx(42, update, repeatedBytes32(3), TxLimits{}); err == nil || !strings.HasPrefix(err.Error(), "carbon serialization failed") {
			t.Fatalf("%s: got %v, want a serialization error", name, err)
		}
	}
}

// The writer sorts the fields of a struct in place. The builder writes a copy, so the update the
// caller holds keeps its order.
func TestBuildUpdateTokenMetadataTxLeavesTheCallersFieldsInTheirOrder(t *testing.T) {
	update := VMDynamicStruct{Fields: []VMNamedDynamicVariable{
		MustVMNamedDynamicVariable("url", VMTypeString, "https://example.invalid/u"),
		MustVMNamedDynamicVariable("description", VMTypeString, "d"),
	}}
	if _, err := BuildUpdateTokenMetadataTx(42, update, repeatedBytes32(3), TxLimits{}); err != nil {
		t.Fatal(err)
	}
	if update.Fields[0].Name.String() != "url" || update.Fields[1].Name.String() != "description" {
		t.Fatalf("the caller's fields were reordered: %+v", update.Fields)
	}
}
