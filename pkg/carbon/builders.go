package carbon

import (
	"encoding/base64"
	"fmt"
	"math/big"
	"regexp"
	"sort"
	"strings"
	"time"
)

var (
	standardSeriesFields = []VMNamedVariableSchema{
		MustVMNamedVariableSchema(StandardMetaID, VMTypeInt256),
		MustVMNamedVariableSchema("mode", VMTypeInt8),
		MustVMNamedVariableSchema("rom", VMTypeBytes),
	}
	standardNFTFields = []VMNamedVariableSchema{
		MustVMNamedVariableSchema(StandardMetaID, VMTypeInt256),
		MustVMNamedVariableSchema("rom", VMTypeBytes),
	}
	standardMetadataFields = []VMNamedVariableSchema{
		MustVMNamedVariableSchema("name", VMTypeString),
		MustVMNamedVariableSchema("description", VMTypeString),
		MustVMNamedVariableSchema("imageURL", VMTypeString),
		MustVMNamedVariableSchema("infoURL", VMTypeString),
		MustVMNamedVariableSchema("royalties", VMTypeInt32),
	}
	iconDataURIPattern = regexp.MustCompile(`(?i)^data:image/(png|jpeg|webp);base64,`)
	base64Pattern      = regexp.MustCompile(`^[A-Za-z0-9+/]+={0,2}$`)
	// decimalIntegerPattern is a whole string of decimal digits with an optional minus sign. Go's $
	// matches only at the end of the text, so a trailing line break does not pass.
	decimalIntegerPattern = regexp.MustCompile(`^-?[0-9]+$`)
)

// MetadataField is one typed metadata value used by token and NFT ROM builders.
type MetadataField struct {
	Name  string
	Value any
}

// MetadataDynamicValue is the value of a Dynamic metadata field, or of one item of an Array_Dynamic
// field. Such a field can hold a value of any VM type, and the chain stores the type with the
// value, so the type is named here. Value is given as for a field of that type. The type cannot be
// Dynamic, Array_Dynamic, Struct or Array_Struct.
type MetadataDynamicValue struct {
	Type  VMType
	Value any
}

// NowUnixMillis returns the current Unix timestamp in milliseconds.
func NowUnixMillis() int64 {
	return time.Now().UnixMilli()
}

// PrepareStandardTokenSchemas builds the standard series, ROM and RAM schemas.
func PrepareStandardTokenSchemas(sharedMetadata bool) TokenSchemas {
	seriesFields := cloneSchemaFields(standardSeriesFields)
	if sharedMetadata {
		seriesFields = append(seriesFields, cloneSchemaFields(standardMetadataFields)...)
	}

	romFields := cloneSchemaFields(standardNFTFields)
	if !sharedMetadata {
		romFields = append(romFields, cloneSchemaFields(standardMetadataFields)...)
	}

	return TokenSchemas{
		SeriesMetadata: VMStructSchema{Fields: seriesFields},
		ROM:            VMStructSchema{Fields: romFields},
		RAM:            VMStructSchema{Flags: VMStructFlagsDynamicExtras},
	}
}

// SerializeTokenSchemas serializes token schemas using Carbon encoding.
func SerializeTokenSchemas(schemas TokenSchemas) []byte {
	return Serialize(&schemas)
}

// VerifyTokenSchemas checks that required standard metadata fields are present.
func VerifyTokenSchemas(schemas TokenSchemas) error {
	if err := assertMetadataFields([]VMStructSchema{schemas.SeriesMetadata, schemas.ROM}, standardMetadataFields); err != nil {
		return err
	}
	if err := assertMetadataFields([]VMStructSchema{schemas.SeriesMetadata}, standardSeriesFields); err != nil {
		return err
	}
	if err := assertMetadataFields([]VMStructSchema{schemas.ROM}, standardNFTFields); err != nil {
		return err
	}
	return nil
}

