package runtime

// An attacker-controlled logical length must never size a HOST (Go heap) allocation: the arena
// cap does not govern the Go heap, and an OOM there is runtime.throw — recover() cannot catch it
// and no embedder can contain it.

import (
	"testing"

	"github.com/samyfodil/warp/internal/mem"
)

func TestZZHostAllocNotSizedByLength(t *testing.T) {
	for _, tc := range []struct{ name, src, want string }{
		// f.apply with a huge array-like must not size a host slice from ToLength(obj.length).
		{"apply huge array-like", `(function(){ function f(){return 1} try { return String(f.apply(null,{length:1e10})); } catch(e) { return "threw:" + (e instanceof RangeError || e instanceof Error); } })()`, ""},
		// The fused map/reduce sized a Go-heap scratch by the logical length.
		{"map/reduce over long sparse", `(function(){ var a=[1,2,3]; a.length=20000000; return String(a.map(function(x){return x*2}).reduce(function(s,x){return s+x},0)); })()`, "12"},
		{"map/reduce normal still folds", `(function(){ var a=[1,2,3]; return String(a.map(function(x){return x*2}).reduce(function(s,x){return s+x},0)); })()`, "12"},
		// A genuinely DENSE array must still take the fold — the guard is `length <= cap`, so only
		// arrays whose logical length outruns their storage decline.
		{"map/reduce dense 50k still folds", `(function(){ var a=[]; for(var i=0;i<50000;i++){a[i]=1;} return String(a.map(function(x){return x*2}).reduce(function(s,x){return s+x},0)); })()`, "100000"},
		{"map/reduce arrow form", `(function(){ var a=[1,2,3]; a.length=20000000; return String(a.map(x=>x*2).reduce((s,x)=>s+x,0)); })()`, "12"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			defer func() {
				if r := recover(); r != nil {
					t.Fatalf("PANIC: %v", r)
				}
			}()
			p := compileProgram(t, tc.src)
			m := mem.New(1<<25, 1<<16)
			v := New(m)
			if err := v.LoadProgram(p); err != nil {
				t.Fatal(err)
			}
			if err := v.InstallBuiltins(); err != nil {
				t.Fatal(err)
			}
			got, err := v.Run()
			if err != nil {
				t.Logf("  recoverable error (acceptable): %v", err)
				return
			}
			if !got.IsString() {
				t.Fatalf("kind=%d, want string", got.Kind)
			}
			s := m.ReadString(got.Ref())
			t.Logf("  -> %q", s)
			if tc.want != "" && s != tc.want {
				t.Errorf("got %q, want %q", s, tc.want)
			}
		})
	}
}
