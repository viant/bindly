package body

import (
	"context"
	"errors"
	"reflect"
	"testing"
)

func TestRootWrapperNativeProviderBoundaries(t *testing.T) {
	target := reflect.TypeFor[[]int]()
	tag := reflect.StructTag(`jsonx:"wrapper=ids"`)
	source, _ := New([]byte(`{"ids":[1,2]}`), "application/json", nil)
	value, found, err := source.ValueWithBodyInputTag(context.Background(), target, "", tag)
	if err != nil || !found || !reflect.DeepEqual(value, []int{1, 2}) {
		t.Fatalf("value=%v found=%v err=%v", value, found, err)
	}
	if _, _, err := source.Value(context.Background(), target, ""); err == nil {
		t.Fatal("policy mutated shared source")
	}
	if _, _, err := source.ValueWithBodyInputTag(context.Background(), target, "ids", tag); err == nil {
		t.Fatal("selected body admitted root policy")
	}
	cancelled, cancel := context.WithCancel(context.Background())
	cancel()
	if _, _, err := source.ValueWithBodyInputTag(cancelled, target, "", tag); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancellation lost: %v", err)
	}
	failed := NewDeferred(func(context.Context) (*Source, error) { return nil, errors.New("sentinel") })
	if _, _, err := failed.ValueWithBodyInputTag(context.Background(), target, "", tag); err == nil || err.Error() != "sentinel" {
		t.Fatalf("deferred error=%v", err)
	}
	never := NewDeferred(func(context.Context) (*Source, error) { t.Fatal("cancelled source loaded"); return nil, nil })
	if _, _, err := never.ValueWithBodyInputTag(cancelled, target, "", tag); !errors.Is(err, context.Canceled) {
		t.Fatalf("deferred cancellation=%v", err)
	}
	for _, media := range []string{"text/plain", "multipart/form-data"} {
		s, _ := New([]byte(`{"ids":[1]}`), media, nil)
		if _, _, err := s.ValueWithBodyInputTag(context.Background(), target, "", tag); err == nil {
			t.Fatalf("accepted media %s", media)
		}
	}
	aliased, _ := New([]byte(`{"value":{"ids":[1]}}`), "application/json", map[string]string{"": "value"})
	if _, _, err := aliased.ValueWithBodyInputTag(context.Background(), target, "", tag); err == nil {
		t.Fatal("aliased selected body admitted")
	}
	registry := NewDecoderRegistry()
	called := false
	registry.Register("application/json", DecoderFunc(func([]byte, any) error { called = true; return nil }))
	configured, _ := New([]byte(`{"ids":[1]}`), "application/json", nil, WithDecoders(registry))
	if _, _, err := configured.ValueWithBodyInputTag(context.Background(), target, "", tag); err == nil || called {
		t.Fatal("configured decoder overridden")
	}
}