// TokenMetadataOptions are the options of BuildTokenMetadataWithOptions.
type TokenMetadataOptions struct {
	// SealContract seals the token against VM contracts at creation: the metadata gets _sealed_c = 1
	// as an Int64. A sealed token never gets a VM contract, from its owner or from governance. Only a
	// token without a contract can be sealed, and the seal cannot be removed. The seal blocks VM
	// contracts only. A sealed token can be minted, transferred and burned, and it can get new NFT
	// series and NFT mints. Its other metadata fields can be changed.
	SealContract bool
}

// BuildTokenMetadata returns the serialized metadata of a new token. fields must hold name, icon,
// url and description, and icon is a base64 data URI of a PNG, JPEG or WebP image. No key may start
// with _, because the chain keeps such keys for its own settings. BuildTokenMetadataWithOptions can
// also seal the token against VM contracts.
func BuildTokenMetadata(fields map[string]string) ([]byte, error) {
	return BuildTokenMetadataWithOptions(fields, TokenMetadataOptions{})
}

// MustBuildTokenMetadata serializes token metadata and panics on validation errors.
func MustBuildTokenMetadata(fields map[string]string) []byte {
	out, err := BuildTokenMetadata(fields)
	if err != nil {
		panic(err)
	}
	return out
}

// BuildTokenMetadataWithOptions returns the serialized metadata of a new token, as
// BuildTokenMetadata does, with the given options.
func BuildTokenMetadataWithOptions(fields map[string]string, options TokenMetadataOptions) ([]byte, error) {
	required := []string{"name", "icon", "url", "description"}
	if len(fields) < len(required) {
		return nil, fmt.Errorf("token metadata is mandatory")
	}
	// Token metadata bytes are part of the signed transaction payload, so map input must be
	// canonicalized before serialization. Go walks a map in random order, so the sorted names also
	// let the refusal below name the same key for the same input.
	names := make([]string, 0, len(fields))
	for name := range fields {
		names = append(names, name)
	}
	sort.Strings(names)
	// The chain takes the seal only as the Int64 1, and these fields are strings. So the seal key is
	// refused here with a message that names the option.
	if _, ok := fields[StandardMetaTokenSealedContract]; ok {
		return nil, fmt.Errorf("pass TokenMetadataOptions{SealContract: true} to seal a token against contracts: _sealed_c holds the Int64 1, which a string field cannot carry")
	}
	// The chain keeps the keys that start with _ for its own settings and refuses any other such key.
	// Its settings are typed values, so a string field that starts with _ is never a valid setting.
	for _, name := range names {
		if strings.HasPrefix(name, "_") {
			return nil, fmt.Errorf("%s is reserved for the chain: string metadata fields cannot start with _", name)
		}
	}
	for _, field := range required {
		value, ok := fields[field]
		if !ok || strings.TrimSpace(value) == "" {
			return nil, fmt.Errorf("token metadata is missing required field: %s", field)
		}
	}
	if err := validateIconDataURI(fields["icon"]); err != nil {
		return nil, err
	}

	structure := VMDynamicStruct{}
	for _, name := range names {
		value := fields[name]
		field, err := NewVMNamedDynamicVariable(name, VMTypeString, value)
		if err != nil {
			return nil, err
		}
		structure.Fields = append(structure.Fields, field)
	}
	if options.SealContract {
		structure.Fields = append(structure.Fields, contractSealField())
	}
	return serializeBlobChecked(&structure)
}

// MustBuildTokenMetadataWithOptions serializes token metadata with the given options and panics on
// validation errors.
func MustBuildTokenMetadataWithOptions(fields map[string]string, options TokenMetadataOptions) []byte {
	out, err := BuildTokenMetadataWithOptions(fields, options)
	if err != nil {
		panic(err)
	}
	return out
}

