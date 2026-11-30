package runtime

import "testing"

// TestSpreadCallLowered covers `fn(...argsArray)` on the native tier. The argument count is not known until
// run time, so it marshals a fixed 3-pair region [this, fn, argsArray] and dispatches through OpCall with
// visa.CallImmCallSpread, letting the runtime expand the array.
//
// What these pin is that the expansion preserves call semantics: argument order and count, the receiver,
// arity padding when the array is shorter than the parameter list, a non-array iterable, and that a throw
// from the callee still unwinds through the exit.
func TestSpreadCallLowered(t *testing.T) {
	for _, tc := range []struct{ name, src, want string }{
		{"argument order", `(function(){function g(x,y){return x+"-"+y} var p=[1,2]; return g(...p)})()`, "1-2"},
		{"argument count", `(function(){function g(){return arguments.length} return String(g(...[1,2,3]))})()`, "3"},
		{"arity padding", `(function(){function g(x,y,z){return String(z)} return g(...[1])})()`, "undefined"},
		{"empty spread", `(function(){function g(x){return x} return String(g(...[]))})()`, "undefined"},
		{"receiver preserved", `(function(){var o={n:5,m:function(a){return this.n+a}}; return String(o.m(...[3]))})()`, "8"},
		{"non-array iterable", `(function(){function g(a,b,c){return a+b+c} var s=new Set([1,2,3]); return String(g(...s))})()`, "6"},
		// Mixed literal + spread arguments still route through APPENDELEM (bytecode tier); the tiers must agree.
		{"mixed literal and spread", `(function(){function g(){return Array.prototype.join.call(arguments,",")} return g(0,...[1,2],3)})()`, "0,1,2,3"},
		{"callee throw unwinds", `(function(){function g(x){throw new Error("e"+x)} try{ g(...[7]) }catch(e){ return e.message } })()`, "e7"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			bc, nat := runStringTiers(t, tc.src)
			if bc != nat {
				t.Fatalf("tier divergence: bytecode=%q native=%q", bc, nat)
			}
			if bc != tc.want {
				t.Fatalf("got %q, want %q", bc, tc.want)
			}
		})
	}
}
