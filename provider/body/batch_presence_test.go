package body

import (
	"reflect"
	"testing"

	"github.com/viant/x/shape"
)

func TestBatchPresenceUsesEachPathsRepresentation(t *testing.T) {
	type row struct {
		Value int
		Has   *struct{ Value bool } `setMarker:"true" json:"-"`
	}
	type request struct {
		Left  []row
		Right []row
	}
	typ := reflect.TypeFor[request]()
	plan, err := shape.CompileRewrite(typ)
	if err != nil {
		t.Fatal(err)
	}
	metadata, err := plan.RewriteRepresentation(func(path string, parent reflect.Type, f *shape.FieldMetadata) (*shape.FieldMetadata, error) {
		if parent == reflect.TypeFor[row]() && f.Name == "Value" {
			switch path {
			case "Left[]":
				return &shape.FieldMetadata{Name: f.Name, Tag: `json:"amount"`}, nil
			case "Right[]":
				return &shape.FieldMetadata{Name: f.Name, Tag: `json:"cost"`}, nil
			}
		}
		return nil, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	source, err := New([]byte(`{"Left":[{"amount":0},{"cost":7}],"Right":[{"cost":0},{"amount":9}]}`), "application/json", nil, WithRepresentation(metadata))
	if err != nil {
		t.Fatal(err)
	}
	value, found, err := source.Value(t.Context(), typ, "")
	if err != nil || !found {
		t.Fatalf("found=%v err=%v", found, err)
	}
	got := value.(request)
	for name, rows := range map[string][]row{"Left": got.Left, "Right": got.Right} {
		if len(rows) != 2 || rows[0].Has == nil || !rows[0].Has.Value || rows[1].Has == nil || rows[1].Has.Value || rows[1].Value != 0 {
			t.Fatalf("%s presence or value did not match the row's wire name: %+v", name, rows)
		}
	}
}
