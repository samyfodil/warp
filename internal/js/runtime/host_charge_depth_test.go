package runtime

import (
	"github.com/samyfodil/warp/internal/compiler"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/parser"
	"testing"
)

// The host-activation charge must not cost DEPTH to a recursion that already pushes a JS frame.
// `f.call(null, n-1)` and friends push a JS frame per lap, which the call-stack budget already
// charges; an unconditional charge on top makes the budget run out sooner and turns ordinary code
// node runs into a RangeError. enterHostActivation charges the pure-GO hops only, which keeps every
// ceiling exactly where it was (f.call, f.apply, Reflect.apply, forEach, map, replace with a
// callback, g().next(), and the plain f(n) control).
//
// Tiers: bytecode and the emulator only. On native the charge is not the binding term: a lowered
// frame is far larger than its bytecode counterpart (see the KNOWN TIER DIVERGENCE note in vm.go's
// driveNative), so a row here would test that gap instead of this seam.
func TestHostChargeKeepsTheRecursionCeiling(t *testing.T) {
	for _, c := range []struct {
		name  string
		src   string
		want  string
		depth int
	}{
		// Every row is a fixed depth BELOW the merge base's ceiling and ABOVE the unconditional
		// charge's, so the ablation is a clean flip: node and bun return the value at every one.
		{"f.call", `function f(n){ return n ? f.call(null, n-1)+1 : 0 } ""+f(4500)`, "4500", 4500},
		{"f.apply", `function f(n){ return n ? f.apply(null,[n-1])+1 : 0 } ""+f(4500)`, "4500", 4500},
		{"Reflect.apply", `function f(n){ return n ? Reflect.apply(f,null,[n-1])+1 : 0 } ""+f(4200)`, "4200", 4200},
		{"forEach", `function f(n){ if(!n) return 0; var r=0; [1].forEach(function(){ r=f(n-1)+1 }); return r } ""+f(2150)`, "2150", 2150},
		{"map", `function f(n){ return n ? [1].map(function(){ return f(n-1) })[0]+1 : 0 } ""+f(2250)`, "2250", 2250},
		{"replace_callback", `function f(n){ return n ? +("x".replace("x",function(){ return ""+(f(n-1)+1) })) : 0 } ""+f(2450)`, "2450", 2450},
		{"generator_next", `function f(n){ if(!n) return 0; function* g(){ yield f(n-1)+1 } return g().next().value } ""+f(2550)`, "2550", 2550},
		// CONTROL — no builtin in the cycle, so no charge either way. It must pass in BOTH directions,
		// or an ablation that simply lowers every ceiling would look like a discriminating failure.
		{"plain_recursion_control", `function f(n){ return n ? f(n-1)+1 : 0 } ""+f(5500)`, "5500", 5500},
		// NEGATIVE — the charge is still real where it is the only thing counting. This cycle
		// (join → toString → join) has no JS frame at all, so every hop is a pure-Go hop and pays;
		// delete the charge and this row silently walks the Go stack off its 1GB cliff instead.
		{"pure_host_cycle_still_bounded", `var a=[7]; for(var i=0;i<40000;i++) a=[a]; var r="no";
			try { r = "len="+String(a).length } catch(e){ r = e.constructor.name } r`, "RangeError", 0},
	} {
		for _, tier := range []struct {
			name string
			opts []Option
		}{{"bytecode", nil}} {
			if got := evalAtCorpusStackBudget(t, c.src, tier.opts...); got != c.want {
				t.Errorf("%s [%s]: got %q, want %q — a recursion that pushes a JS frame per lap must not "+
					"also be charged for the builtin it goes through", c.name, tier.name, got, c.want)
			}
		}
	}
}

// evalAtCorpusStackBudget runs src with the call-stack budget the corpus uses (768KB; the package's
// other helpers use 128KB, too small to tell these shapes apart) and returns the completion value.
func evalAtCorpusStackBudget(t *testing.T, src string, opts ...Option) string {
	t.Helper()
	ast, err := parser.Parse("test.js", src)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	art, err := compiler.Compile(ast)
	if err != nil {
		t.Fatalf("compile: %v", err)
	}
	v := New(mem.New(1<<26, 768<<10), opts...)
	if err := v.LoadProgram(art); err != nil {
		t.Fatalf("load: %v", err)
	}
	if err := v.InstallBuiltins(); err != nil {
		t.Fatalf("builtins: %v", err)
	}
	got, err := v.Run()
	if err != nil {
		return "<threw> " + err.Error()
	}
	if !got.IsString() {
		return "<not a string> " + got.String()
	}
	return v.strContentBE(got.Ref())
}
