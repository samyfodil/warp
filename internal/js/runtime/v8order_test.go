package runtime

import (
	"slices"
	"strings"
	"testing"

	"github.com/samyfodil/warp/internal/mem"
)

// Each builtin object of v8KeyOrder reports the own keys it shares with V8 in V8's order, and every
// intrinsic the table names is one the realm has.
//
// Ablate: leave orderBuiltinKeys out of installBuiltins, and Math reports its keys as they were made.
func TestV8KeyOrder(t *testing.T) {
	vm := New(mem.New(1<<24, 1<<17))
	if err := vm.InstallBuiltins(); err != nil {
		t.Fatal(err)
	}
	for _, o := range v8KeyOrder {
		obj, ok := vm.featureObject(o.path)
		if !ok {
			if strings.HasPrefix(o.path, "%") {
				t.Errorf("%s: the realm has no such intrinsic", o.path)
			}
			continue
		}
		keys, err := vm.ownKeyList(obj)
		if err != nil {
			t.Fatal(err)
		}
		var got []string
		for _, k := range keys {
			got = append(got, vm.keyName(k.Ref()))
		}
		want := make([]string, 0, len(o.keys))
		for _, k := range o.keys {
			if name, ok := strings.CutPrefix(k, "@@"); ok {
				k = "Symbol(Symbol." + name + ")"
			}
			want = append(want, k)
		}
		shared := func(a, b []string) []string {
			return slices.DeleteFunc(slices.Clone(a), func(k string) bool { return !slices.Contains(b, k) })
		}
		if g, w := shared(got, want), shared(want, got); !slices.Equal(g, w) {
			t.Errorf("%s:\n got %s\nwant %s", o.path, strings.Join(g, ","), strings.Join(w, ","))
		}
	}
}
