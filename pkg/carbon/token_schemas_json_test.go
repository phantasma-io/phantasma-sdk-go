package carbon

import (
	"encoding/json"
	"testing"
)

// A Struct or Array_Struct field carries the schema of its struct, and the chain writes the field's
// values by it. The JSON of token schemas names that struct's fields under "fields".

// The fields every NFT token schema needs, so that TokenSchemasFromJSON accepts the schemas.
const standardROMFieldsJSON = `
	{"name": "name", "type": "String"},
	{"name": "description", "type": "String"},
	{"name": "imageURL", "type": "String"},
	{"name": "infoURL", "type": "String"},
	{"name": "royalties", "type": "Int32"}`

const statsFieldJSON = `{"name": "stats", "type": "Struct", "fields": [
	{"name": "level", "type": "Int32"},
	{"name": "class", "type": "String"}]}`

func romSchemasJSON(extraFields string) string {
	return `{"seriesMetadata": [], "rom": [` + standardROMFieldsJSON + `, ` + extraFields + `], "ram": []}`
}

// The schemas as the TypeScript SDK writes them for the JSON of these tests. A field is a
// length-prefixed name and a type byte (Struct is 0x04, Array_Struct is 0x05). A struct field then
// has the schema of its struct: a u32 field count, the fields and a flags byte.
const (
	statsSchemaHex = "057374617473" + "04" + "02000000" + "056C6576656C0A" + "05636C61737316" + "00"
	itemsSchemaHex = "056974656D73" + "05" + "01000000" + "0269640C" + "00"
	outerSchemaHex = "056F75746572" + "04" + "01000000" + statsSchemaHex + "00"
)

func TestTokenSchemasFromJSONGivesAStructFieldTheSchemaOfItsStruct(t *testing.T) {
	items := `{"name": "items", "type": "Array_Struct", "fields": [{"name": "id", "type": "Int64"}]}`
	outer := `{"name": "outer", "type": "Struct", "fields": [` + statsFieldJSON + `]}`
	schemas, err := TokenSchemasFromJSON(romSchemasJSON(statsFieldJSON + ", " + items + ", " + outer))
	if err != nil {
		t.Fatal(err)
	}
	want := "03000000" + "025F690E" + "046D6F646506" + "03726F6D02" + "00" + // series metadata: _i, mode, rom
		"0A000000" + "025F690E" + "03726F6D02" + // rom: _i and rom, which the SDK adds
		"046E616D6516" + "0B6465736372697074696F6E16" + "08696D61676555524C16" + "07696E666F55524C16" + "09726F79616C746965730A" +
		statsSchemaHex + itemsSchemaHex + outerSchemaHex + "00" +
		"00000000" + "01" // ram: no fields, dynamic extras
	if got := SerializeTokenSchemasHex(schemas); got != want {
		t.Fatalf("schemas:\nwant %s\n got %s", want, got)
	}
}

// The fields of a struct are written back under "fields", in their order, so the JSON round-trips. A
// field of another type writes no fields.
func TestTokenSchemasJSONRoundTripsTheFieldsOfAStruct(t *testing.T) {
	parsed, err := ParseTokenSchemasJSON(romSchemasJSON(statsFieldJSON))
	if err != nil {
		t.Fatal(err)
	}
	stats, err := json.Marshal(parsed.ROM[len(parsed.ROM)-1])
	if err != nil {
		t.Fatal(err)
	}
	const want = `{"name":"stats","type":"Struct","fields":[{"name":"level","type":"Int32"},{"name":"class","type":"String"}]}`
	if string(stats) != want {
		t.Fatalf("stats written as %s, want %s", stats, want)
	}
	if title, err := json.Marshal(FieldType{Name: "title", Type: VMTypeString}); err != nil || string(title) != `{"name":"title","type":"String"}` {
		t.Fatalf("a String field written as %s (%v)", title, err)
	}

	written, err := json.Marshal(parsed)
	if err != nil {
		t.Fatal(err)
	}
	first, err := TokenSchemasFromJSON(romSchemasJSON(statsFieldJSON))
	if err != nil {
		t.Fatal(err)
	}
	again, err := TokenSchemasFromJSON(string(written))
	if err != nil {
		t.Fatalf("the written JSON must read back: %v\n%s", err, written)
	}
	if SerializeTokenSchemasHex(again) != SerializeTokenSchemasHex(first) {
		t.Fatalf("the written JSON builds other schemas:\n%s", written)
	}
}