// BuildContractSealUpdate returns the metadata update that seals an existing token against VM
// contracts, for BuildUpdateTokenMetadataTx. The chain merges an update into the stored metadata,
// so every other field keeps its value. The rules of the seal are those of
// TokenMetadataOptions.SealContract, and a token that has a VM contract cannot be sealed.
func BuildContractSealUpdate() VMDynamicStruct {
	return VMDynamicStruct{Fields: []VMNamedDynamicVariable{contractSealField()}}
}

// contractSealField returns the field that seals a token: _sealed_c holding the Int64 1, the only
// form of the seal the chain takes.
func contractSealField() VMNamedDynamicVariable {
	return MustVMNamedDynamicVariable(StandardMetaTokenSealedContract, VMTypeInt64, int64(1))
}

// BuildSeriesInfo builds a series definition with standard metadata schemas.
func BuildSeriesInfo(phantasmaSeriesID *big.Int, maxMint uint32, maxSupply uint32, owner Bytes32) (SeriesInfo, error) {
	if err := requireBigInt("phantasmaSeriesID", phantasmaSeriesID); err != nil {
		return SeriesInfo{}, err
	}
	schemas := PrepareStandardTokenSchemas(false)
	metadata, err := BuildTokenSeriesMetadata(schemas.SeriesMetadata, phantasmaSeriesID, nil)
	if err != nil {
		return SeriesInfo{}, err
	}
	return SeriesInfo{
		MaxMint:   maxMint,
		MaxSupply: maxSupply,
		Owner:     owner,
		Metadata:  metadata,
		ROM:       VMStructSchema{},
		RAM:       VMStructSchema{},
	}, nil
}

// MustBuildSeriesInfo builds a series definition and panics on validation errors.
func MustBuildSeriesInfo(phantasmaSeriesID *big.Int, maxMint uint32, maxSupply uint32, owner Bytes32) SeriesInfo {
	out, err := BuildSeriesInfo(phantasmaSeriesID, maxMint, maxSupply, owner)
	if err != nil {
		panic(err)
	}
	return out
}

// BuildTokenSeriesMetadata serializes series metadata according to schema.
func BuildTokenSeriesMetadata(schema VMStructSchema, phantasmaSeriesID *big.Int, metadata []MetadataField) ([]byte, error) {
	if err := requireBigInt("phantasmaSeriesID", phantasmaSeriesID); err != nil {
		return nil, err
	}
	rom, err := metadataBytes(metadata, "rom")
	if err != nil {
		return nil, err
	}
	structure := VMDynamicStruct{}
	for _, field := range []struct {
		name   string
		vmType VMType
		value  any
	}{
		{name: StandardMetaID, vmType: VMTypeInt256, value: phantasmaSeriesID},
		{name: "mode", vmType: VMTypeInt8, value: int8(boolToInt(len(rom) > 0))},
		{name: "rom", vmType: VMTypeBytes, value: rom},
	} {
		dynamicField, err := NewVMNamedDynamicVariable(field.name, field.vmType, field.value)
		if err != nil {
			return nil, err
		}
		structure.Fields = append(structure.Fields, dynamicField)
	}
	if err := appendSchemaMetadataFields(&structure, schema, standardSeriesFields, metadata); err != nil {
		return nil, err
	}

	return writeDynamicStructWithSchema(&structure, &schema)
}

// MustBuildTokenSeriesMetadata serializes series metadata and panics on validation errors.
func MustBuildTokenSeriesMetadata(schema VMStructSchema, phantasmaSeriesID *big.Int, metadata []MetadataField) []byte {
	out, err := BuildTokenSeriesMetadata(schema, phantasmaSeriesID, metadata)
	if err != nil {
		panic(err)
	}
	return out
}

