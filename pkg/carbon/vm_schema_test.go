package carbon

import (
	"testing"
)

// NFT data and series metadata are written by their schema: only the values, in schema order. A
// Struct or Array_Struct field inside is written by that field's own struct schema, and the chain
// reads it by that schema as well. The bytes in these tests are the chain layouts the C# SDK pins for
// the same data: a string is its UTF-8 bytes and a zero byte, an Int32 four and an Int64 eight
// little-endian bytes, and a count four little-endian bytes.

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
