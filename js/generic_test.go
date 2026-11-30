package js

import (
	"errors"
	"strings"
	"testing"
)

func TestTypedHostFunctions(t *testing.T) {
	r := newConvRuntime(t)
	r.Set("add", Fn2(func(a, b int) int { return a + b }))
	r.Set("hello", Fn1(func(s string) string { return "hi " + s }))
	r.Set("now", Fn0(func() float64 { return 7 }))
	r.Set("clamp", Fn3(func(x, lo, hi float64) float64 { return max(lo, min(x, hi)) }))
	r.Set("parse", Fn1E(func(s string) (int, error) {
		if s == "" {
			return 0, errors.New("empty input")
		}
		return len(s), nil
	}))
	r.Set("items", Fn1(func(n int) []convAddr { return []convAddr{{City: "A", Zip: n}} }))
	r.Set("boom", Fn0(func() int { panic(errors.New("kaboom")) }))
	// A typed function may call back into JS (re-entrancy and the depth count).
	r.Set("twice", Fn1E(func(f Value) (int, error) {
		n, err := CallAs[int](r, f, 1)
		return 2 * n, err
	}))
	v, err := r.RunString(`let e1, e2;
		try { parse("") } catch (e) { e1 = e.message }
		try { add(1.5, 2) } catch (e) { e2 = e.name }
		[add(2, 3), hello("x"), now(), clamp(9, 0, 5), parse("abc"), items(9)[0].zip, twice(x => x + 41), e1, e2].join(",")`)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := v.String(), "5,hi x,7,5,3,9,84,empty input,TypeError"; got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
	// A plain Go panic is a host bug, as in any host function: an engine fault for the Go caller, not
	// a JS exception the script could catch.
	_, err = r.RunString(`try { boom() } catch (e) {}`)
	var ex *Exception
	if err == nil || errors.As(err, &ex) || !strings.Contains(err.Error(), "kaboom") {
		t.Fatalf("boom(): err = %v", err)
	}
}

func TestExportAsAndCallAs(t *testing.T) {
	r := newConvRuntime(t)
	v, _ := r.RunString(`({city: "Oslo", zip: 150})`)
	a, err := ExportAs[convAddr](r, v)
	if err != nil || a != (convAddr{City: "Oslo", Zip: 150}) {
		t.Fatalf("ExportAs struct = %+v, %v", a, err)
	}
	if n, err := ExportAs[int](r, must(t)(r.ToValue(42))); n != 42 || err != nil {
		t.Fatalf("ExportAs[int] = %v, %v", n, err)
	}
	if _, err := ExportAs[int](r, must(t)(r.ToValue(0.5))); !errors.Is(err, ErrExport) {
		t.Fatalf("ExportAs[int](0.5): err = %v", err)
	}
	f, _ := r.RunString(`(a, b) => a + "-" + b`)
	if s, err := CallAs[string](r, f, "x", 3); s != "x-3" || err != nil {
		t.Fatalf("CallAs = %q, %v", s, err)
	}
}

type convTree struct {
	Val  int         `js:"val"`
	Kids []*convTree `js:"kids"`
}

func TestRecursiveTypes(t *testing.T) {
	r := newConvRuntime(t)
	tree := &convTree{Val: 1, Kids: []*convTree{{Val: 2}, {Val: 3, Kids: []*convTree{{Val: 4}}}}}
	r.Set("tree", tree)
	v, err := r.RunString(`JSON.stringify(tree)`)
	if err != nil || v.String() != `{"val":1,"kids":[{"val":2,"kids":null},{"val":3,"kids":[{"val":4,"kids":null}]}]}` {
		t.Fatalf("got %v, %v", v, err)
	}
	back, err := ExportAs[*convTree](r, r.tGet(t, "tree"))
	if err != nil || back.Kids[1].Kids[0].Val != 4 {
		t.Fatalf("back = %+v, %v", back, err)
	}
}

// A converted object is built with CreateDataProperty: a setter a script planted on Object.prototype
// never sees the host's data.
func TestConversionIgnoresInheritedSetters(t *testing.T) {
	r := newConvRuntime(t)
	if _, err := r.RunString(`var leaked = []; Object.defineProperty(Object.prototype, "city", {
		set(v) { leaked.push(v) }, configurable: true })`); err != nil {
		t.Fatal(err)
	}
	r.Set("a", convAddr{City: "secret"})
	v, err := r.RunString(`leaked.length + ":" + a.city`)
	if err != nil || !strings.HasPrefix(v.String(), "0:secret") {
		t.Fatalf("got %v, %v", v, err)
	}
}