// BuildNFTRom serializes NFT ROM metadata according to schema.
func BuildNFTRom(schema VMStructSchema, phantasmaNFTID *big.Int, metadata []MetadataField) ([]byte, error) {
	if err := requireBigInt("phantasmaNFTID", phantasmaNFTID); err != nil {
		return nil, err
	}
	rom, err := metadataBytes(metadata, "rom")
	if err != nil {
		return nil, err
	}
	structure := VMDynamicStruct{}
	for _, field := range []struct {
		name   string
		vmType VMType
		value  any
	}{
		{name: StandardMetaID, vmType: VMTypeInt256, value: phantasmaNFTID},
		{name: "rom", vmType: VMTypeBytes, value: rom},
	} {
		dynamicField, err := NewVMNamedDynamicVariable(field.name, field.vmType, field.value)
		if err != nil {
			return nil, err
		}
		structure.Fields = append(structure.Fields, dynamicField)
	}
	if err := appendSchemaMetadataFields(&structure, schema, standardNFTFields, metadata); err != nil {
		return nil, err
	}

	return writeDynamicStructWithSchema(&structure, &schema)
}

// MustBuildNFTRom serializes NFT ROM metadata and panics on validation errors.
func MustBuildNFTRom(schema VMStructSchema, phantasmaNFTID *big.Int, metadata []MetadataField) []byte {
	out, err := BuildNFTRom(schema, phantasmaNFTID, metadata)
	if err != nil {
		panic(err)
	}
	return out
}

// BuildPhantasmaNFTPublicMintSchema removes chain-owned fields from an NFT ROM schema.
func BuildPhantasmaNFTPublicMintSchema(nftRomSchema VMStructSchema) VMStructSchema {
	fields := make([]VMNamedVariableSchema, 0, len(nftRomSchema.Fields))
	for _, field := range nftRomSchema.Fields {
		if isPhantasmaNFTReservedField(field.Name.String()) {
			continue
		}
		fields = append(fields, field)
	}
	return VMStructSchema{
		Fields: fields,
		Flags:  nftRomSchema.Flags,
	}
}

// BuildPhantasmaNFTRom serializes public mint ROM metadata for Phantasma NFT minting.
func BuildPhantasmaNFTRom(nftRomSchema VMStructSchema, metadata []MetadataField) ([]byte, error) {
	if metadata == nil {
		return nil, fmt.Errorf("metadata is required")
	}
	for _, field := range metadata {
		if isPhantasmaNFTReservedField(field.Name) {
			return nil, fmt.Errorf("metadata field %q is reserved for chain-owned deterministic mint fields", field.Name)
		}
	}

	publicMintSchema := BuildPhantasmaNFTPublicMintSchema(nftRomSchema)
	structure := VMDynamicStruct{}
	if err := appendSchemaMetadataFields(&structure, publicMintSchema, nil, metadata); err != nil {
		return nil, err
	}

	return writeDynamicStructWithSchema(&structure, &publicMintSchema)
}

// MustBuildPhantasmaNFTRom serializes public mint ROM metadata and panics on validation errors.
func MustBuildPhantasmaNFTRom(nftRomSchema VMStructSchema, metadata []MetadataField) []byte {
	out, err := BuildPhantasmaNFTRom(nftRomSchema, metadata)
	if err != nil {
		panic(err)
	}
	return out
}

func isPhantasmaNFTReservedField(name string) bool {
	return strings.EqualFold(name, StandardMetaID) || strings.EqualFold(name, "rom")
}

func appendSchemaMetadataFields(structure *VMDynamicStruct, schema VMStructSchema, defaults []VMNamedVariableSchema, metadata []MetadataField) error {
	for _, fieldSchema := range schema.Fields {
		if hasDefaultField(defaults, fieldSchema.Name.String()) {
			continue
		}
		field, ok, err := findMetadataField(metadata, fieldSchema.Name.String())
		if err != nil {
			return err
		}
		if !ok {
			return fmt.Errorf("metadata field %q is mandatory", fieldSchema.Name.String())
		}
		value, err := coerceMetadataValue(fieldSchema.Name.String(), fieldSchema.Schema, field.Value)
		if err != nil {
			return err
		}
		dynamicField, err := NewVMNamedDynamicVariable(fieldSchema.Name.String(), fieldSchema.Schema.Type, value)
		if err != nil {
			return err
		}
		structure.Fields = append(structure.Fields, dynamicField)
	}
	return nil
}

