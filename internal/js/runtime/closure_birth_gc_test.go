package runtime

import (
	"testing"

	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
)

// A closure born on the service arm of optimized code parks at the function's allocation with its
// upvalue array filled and rooted bare, and its by-value boxes held nowhere else. A collection there
// keeps the boxes: the closures read back what they captured, under a collection at every service
// exit, as the bytecode tier answers. The shape is a Next.js request store's: getters over captured
// parameters and a closure capturing another closure.
//
// Ablate: drop MarkInternalCell's TagUpvals arm; the stores' closures read freed boxes and the run
// throws or the collector faults.
func TestClosureBirthKeepsByValueBoxes(t *testing.T) {
	const src = `
function store(phase, req, res) {
    function onUpdate(c) { if (res) res.setHeader("Set-Cookie", c); }
    const cache = {};
    const g = function () { return {h: req.headers}; };
    const h = function () { return g(); };
    return {
        phase,
        read: h,
        get headers() { if (!cache.headers) cache.headers = {h: req.headers}; return cache.headers; },
        get mutable() { return [req.headers.cookie, res ? onUpdate : undefined]; },
    };
}
function check(s) { return s.read().h.cookie + s.headers.h.cookie + s.mutable[0] + typeof s.mutable[1] + s.phase; }
function drive(n) {
    const live = [];
    let out = "";
    for (let i = 0; i < n; i++) {
        live.push(store("p" + (i % 3), {headers: {cookie: "c" + i}}, {setHeader(k, v) {}}));
        if (live.length > 40) out += check(live.shift()) + ";";
    }
    for (const s of live) out += check(s) + ";";
    return out;
}
drive`
	run := func(t *testing.T, opts []Option, stress bool) string {
		t.Helper()
		p := compileProgram(t, src)
		v := New(mem.New(1<<24, 1<<18), opts...)
		if err := v.LoadProgram(p); err != nil {
			t.Fatal(err)
		}
		if err := v.InstallBuiltins(); err != nil {
			t.Fatal(err)
		}
		drive, err := v.Run()
		if err != nil {
			t.Fatal(err)
		}
		v.mem.SetGCStress(stress)
		defer v.mem.SetGCStress(false)
		var out string
		for range 3 {
			r, err := v.Call(drive, value.Undefined, []value.Value{value.Number(200)})
			if err != nil {
				t.Fatal(err)
			}
			out = v.ToString(r)
		}
		return out
	}
	want := run(t, nil, false)
	if got := run(t, []Option{WithNative()}, true); got != want {
		t.Fatalf("closures read %.200q; the bytecode tier reads %.200q", got, want)
	}
}
