package carbon

import (
	"testing"
)

// NFT data and series metadata are written by their schema: only the values, in schema order. A
// Struct or Array_Struct field inside is written by that field's own struct schema, and the chain
// reads it by that schema as well. A Dynamic field is written as its value's type byte and then the
// value. The bytes in these tests are the chain layouts the C# SDK pins for the same data: a string
// is its UTF-8 bytes and a zero byte, an Int32 four and an Int64 eight little-endian bytes, and a
// count four little-endian bytes.

// readBySchema reads data by schema and requires that the schema consumes every byte.
func readBySchema(t *testing.T, schema VMStructSchema, data []byte) VMDynamicStruct {
	t.Helper()
	var read VMDynamicStruct
	r := NewReader(data)
	read.ReadWithSchema(&schema, r)
	r.AssertEOF()
	return read
}

func TestStructFieldsAreWrittenAndReadBackByTheirOwnSchemas(t *testing.T) {
	stats := VMStructSchema{Fields: []VMNamedVariableSchema{
		MustVMNamedVariableSchema("hp", VMTypeInt32),
		MustVMNamedVariableSchema("tag", VMTypeString),
	}}
	item := VMStructSchema{Fields: []VMNamedVariableSchema{MustVMNamedVariableSchema("id", VMTypeInt64)}}
	schema := VMStructSchema{Fields: []VMNamedVariableSchema{
		{Name: MustSmallString("stats"), Schema: NewVMVariableSchema(VMTypeStruct, &stats)},
		{Name: MustSmallString("items"), Schema: NewVMVariableSchema(VMTypeArrayStruct, &item)},
		MustVMNamedVariableSchema("note", VMTypeString),
	}}
	itemWithID := func(id int64) VMDynamicStruct {
		return VMDynamicStruct{Fields: []VMNamedDynamicVariable{MustVMNamedDynamicVariable("id", VMTypeInt64, id)}}
	}
	data, err := BuildPhantasmaNFTRom(schema, []MetadataField{
		{Name: "stats", Value: VMDynamicStruct{Fields: []VMNamedDynamicVariable{
			MustVMNamedDynamicVariable("hp", VMTypeInt32, int32(7)),
			MustVMNamedDynamicVariable("tag", VMTypeString, "x"),
		}}},
		{Name: "items", Value: VMStructArray{Structs: []VMDynamicStruct{itemWithID(1), itemWithID(2)}}},
		{Name: "note", Value: "after the structs"},
	})
	if err != nil {
		t.Fatal(err)
	}
	want := "07000000" + stringZHex("x") + // stats: hp, tag
		"02000000" + "0100000000000000" + "0200000000000000" + // items: the count, then each id
		stringZHex("after the structs")
	if got := hexString(data); got != want {
		t.Fatalf("NFT data:\nwant %s\n got %s", want, got)
	}

	read := readBySchema(t, schema, data)
	readStats, ok := read.Get("stats").Data.(VMDynamicStruct)
	if !ok || readStats.Get("hp").Data != int32(7) || readStats.Get("tag").Data != "x" {
		t.Fatalf("stats read back as %+v", read.Get("stats"))
	}
	readItems, ok := read.Get("items").Data.(VMStructArray)
	if !ok || len(readItems.Structs) != 2 || readItems.Structs[0].Get("id").Data != int64(1) || readItems.Structs[1].Get("id").Data != int64(2) {
		t.Fatalf("items read back as %+v", read.Get("items"))
	}
	if read.Get("note").Data != "after the structs" {
		t.Fatalf("note read back as %+v", read.Get("note"))
	}
}

// WriteWithSchema writes a missing field and a field with a value of another type as the default value
// of the field's type. In both cases it must return false, as the chain's writer does. For a complete
// struct it must return true.
func TestWriteWithSchemaReportsAMissingOrMistypedField(t *testing.T) {
	schema := VMStructSchema{Fields: []VMNamedVariableSchema{
		MustVMNamedVariableSchema("class", VMTypeString),
		MustVMNamedVariableSchema("level", VMTypeInt32),
	}}
	write := func(fields ...VMNamedDynamicVariable) (bool, string) {
		w := NewWriter()
		structure := VMDynamicStruct{Fields: fields}
		ok := structure.WriteWithSchema(&schema, w)
		return ok, hexString(w.Bytes())
	}

	ok, data := write(MustVMNamedDynamicVariable("level", VMTypeInt32, int32(3)))
	if ok || data != stringZHex("")+"03000000" {
		t.Fatalf("a struct without class: reported %v, wrote %s", ok, data)
	}
	ok, data = write(
		MustVMNamedDynamicVariable("class", VMTypeString, "mage"),
		MustVMNamedDynamicVariable("level", VMTypeString, "3"),
	)
	if ok || data != stringZHex("mage")+"00000000" {
		t.Fatalf("a struct with level as a String: reported %v, wrote %s", ok, data)
	}
	ok, data = write(
		MustVMNamedDynamicVariable("class", VMTypeString, "mage"),
		MustVMNamedDynamicVariable("level", VMTypeInt32, int32(3)),
	)
	if !ok || data != stringZHex("mage")+"03000000" {
		t.Fatalf("a complete struct: reported %v, wrote %s", ok, data)
	}
}