// coerceMetadataValue checks a metadata value against the schema of its field and returns the value
// to store. Text must not be empty or only whitespace, as in the other SDKs. Integers, and the items of
// an Array_Int64 or Array_Int256 value, are checked by coerceMetadataInteger. A Dynamic value is checked
// by coerceMetadataDynamic, and an Array_Dynamic value by coerceMetadataDynamicArray. A Struct or
// Array_Struct value is converted field by field by the struct schema of its field. A value of another
// type is returned unchanged.
func coerceMetadataValue(name string, schema VMVariableSchema, value any) (any, error) {
	switch schema.Type {
	case VMTypeString:
		if value == nil {
			return nil, fmt.Errorf("metadata field %q is mandatory", name)
		}
		text, ok := value.(string)
		if !ok {
			return nil, fmt.Errorf("metadata field %q must be a string", name)
		}
		if strings.TrimSpace(text) == "" {
			return nil, fmt.Errorf("metadata field %q is mandatory", name)
		}
		return text, nil
	case VMTypeArrayString:
		if value == nil {
			return nil, fmt.Errorf("metadata field %q is mandatory", name)
		}
		texts, ok := value.([]string)
		if !ok {
			return nil, fmt.Errorf("metadata field %q must be a string array", name)
		}
		for i, text := range texts {
			if strings.TrimSpace(text) == "" {
				return nil, fmt.Errorf("metadata field %q is mandatory", fmt.Sprintf("%s[%d]", name, i))
			}
		}
		return texts, nil
	case VMTypeArrayInt64:
		return coerceMetadataInt64Array(name, value)
	case VMTypeArrayInt256:
		return coerceMetadataInt256Array(name, value)
	case VMTypeDynamic:
		return coerceMetadataDynamic(name, value)
	case VMTypeArrayDynamic:
		return coerceMetadataDynamicArray(name, value)
	case VMTypeStruct:
		return coerceMetadataStruct(name, schema.StructDef, value)
	case VMTypeArrayStruct:
		return coerceMetadataStructArray(name, schema.StructDef, value)
	default:
		return coerceMetadataInteger(name, schema.Type, value)
	}
}

// coerceMetadataInteger checks an integer metadata value against the width of its field, as the
// other SDKs do: a field of n bits takes the signed or the unsigned range of n bits, and an unsigned
// value above the signed maximum is stored as its two's complement. A wider value is refused; the
// writer would otherwise keep its low bytes and store a different number. An Int256 is stored as a
// big.Int. Other types pass through.
func coerceMetadataInteger(name string, vmType VMType, value any) (any, error) {
	var bits uint
	switch vmType {
	case VMTypeInt8:
		bits = 8
	case VMTypeInt16:
		bits = 16
	case VMTypeInt32:
		bits = 32
	case VMTypeInt64:
		bits = 64
	case VMTypeInt256:
		bits = 256
	default:
		return value, nil
	}
	var integer *big.Int
	switch v := value.(type) {
	case int:
		integer = big.NewInt(int64(v))
	case int8:
		integer = big.NewInt(int64(v))
	case int16:
		integer = big.NewInt(int64(v))
	case int32:
		integer = big.NewInt(int64(v))
	case int64:
		integer = big.NewInt(v)
	case uint:
		integer = new(big.Int).SetUint64(uint64(v))
	case uint8:
		integer = new(big.Int).SetUint64(uint64(v))
	case uint16:
		integer = new(big.Int).SetUint64(uint64(v))
	case uint32:
		integer = new(big.Int).SetUint64(uint64(v))
	case uint64:
		integer = new(big.Int).SetUint64(v)
	default:
		wide, err := metadataWideInteger(name, vmType, value)
		if err != nil {
			return nil, err
		}
		integer = wide
	}
	signedMin := new(big.Int).Neg(new(big.Int).Lsh(big.NewInt(1), bits-1))
	signedMax := new(big.Int).Sub(new(big.Int).Lsh(big.NewInt(1), bits-1), big.NewInt(1))
	unsignedMax := new(big.Int).Sub(new(big.Int).Lsh(big.NewInt(1), bits), big.NewInt(1))
	if integer.Cmp(signedMin) < 0 || integer.Cmp(unsignedMax) > 0 {
		return nil, fmt.Errorf("metadata field %q must be between %s and %s or between 0 and %s", name, signedMin, signedMax, unsignedMax)
	}
	// The writer keeps the low 256 bits of an Int256, so a value of the unsigned range is stored as
	// it is given.
	if vmType == VMTypeInt256 {
		return integer, nil
	}
	if integer.Cmp(signedMax) > 0 {
		integer.Sub(integer, new(big.Int).Lsh(big.NewInt(1), bits))
	}
	return integer.Int64(), nil
}