// FieldType's own JSON reader takes the same form. Its messages start at the field, because it does
// not know the list the field stands in.
func TestFieldTypeUnmarshalJSONReadsTheFieldsOfAStruct(t *testing.T) {
	var stats FieldType
	if err := json.Unmarshal([]byte(statsFieldJSON), &stats); err != nil {
		t.Fatal(err)
	}
	if len(stats.Fields) != 2 || stats.Fields[0].Name != "level" || stats.Fields[0].Type != VMTypeInt32 ||
		stats.Fields[1].Name != "class" || stats.Fields[1].Type != VMTypeString {
		t.Fatalf("stats read as %+v", stats)
	}

	var field FieldType
	if err := json.Unmarshal([]byte(`{"name": "stats", "type": "Struct"}`), &field); err == nil || err.Error() != "stats has the type Struct and needs a fields array" {
		t.Fatalf("a struct without fields: got %v", err)
	}
	if err := json.Unmarshal([]byte(`{"name": "", "type": "String"}`), &field); err == nil || err.Error() != "field name must be string" {
		t.Fatalf("an empty name: got %v", err)
	}
}

// Each refusal names the field by its path: the list, then the name of each struct field above it.
func TestParseTokenSchemasJSONRefusesAMalformedField(t *testing.T) {
	cases := []struct {
		field string
		want  string
	}{
		{`{"name": "stats", "type": "Struct"}`, "rom.stats has the type Struct and needs a fields array"},
		// JSON null and an object are no array either.
		{`{"name": "stats", "type": "Struct", "fields": null}`, "rom.stats has the type Struct and needs a fields array"},
		{`{"name": "stats", "type": "Struct", "fields": {}}`, "rom.stats has the type Struct and needs a fields array"},
		{`{"name": "items", "type": "Array_Struct", "fields": []}`, "rom.items has the type Array_Struct and needs at least one field"},
		{`{"name": "title", "type": "String", "fields": []}`, "rom.title has the type String and cannot have fields"},
		// The SDK names the type of Array_Dynamic, which is the plain Array type, "Array".
		{`{"name": "extras", "type": "Array_Dynamic", "fields": []}`, "rom.extras has the type Array and cannot have fields"},
		{`{"name": "stats", "type": "Struct", "fields": [{"name": "level", "type": 5}]}`, "rom.stats field type must be string"},
		{`{"name": "stats", "type": "Struct", "fields": [{"name": 5, "type": "Int32"}]}`, "rom.stats field name must be string"},
		{`{"name": "stats", "type": "Struct", "fields": ["level"]}`, "rom.stats field must be an object"},
		{`{"name": "outer", "type": "Struct", "fields": [{"name": "stats", "type": "Struct"}]}`, "rom.outer.stats has the type Struct and needs a fields array"},
		{`"stats"`, "rom field must be an object"},
	}
	for _, c := range cases {
		if _, err := ParseTokenSchemasJSON(romSchemasJSON(c.field)); err == nil || err.Error() != c.want {
			t.Fatalf("%s: got %v, want %q", c.field, err, c.want)
		}
	}
}

// Each of the three lists must be a JSON array, as in the other SDKs. JSON null reads into a Go slice
// without an error, so it is checked as well.
func TestParseTokenSchemasJSONRefusesAListThatIsNotAnArray(t *testing.T) {
	cases := []struct {
		json string
		want string
	}{
		{`{"seriesMetadata": null, "rom": [], "ram": []}`, "seriesMetadata must be an array"},
		{`{"seriesMetadata": [], "rom": null, "ram": []}`, "rom must be an array"},
		{`{"seriesMetadata": [], "rom": [], "ram": null}`, "ram must be an array"},
		{`{"seriesMetadata": [], "rom": {}, "ram": []}`, "rom must be an array"},
		{`{"seriesMetadata": [], "ram": []}`, "rom must be an array"},
	}
	for _, c := range cases {
		if _, err := ParseTokenSchemasJSON(c.json); err == nil || err.Error() != c.want {
			t.Fatalf("%s: got %v, want %q", c.json, err, c.want)
		}
	}
}

