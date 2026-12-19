package js

import (
	"runtime"
	"testing"
	"weak"
)

type selfRef struct{ self Global }

// TestGlobal: a strong Global keeps its object through collections; made weak, the object goes once
// JS drops it; ClearWeak makes a live one strong again; and a host object whose Go data keeps a weak
// Global of itself (a binding's wrapper) is collected, data and all, which a Value there never is.
func TestGlobal(t *testing.T) {
	r := newRT(t)
	churn := func() {
		t.Helper()
		r.goGC()
		r.sweepPins()
		for i := 0; i < 3; i++ {
			if _, err := r.RunString(`{ let s = 0; for (let i = 0; i < 200000; i++) s += ({ a: "x" + i }).a.length }`); err != nil {
				t.Fatal(err)
			}
		}
	}
	mk := func(src string) Global {
		t.Helper()
		g, err := r.NewGlobal(must(t)(r.RunString(src)))
		if err != nil {
			t.Fatal(err)
		}
		return g
	}
	strong := mk(`({ tag: "strong" })`)
	weak := mk(`({ tag: "weak" })`)
	weak.SetWeak()
	held := mk(`globalThis.held = { tag: "held" }`)
	held.SetWeak()
	churn()
	if v, ok := strong.Value(); !ok || must(t)(v.Get("tag")).String() != "strong" {
		t.Fatal("a strong Global lost its object")
	}
	if _, ok := weak.Value(); ok {
		t.Fatal("a weak Global kept an object nothing refers to")
	}
	if _, ok := held.Value(); !ok {
		t.Fatal("a weak Global lost an object JS still refers to")
	}
	held.ClearWeak()
	if _, err := r.RunString(`delete globalThis.held`); err != nil {
		t.Fatal(err)
	}
	churn()
	if v, ok := held.Value(); !ok || must(t)(v.Get("tag")).String() != "held" {
		t.Fatal("ClearWeak did not keep the object")
	}
	held.Reset()
	if _, ok := held.Value(); ok {
		t.Fatal("a Reset Global still reports an object")
	}

	before := r.hostDataLive()
	for i := 0; i < 200; i++ {
		d := &selfRef{}
		o, err := r.NewHostObject(Value{}, d)
		if err != nil {
			t.Fatal(err)
		}
		if d.self, err = r.NewGlobal(o); err != nil {
			t.Fatal(err)
		}
		d.self.SetWeak()
	}
	churn()
	churn()
	if after := r.hostDataLive(); after > before+20 {
		t.Fatalf("%d host objects whose data holds a weak Global of themselves are still alive", after-before)
	}
}

// A Runtime whose own data holds one of its Globals is collected once dropped: a pending Global's
// cleanup must not keep the Runtime alive (a worker's, after it ends, would leak whole).
func TestGlobalDoesNotKeepRuntime(t *testing.T) {
	gone := func() weak.Pointer[Runtime] {
		r, err := New()
		if err != nil {
			t.Fatal(err)
		}
		g, err := r.NewGlobal(must(t)(r.RunString(`({})`)))
		if err != nil {
			t.Fatal(err)
		}
		r.SetData(selfRef{}, g)
		r.Close()
		return weak.Make(r)
	}()
	for i := 0; i < 5 && gone.Value() != nil; i++ {
		runtime.GC()
	}
	if gone.Value() != nil {
		t.Fatal("a closed Runtime holding its own Global was never collected")
	}
}