// metadataWideInteger returns an Int64 or Int256 metadata value that is not a Go integer: a string
// of decimal digits, or for an Int256 a big integer type its writer takes. The other integer fields
// take only Go integers, so for them it returns that error.
func metadataWideInteger(name string, vmType VMType, value any) (*big.Int, error) {
	if vmType != VMTypeInt64 && vmType != VMTypeInt256 {
		return nil, fmt.Errorf("metadata field %q must be an integer", name)
	}
	// JSON has no integer type. A reader that turns a JSON number into a float loses the digits of an
	// integer above 2^53, so such integers come as text.
	if text, ok := value.(string); ok && decimalIntegerPattern.MatchString(text) {
		// The pattern leaves SetString nothing to refuse.
		integer, _ := new(big.Int).SetString(text, 10)
		return integer, nil
	}
	if vmType == VMTypeInt256 {
		switch v := value.(type) {
		case *big.Int:
			if v != nil {
				return new(big.Int).Set(v), nil
			}
		case big.Int:
			return new(big.Int).Set(&v), nil
		case IntX:
			return v.BigInt(), nil
		}
	}
	return nil, fmt.Errorf("metadata field %q must be an integer or a string of decimal digits", name)
}

// metadataIntegerItems returns the items of an integer array given as an []any, a []string or a
// []*big.Int, so that each item can be checked. ok is false for any other form.
func metadataIntegerItems(value any) (items []any, ok bool) {
	switch v := value.(type) {
	case []any:
		return v, true
	case []string:
		items = make([]any, len(v))
		for i := range v {
			items[i] = v[i]
		}
		return items, true
	case []*big.Int:
		items = make([]any, len(v))
		for i := range v {
			items[i] = v[i]
		}
		return items, true
	}
	return nil, false
}

// coerceMetadataInt64Array returns the items of an Array_Int64 field, each checked as an Int64
// value. An []int64, the form the writer stores, passes through. So does any other form, and the
// writer refuses a form it cannot store.
func coerceMetadataInt64Array(name string, value any) (any, error) {
	items, ok := metadataIntegerItems(value)
	if !ok {
		return value, nil
	}
	out := make([]int64, len(items))
	for i, item := range items {
		stored, err := coerceMetadataInteger(fmt.Sprintf("%s[%d]", name, i), VMTypeInt64, item)
		if err != nil {
			return nil, err
		}
		// coerceMetadataInteger returns an int64 for an Int64 value.
		out[i] = stored.(int64)
	}
	return out, nil
}

// coerceMetadataInt256Array returns the items of an Array_Int256 field, each checked as an Int256
// value, the writer's own []*big.Int included. Other forms pass through, and the writer refuses
// them.
func coerceMetadataInt256Array(name string, value any) (any, error) {
	items, ok := metadataIntegerItems(value)
	if !ok {
		return value, nil
	}
	out := make([]*big.Int, len(items))
	for i, item := range items {
		stored, err := coerceMetadataInteger(fmt.Sprintf("%s[%d]", name, i), VMTypeInt256, item)
		if err != nil {
			return nil, err
		}
		// coerceMetadataInteger returns a *big.Int for an Int256 value.
		out[i] = stored.(*big.Int)
	}
	return out, nil
}

