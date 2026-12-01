package carbon

import (
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"
)

// FieldType describes one public token-schema field declaration.
type FieldType struct {
	Name string `json:"name"`
	Type VMType `json:"type"`
	// Fields are the fields of a Struct field, or of each struct of an Array_Struct field. Other
	// types have none.
	Fields []FieldType `json:"fields,omitempty"`
}

// TokenSchemasJSON is the public JSON token-schema shape shared by the SDKs.
type TokenSchemasJSON struct {
	SeriesMetadata []FieldType `json:"seriesMetadata"`
	ROM            []FieldType `json:"rom"`
	RAM            []FieldType `json:"ram"`
}

// MarshalJSON encodes the field type name in the public SDK JSON shape, and the fields of a struct
// under "fields".
func (f FieldType) MarshalJSON() ([]byte, error) {
	type fieldTypeJSON struct {
		Name   string      `json:"name"`
		Type   string      `json:"type"`
		Fields []FieldType `json:"fields,omitempty"`
	}

	typeName, err := VMTypeName(f.Type)
	if err != nil {
		return nil, err
	}
	return json.Marshal(fieldTypeJSON{Name: f.Name, Type: typeName, Fields: f.Fields})
}

// UnmarshalJSON decodes one field from the public SDK JSON shape, the fields of a struct included.
func (f *FieldType) UnmarshalJSON(data []byte) error {
	field, err := parseTokenSchemaField(data, "")
	if err != nil {
		return err
	}
	*f = field
	return nil
}

// ParseTokenSchemasJSON parses the public JSON token-schema shape: three arrays of fields,
// seriesMetadata, rom and ram. A field is {"name", "type"}, and a Struct or Array_Struct field also
// has "fields", the fields of its struct in the same form.
func ParseTokenSchemasJSON(data string) (TokenSchemasJSON, error) {
	var raw map[string]json.RawMessage
	if err := json.Unmarshal([]byte(data), &raw); err != nil {
		return TokenSchemasJSON{}, err
	}

	series, err := parseTokenSchemaFieldArray(raw, "seriesMetadata")
	if err != nil {
		return TokenSchemasJSON{}, err
	}
	rom, err := parseTokenSchemaFieldArray(raw, "rom")
	if err != nil {
		return TokenSchemasJSON{}, err
	}
	ram, err := parseTokenSchemaFieldArray(raw, "ram")
	if err != nil {
		return TokenSchemasJSON{}, err
	}

	return TokenSchemasJSON{
		SeriesMetadata: series,
		ROM:            rom,
		RAM:            ram,
	}, nil
}

// TokenSchemasFromJSON builds validated token schemas from the public JSON shape.
func TokenSchemasFromJSON(data string) (TokenSchemas, error) {
	fields, err := ParseTokenSchemasJSON(data)
	if err != nil {
		return TokenSchemas{}, err
	}
	return BuildTokenSchemasFromFields(fields.SeriesMetadata, fields.ROM, fields.RAM)
}

// MustTokenSchemasFromJSON builds token schemas from JSON and panics on invalid input.
func MustTokenSchemasFromJSON(data string) TokenSchemas {
	out, err := TokenSchemasFromJSON(data)
	if err != nil {
		panic(err)
	}
	return out
}

// BuildTokenSchemasFromFields builds validated token schemas from field declarations.
func BuildTokenSchemasFromFields(seriesMetadata []FieldType, rom []FieldType, ram []FieldType) (TokenSchemas, error) {
	seriesFields, err := fieldTypesToSchemas(append(standardSeriesFieldTypes(), seriesMetadata...), "seriesMetadata")
	if err != nil {
		return TokenSchemas{}, err
	}
	romFields, err := fieldTypesToSchemas(append(standardNFTFieldTypes(), rom...), "rom")
	if err != nil {
		return TokenSchemas{}, err
	}
	ramFields, err := fieldTypesToSchemas(ram, "ram")
	if err != nil {
		return TokenSchemas{}, err
	}

	schemas := TokenSchemas{
		SeriesMetadata: VMStructSchema{
			Fields: seriesFields,
		},
		ROM: VMStructSchema{
			Fields: romFields,
		},
		RAM: VMStructSchema{
			Fields: ramFields,
			Flags:  VMStructFlagsNone,
		},
	}
	if len(ram) == 0 {
		schemas.RAM.Flags = VMStructFlagsDynamicExtras
	}
	if err := VerifyTokenSchemas(schemas); err != nil {
		return TokenSchemas{}, err
	}
	return schemas, nil
}

// SerializeTokenSchemasHex serializes token schemas to uppercase hex.
func SerializeTokenSchemasHex(schemas TokenSchemas) string {
	return strings.ToUpper(hex.EncodeToString(SerializeTokenSchemas(schemas)))
}

