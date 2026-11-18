package bindly

import (
	"encoding/json"
	"fmt"
	"reflect"
	"strconv"
	"strings"

	"github.com/viant/bindly/internal/bodyjson"
	"github.com/viant/bindly/state"
	"github.com/viant/bindly/xform"
	"github.com/viant/tagly/tags"
	xshape "github.com/viant/x/shape"
)

type BindingSpec struct {
	// BodyRepresentation is immutable native body metadata. It changes admission
	// and presence over the linked source type without replacing its decoder.
	BodyRepresentation    *xshape.Representation
	bodyRepresentationKey string
	// BodyInputTag carries the authored whole-body JSON input policy, not element metadata.
	BodyInputTag                                                             reflect.StructTag
	PresenceOnly                                                             bool
	ResolutionGroup                                                          *ResolutionGroupSpec
	BodyNullPolicy                                                           string
	MarkerField                                                              string
	Path, Name                                                               string
	Location                                                                 state.Location
	SourceType                                                               reflect.Type
	Required, Cacheable                                                      *bool
	MinAllowedRecords, MaxAllowedRecords, ExpectedReturned                   *int
	When, Scope, With, URI, ResourceRef, DataType, ErrorMessage, Cardinality string
	Priority                                                                 int
	Async                                                                    bool
	DefaultValue, Extension                                                  any
	ErrorCode                                                                int
	Transformer                                                              xform.Transformer
}

func BindingSpecFromField(field reflect.StructField) (BindingSpec, bool, error) {
	return bindingSpecFromField(field, "bind", true)
}

func bindingSpecFromField(field reflect.StructField, key string, aliases bool) (BindingSpec, bool, error) {
	source, found := field.Tag.Lookup(key)
	if aliases {
		if alternate, ok := field.Tag.Lookup("parameter"); ok {
			if found {
				return BindingSpec{}, false, fmt.Errorf("field %s binding tags bind and parameter cannot both be declared", field.Name)
			}
			source, found = alternate, true
		}
	}
	if !found {
		return BindingSpec{}, false, nil
	}
	result := BindingSpec{Path: field.Name, Name: field.Name}
	name, options := tags.Values(source).Name()
	if name != "" {
		result.Name = name
	}
	// A first key=value pair is not a positional binding name.
	if strings.Contains(name, "=") {
		options = tags.Values(source)
		result.Name = field.Name
	}
	err := options.MatchPairs(func(key, value string) error {
		var err error
		value, err = decodeBindingScalar(value)
		if err != nil {
			return err
		}
		switch key {
		case "kind":
			result.Location.Kind = value
		case "in":
			result.Location.In = value
		case "name":
			result.Name = value
		case "required", "cacheable":
			if value == "" {
				value = "true"
			}
			v, err := strconv.ParseBool(value)
			if err != nil {
				return err
			}
			if key == "required" {
				result.Required = &v
			} else {
				result.Cacheable = &v
			}
		case "resolutionGroup", "resolutionMode", "resolutionAfter", "dependsOn":
			if result.ResolutionGroup == nil {
				result.ResolutionGroup = &ResolutionGroupSpec{}
			}
			switch key {
			case "resolutionGroup":
				result.ResolutionGroup.Name = value
			case "resolutionMode":
				result.ResolutionGroup.Mode = ResolutionGroupMode(value)
			case "resolutionAfter":
				result.ResolutionGroup.After = strings.Split(value, "|")
			case "dependsOn":
				result.ResolutionGroup.DependsOn = strings.Split(value, "|")
			}
		case "when":
			result.When = value
		case "scope":
			result.Scope = value
		case "with":
			result.With = value
		case "uri":
			result.URI = value
		case "resource", "resourceRef":
			result.ResourceRef = value
		case "async":
			if value == "" {
				value = "true"
			}
			v, err := strconv.ParseBool(value)
			if err != nil {
				return err
			}
			result.Async = v
		case "value", "default":
			result.DefaultValue = value
		case "dataType", "type":
			result.DataType = value
		case "errorCode", "errorStatusCode":
			v, err := strconv.Atoi(value)
			if err != nil {
				return err
			}
			result.ErrorCode = v
		case "errorMessage":
			result.ErrorMessage = value
		case "minAllowedRecords", "maxAllowedRecords", "expectedReturned":
			v, err := strconv.Atoi(value)
			if err != nil {
				return err
			}
			switch key {
			case "minAllowedRecords":
				result.MinAllowedRecords = &v
			case "maxAllowedRecords":
				result.MaxAllowedRecords = &v
			case "expectedReturned":
				result.ExpectedReturned = &v
			}
		case "presenceOnly":
			if value == "" {
				value = "true"
			}
			v, err := strconv.ParseBool(value)
			if err != nil {
				return err
			}
			result.PresenceOnly = v
		case "bodyNullPolicy":
			result.BodyNullPolicy = value
		case "cardinality":
			result.Cardinality = value
		default:
			return fmt.Errorf("unsupported bind tag key %q", key)
		}
		return nil
	})
	if result.Location.Kind == "" && result.Location.In != "" {
		result.Location.Kind = "state"
	}
	return result, true, err
}

