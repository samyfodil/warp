package runtime

import (
	"errors"
	"runtime"
	"testing"

	"github.com/samyfodil/warp/internal/mem"
)

// Does the ARENA cap hold against hostile JS? Each case tries to exhaust memory a different way.
// A prod engine must answer with a clean, catchable error — never a panic, never an OOM kill, never
// silent truncation.
func TestZZArenaCapHolds(t *testing.T) {
	cases := []struct{ name, src string }{
		{"object churn retained", `var a=[]; for(;;){ a.push({x:1,y:2}); }`},
		{"array growth", `var a=[]; for(var i=0;;i++){ a[i]=i; }`},
		{"string doubling", `var s="x"; for(;;){ s=s+s; }`},
		{"string concat linear", `var s=""; for(;;){ s+="xxxxxxxxxxxxxxxx"; }`},
		{"closure churn retained", `var a=[]; for(;;){ a.push(function(){return 1}); }`},
		{"map growth", `var m=new Map(); for(var i=0;;i++){ m.set(i,{v:i}); }`},
		{"deep recursion", `function f(n){ return f(n+1)+1 } f(0)`},
		{"huge typed array", `var a=[]; for(;;){ a.push(new Uint8Array(1<<20)); }`},
		{"property explosion", `var o={}; for(var i=0;;i++){ o["k"+i]=i; }`},
		{"nested arrays", `var a=[]; var c=a; for(;;){ var n=[]; c.push(n); c=n; }`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var ms0, ms1 runtime.MemStats
			runtime.GC()
			runtime.ReadMemStats(&ms0)

			const capBytes = 16 << 20
			v := New(mem.New(capBytes, 256<<10))
			defer v.Close()
			if err := v.InstallBuiltins(); err != nil {
				t.Fatal(err)
			}
			// A panic here is the failure we are hunting: report it rather than letting it kill the run.
			var res error
			func() {
				defer func() {
					if r := recover(); r != nil {
						t.Errorf("PANIC (a prod crash): %v", r)
					}
				}()
				_, res = v.EvalScript(tc.src)
			}()
			runtime.ReadMemStats(&ms1)
			peak := float64(ms1.HeapAlloc-ms0.HeapAlloc) / (1 << 20)

			switch {
			case res == nil:
				t.Errorf("completed without error — an unbounded loop must not finish")
			case errors.Is(res, mem.ErrOutOfMemory):
				t.Logf("clean ErrOutOfMemory; go-heap delta %.1f MiB (arena cap %d MiB)", peak, capBytes>>20)
			default:
				var te *ThrownError
				if errors.As(res, &te) {
					msg, _ := v.GetProperty(te.Value, "message")
					t.Logf("JS throw: %s; go-heap delta %.1f MiB", v.ToString(msg), peak)
				} else {
					t.Logf("error: %v; go-heap delta %.1f MiB", res, peak)
				}
			}
		})
	}
}
