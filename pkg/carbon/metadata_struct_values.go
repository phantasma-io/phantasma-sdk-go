package carbon

import "fmt"

// This file converts Struct and Array_Struct metadata values before they are written. The writer writes
// such a value by the struct schema of its field. It writes a missing field and a field of another type
// as the default value of the field's type. It leaves out a field that the schema does not name. So the
// builders convert a struct value field by field first, as the other SDKs do. Every field of the schema
// must be given, and no other field. Each value must pass the checks of a top-level field of its type.

// coerceMetadataStruct converts the value of a Struct field and returns the struct to store. schema is
// the struct schema of the field. The value is a []MetadataField in the form of the top-level fields, a
// VMDynamicStruct, or a pointer to a VMDynamicStruct.
func coerceMetadataStruct(name string, schema *VMStructSchema, value any) (VMDynamicStruct, error) {
	if schema == nil {
		return VMDynamicStruct{}, fmt.Errorf("metadata field %q is missing struct schema", name)
	}
	var given []MetadataField
	switch v := value.(type) {
	case []MetadataField:
		given = v
	case VMDynamicStruct:
		given = dynamicStructMetadataFields(v)
	case *VMDynamicStruct:
		if v == nil {
			return VMDynamicStruct{}, fmt.Errorf("metadata field %q is mandatory", name)
		}
		given = dynamicStructMetadataFields(*v)
	default:
		return VMDynamicStruct{}, fmt.Errorf("metadata field %q must be a []MetadataField or a VMDynamicStruct", name)
	}
	return convertMetadataStructFields(name, schema, given)
}

// coerceMetadataStructArray converts each struct of an Array_Struct value as coerceMetadataStruct does
// and returns the array to store. schema is the struct schema of the field. The value is a
// [][]MetadataField or a VMStructArray.
func coerceMetadataStructArray(name string, schema *VMStructSchema, value any) (VMStructArray, error) {
	if schema == nil {
		return VMStructArray{}, fmt.Errorf("metadata field %q is missing struct schema", name)
	}
	var items []any
	switch v := value.(type) {
	case [][]MetadataField:
		for _, fields := range v {
			items = append(items, fields)
		}
	case VMStructArray:
		for _, structure := range v.Structs {
			items = append(items, structure)
		}
	default:
		return VMStructArray{}, fmt.Errorf("metadata field %q must be a [][]MetadataField or a VMStructArray", name)
	}
	out := VMStructArray{Schema: *schema, Structs: make([]VMDynamicStruct, len(items))}
	for i, item := range items {
		converted, err := coerceMetadataStruct(fmt.Sprintf("%s[%d]", name, i), schema, item)
		if err != nil {
			return VMStructArray{}, err
		}
		out.Structs[i] = converted
	}
	return out, nil
}

// dynamicStructMetadataFields returns the fields of a struct as metadata fields. Each metadata field
// gets the data of the struct field without its type, because the conversion takes the type from the
// schema.
func dynamicStructMetadataFields(structure VMDynamicStruct) []MetadataField {
	fields := make([]MetadataField, len(structure.Fields))
	for i, field := range structure.Fields {
		fields[i] = MetadataField{Name: field.Name.String(), Value: field.Value.Data}
	}
	return fields
}

// convertMetadataStructFields returns a struct with every field of schema. Each field takes its value
// from given and is converted as a top-level field of its type. A missing field and a field that the
// schema does not name are refused with an error.
func convertMetadataStructFields(name string, schema *VMStructSchema, given []MetadataField) (VMDynamicStruct, error) {
	out := VMDynamicStruct{Fields: make([]VMNamedDynamicVariable, 0, len(schema.Fields))}
	for _, fieldSchema := range schema.Fields {
		fieldName := fieldSchema.Name.String()
		path := name + "." + fieldName
		field, ok, err := findMetadataField(given, fieldName)
		if err != nil {
			return VMDynamicStruct{}, err
		}
		if !ok {
			return VMDynamicStruct{}, fmt.Errorf("metadata field %q is mandatory", path)
		}
		value, err := coerceMetadataValue(path, fieldSchema.Schema, field.Value)
		if err != nil {
			return VMDynamicStruct{}, err
		}
		converted, err := NewVMNamedDynamicVariable(fieldName, fieldSchema.Schema.Type, value)
		if err != nil {
			return VMDynamicStruct{}, err
		}
		out.Fields = append(out.Fields, converted)
	}
	for _, field := range given {
		if !schemaHasField(schema, field.Name) {
			return VMDynamicStruct{}, fmt.Errorf("metadata field %q received unknown property %q", name, field.Name)
		}
	}
	return out, nil
}