// BuildAndSerializeTokenSchemas serializes schemas or the default schemas when schemas is nil.
func BuildAndSerializeTokenSchemas(schemas *TokenSchemas) []byte {
	if schemas == nil {
		defaults := PrepareStandardTokenSchemas(false)
		return SerializeTokenSchemas(defaults)
	}
	return SerializeTokenSchemas(*schemas)
}

// VMTypeFromString converts the public schema type name to a Carbon VM type.
func VMTypeFromString(value string) (VMType, error) {
	trimmed := strings.TrimSpace(value)
	if vmType, ok := vmTypeNameMap[trimmed]; ok {
		return vmType, nil
	}
	return 0, fmt.Errorf("unknown VM type: %s", value)
}

// VMTypeName returns the canonical public schema type name.
func VMTypeName(vmType VMType) (string, error) {
	if name, ok := vmTypeCanonicalNames[vmType]; ok {
		return name, nil
	}
	return "", fmt.Errorf("unknown VM type: %d", vmType)
}

func parseTokenSchemaFieldArray(raw map[string]json.RawMessage, key string) ([]FieldType, error) {
	body, ok := raw[key]
	if !ok {
		return nil, fmt.Errorf("%s must be an array", key)
	}
	// JSON null reads into a slice without an error, so it is refused before it can pass for an empty
	// list.
	var items []json.RawMessage
	if string(body) == "null" || json.Unmarshal(body, &items) != nil {
		return nil, fmt.Errorf("%s must be an array", key)
	}
	return parseTokenSchemaFields(items, key)
}

func parseTokenSchemaFields(items []json.RawMessage, path string) ([]FieldType, error) {
	fields := make([]FieldType, len(items))
	for i, item := range items {
		field, err := parseTokenSchemaField(item, path)
		if err != nil {
			return nil, err
		}
		fields[i] = field
	}
	return fields, nil
}

// parseTokenSchemaField reads one field of a token schema. path names the list the field stands in,
// for the error messages: the list name, then the name of each struct field above it. FieldType's
// UnmarshalJSON passes no path.
func parseTokenSchemaField(data []byte, path string) (FieldType, error) {
	prefix := "field"
	if path != "" {
		prefix = path + " field"
	}
	var object map[string]json.RawMessage
	if err := json.Unmarshal(data, &object); err != nil || object == nil {
		return FieldType{}, fmt.Errorf("%s must be an object", prefix)
	}
	var name, typeText string
	if err := json.Unmarshal(object["name"], &name); err != nil || name == "" {
		return FieldType{}, fmt.Errorf("%s name must be string", prefix)
	}
	if err := json.Unmarshal(object["type"], &typeText); err != nil || typeText == "" {
		return FieldType{}, fmt.Errorf("%s type must be string", prefix)
	}
	vmType, err := VMTypeFromString(typeText)
	if err != nil {
		return FieldType{}, err
	}

	fieldPath := name
	if path != "" {
		fieldPath = path + "." + name
	}
	typeName := vmTypeCanonicalNames[vmType]
	children, hasFields := object["fields"]
	// The chain keeps the schema of a struct inside the schema of a Struct or Array_Struct field, and
	// writes the field's values by it. So such a field cannot be built without its fields.
	if vmType != VMTypeStruct && vmType != VMTypeArrayStruct {
		if hasFields {
			return FieldType{}, fmt.Errorf("%s has the type %s and cannot have fields", fieldPath, typeName)
		}
		return FieldType{Name: name, Type: vmType}, nil
	}
	// JSON null reads into a slice without an error, so it is refused before it can pass for an empty
	// list.
	var items []json.RawMessage
	if !hasFields || string(children) == "null" || json.Unmarshal(children, &items) != nil {
		return FieldType{}, fmt.Errorf("%s has the type %s and needs a fields array", fieldPath, typeName)
	}
	if len(items) == 0 {
		return FieldType{}, fmt.Errorf("%s has the type %s and needs at least one field", fieldPath, typeName)
	}
	fields, err := parseTokenSchemaFields(items, fieldPath)
	if err != nil {
		return FieldType{}, err
	}
	return FieldType{Name: name, Type: vmType, Fields: fields}, nil
}