// coerceMetadataDynamic returns the value a Dynamic field stores. A MetadataDynamicValue becomes a
// VMDynamicVariable of the type it names. A VMDynamicVariable is stored as it is given.
func coerceMetadataDynamic(name string, value any) (any, error) {
	switch v := value.(type) {
	case MetadataDynamicValue:
		return metadataDynamicVariable(name, v)
	case VMDynamicVariable:
		return v, nil
	}
	return nil, fmt.Errorf("metadata field %q is Dynamic and must be given as a MetadataDynamicValue", name)
}

// coerceMetadataDynamicArray returns the items an Array_Dynamic field stores. Each item of a
// []MetadataDynamicValue becomes a VMDynamicVariable of the type it names. A []VMDynamicVariable is
// stored as it is given.
func coerceMetadataDynamicArray(name string, value any) (any, error) {
	switch v := value.(type) {
	case []MetadataDynamicValue:
		out := make([]VMDynamicVariable, len(v))
		for i, item := range v {
			variable, err := metadataDynamicVariable(fmt.Sprintf("%s[%d]", name, i), item)
			if err != nil {
				return nil, err
			}
			out[i] = variable
		}
		return out, nil
	case []VMDynamicVariable:
		return v, nil
	}
	return nil, fmt.Errorf("metadata field %q is Array_Dynamic and must be given as a []MetadataDynamicValue", name)
}

// metadataDynamicVariable returns the variable a Dynamic value stores: its value, checked as for a
// field of the type it names.
func metadataDynamicVariable(name string, value MetadataDynamicValue) (VMDynamicVariable, error) {
	typeName, known := vmTypeCanonicalNames[value.Type]
	if !known {
		return VMDynamicVariable{}, fmt.Errorf("metadata field %q names an unknown type %d", name, value.Type)
	}
	// The writer writes a Dynamic value with its own type and without a schema, so one type cannot
	// give the fields of a Struct or Array_Struct. No use is known for a typed value inside a typed
	// value, so Dynamic and Array_Dynamic are refused as well.
	switch value.Type {
	case VMTypeDynamic, VMTypeArrayDynamic, VMTypeStruct, VMTypeArrayStruct:
		return VMDynamicVariable{}, fmt.Errorf("metadata field %q cannot hold a Dynamic value of type %s", name, typeName)
	}
	stored, err := coerceMetadataValue(name, NewVMVariableSchema(value.Type, nil), value.Value)
	if err != nil {
		return VMDynamicVariable{}, err
	}
	return NewVMDynamicVariable(value.Type, stored), nil
}

func findMetadataField(fields []MetadataField, name string) (MetadataField, bool, error) {
	for _, field := range fields {
		if field.Name == name {
			return field, true, nil
		}
	}
	for _, field := range fields {
		if strings.EqualFold(field.Name, name) {
			return MetadataField{}, false, fmt.Errorf("metadata field %q provided in incorrect case as %q", name, field.Name)
		}
	}
	return MetadataField{}, false, nil
}

func metadataBytes(fields []MetadataField, name string) ([]byte, error) {
	field, ok, err := findMetadataField(fields, name)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, nil
	}
	switch value := field.Value.(type) {
	case []byte:
		return value, nil
	case string:
		data, err := decodeFlexibleHex(value)
		if err != nil {
			return nil, err
		}
		return data, nil
	default:
		return nil, fmt.Errorf("metadata field %q must be bytes or hex string", name)
	}
}

func serializeBlobChecked(blob Blob) (out []byte, err error) {
	defer func() {
		if recovered := recover(); recovered != nil {
			out = nil
			err = fmt.Errorf("carbon serialization failed: %v", recovered)
		}
	}()
	return Serialize(blob), nil
}

