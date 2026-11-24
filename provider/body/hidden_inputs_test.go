package body

import (
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/viant/bindly/input"
	"github.com/viant/x/shape"
)

func TestRejectedHiddenInputsUseEffectiveFieldNames(t *testing.T) {
	type row struct {
		Value  int    `json:"old/value"`
		Label  string `json:"label" format:"inputNames=visibleAlias"`
		Hidden string `json:"hidden" format:"inputNames=hiddenAlias"`
		Static bool   `json:"static" internal:"true" format:"inputNames=staticAlias"`
	}
	type batch struct {
		Rows map[string][]row `json:"rows"`
	}
	typ := reflect.TypeFor[batch]()
	plan, err := shape.CompileRewrite(typ)
	if err != nil {
		t.Fatal(err)
	}
	representation, err := plan.RewriteRepresentation(func(_ string, parent reflect.Type, field *shape.FieldMetadata) (*shape.FieldMetadata, error) {
		if parent != reflect.TypeFor[row]() {
			return nil, nil
		}
		switch field.Name {
		case "Value":
			return &shape.FieldMetadata{Name: field.Name, Tag: `json:"visibleValue"`}, nil
		case "Hidden":
			return &shape.FieldMetadata{Name: field.Name, Tag: `json:"-" internal:"true"`}, nil
		default:
			return nil, nil
		}
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name, member, wantPath string
		optIn                  bool
	}{
		{"default discards hidden", `"hidden":"private"`, "", false},
		{"explicit null", `"hidden":null`, "/rows/a~1~0/1/hidden", true},
		{"hidden alias", `"hiddenAlias":"private"`, "/rows/a~1~0/1/hiddenAlias", true},
		{"retired JSON spelling", `"old/value":7`, "/rows/a~1~0/1/old~1value", true},
		{"static internal", `"staticAlias":true`, "", true},
		{"unrelated unknown remains lenient", `"unrelated":true`, "", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			raw := `{"rows":{"a/~":[{"visibleValue":1},{"visibleValue":2,"visibleAlias":"ok",` + tc.member + `}]}}`
			options := []Option{WithRepresentation(representation)}
			if tc.optIn {
				options = append(options, WithRejectedHiddenInputs())
			}
			source, err := New([]byte(raw), "application/json", nil, options...)
			if err != nil {
				t.Fatal(err)
			}
			value, _, err := source.Value(t.Context(), typ, "")
			if tc.wantPath != "" {
				var inputError *input.Error
				var hidden *input.HiddenInputError
				if !errors.As(err, &inputError) || !errors.As(err, &hidden) || hidden.Path != tc.wantPath || strings.Contains(err.Error(), "private") {
					t.Fatalf("unexpected rejection: %v", err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			rows := value.(batch).Rows["a/~"]
			if len(rows) != 2 || rows[0].Value != 1 || rows[1] != (row{Value: 2, Label: "ok"}) {
				t.Fatalf("native values or static filtering changed: %+v", rows)
			}
		})
	}
}
