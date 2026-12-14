package bodyjson

import (
	"bytes"
	"encoding/json"
	"fmt"
	"reflect"
	"strconv"
	"strings"

	"github.com/viant/bindly/input"
	"github.com/viant/tagly/choice"
	xshape "github.com/viant/x/shape"
)

// ValidateRequired checks explicit required/optional field metadata using the
// same canonical JSON field selection as public decoding. It is opt-in, and
// checks presence, not truthiness or membership. Supplied null counts as present;
// the decoder and the field's value contract retain null/type semantics.
func ValidateRequired(raw []byte, target reflect.Type, metadata ...*xshape.Representation) error {
	plan, err := compileInternalPlan(target, nil, metadata...)
	if err != nil {
		return err
	}
	return plan.validateRequired(raw, target, "$")
}

func (p *internalPlan) validateRequired(raw []byte, target reflect.Type, path string) error {
	if p == nil || bytes.Equal(bytes.TrimSpace(raw), []byte("null")) {
		return nil
	}
	target = (xshape.Runtime{}).Indirect(target)
	switch p.kind {
	case reflect.Slice, reflect.Array:
		var items []json.RawMessage
		if err := json.Unmarshal(raw, &items); err != nil {
			return requiredCollectionTypeError(err, target, path)
		}
		for i, item := range items {
			if p.kind == reflect.Array && i >= p.arrayLen {
				break
			}
			if err := p.item.validateRequired(item, target.Elem(), fmt.Sprintf("%s[%d]", path, i)); err != nil {
				return err
			}
		}
	case reflect.Map:
		var items map[string]json.RawMessage
		if err := json.Unmarshal(raw, &items); err != nil {
			return err
		}
		for key, item := range items {
			if err := p.item.validateRequired(item, target.Elem(), path+"["+strconv.Quote(key)+"]"); err != nil {
				return err
			}
		}
	case reflect.Struct:
		var values map[string]json.RawMessage
		if err := json.Unmarshal(raw, &values); err != nil {
			return err
		}
		for i := range p.fields {
			field := &p.fields[i]
			if field.denied || field.field.Field.Tag.Get("setMarker") == "true" {
				continue
			}
			value, present := values[field.field.Name]
			if !present {
				for key, candidate := range values {
					if p.field(key) == field {
						value, present = candidate, true
						break
					}
				}
			}
			required := field.field.Field.Tag.Get("required") == "true"
			if field.field.Field.Tag.Get("optional") == "true" {
				required = false
			}
			if required && !present {
				if path == "$" {
					return &input.RequiredFieldError{Field: field.field.Name}
				}
				return fmt.Errorf("field %s.%s is required", path, field.field.Name)
			}
			// Scalar choices and integer wrappers have no nested required
			// storage fields. The native decoder validates their wire forms.
			if !present || isScalarChoiceField(field.field.Field.Tag, field.field.Field.ReflectedType) {
				continue
			}
			domain := field.input.policy.InputDomain()
			if domain.Wrapper != "" || domain.String && domain.Array {
				continue
			}
			if err := field.child.validateRequired(value, field.field.Field.ReflectedType, path+"."+field.field.Name); err != nil {
				return err
			}
		}
	}
	return nil
}

// The presence walk decodes collections as raw messages. Restore the declared
// type and canonical name for a direct batch field, where the path contains
// only a row index and a schema field, without caller-supplied map keys.
func requiredCollectionTypeError(err error, target reflect.Type, path string) error {
	mismatch, ok := err.(*json.UnmarshalTypeError)
	if !ok || !strings.HasPrefix(path, "$[") {
		return err
	}
	index, field, found := strings.Cut(path[2:], "].")
	if !found || field == "" || strings.ContainsAny(field, ".[]") {
		return err
	}
	if _, err := strconv.Atoi(index); err != nil {
		return mismatch
	}
	mismatch.Field = index + "." + field
	mismatch.Type = target
	return mismatch
}

func isScalarChoiceField(tag reflect.StructTag, typ reflect.Type) bool {
	if typ.Kind() == reflect.Pointer {
		typ = typ.Elem()
	}
	return typ == reflect.TypeFor[choice.ScalarValue]() && tag.Get("enumAccept") == "scalar" && tag.Get("enumStyle") == "scalar"
}