func writeDynamicStructWithSchema(structure *VMDynamicStruct, schema *VMStructSchema) (out []byte, err error) {
	defer func() {
		if recovered := recover(); recovered != nil {
			out = nil
			err = fmt.Errorf("metadata serialization failed: %v", recovered)
		}
	}()

	w := NewWriter()
	if !structure.WriteWithSchema(schema, w) {
		return nil, fmt.Errorf("metadata does not match schema")
	}
	return w.Bytes(), nil
}

func hasDefaultField(defaults []VMNamedVariableSchema, name string) bool {
	for _, field := range defaults {
		if field.Name.String() == name {
			return true
		}
	}
	return false
}

func cloneSchemaFields(fields []VMNamedVariableSchema) []VMNamedVariableSchema {
	out := make([]VMNamedVariableSchema, len(fields))
	copy(out, fields)
	return out
}

func validateIconDataURI(icon string) error {
	candidate := strings.TrimSpace(icon)
	if candidate == "" || !iconDataURIPattern.MatchString(candidate) {
		return fmt.Errorf("token metadata icon must be a base64-encoded data URI (PNG, JPEG, or WebP)")
	}
	payload := candidate[strings.Index(candidate, ",")+1:]
	if payload == "" || len(payload)%4 != 0 || !base64Pattern.MatchString(payload) {
		return fmt.Errorf("token metadata icon payload is not valid base64")
	}
	decoded, err := base64.StdEncoding.DecodeString(payload)
	if err != nil || len(decoded) == 0 {
		return fmt.Errorf("token metadata icon payload is not valid base64")
	}
	if strings.TrimRight(base64.StdEncoding.EncodeToString(decoded), "=") != strings.TrimRight(payload, "=") {
		return fmt.Errorf("token metadata icon payload is not valid base64")
	}
	return nil
}

func decodeFlexibleHex(value string) ([]byte, error) {
	value = strings.TrimPrefix(strings.TrimPrefix(value, "0x"), "0X")
	if len(value)%2 != 0 {
		value = "0" + value
	}
	out := make([]byte, len(value)/2)
	for i := 0; i < len(out); i++ {
		var b byte
		for j := 0; j < 2; j++ {
			c := value[i*2+j]
			switch {
			case c >= '0' && c <= '9':
				b = b<<4 | (c - '0')
			case c >= 'a' && c <= 'f':
				b = b<<4 | (c - 'a' + 10)
			case c >= 'A' && c <= 'F':
				b = b<<4 | (c - 'A' + 10)
			default:
				return nil, fmt.Errorf("invalid hex byte")
			}
		}
		out[i] = b
	}
	return out, nil
}

func boolToInt(value bool) int {
	if value {
		return 1
	}
	return 0
}

func requireBigInt(name string, value *big.Int) error {
	if value == nil {
		return fmt.Errorf("%s is required", name)
	}
	return nil
}

func assertMetadataFields(schemas []VMStructSchema, fields []VMNamedVariableSchema) error {
	for _, expected := range fields {
		expectedName := expected.Name.String()
		var caseMismatch *VMNamedVariableSchema
		for schemaIndex := range schemas {
			for fieldIndex := range schemas[schemaIndex].Fields {
				actual := &schemas[schemaIndex].Fields[fieldIndex]
				actualName := actual.Name.String()
				if actualName == expectedName {
					if actual.Schema.Type != expected.Schema.Type {
						return fmt.Errorf("type mismatch for %s field", expectedName)
					}
					caseMismatch = nil
					goto found
				}
				if caseMismatch == nil && strings.EqualFold(actualName, expectedName) {
					caseMismatch = actual
				}
			}
		}
		if caseMismatch != nil {
			return fmt.Errorf("case mismatch for %s field", expectedName)
		}
		return fmt.Errorf("mandatory metadata field not found: %s", expectedName)
	found:
	}
	return nil
}
