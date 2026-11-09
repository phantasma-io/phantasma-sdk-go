package carbon

import (
	"math/big"
	"testing"
)

// The chain keeps the token metadata keys that start with _ for its own settings: staking, inflation
// and the contract seal. It refuses any other such key in the metadata a token is left with. It also
// refuses _brn in an update, because only genesis sets it. An update may still name another _ key to
// remove it, with an empty Array_Dynamic, the only value the chain reads as a removal. These tests
// hold the builders to the same rule. The keys are written out, so a wrong constant fails them too.

func reservedProbeFields() map[string]string {
	return map[string]string{
		"name":        "Reserve probe",
		"icon":        "data:image/png;base64,iVBORw0KGgo=",
		"url":         "https://example.invalid/reserve",
		"description": "A token with ordinary metadata",
	}
}

func updateOf(fields ...VMNamedDynamicVariable) VMDynamicStruct {
	return VMDynamicStruct{Fields: fields}
}

// removalOf returns the field that removes key: an empty Array_Dynamic.
func removalOf(key string) VMNamedDynamicVariable {
	return MustVMNamedDynamicVariable(key, VMTypeArrayDynamic, []VMDynamicVariable{})
}

// A string field whose key starts with _ is refused. That includes the chain's own keys: the chain
// takes _sl only as an Int64, and creation fields are strings.
func TestBuildTokenMetadataRefusesAStringFieldWhoseKeyStartsWithAnUnderscore(t *testing.T) {
	for _, key := range []string{"_note", "_sl", "_brn", "_phs"} {
		fields := reservedProbeFields()
		fields[key] = "x"
		want := key + " is reserved for the chain: string metadata fields cannot start with _"
		if _, err := BuildTokenMetadata(fields); err == nil || err.Error() != want {
			t.Fatalf("%s: got %v, want %q", key, err, want)
		}
	}
}

// Go walks a map in random order. The refusal names the reserved key that comes first in name
// order, so the message does not change from one call to the next. With eight reserved keys, a
// builder that walks the map names _a in about one call of eight, so twenty calls catch it.
func TestBuildTokenMetadataNamesTheSameReservedKeyEveryTime(t *testing.T) {
	fields := reservedProbeFields()
	for _, key := range []string{"_h", "_g", "_f", "_e", "_d", "_c", "_b", "_a"} {
		fields[key] = "x"
	}
	const want = "_a is reserved for the chain: string metadata fields cannot start with _"
	for i := 0; i < 20; i++ {
		if _, err := BuildTokenMetadata(fields); err == nil || err.Error() != want {
			t.Fatalf("got %v, want %q", err, want)
		}
	}
}

// Only the first character of a key counts.
func TestBuildTokenMetadataTakesAKeyWhoseUnderscoreIsNotItsFirstCharacter(t *testing.T) {
	fields := reservedProbeFields()
	fields["my_note"] = "a"
	fields["note_"] = "b"

	metadata, err := BuildTokenMetadata(fields)
	if err != nil {
		t.Fatal(err)
	}
	decoded, err := Deserialize(metadata, &VMDynamicStruct{})
	if err != nil {
		t.Fatal(err)
	}
	for key, want := range map[string]string{"my_note": "a", "note_": "b"} {
		value := decoded.Get(key)
		if value == nil || value.Type != VMTypeString || value.Data != want {
			t.Fatalf("%s read back as %+v, want the text %q", key, value, want)
		}
	}
}

// Only genesis sets _brn, so the chain refuses an update that names it, a removal included.
func TestBuildUpdateTokenMetadataTxRefusesBrnAsAValueAndAsARemoval(t *testing.T) {
	const want = "_brn is set at genesis only"
	for _, field := range []VMNamedDynamicVariable{
		MustVMNamedDynamicVariable("_brn", VMTypeInt256, big.NewInt(70)),
		removalOf("_brn"),
	} {
		if _, err := BuildUpdateTokenMetadataTx(42, updateOf(field), repeatedBytes32(3), TxLimits{}); err == nil || err.Error() != want {
			t.Fatalf("%+v: got %v, want %q", field.Value, err, want)
		}
	}
}