// BuildTokenSchemasFromFields must refuse the same malformed fields as the JSON reader: a Struct or
// Array_Struct field without fields, and a field of another type with fields. Each case must fail with
// the message of the JSON reader.
func TestBuildTokenSchemasFromFieldsRefusesAMalformedStructField(t *testing.T) {
	// The fields that every NFT token needs. With them, only the field under test can make the build fail.
	standard := []FieldType{
		{Name: "name", Type: VMTypeString},
		{Name: "description", Type: VMTypeString},
		{Name: "imageURL", Type: VMTypeString},
		{Name: "infoURL", Type: VMTypeString},
		{Name: "royalties", Type: VMTypeInt32},
	}
	cases := []struct {
		field FieldType
		want  string
	}{
		{FieldType{Name: "stats", Type: VMTypeStruct}, "rom.stats has the type Struct and needs at least one field"},
		{FieldType{Name: "items", Type: VMTypeArrayStruct, Fields: []FieldType{}}, "rom.items has the type Array_Struct and needs at least one field"},
		{FieldType{Name: "title", Type: VMTypeString, Fields: []FieldType{{Name: "level", Type: VMTypeInt32}}}, "rom.title has the type String and cannot have fields"},
		{FieldType{Name: "outer", Type: VMTypeStruct, Fields: []FieldType{{Name: "stats", Type: VMTypeStruct}}}, "rom.outer.stats has the type Struct and needs at least one field"},
	}
	for _, c := range cases {
		rom := append(append([]FieldType{}, standard...), c.field)
		if _, err := BuildTokenSchemasFromFields(nil, rom, nil); err == nil || err.Error() != c.want {
			t.Fatalf("%+v: got %v, want %q", c.field, err, c.want)
		}
	}
}

// NFT data of a struct field is written by the struct's schema from the JSON: only the values, in the
// schema's order. The bytes are the chain layout the C# SDK pins for this data: a string is its UTF-8
// bytes and a zero byte, an Int32 four little-endian bytes.
func TestBuildPhantasmaNFTRomWritesAStructFieldByTheSchemaFromJSON(t *testing.T) {
	schemas, err := TokenSchemasFromJSON(romSchemasJSON(statsFieldJSON))
	if err != nil {
		t.Fatal(err)
	}
	// The fields of a struct value can come in any order.
	stats := VMDynamicStruct{Fields: []VMNamedDynamicVariable{
		MustVMNamedDynamicVariable("class", VMTypeString, "mage"),
		MustVMNamedDynamicVariable("level", VMTypeInt32, int32(3)),
	}}
	rom, err := BuildPhantasmaNFTRom(schemas.ROM, []MetadataField{
		{Name: "name", Value: "Hero"},
		{Name: "description", Value: "An NFT with a struct field"},
		{Name: "imageURL", Value: "https://example.invalid/hero.png"},
		{Name: "infoURL", Value: "https://example.invalid/hero"},
		{Name: "royalties", Value: int32(0)},
		{Name: "stats", Value: stats},
	})
	if err != nil {
		t.Fatal(err)
	}
	want := stringZHex("Hero") + stringZHex("An NFT with a struct field") +
		stringZHex("https://example.invalid/hero.png") + stringZHex("https://example.invalid/hero") +
		"00000000" + // royalties
		"03000000" + stringZHex("mage") // stats: level, then class
	if got := hexString(rom); got != want {
		t.Fatalf("NFT data:\nwant %s\n got %s", want, got)
	}
}

// stringZHex returns the hex of text as the chain stores a string: its UTF-8 bytes and a zero byte.
func stringZHex(text string) string {
	return hexString(append([]byte(text), 0))
}
