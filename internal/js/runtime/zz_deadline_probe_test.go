package runtime

import (
	"testing"
	"time"

	"github.com/samyfodil/warp/internal/mem"
)

// Does SetDeadline actually interrupt a non-terminating program, on BOTH tiers? A host running
// untrusted JS relies on this: if some loop shape ignores the deadline, that code cannot be stopped.
func TestZZDeadlineInterrupts(t *testing.T) {
	cases := []struct{ name, src string }{
		{"empty for", `for(;;){}`},
		{"for no increment", `var o={}; for(var i=0;i<40;){ o["k"+i]=i }`},
		{"while true", `while(true){}`},
		{"do while", `do {} while(true)`},
		{"tight arithmetic", `var x=0; for(;;){ x=x+1 }`},
		{"nested loops", `for(;;){ for(var j=0;j<10;j++){} }`},
		{"call in loop", `function f(){return 1} for(;;){ f() }`},
		{"string growth loop", `var s=""; for(;;){ s="x" }`},
		{"label continue", `outer: for(;;){ continue outer }`},
		{"try in loop", `for(;;){ try { } catch(e) {} }`},
		{"regexp in loop", `for(;;){ /a/.test("a") }`},
		{"getter loop", `var o={get p(){return 1}}; for(;;){ o.p }`},
	}
	for _, tc := range cases {
		for _, native := range []bool{false, true} {
			tier := "bytecode"
			if native {
				tier = "native"
			}
			t.Run(tc.name+"/"+tier, func(t *testing.T) {
				var opts []Option
				if native {
					opts = append(opts, WithNative())
				}
				v := New(mem.New(8<<20, 128<<10), opts...)
				defer v.Close()
				if err := v.InstallBuiltins(); err != nil {
					t.Fatal(err)
				}
				done := make(chan error, 1)
				go func() {
					_, err := v.EvalScript(tc.src)
					done <- err
				}()
				v.SetDeadline(time.Now().Add(200 * time.Millisecond))
				select {
				case err := <-done:
					if err == nil {
						t.Errorf("completed without error — a non-terminating program must not finish")
					}
				case <-time.After(15 * time.Second):
					t.Fatalf("DEADLINE IGNORED: still running 15 s after a 200 ms deadline — "+
						"untrusted code in this shape cannot be interrupted (%s, %s)", tc.name, tier)
				}
			})
		}
	}
}
