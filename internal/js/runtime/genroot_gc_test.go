package runtime

import "testing"

// TestDrivenSuspendableRootedAtEveryNestLevel: a generator/async frame that is being DRIVEN must
// survive a collection taken while a NESTED suspendable runs.
//
// markRoots roots every DRIVEN frame, not just `vm.curGen`: runEntry / runEntryLowered / stepFrame
// each save curGen into a Go LOCAL, and a suspendable's parameter instantiation or body can drive
// another suspendable. While the inner frame runs, the outer state cell and heap TagFrame are
// reachable from nothing in the arena in two windows: a generator still inside its ENTRY segment and
// an async function's synchronous first segment.
//
// Failure modes without genRoots (bytecode tier): a slice-bounds panic, a wrong result, and a HANG
// inside mem.Sweep (a stomped Size 0 header).
//
// Fix: vm.genRoots, a LIFO pushed at all three curGen sites and marked in full by markRoots.
//
// Ablate: revert markRoots to `if vm.curGen != 0 { ... }` (gc.go). Two rows then HANG rather than
// fail, so an ablation run needs `-timeout`.
func TestDrivenSuspendableRootedAtEveryNestLevel(t *testing.T) {
	for _, c := range []struct{ name, expr, want string }{
		// ENTRY segment drives a nested generator: parameter default, destructuring iterator, both.
		{"gen_default_calls_gen",
			`(function(){ var got=""; function* g(){ yield 11 } function* f(a = g().next().value){ got=""+a } f().next(); return got })()`, "11"},
		{"gen_dstr_iter_is_gen",
			`(function(){ var src={}; src[Symbol.iterator]=function*(){ yield 1; yield 2 }; var got=""; function* f([x,y]){ got=x+","+y } f(src).next(); return got })()`, "1,2"},
		{"async_dstr_and_default",
			`(function(){ var got="pending"; function* g(){ yield 11 } async function a([p], q = g().next().value){ got=p+","+q } var src={}; src[Symbol.iterator]=function*(){ yield 3 }; a(src); return got })()`, "3,11"},
		{"gen_many_params",
			`(function(){ var src={}; src[Symbol.iterator]=function*(){ for(var i=1;i<=8;i++) yield i*i }; var got=""; function* f([a,b,c,d,e,g2,h,i], j=99, k=98){ got=[a,b,c,d,e,g2,h,i,j,k].join(",") } f(src).next(); return got })()`,
			"1,4,9,16,25,36,49,64,99,98"},
		// The outer frame must keep a LIVE heap ref across the nested activation, not merely survive:
		// a swept frame reads `keep` back as garbage rather than only crashing.
		{"outer_frame_ref_survives",
			`(function(){ var got=""; function* g(){ yield 1 } function* f(keep = {tag:"LIVE"}, n = g().next().value){ got=keep.tag+":"+n } f().next(); return got })()`, "LIVE:1"},
		// One level out: an async function's SYNCHRONOUS FIRST SEGMENT (stepFrame), driven by
		// makeAsync -> advanceAsync, with nothing naming the frame until the first await.
		{"async_body_nests_gen",
			`(function(){ var got="pending"; function* g(){ yield 1; yield 2 } async function a(){ var keep={t:"LIVE"}; var s=0; for (var v of g()){ s+=v } got=keep.t+":"+s } a(); return got })()`, "LIVE:3"},
		// Controls: an entry segment that drives nothing, so curGen alone was already enough.
		{"ctl_plain_gen", `(function(){ var got=""; function* f(){ got="ok" } f().next(); return got })()`, "ok"},
		{"ctl_gen_array_dstr", `(function(){ var got=""; function* f([x,y]){ got=x+","+y } f([1,2]).next(); return got })()`, "1,2"},
	} {
		if got := evalStrGCStress(t, c.expr); got != c.want {
			t.Errorf("%s: got %q, want %q", c.name, got, c.want)
		}
	}
}