// A Dynamic field is written as its value's type byte and the value. An Array_Dynamic field is a
// count and then each item in the same way. The TypeScript SDK writes the same bytes for this data.
func TestDynamicFieldsAreWrittenWithTheirTypeAndReadBackAroundTheirValue(t *testing.T) {
	schema := VMStructSchema{Fields: []VMNamedVariableSchema{
		MustVMNamedVariableSchema("extra", VMTypeDynamic),
		MustVMNamedVariableSchema("extras", VMTypeArrayDynamic),
		MustVMNamedVariableSchema("note", VMTypeString),
	}}
	data, err := BuildPhantasmaNFTRom(schema, []MetadataField{
		{Name: "extra", Value: MetadataDynamicValue{Type: VMTypeInt64, Value: "9007199254740993"}},
		{Name: "extras", Value: []MetadataDynamicValue{
			{Type: VMTypeString, Value: "a"},
			{Type: VMTypeInt32, Value: 7},
		}},
		{Name: "note", Value: "after the dynamic values"},
	})
	if err != nil {
		t.Fatal(err)
	}
	want := "0C" + "0100000000002000" + // Int64, then 9007199254740993
		"02000000" + "16" + stringZHex("a") + "0A" + "07000000" + // two items: a String, an Int32
		stringZHex("after the dynamic values")
	if got := hexString(data); got != want {
		t.Fatalf("NFT data:\nwant %s\n got %s", want, got)
	}

	// A Dynamic field reads back as a Dynamic around the value, and the value keeps its own type. So
	// the data read writes back to the same bytes.
	read := readBySchema(t, schema, data)
	extra := read.Get("extra")
	held, ok := extra.Data.(VMDynamicVariable)
	if extra.Type != VMTypeDynamic || !ok || held.Type != VMTypeInt64 || held.Data != int64(9007199254740993) {
		t.Fatalf("extra read back as %+v", extra)
	}
	items, ok := read.Get("extras").Data.([]VMDynamicVariable)
	if !ok || len(items) != 2 || items[0].Type != VMTypeString || items[0].Data != "a" || items[1].Type != VMTypeInt32 || items[1].Data != int32(7) {
		t.Fatalf("extras read back as %+v", read.Get("extras"))
	}
	w := NewWriter()
	if !read.WriteWithSchema(&schema, w) || hexString(w.Bytes()) != want {
		t.Fatalf("the data read must write back to the same bytes:\n got %s", hexString(w.Bytes()))
	}
}

// A value that names its own type can be Dynamic as well: the type byte of Dynamic, then the value
// it holds with that value's type byte. It reads back as a Dynamic around the value and writes back
// unchanged.
func TestADynamicValueReadsBackAroundItsValueAndWritesBackUnchanged(t *testing.T) {
	const data = "00" + "0C" + "0500000000000000"
	var read VMDynamicVariable
	readCarbon(t, data, &read)
	held, ok := read.Data.(VMDynamicVariable)
	if read.Type != VMTypeDynamic || !ok || held.Type != VMTypeInt64 || held.Data != int64(5) {
		t.Fatalf("read as %+v", read)
	}
	assertSerializedHex(t, data, &read)
}

// A struct schema that is read must not hold a Struct or Array_Struct field whose struct schema has no
// fields, at any depth and also with DynamicExtras, as the chain requires. A field whose struct schema
// has fields reads, and so does a struct schema without fields that is not a field.
func TestReadingAStructSchemaRefusesAStructFieldWithoutFields(t *testing.T) {
	noFields := VMStructSchema{}
	extrasOnly := VMStructSchema{Flags: VMStructFlagsDynamicExtras}
	withID := VMStructSchema{Fields: []VMNamedVariableSchema{MustVMNamedVariableSchema("id", VMTypeInt64)}}
	holding := func(vmType VMType, structDef VMStructSchema) VMStructSchema {
		return VMStructSchema{Fields: []VMNamedVariableSchema{
			{Name: MustSmallString("s"), Schema: NewVMVariableSchema(vmType, &structDef)},
		}}
	}

	refused := []struct {
		name   string
		schema VMStructSchema
		want   string
	}{
		{"a Struct field without fields", holding(VMTypeStruct, noFields), "Struct needs at least one field in its struct schema"},
		{"an Array_Struct field without fields", holding(VMTypeArrayStruct, noFields), "Array_Struct needs at least one field in its struct schema"},
		{"a Struct field with only extra fields", holding(VMTypeStruct, extrasOnly), "Struct needs at least one field in its struct schema"},
		{"an Array_Struct field with only extra fields", holding(VMTypeArrayStruct, extrasOnly), "Array_Struct needs at least one field in its struct schema"},
		{"an Array_Struct field without fields inside a Struct field", holding(VMTypeStruct, holding(VMTypeArrayStruct, noFields)), "Array_Struct needs at least one field in its struct schema"},
	}
	// The whole message is compared, so "Struct" does not match "Array_Struct".
	for _, c := range refused {
		want := "carbon deserialization failed: " + c.want
		if _, err := Deserialize(Serialize(&c.schema), &VMStructSchema{}); err == nil || err.Error() != want {
			t.Errorf("%s: want the error %q, got %v", c.name, want, err)
		}
	}

	read := []struct {
		name   string
		schema VMStructSchema
	}{
		{"a Struct field with fields", holding(VMTypeStruct, withID)},
		{"an Array_Struct field with fields", holding(VMTypeArrayStruct, withID)},
		{"a struct schema without fields", noFields},
		{"a struct schema with only extra fields", extrasOnly},
	}
	for _, c := range read {
		got, err := Deserialize(Serialize(&c.schema), &VMStructSchema{})
		if err != nil || len(got.Fields) != len(c.schema.Fields) {
			t.Errorf("%s: read as %+v, %v", c.name, got, err)
		}
	}
}