// Tagly tokenizes comma-bearing scalar quotes without splitting their content.
// Its generic unquote step leaves multi-character single-quoted tokens intact;
// binding metadata decodes that supported scalar form using Go's escape parser.
func decodeBindingScalar(value string) (string, error) {
	if len(value) == 0 || value[0] != '\'' {
		return value, nil
	}
	if len(value) < 2 || value[len(value)-1] != '\'' {
		return "", fmt.Errorf("unterminated binding scalar")
	}
	remaining := value[1 : len(value)-1]
	var result strings.Builder
	for remaining != "" {
		character, _, tail, err := strconv.UnquoteChar(remaining, '\'')
		if err != nil {
			return "", err
		}
		result.WriteRune(character)
		remaining = tail
	}
	return result.String(), nil
}

// ValidateBodyNullPolicy checks the bounded whole-body normalization contract.
// The empty policy preserves the existing decoding and required-value behavior.
func (b BindingSpec) ValidateBodyNullPolicy(target reflect.Type) error {
	if b.BodyNullPolicy == "" {
		return nil
	}
	if b.BodyNullPolicy != "empty-record" {
		return fmt.Errorf("unsupported bodyNullPolicy %q", b.BodyNullPolicy)
	}
	if b.Location.Kind != "body" || b.Location.In != "" {
		return fmt.Errorf("bodyNullPolicy requires the whole body location")
	}
	if target == nil || target.Kind() != reflect.Pointer || target.Elem().Kind() != reflect.Struct {
		return fmt.Errorf("bodyNullPolicy requires a direct pointer-to-struct target")
	}
	if (b.SourceType != nil || b.Transformer != nil) && !b.rawBodyNullPolicy() {
		return fmt.Errorf("bodyNullPolicy does not support source-type adaptations or transformers")
	}
	return nil
}

// rawBodyNullPolicy is the bounded JSON decoder adaptation of a whole *struct
// body. The source stays raw; explicit null is allocated by native binding before
// transformation, just as it is for a directly decoded body.
func (b BindingSpec) rawBodyNullPolicy() bool {
	return b.BodyNullPolicy == "empty-record" && b.SourceType == reflect.TypeFor[json.RawMessage]() && b.Transformer != nil
}

// ValidatePresenceOnly checks the bounded named JSON source-presence projection.
func (b BindingSpec) ValidatePresenceOnly(target reflect.Type) error {
	if !b.PresenceOnly {
		return nil
	}
	if b.Location.Kind != "body" || b.Location.In == "" || target == nil || target.Kind() != reflect.Bool {
		return fmt.Errorf("presenceOnly requires a bool target at a named body location")
	}
	if (b.SourceType != nil && b.SourceType != target) || b.Transformer != nil || b.BodyNullPolicy != "" || b.DefaultValue != nil || (b.DataType != "" && b.DataType != target.String()) || b.MinAllowedRecords != nil || b.MaxAllowedRecords != nil || b.ExpectedReturned != nil {
		return fmt.Errorf("presenceOnly does not support source adaptation, conversion, defaults or record policies")
	}
	return nil
}

// ValidateBodyInputTag validates an explicit native whole-body collection policy.
func (b BindingSpec) ValidateBodyInputTag(target reflect.Type) error {
	if b.BodyInputTag == "" {
		return nil
	}
	if b.Location.Kind != "body" || b.Location.In != "" {
		return fmt.Errorf("body input tag requires the whole body location")
	}
	if b.Transformer != nil || b.SourceType != nil && b.SourceType != target || b.BodyNullPolicy != "" || b.PresenceOnly {
		return fmt.Errorf("body input tag conflicts with source adaptation, null policy or presence-only binding")
	}
	return bodyjson.ValidateRootInputTag(b.BodyInputTag, target)
}