// fieldTypesToSchemas returns the schemas of fields. path is used in the error messages. It is the key
// of the field list, followed by the names of the struct fields that contain these fields, for example
// rom.stats.
func fieldTypesToSchemas(fields []FieldType, path string) ([]VMNamedVariableSchema, error) {
	out := make([]VMNamedVariableSchema, len(fields))
	for i, field := range fields {
		schema, err := NewVMNamedVariableSchema(field.Name, field.Type)
		if err != nil {
			return nil, err
		}
		fieldPath := path + "." + field.Name
		typeName := vmTypeCanonicalNames[field.Type]
		// The token schemas store a struct schema for each Struct and Array_Struct field. The chain reads
		// the values of such a field by that struct schema. A field without fields would get a struct
		// schema without fields, and the chain would read every value of it as an empty struct. So such
		// a field is refused, as the JSON reader refuses it. A field of another type has no struct
		// schema, so it must not have fields.
		if field.Type != VMTypeStruct && field.Type != VMTypeArrayStruct {
			if len(field.Fields) > 0 {
				return nil, fmt.Errorf("%s has the type %s and cannot have fields", fieldPath, typeName)
			}
			out[i] = schema
			continue
		}
		if len(field.Fields) == 0 {
			return nil, fmt.Errorf("%s has the type %s and needs at least one field", fieldPath, typeName)
		}
		structFields, err := fieldTypesToSchemas(field.Fields, fieldPath)
		if err != nil {
			return nil, err
		}
		schema.Schema.StructDef = &VMStructSchema{Fields: structFields, Flags: VMStructFlagsNone}
		out[i] = schema
	}
	return out, nil
}

func standardSeriesFieldTypes() []FieldType {
	return schemaFieldsToFieldTypes(standardSeriesFields)
}

func standardNFTFieldTypes() []FieldType {
	return schemaFieldsToFieldTypes(standardNFTFields)
}

func schemaFieldsToFieldTypes(fields []VMNamedVariableSchema) []FieldType {
	out := make([]FieldType, len(fields))
	for i, field := range fields {
		out[i] = FieldType{Name: field.Name.String(), Type: field.Schema.Type}
	}
	return out
}

var vmTypeNameMap = map[string]VMType{
	"Dynamic":       VMTypeDynamic,
	"Array":         VMTypeArray,
	"Bytes":         VMTypeBytes,
	"Struct":        VMTypeStruct,
	"Int8":          VMTypeInt8,
	"Int16":         VMTypeInt16,
	"Int32":         VMTypeInt32,
	"Int64":         VMTypeInt64,
	"Int256":        VMTypeInt256,
	"Bytes16":       VMTypeBytes16,
	"Bytes32":       VMTypeBytes32,
	"Bytes64":       VMTypeBytes64,
	"String":        VMTypeString,
	"Array_Dynamic": VMTypeArrayDynamic,
	"Array_Bytes":   VMTypeArrayBytes,
	"Array_Struct":  VMTypeArrayStruct,
	"Array_Int8":    VMTypeArrayInt8,
	"Array_Int16":   VMTypeArrayInt16,
	"Array_Int32":   VMTypeArrayInt32,
	"Array_Int64":   VMTypeArrayInt64,
	"Array_Int256":  VMTypeArrayInt256,
	"Array_Bytes16": VMTypeArrayBytes16,
	"Array_Bytes32": VMTypeArrayBytes32,
	"Array_Bytes64": VMTypeArrayBytes64,
	"Array_String":  VMTypeArrayString,
	"ArrayDynamic":  VMTypeArrayDynamic,
	"ArrayBytes":    VMTypeArrayBytes,
	"ArrayStruct":   VMTypeArrayStruct,
	"ArrayInt8":     VMTypeArrayInt8,
	"ArrayInt16":    VMTypeArrayInt16,
	"ArrayInt32":    VMTypeArrayInt32,
	"ArrayInt64":    VMTypeArrayInt64,
	"ArrayInt256":   VMTypeArrayInt256,
	"ArrayBytes16":  VMTypeArrayBytes16,
	"ArrayBytes32":  VMTypeArrayBytes32,
	"ArrayBytes64":  VMTypeArrayBytes64,
	"ArrayString":   VMTypeArrayString,
}

var vmTypeCanonicalNames = map[VMType]string{
	VMTypeDynamic:      "Dynamic",
	VMTypeArray:        "Array",
	VMTypeBytes:        "Bytes",
	VMTypeStruct:       "Struct",
	VMTypeInt8:         "Int8",
	VMTypeInt16:        "Int16",
	VMTypeInt32:        "Int32",
	VMTypeInt64:        "Int64",
	VMTypeInt256:       "Int256",
	VMTypeBytes16:      "Bytes16",
	VMTypeBytes32:      "Bytes32",
	VMTypeBytes64:      "Bytes64",
	VMTypeString:       "String",
	VMTypeArrayBytes:   "Array_Bytes",
	VMTypeArrayStruct:  "Array_Struct",
	VMTypeArrayInt8:    "Array_Int8",
	VMTypeArrayInt16:   "Array_Int16",
	VMTypeArrayInt32:   "Array_Int32",
	VMTypeArrayInt64:   "Array_Int64",
	VMTypeArrayInt256:  "Array_Int256",
	VMTypeArrayBytes16: "Array_Bytes16",
	VMTypeArrayBytes32: "Array_Bytes32",
	VMTypeArrayBytes64: "Array_Bytes64",
	VMTypeArrayString:  "Array_String",
}
