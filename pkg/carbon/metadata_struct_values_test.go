package carbon

import "testing"

// Tests of the conversion of Struct and Array_Struct metadata values. Without the conversion, the writer
// would write a missing or mistyped field as the default value of its type. It would also leave out a
// field that the schema does not name. In neither case would it return an error. So the builders must
// refuse each of these cases. Each value inside a struct must pass the checks of a top-level field of
// its type.

// structValuesSchema returns the ROM schema of these tests: a Struct field stats and an Array_Struct
// field items.
func structValuesSchema() VMStructSchema {
	stats := VMStructSchema{Fields: []VMNamedVariableSchema{
		MustVMNamedVariableSchema("class", VMTypeString),
		MustVMNamedVariableSchema("extra", VMTypeDynamic),
		MustVMNamedVariableSchema("level", VMTypeInt8),
		MustVMNamedVariableSchema("power", VMTypeInt64),
	}}
	item := VMStructSchema{Fields: []VMNamedVariableSchema{MustVMNamedVariableSchema("id", VMTypeInt8)}}
	return VMStructSchema{Fields: []VMNamedVariableSchema{
		{Name: MustSmallString("stats"), Schema: NewVMVariableSchema(VMTypeStruct, &stats)},
		{Name: MustSmallString("items"), Schema: NewVMVariableSchema(VMTypeArrayStruct, &item)},
	}}
}

// statsFields returns the fields of a complete stats value, each with the type of its schema field. If
// field is nil, the field named replace is left out. Otherwise that field is replaced by field.
func statsFields(replace string, field *VMNamedDynamicVariable) []VMNamedDynamicVariable {
	fields := []VMNamedDynamicVariable{
		MustVMNamedDynamicVariable("class", VMTypeString, "mage"),
		MustVMNamedDynamicVariable("extra", VMTypeDynamic, NewVMDynamicVariable(VMTypeInt32, int32(7))),
		MustVMNamedDynamicVariable("level", VMTypeInt8, int8(3)),
		MustVMNamedDynamicVariable("power", VMTypeInt64, int64(9007199254740993)),
	}
	out := make([]VMNamedDynamicVariable, 0, len(fields))
	for _, existing := range fields {
		if existing.Name.String() != replace {
			out = append(out, existing)
		} else if field != nil {
			out = append(out, *field)
		}
	}
	return out
}

func structItem(id any) VMDynamicStruct {
	return VMDynamicStruct{Fields: []VMNamedDynamicVariable{MustVMNamedDynamicVariable("id", VMTypeInt8, id)}}
}

func buildStructValues(stats []VMNamedDynamicVariable, items ...VMDynamicStruct) ([]byte, error) {
	return BuildPhantasmaNFTRom(structValuesSchema(), []MetadataField{
		{Name: "stats", Value: VMDynamicStruct{Fields: stats}},
		{Name: "items", Value: VMStructArray{Structs: items}},
	})
}

// Inside a struct, an Int64 field takes a string of decimal digits, as at the top level. A Dynamic field
// takes a MetadataDynamicValue, also as at the top level. Both are converted to the forms that
// statsFields gives. So the bytes hold the values in the order of the schema.
func TestStructValuesAreConvertedByTheirSchemaBeforeTheyAreWritten(t *testing.T) {
	stats := []VMNamedDynamicVariable{
		MustVMNamedDynamicVariable("class", VMTypeString, "mage"),
		MustVMNamedDynamicVariable("extra", VMTypeDynamic, MetadataDynamicValue{Type: VMTypeInt32, Value: 7}),
		MustVMNamedDynamicVariable("level", VMTypeInt8, int8(3)),
		MustVMNamedDynamicVariable("power", VMTypeInt64, "9007199254740993"),
	}
	data, err := buildStructValues(stats, structItem(int8(5)))
	if err != nil {
		t.Fatal(err)
	}
	want := stringZHex("mage") + // class
		"0A" + "07000000" + // extra: an Int32 7
		"03" + // level
		"0100000000002000" + // power: 9007199254740993
		"01000000" + "05" // items: one item with the id 5
	if got := hexString(data); got != want {
		t.Fatalf("NFT data:\nwant %s\n got %s", want, got)
	}
}