// Every other _ key is refused as a value: a key the chain does not know, a key that resembles the
// seal, and the keys the SDK names for other uses. An update may remove each of them.
func TestBuildUpdateTokenMetadataTxRefusesAValueForAnUnderscoreKeyTheChainDoesNotLetAnUpdateSet(t *testing.T) {
	values := []VMNamedDynamicVariable{
		MustVMNamedDynamicVariable("_note", VMTypeString, "x"),
		MustVMNamedDynamicVariable("_phs", VMTypeBytes, []byte{1}),
		MustVMNamedDynamicVariable("_phb", VMTypeBytes, []byte{1}),
		MustVMNamedDynamicVariable("_sealed", VMTypeInt64, int64(1)),
		MustVMNamedDynamicVariable("_i", VMTypeInt256, big.NewInt(1)),
		MustVMNamedDynamicVariable("_a", VMTypeBytes32, repeatedBytes32(1)),
		MustVMNamedDynamicVariable("_n", VMTypeString, "x"),
		MustVMNamedDynamicVariable("_x", VMTypeString, "x"),
		MustVMNamedDynamicVariable("_t", VMTypeString, "x"),
	}
	for _, value := range values {
		key := value.Name.String()
		want := key + " is reserved for the chain: an update can only remove it"
		if _, err := BuildUpdateTokenMetadataTx(42, updateOf(value), repeatedBytes32(3), TxLimits{}); err == nil || err.Error() != want {
			t.Fatalf("%s: got %v, want %q", key, err, want)
		}
		if _, err := BuildUpdateTokenMetadataTx(42, updateOf(removalOf(key)), repeatedBytes32(3), TxLimits{}); err != nil {
			t.Fatalf("removing %s must be allowed, got %v", key, err)
		}
	}
}

// The chain reads only an empty Array_Dynamic as a removal. A Dynamic value without data is stored
// as a value, and so is an Array_Dynamic that holds an item.
func TestBuildUpdateTokenMetadataTxRefusesAValueThatOnlyLooksLikeARemoval(t *testing.T) {
	const want = "_note is reserved for the chain: an update can only remove it"
	for name, value := range map[string]VMDynamicVariable{
		"a Dynamic without data":         {},
		"an Array_Dynamic with one item": NewVMDynamicVariable(VMTypeArrayDynamic, []VMDynamicVariable{NewVMDynamicVariable(VMTypeInt64, int64(1))}),
	} {
		update := updateOf(VMNamedDynamicVariable{Name: MustSmallString("_note"), Value: value})
		if _, err := BuildUpdateTokenMetadataTx(42, update, repeatedBytes32(3), TxLimits{}); err == nil || err.Error() != want {
			t.Fatalf("%s: got %v, want %q", name, err, want)
		}
	}
}

// The token id as a u64, a u32 field count, the length-prefixed name, then the type byte of
// Array_Dynamic (0x01) and its u32 item count 0. The chain reads exactly this value as a removal.
// The C# SDK pins the same bytes.
func TestBuildUpdateTokenMetadataTxRemovesAKeyWithAnEmptyArrayDynamic(t *testing.T) {
	msg, err := BuildUpdateTokenMetadataTx(42, updateOf(removalOf("_note")), repeatedBytes32(3), TxLimits{})
	if err != nil {
		t.Fatal(err)
	}
	call, ok := msg.Msg.(*TxMsgCall)
	if !ok {
		t.Fatalf("the message carries %T, want a call", msg.Msg)
	}
	if got, want := hexString(call.Args), "2A00000000000000"+"01000000"+"055F6E6F7465"+"01"+"00000000"; got != want {
		t.Fatalf("removal arguments:\nwant %s\n got %s", want, got)
	}
}

// The keys an update may set, as the chain names them. The SDK checks the reserve only, so the
// Int64 1 stands for every value here, and the chain checks the type of each setting itself.
func TestBuildUpdateTokenMetadataTxLetsAnUpdateSetEveryChainKeyItMaySet(t *testing.T) {
	keys := []string{
		"_soi", "_sot", "_srt", "_srp", "_srm", "_srd", "_sl", "_sbt", "_sbm", "_sbd", "_sbl",
		"_ip", "_ia", "_iib", "_iie", "_ifr", "_sealed_c",
	}
	for _, key := range keys {
		update := updateOf(MustVMNamedDynamicVariable(key, VMTypeInt64, int64(1)))
		if _, err := BuildUpdateTokenMetadataTx(42, update, repeatedBytes32(3), TxLimits{}); err != nil {
			t.Fatalf("an update must be allowed to set %s, got %v", key, err)
		}
	}
}
