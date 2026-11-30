package require

import (
	"context"
	"testing"

	"github.com/samyfodil/warp/hostmod"
)

const hostmodWIT = `package acme:t@1.0.0;

interface api {
  resource counter {
    constructor(start: u32);
    get: func() -> u32;
  }
  greet: func(name: string) -> string;
}`

// A host module is a CommonJS module and an ES module of the same values.
func TestRequireHostModule(t *testing.T) {
	reg := hostmod.New()
	if err := reg.DefineSource("api.wit", hostmodWIT); err != nil {
		t.Fatal(err)
	}
	const iface = "acme:t/api@1.0.0"
	counters := map[uint32]uint32{}
	impls := map[string]hostmod.Func{
		"greet": func(_ context.Context, a []hostmod.Value) ([]hostmod.Value, error) {
			return []hostmod.Value{"hello " + a[0].(string)}, nil
		},
		"[constructor]counter": func(_ context.Context, a []hostmod.Value) ([]hostmod.Value, error) {
			rep := uint32(len(counters) + 1)
			counters[rep] = a[0].(uint32)
			return []hostmod.Value{rep}, nil
		},
		"[method]counter.get": func(_ context.Context, a []hostmod.Value) ([]hostmod.Value, error) {
			return []hostmod.Value{counters[a[0].(uint32)]}, nil
		},
	}
	for name, fn := range impls {
		if err := reg.Implement(iface, name, fn); err != nil {
			t.Fatal(err)
		}
	}
	registry := new(Registry)
	if err := registry.RegisterHostModules(reg); err != nil {
		t.Fatal(err)
	}
	vm := newVM(t)
	enable(t, registry, vm)
	v, err := vm.RunString(`const m = require("acme:t/api@1.0.0"), n = require("acme:t/api");
globalThis.C = m.Counter;
[m.greet("you"), new m.Counter(5).get(), m.Counter === n.Counter, Object.keys(m).join(",")].join("|")`)
	if err != nil {
		t.Fatal(err)
	}
	if want := "hello you|5|true|Counter,greet"; v.String() != want {
		t.Fatalf("got %q, want %q", v, want)
	}
	ns, _, err := vm.EvaluateModule("", "acme:t/api", nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	c, err := ns.Get("Counter")
	if err != nil {
		t.Fatal(err)
	}
	cjs, err := vm.Get("C")
	if err != nil {
		t.Fatal(err)
	}
	if !c.SameAs(cjs) {
		t.Fatal("the ES module and the CommonJS module have different classes")
	}
}
