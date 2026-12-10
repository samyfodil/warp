package hostmod

import (
	"context"
	_ "embed"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/samyfodil/wazy"
	"github.com/samyfodil/wazy/component"
)

// testdata/custom_wit.* are wazy's component/testdata fixtures: a guest whose run() calls every
// function of acme:api/host, with a record, a variant, a result, a list and a resource.

//go:embed testdata/custom_wit.wit
var customWIT string

//go:embed testdata/custom_wit.component.wasm
var customWITWasm []byte

const hostIface = "acme:api/host@1.0.0"

func counterRegistry(t *testing.T) (*Registry, map[uint32]uint32) {
	t.Helper()
	reg := New()
	if err := reg.DefineSource("custom_wit.wit", customWIT); err != nil {
		t.Fatal(err)
	}
	counters, next := map[uint32]uint32{}, uint32(1)
	bump := func(_ context.Context, args []Value) ([]Value, error) {
		rep, by := args[0].(uint32), args[1].(uint32)
		v, ok := counters[rep]
		if !ok {
			return nil, fmt.Errorf("no counter %d", rep)
		}
		counters[rep] = v + by
		return []Value{v + by}, nil
	}
	mk := func(_ context.Context, args []Value) ([]Value, error) {
		rep := next
		next++
		counters[rep] = args[0].(uint32)
		return []Value{rep}, nil
	}
	impls := map[string]Func{
		"lookup": func(_ context.Context, args []Value) ([]Value, error) {
			q := args[0].([]Value)
			name, limit := q[0].(string), q[1].(uint32)
			if name == "" {
				return []Value{ResultValue{IsErr: true, Payload: VariantValue{Disc: 1, Payload: "empty name"}}}, nil
			}
			var out []Value
			for i := range limit {
				out = append(out, fmt.Sprintf("%s-%d", name, i))
			}
			return []Value{ResultValue{Payload: out}}, nil
		},
		"make":                 mk,
		"[constructor]counter": mk,
		"[method]counter.bump": bump,
		"use-it":               bump,
	}
	for name, fn := range impls {
		if err := reg.Implement(hostIface, name, fn); err != nil {
			t.Fatal(err)
		}
	}
	if err := reg.ImplementResource(hostIface, "counter", func(_ context.Context, rep uint32) error {
		delete(counters, rep)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	return reg, counters
}

// TestComponentImportsFromWIT runs a component against a registry defined from its .wit source
// alone: the signatures, resource tags and drops come from the registry.
func TestComponentImportsFromWIT(t *testing.T) {
	reg, counters := counterRegistry(t)
	opts, err := reg.ComponentOptions()
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	r := wazy.NewRuntime(ctx)
	defer r.Close(ctx)
	inst, err := component.Instantiate(ctx, r, customWITWasm, opts...)
	if err != nil {
		t.Fatal(err)
	}
	defer inst.Close(ctx)
	res, err := inst.Call(ctx, "run")
	if err != nil {
		t.Fatal(err)
	}
	if got, want := res[0], "wazy-0,wazy-1|15|22"; got != want {
		t.Fatalf("run() = %v, want %q", got, want)
	}
	if len(counters) != 0 {
		t.Errorf("counters left undropped: %v", counters)
	}
}

func TestRegistryRules(t *testing.T) {
	reg := New()
	if err := reg.DefineSource("custom_wit.wit", customWIT); err != nil {
		t.Fatal(err)
	}
	if err := reg.Implement(hostIface, "nope", func(context.Context, []Value) ([]Value, error) { return nil, nil }); err == nil {
		t.Error("implementing an undeclared function succeeded")
	}
	if err := reg.Implement("acme:api/other@1.0.0", "lookup", func(context.Context, []Value) ([]Value, error) { return nil, nil }); err == nil {
		t.Error("implementing an undeclared interface succeeded")
	}
	if err := reg.Implement(hostIface, "lookup", func(context.Context, []Value) ([]Value, error) { return nil, nil }); err != nil {
		t.Fatal(err)
	}
	err := reg.Freeze()
	if err == nil || !strings.Contains(err.Error(), hostIface+"#make") {
		t.Fatalf("a partly implemented interface froze: %v", err)
	}
	if err := reg.DefineSource("custom_wit.wit", customWIT); !errors.Is(err, ErrFrozen) {
		t.Errorf("Define after Freeze: %v", err)
	}

	types := New()
	if err := types.DefineSource("custom_wit.wit", customWIT); err != nil {
		t.Fatal(err)
	}
	ifaces, err := types.Interfaces()
	if err != nil || len(ifaces) != 0 {
		t.Fatalf("an unimplemented interface counted as provided: %v %v", ifaces, err)
	}
	in, err := types.Interface(hostIface)
	if err != nil || len(in.Funcs) != 5 || len(in.Resources) != 1 || in.Resources[0].Tag == 0 {
		t.Fatalf("interface %+v, %v", in, err)
	}
}

func TestImplementAsync(t *testing.T) {
	reg := New()
	if err := reg.DefineSource("later.wit", `package acme:later@1.0.0;
interface later {
  resource box;
  twice: async func(v: u32) -> u32;
  now: func() -> u32;
  open: async func() -> box;
  peek: async func(b: borrow<box>) -> u32;
  boxes: async func() -> list<option<box>>;
}`); err != nil {
		t.Fatal(err)
	}
	const iface = "acme:later/later@1.0.0"
	async := func(context.Context, []Value, func([]Value, error)) {}
	for _, fn := range []string{"now", "open", "peek", "boxes"} {
		if err := reg.ImplementAsync(iface, fn, async); err == nil {
			t.Errorf("ImplementAsync(%s) succeeded", fn)
		}
		if err := reg.Implement(iface, fn, func(context.Context, []Value) ([]Value, error) { return nil, nil }); err != nil {
			t.Fatal(err)
		}
	}
	if err := reg.ImplementAsync(iface, "twice", async); err != nil {
		t.Fatal(err)
	}
	opts, err := reg.ComponentOptions()
	if err != nil || len(opts) != 6 {
		t.Fatalf("ComponentOptions: %d options, %v; want the resource's tag and 5 functions", len(opts), err)
	}
}

// testdata/async_import.wat calls acme:later/later@1.0.0#twice lowered sync from a sync lift
// (run-sync) and from a callback lift (run-sync-lower), and lowered async (run-async).
//
//go:embed testdata/async_import.wasm
var asyncImportWasm []byte

func asyncGuest(t *testing.T, twice AsyncFunc) *component.Instance {
	t.Helper()
	reg := New()
	if err := reg.DefineSource("later.wit", "package acme:later@1.0.0;\ninterface later {\n  twice: async func(v: u32) -> u32;\n}"); err != nil {
		t.Fatal(err)
	}
	if err := reg.ImplementAsync("acme:later/later@1.0.0", "twice", twice); err != nil {
		t.Fatal(err)
	}
	opts, err := reg.ComponentOptions()
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	r := wazy.NewRuntime(ctx)
	t.Cleanup(func() { r.Close(ctx) })
	inst, err := component.Instantiate(ctx, r, asyncImportWasm, opts...)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { inst.Close(ctx) })
	return inst
}

func doubled(args []Value) []Value { return []Value{2 * args[0].(uint32)} }

// TestAsyncFuncGuest runs an AsyncFunc for a WebAssembly guest, lowered either way and called
// either way: done completes the call before or after the AsyncFunc returned, from any goroutine,
// and its error traps the call.
func TestAsyncFuncGuest(t *testing.T) {
	boom := errors.New("boom")
	ways := map[string]struct {
		twice AsyncFunc
		err   error
	}{
		"at once": {twice: func(_ context.Context, args []Value, done func([]Value, error)) {
			done(doubled(args), nil)
		}},
		"before returning, from another goroutine": {twice: func(_ context.Context, args []Value, done func([]Value, error)) {
			finished := make(chan struct{})
			go func() {
				done(doubled(args), nil)
				close(finished)
			}()
			<-finished
		}},
		"after returning": {twice: func(_ context.Context, args []Value, done func([]Value, error)) {
			time.AfterFunc(10*time.Millisecond, func() { done(doubled(args), nil) })
		}},
		"an error at once": {twice: func(_ context.Context, _ []Value, done func([]Value, error)) {
			done(nil, boom)
		}, err: boom},
		"an error after returning": {twice: func(_ context.Context, _ []Value, done func([]Value, error)) {
			time.AfterFunc(10*time.Millisecond, func() { done(nil, boom) })
		}, err: boom},
	}
	type caller func(ctx context.Context, inst *component.Instance, export string) ([]Value, error)
	calls := []struct {
		name    string
		call    caller
		exports []string
	}{
		{"Call", func(ctx context.Context, inst *component.Instance, export string) ([]Value, error) {
			return inst.Call(ctx, export, uint32(21))
		}, []string{"run-sync", "run-sync-lower", "run-async"}},
		// CallAsync takes an async lift.
		{"CallAsync", func(ctx context.Context, inst *component.Instance, export string) ([]Value, error) {
			p, err := inst.CallAsync(ctx, export, uint32(21))
			if err != nil {
				return nil, err
			}
			return p.Await(ctx)
		}, []string{"run-sync-lower", "run-async"}},
	}
	for how, way := range ways {
		for _, c := range calls {
			for _, export := range c.exports {
				t.Run(how+"/"+c.name+"/"+export, func(t *testing.T) {
					inst := asyncGuest(t, way.twice)
					ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
					defer cancel()
					res, err := c.call(ctx, inst, export)
					if way.err != nil {
						if err == nil || !strings.Contains(err.Error(), way.err.Error()) {
							t.Fatalf("%s = %v, %v; want it to trap with %v", export, res, err, way.err)
						}
						return
					}
					if err != nil || len(res) != 1 || res[0] != uint32(42) {
						t.Fatalf("%s = %v, %v; want [42]", export, res, err)
					}
					if err := inst.Drive(ctx, func() bool { return false }); err == nil || !strings.Contains(err.Error(), "deadlock") {
						t.Fatalf("Drive after the call = %v, want a deadlock: the call let go of its hold", err)
					}
				})
			}
		}
	}
}

// A second done panics, as in JavaScript, also after the AsyncFunc returned.
func TestAsyncFuncGuestDoneTwice(t *testing.T) {
	second := make(chan any, 1)
	inst := asyncGuest(t, func(_ context.Context, args []Value, done func([]Value, error)) {
		time.AfterFunc(10*time.Millisecond, func() {
			done(doubled(args), nil)
			defer func() { second <- recover() }()
			done(doubled(args), nil)
		})
	})
	res, err := inst.Call(context.Background(), "run-async", uint32(21))
	if err != nil || res[0] != uint32(42) {
		t.Fatalf("run-async = %v, %v; want [42]", res, err)
	}
	if <-second == nil {
		t.Fatal("a second done did not panic")
	}
}
