package body

import (
	"context"
	"encoding/json"
	"reflect"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/viant/bindly/input"
	"github.com/viant/tagly/choice"
	"github.com/viant/x/shape"
)

func TestRequiredPresenceIsExplicitAndNotTruthiness(t *testing.T) {
	type item struct {
		Value    int    `json:"value" required:"true"`
		Flag     bool   `json:"flag" required:"true"`
		Hidden   string `json:"hidden" internal:"true" required:"true"`
		Optional string `json:"optional" required:"true" optional:"true"`
	}
	type root struct {
		Items  []*item `json:"items"`
		Detail *item   `json:"detail"`
	}
	for _, tc := range []struct {
		raw   string
		valid bool
	}{{`{}`, true}, {`{"items":[{"value":0,"flag":false}]}`, true}, {`{"detail":null}`, true}, {`{"detail":{"value":null,"flag":false}}`, true}, {`{"items":[{"value":1}]}`, false}, {`{"detail":{}}`, false}, {`{"items":[null,{"VALUE":0,"FLAG":false}]}`, true}} {
		err := ValidateRequired([]byte(tc.raw), reflect.TypeOf(root{}))
		if (err == nil) != tc.valid {
			t.Fatalf("%s: %v", tc.raw, err)
		}
	}
	// Existing native decode remains unchanged without the opt-in check.
	source, _ := New([]byte(`{}`), "application/json", nil)
	if _, _, err := source.Value(context.Background(), reflect.TypeOf(item{}), ""); err != nil {
		t.Fatal(err)
	}
}

func TestRequiredPresenceUsesScalarChoiceWireShape(t *testing.T) {
	type fee struct {
		Type *choice.ScalarValue `json:"feeTypeId" required:"true" choice:"4237:AD_SERVING" enumAccept:"scalar" enumStyle:"scalar" enumInteger:"passthrough"`
	}
	target := reflect.TypeFor[[]fee]()
	for _, tc := range []struct {
		raw   string
		valid bool
	}{
		{`[{"feeTypeId":"AD_SERVING"}]`, true},
		{`[{"feeTypeId":4237}]`, true},
		{`[{"feeTypeId":null}]`, true},
		{`[{}]`, false},
	} {
		t.Run(tc.raw, func(t *testing.T) {
			if err := ValidateRequired([]byte(tc.raw), target); (err == nil) != tc.valid {
				t.Fatalf("required presence: %v", err)
			}
		})
	}
}

func TestRequiredPresenceReportsBatchCollectionField(t *testing.T) {
	type row struct {
		Name       string   `json:"name" required:"true"`
		Categories []string `json:"categories"`
		Hidden     []string `json:"hidden"`
	}
	target := reflect.TypeFor[[]*row]()
	walker, err := shape.CompileRewrite(target)
	require.NoError(t, err)
	metadata, err := walker.RewriteRepresentation(func(_ string, _ reflect.Type, field *shape.FieldMetadata) (*shape.FieldMetadata, error) {
		if field.Name == "Hidden" {
			return &shape.FieldMetadata{Name: field.Name, Tag: `json:"-" internal:"true"`}, nil
		}
		return nil, nil
	})
	require.NoError(t, err)
	source, err := New([]byte(`{"data":[{"name":"first","categories":[],"hidden":"private-marker"},{"name":"second","categories":"submitted-value-marker"}]}`), "application/json", nil)
	require.NoError(t, err)

	_, _, err = source.ValueWithBodyRepresentation(t.Context(), target, "data", metadata, "", "")
	var mismatch *json.UnmarshalTypeError
	require.ErrorAs(t, err, &mismatch)
	require.Equal(t, "1.categories", mismatch.Field)
	require.Equal(t, reflect.TypeFor[[]string](), mismatch.Type)
	require.Equal(t, "string", mismatch.Value)
	require.NotContains(t, mismatch.Error(), "submitted-value-marker")
	require.NotContains(t, err.Error(), "private-marker")
}

func TestRequiredPresenceReportsDeclaredRootField(t *testing.T) {
	type inputBody struct {
		ID int `json:"id" required:"true"`
	}
	target := reflect.TypeFor[*inputBody]()
	err := ValidateRequired([]byte(`{"value":"submitted-value-marker"}`), target)
	var missing *input.RequiredFieldError
	require.ErrorAs(t, err, &missing)
	require.Equal(t, "id", missing.Field)
	require.NotContains(t, err.Error(), "submitted-value-marker")
	require.NoError(t, ValidateRequired([]byte(`{"id":0}`), target))
}
