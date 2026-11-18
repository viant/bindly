package bindly

import (
	"context"
	"encoding/json"
	"github.com/viant/bindly/locator"
	"github.com/viant/bindly/provider/body"
	"github.com/viant/bindly/state"
	"reflect"
	"strings"
	"testing"
)

type wrapperIDs []int
type wrapperInput struct {
	Body wrapperIDs           `parameter:"kind=body" jsonx:"wrapper=ids"`
	Has  *struct{ Body bool } `json:"-" setMarker:"true"`
}
type strictIDsInput struct {
	Body wrapperIDs `parameter:"kind=body"`
}

func TestBodyWrapperNativeValuesAndPresence(t *testing.T) {
	for _, deferred := range []bool{false, true} {
		for _, tc := range []struct {
			raw          string
			want         []int
			present, bad bool
		}{
			{"", nil, false, false}, {"null", nil, true, false}, {"[]", []int{}, true, false}, {"[1,2]", []int{1, 2}, true, false},
			{`{"ids":[]}`, []int{}, true, false}, {`{"ids":[1,2]}`, []int{1, 2}, true, false}, {`{"IDS":[3]}`, []int{3}, true, false},
			{`{"ids":[1],"IDs":[2]}`, []int{2}, true, false}, {`{"ids":[1],"ids":[null]}`, []int{1}, true, false},
			{`[null]`, []int{0}, true, false}, {`{"ids":[null]}`, []int{0}, true, false},
			{`{}`, nil, false, true}, {`{"ids":null}`, nil, false, true}, {`{"ids":[1],"extra":2}`, nil, false, true},
			{`{"ids":[1],"Has":{"Body":true}}`, nil, false, true}, {`{"other":[1]}`, nil, false, true},
			{`{"ids":["bad"],"ids":[1]}`, nil, false, true}, {`{"ids":[1.5]}`, nil, false, true},
			{`{"ids":[99999999999999999999999]}`, nil, false, true}, {`{"ids":[1]} {}`, nil, false, true},
			{`[] []`, nil, false, true}, {`1`, nil, false, true}, {`{"ids":true}`, nil, false, true},
		} {
			t.Run(tc.raw+map[bool]string{true: " deferred", false: " direct"}[deferred], func(t *testing.T) {
				source, _ := body.New([]byte(tc.raw), "application/json", nil)
				if deferred {
					original := source
					source = body.NewDeferred(func(context.Context) (*body.Source, error) { return original, nil })
				}
				injector, _ := NewInjector(WithProviders(source))
				var got wrapperInput
				err := injector.Bind(context.Background(), &got)
				if (err != nil) != tc.bad {
					t.Fatalf("raw=%s error=%v", tc.raw, err)
				}
				if tc.bad {
					return
				}
				if !reflect.DeepEqual([]int(got.Body), tc.want) || (got.Has != nil && got.Has.Body) != tc.present {
					t.Fatalf("body=%#v has=%+v want=%#v present=%v", got.Body, got.Has, tc.want, tc.present)
				}
			})
		}
	}
}
func TestBodyWrapperRequiredAndNullOmit(t *testing.T) {
	type required struct {
		Body []int `parameter:"kind=body,required=true" jsonx:"wrapper=ids"`
	}
	type omitted struct {
		Body []int                `parameter:"kind=body" jsonx:"wrapper=ids,null=omit"`
		Has  *struct{ Body bool } `json:"-" setMarker:"true"`
	}
	for _, raw := range []string{"", "null", "[]", `{"ids":[]}`} {
		source, _ := body.New([]byte(raw), "application/json", nil)
		injector, _ := NewInjector(WithProviders(source))
		if err := injector.Bind(context.Background(), &required{}); err == nil {
			t.Fatalf("required accepted %s", raw)
		}
	}
	for _, raw := range []string{`[1,2]`, `{"ids":[1,2]}`} {
		source, _ := body.New([]byte(raw), "application/json", nil)
		injector, _ := NewInjector(WithProviders(source))
		var got required
		if err := injector.Bind(context.Background(), &got); err != nil || !reflect.DeepEqual(got.Body, []int{1, 2}) {
			t.Fatalf("required body=%#v error=%v for %s", got.Body, err, raw)
		}
	}
	for _, raw := range []string{"", "null", `{"ids":null}`} {
		source, _ := body.New([]byte(raw), "application/json", nil)
		injector, _ := NewInjector(WithProviders(source))
		var got omitted
		err := injector.Bind(context.Background(), &got)
		if strings.HasPrefix(raw, "{") {
			if err == nil {
				t.Fatal("wrapped null bypassed required envelope member")
			}
			continue
		}
		if err != nil || got.Body != nil || got.Has != nil && got.Has.Body {
			t.Fatalf("omission=%+v error=%v", got, err)
		}
	}
}
func TestBodyWrapperIsolationReplayAndCache(t *testing.T) {
	ctx := context.Background()
	source, _ := body.New([]byte(`{"ids":[1,2]}`), "application/json", nil)
	injector, _ := NewInjector(WithProviders(source))
	cache := NewValueCache()
	for n := 0; n < 2; n++ {
		var got wrapperInput
		if err := injector.Bind(ctx, &got, func(o *bindOptions) { o.cache = cache }); err != nil {
			t.Fatal(err)
		}
		if err := injector.Bind(ctx, &strictIDsInput{}, func(o *bindOptions) { o.cache = cache }); err == nil {
			t.Fatal("wrapper leaked to untagged binding")
		}
		var other struct {
			Body wrapperIDs `parameter:"kind=body" jsonx:"wrapper=values"`
		}
		if err := injector.Bind(ctx, &other, func(o *bindOptions) { o.cache = cache }); err == nil {
			t.Fatal("wrapper name leaked across cache")
		}
	}
	plan, err := injector.CompilePlan(reflect.TypeFor[wrapperInput]())
	if err != nil {
		t.Fatal(err)
	}
	selected, err := plan.Replay("Body")
	if err != nil {
		t.Fatal(err)
	}
	replay, err := selected.CaptureSources(ctx, []locator.Provider{source})
	if err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(replay)
	if err != nil || string(raw) != `{"Body":{"ids":[1,2]}}` {
		t.Fatalf("source mutated: %s %v", raw, err)
	}
	var got wrapperInput
	if err := injector.Bind(ctx, &got, WithPlan(plan), WithReplay(ReplayBinding{Replay: replay, Only: true})); err != nil || !reflect.DeepEqual([]int(got.Body), []int{1, 2}) {
		t.Fatalf("replay=%v %v", got.Body, err)
	}
}