// Each case gives a stats or items value that does not match its schema. The build must fail with the
// error of the case.
func TestStructValuesThatDoNotMatchTheirSchemaAreRefused(t *testing.T) {
	speed := MustVMNamedDynamicVariable("speed", VMTypeInt8, int8(1))
	levelAsText := MustVMNamedDynamicVariable("level", VMTypeString, "3")
	levelTooWide := MustVMNamedDynamicVariable("level", VMTypeInt8, 300)
	blankClass := MustVMNamedDynamicVariable("class", VMTypeString, " ")
	cases := []struct {
		name  string
		stats []VMNamedDynamicVariable
		items []VMDynamicStruct
		want  string
	}{
		{"a missing field", statsFields("class", nil), []VMDynamicStruct{structItem(1)},
			`metadata field "stats.class" is mandatory`},
		{"a field the schema does not name", append(statsFields("", nil), speed), []VMDynamicStruct{structItem(1)},
			`metadata field "stats" received unknown property "speed"`},
		{"a value of another type", statsFields("level", &levelAsText), []VMDynamicStruct{structItem(1)},
			`metadata field "stats.level" must be an integer`},
		{"an integer out of the range of its field", statsFields("level", &levelTooWide), []VMDynamicStruct{structItem(1)},
			`metadata field "stats.level" must be between -128 and 127 or between 0 and 255`},
		{"blank text", statsFields("class", &blankClass), []VMDynamicStruct{structItem(1)},
			`metadata field "stats.class" is mandatory`},
		{"an array item without its field", statsFields("", nil), []VMDynamicStruct{structItem(1), {}},
			`metadata field "items[1].id" is mandatory`},
		{"an array item out of the range of its field", statsFields("", nil), []VMDynamicStruct{structItem(300)},
			`metadata field "items[0].id" must be between -128 and 127 or between 0 and 255`},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			_, err := buildStructValues(c.stats, c.items...)
			if err == nil || err.Error() != c.want {
				t.Fatalf("want the error %q, got %v", c.want, err)
			}
		})
	}
}

// A Struct value can be given as a []MetadataField, in the form of the top-level fields. An Array_Struct
// value can be given as a [][]MetadataField. Both forms must give the same bytes as a VMDynamicStruct
// with the same values.
func TestStructValuesGivenAsMetadataFieldsAreWrittenAsTheSameStruct(t *testing.T) {
	fromFields, err := BuildPhantasmaNFTRom(structValuesSchema(), []MetadataField{
		{Name: "stats", Value: []MetadataField{
			{Name: "class", Value: "mage"},
			{Name: "extra", Value: MetadataDynamicValue{Type: VMTypeInt32, Value: 7}},
			{Name: "level", Value: 3},
			{Name: "power", Value: "9007199254740993"},
		}},
		{Name: "items", Value: [][]MetadataField{{{Name: "id", Value: 5}}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	fromStruct, err := buildStructValues(statsFields("", nil), structItem(int8(5)))
	if err != nil {
		t.Fatal(err)
	}
	if hexString(fromFields) != hexString(fromStruct) {
		t.Fatalf("NFT data from metadata fields:\nwant %s\n got %s", hexString(fromStruct), hexString(fromFields))
	}
}

// The fields of a struct value are found by name, as at the top level. So a field name in another letter
// case must be refused with the error of the top level. A value in neither form must be refused with an
// error that names both forms.
func TestStructValuesGivenAsMetadataFieldsAreRefusedAsAtTheTopLevel(t *testing.T) {
	inAnotherCase := []MetadataField{
		{Name: "Class", Value: "mage"},
		{Name: "extra", Value: MetadataDynamicValue{Type: VMTypeInt32, Value: 7}},
		{Name: "level", Value: 3},
		{Name: "power", Value: 1},
	}
	cases := []struct {
		name  string
		stats any
		items any
		want  string
	}{
		{"a field in another case", inAnotherCase, [][]MetadataField{{{Name: "id", Value: 5}}},
			`metadata field "class" provided in incorrect case as "Class"`},
		{"a Struct value in neither form", "mage", [][]MetadataField{{{Name: "id", Value: 5}}},
			`metadata field "stats" must be a []MetadataField or a VMDynamicStruct`},
		{"an Array_Struct value in neither form", statsFields("", nil), "5",
			`metadata field "items" must be a [][]MetadataField or a VMStructArray`},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			stats := c.stats
			if fields, ok := stats.([]VMNamedDynamicVariable); ok {
				stats = VMDynamicStruct{Fields: fields}
			}
			_, err := BuildPhantasmaNFTRom(structValuesSchema(), []MetadataField{
				{Name: "stats", Value: stats},
				{Name: "items", Value: c.items},
			})
			if err == nil || err.Error() != c.want {
				t.Fatalf("want the error %q, got %v", c.want, err)
			}
		})
	}
}

// A Struct field without a struct schema cannot be converted, so its value must be refused. The writer
// would write the struct with its own field names and types. The token schema does not describe such
// bytes, and the chain refuses them at the mint.
func TestAStructValueOfAFieldWithoutAStructSchemaIsRefused(t *testing.T) {
	schema := VMStructSchema{Fields: []VMNamedVariableSchema{MustVMNamedVariableSchema("stats", VMTypeStruct)}}
	_, err := BuildPhantasmaNFTRom(schema, []MetadataField{
		{Name: "stats", Value: VMDynamicStruct{Fields: statsFields("", nil)}},
	})
	if want := `metadata field "stats" is missing struct schema`; err == nil || err.Error() != want {
		t.Fatalf("want the error %q, got %v", want, err)
	}
}