type customWrapperIDs []int

func (*customWrapperIDs) UnmarshalJSON([]byte) error { return nil }
func TestBodyWrapperRejectsUnsupportedContracts(t *testing.T) {
	injector, _ := NewInjector()
	for _, typ := range []reflect.Type{
		reflect.TypeOf(struct {
			Body []int `parameter:"kind=body,in=ids" jsonx:"wrapper=ids"`
		}{}),
		reflect.TypeOf(struct {
			Body []int `parameter:"kind=query,in=ids" jsonx:"wrapper=ids"`
		}{}),
		reflect.TypeOf(struct {
			Body *wrapperIDs `parameter:"kind=body" jsonx:"wrapper=ids"`
		}{}),
		reflect.TypeOf(struct {
			Body customWrapperIDs `parameter:"kind=body" jsonx:"wrapper=ids"`
		}{}),
		reflect.TypeOf(struct {
			Body []string `parameter:"kind=body" jsonx:"wrapper=ids"`
		}{}),
		reflect.TypeOf(struct {
			Body []int `parameter:"kind=body" jsonx:"wrapper="`
		}{}),
		reflect.TypeOf(struct {
			Body []int `parameter:"kind=body" jsonx:"wrapper=ids,objectToSlice"`
		}{}),
	} {
		if _, err := injector.CompilePlan(typ); err == nil {
			t.Fatalf("accepted %v", typ)
		}
	}
}

func TestBodyWrapperRecordLimits(t *testing.T) {
	min, max := 1, 2
	for _, tc := range []struct {
		raw string
		bad bool
	}{{"[]", true}, {`{"ids":[]}`, true}, {"[1]", false}, {`{"ids":[1]}`, false}, {"[1,2]", false}, {`{"ids":[1,2]}`, false}, {"[1,2,3]", true}, {`{"ids":[1,2,3]}`, true}} {
		source, _ := body.New([]byte(tc.raw), "application/json", nil)
		injector, _ := NewInjector(WithProviders(source))
		plan, err := injector.CompilePlan(reflect.TypeFor[wrapperInput](), BindingSpec{Path: "Body", Name: "Body", Location: state.Location{Kind: "body"}, MinAllowedRecords: &min, MaxAllowedRecords: &max})
		if err != nil {
			t.Fatal(err)
		}
		var got wrapperInput
		err = injector.Bind(context.Background(), &got, WithPlan(plan))
		if (err != nil) != tc.bad {
			t.Fatalf("raw %s error %v", tc.raw, err)
		}
	}
}
func TestBodyWrapperConflictingBindingPolicies(t *testing.T) {
	for _, spec := range []BindingSpec{{SourceType: reflect.TypeFor[json.RawMessage]()}, {Transformer: recordTransformer{}}, {BodyNullPolicy: "empty-record"}, {PresenceOnly: true}} {
		spec.Location = state.Location{Kind: "body"}
		spec.BodyInputTag = `jsonx:"wrapper=ids"`
		if spec.ValidateBodyInputTag(reflect.TypeFor[[]int]()) == nil {
			t.Fatalf("accepted conflict %+v", spec)
		}
	}
	injector, _ := NewInjector()
	if _, err := injector.CompilePlan(reflect.TypeOf(struct {
		Body []int `parameter:"kind=body" jsonx:"wrapper"`
	}{})); err == nil {
		t.Fatal("malformed wrapper ignored")
	}
}
