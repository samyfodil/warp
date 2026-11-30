//go:build amd64 || arm64

package runtime

// The gap-map shape table, shared by the amd64 and arm64 runners (zz_gapmap_test.go,
// zz_gapmap_m4_test.go) and by the probes that read it. A shape added here is timed on both.

import (
	"encoding/json"
	"os"
	"strconv"
)

// zzGapShapes is the one source of truth for the gap-map shape list; the disasm probe reads it
// too, so a shape added in one place cannot go missing in the other.
func zzGapShapes() []struct{ name, src string } {
	// ZZ_GAPMAP_SRC=<file.json> replaces the table with [[name, src], ...] read from disk, the same
	// format testdata_v8gap.js parses, so both legs read one file. map_get/map_has are the
	// Map.prototype.get/has fold's (Number keys only, see internal/js/runtime/builtinfold.go).
	if f := os.Getenv("ZZ_GAPMAP_SRC"); f != "" {
		b, err := os.ReadFile(f)
		if err != nil {
			panic("ZZ_GAPMAP_SRC: " + err.Error())
		}
		var raw [][2]string
		if err := json.Unmarshal(b, &raw); err != nil {
			panic("ZZ_GAPMAP_SRC: " + err.Error())
		}
		out := make([]struct{ name, src string }, len(raw))
		for i, r := range raw {
			out[i].name, out[i].src = r[0], r[1]
		}
		return out
	}
	big := zzBigArr(1000)
	return []struct{ name, src string }{
		{"alen_sum", `(function(){ var a=[1,2,3,4,5,6,7,8]; var s=0; for(var k=0;k<125;k=k+1){ for(var i=0;i<a.length;i=i+1){ s=s+a[i]; } } return s; })()`},
		{"reg_bound", `(function(){ var a=[1,2,3,4,5,6,7,8]; var n=a.length; var s=0; for(var k=0;k<125;k=k+1){ for(var i=0;i<n;i=i+1){ s=s+a[i]; } } return s; })()`},
		{"dense_read", `(function(){ var a=[1,2,3,4,5,6,7,8]; var s=0; for(var k=0;k<125;k=k+1){ for(var i=0;i<8;i=i+1){ s=s+a[i]; } } return s; })()`},
		{"array_index_read", `(function(){ var a=[1,2,3,4,5,6,7,8]; var s=0; for(var i=0;i<1000;i=i+1){ s=s+(a[i&7]-0); } return s; })()`},
		{"obj_receiver", `(function(){ var o={x:1}; var s=0; for(var i=0;i<1000;i=i+1){ s=s+(o.x-0); } return s; })()`},
		{"static_seed", `(function(){ var o={x:1}; var s=0; for(var i=0;i<1000;i=i+1){ s=s+o.x; } return s; })()`},
		{"obj_len", `(function(){ var o={length:8}; var s=0; for(var k=0;k<125;k=k+1){ for(var i=0;i<o.length;i=i+1){ s=s+1; } } return s; })()`},
		{"obj_len_hoist", `(function(){ var o={length:8}; var n=o.length; var s=0; for(var k=0;k<125;k=k+1){ for(var i=0;i<n;i=i+1){ s=s+1; } } return s; })()`},
		{"forof_sum", `(function(){var a=[1,2,3,4,5,6,7,8];var s=0;for(var k=0;k<125;k++){for(const x of a){s+=x;}}return s;})()`},
		{"indexed_sum", `(function(){var a=[1,2,3,4,5,6,7,8];var s=0;for(var k=0;k<125;k++){for(var i=0;i<a.length;i++){s+=a[i];}}return s;})()`},
		{"forof_sum_flat", `(function(){var a=` + big + `;var s=0;for(const x of a){s+=x;}return s;})()`},
		{"indexed_sum_flat", `(function(){var a=` + big + `;var s=0;for(var i=0;i<a.length;i++){s+=a[i];}return s;})()`},
		{"counted_reads8", `(function(){ var a=[1,2,3,4,5,6,7,8]; var s=0; for(var k=0;k<125;k=k+1){ for(var i=0;i<8;i=i+1){ s=s+a[i]+a[i]+a[i]+a[i]+a[i]+a[i]+a[i]+a[i]; } } return s; })()`},
		{"str_indexof", `(function(){ var s="the quick brown fox jumps over the lazy dog"; var n=0; for(var i=0;i<1000;i=i+1){ n=n+s.indexOf("o",i&7); } return n; })()`},
		{"map_get", `(function(){ var m=new Map(); for(var i=0;i<8;i=i+1){ m.set(i,i*2); } var s=0; for(var k=0;k<125;k=k+1){ for(var i=0;i<8;i=i+1){ s=s+m.get(i); } } return s; })()`},
		{"map_has", `(function(){ var m=new Map(); for(var i=0;i<8;i=i+1){ m.set(i,i*2); } var s=0; for(var k=0;k<125;k=k+1){ for(var i=0;i<8;i=i+1){ if(m.has(i)){ s=s+1; } } } return s; })()`},
		// `s[i]` on a STRING primitive (compile.lowerGetIndexString).
		{"str_index_read", `(function(){ var s="0123456789"; var n=0; for(var k=0;k<100;k=k+1){ for(var i=0;i<10;i=i+1){ n=n+(s[i]-0); } } return n; })()`},
		// `arr.slice(a,b)` over a packed array, read back by one element (the Array arm of the slice fold row).
		{"slice_copy", `(function(){ var a=[1,2,3,4,5,6,7,8]; var s=0; for(var k=0;k<32;k=k+1){ s=s+a.slice(0,8)[7]; } return s; })()`},
		// `new Array(n)` filled by index (a hole below length never takes the inline store).
		{"new_array8_fill", `(function(){ var s=0; for(var k=0;k<32;k=k+1){ var a=new Array(8); for(var i=0;i<8;i=i+1){ a[i]=i+1; } s=s+a[7]; } return s; })()`},
		// `a.map(cb).reduce(cb, 0)` with sloppy function-literal callbacks (the OpMapReduce exit).
		{"mapreduce_sloppy", `(function(){ var a=[1,2,3,4,5,6,7,8]; var s=0; for(var k=0;k<16;k=k+1){ s=s+a.map(function(x){return x*2;}).reduce(function(p,q){return p+q;},0); } return s; })()`},
		// `for (e of map)` over an 8-entry Map, 32 entries of the loop (Map iterator steps and MapIterator births).
		{"forof_map", `(function(){ var m=new Map(); for(var i=0;i<8;i=i+1){ m.set(i,i+1); } var s=0; for(var k=0;k<32;k=k+1){ for(var e of m){ s=s+e[1]; } } return s; })()`},
		// Allocation in a loop, one kind each; every allocation escapes into `keep`, so scalar
		// replacement cannot delete it.
		{"obj_literal_loop", `(function(){ var keep; var s=0; for(var i=0;i<128;i=i+1){ var o={x:i, y:i+1}; keep=o; s=s+o.x+o.y; } return s; })()`},
		{"arr_literal_loop", `(function(){ var keep; var s=0; for(var i=0;i<128;i=i+1){ var a=[i, i+1, i+2]; keep=a; s=s+a[0]+a[2]; } return s; })()`},
		{"closure_loop", `(function(){ var keep; var s=0; for(let i=0;i<128;i=i+1){ var f=function(){ return i; }; keep=f; s=s+f(); } return s; })()`},
		// closure_loop with keep read after the loop: a closure stored only into a write-only local is
		// spliced away, so this keeps the birth (function, upvalue array, per-iteration let box) on the map.
		{"closure_escape", `(function(){ var keep; var s=0; for(let i=0;i<128;i=i+1){ var f=function(){ return i; }; keep=f; s=s+f(); } return s+keep(); })()`},
		{"new_array_n", `(function(){ var keep; var s=0; for(var i=0;i<128;i=i+1){ var a=new Array(8); a[0]=i; keep=a; s=s+a.length+a[0]; } return s; })()`},
		{"new_ctor_loop", `(function(){ function P(x){ this.x=x; this.y=x+1; } var keep; var s=0; for(var i=0;i<128;i=i+1){ var o=new P(i); keep=o; s=s+o.x+o.y; } return s; })()`},
		// `for (p in o)` over an 8-key plain object, read back by `o[p]`, 64 entries of the loop (key list
		// build, deletion check, SvcGetIndex).
		{"forin_sum", `(function(){ var o={a:1,b:2,c:3,d:4,e:5,f:6,g:7,h:8}; var s=0; for(var k=0;k<64;k=k+1){ for(var p in o){ s=s+o[p]; } } return s; })()`},
		// Call machinery, 1000 calls each. None leaves native code, so they time the native call itself:
		// `g.apply(null, ar)` over a 2-element Array, `g(i, ...ar)`, and a closure bumping its captured counter.
		{"apply_hostbuiltin", `(function(){ function g(a,b){return a+b;} var ar=[1,2]; var s=0; for(var i=0;i<1000;i=i+1){ s=s+g.apply(null,ar)+i; } return s; })()`},
		{"spread_args", `(function(){ function g(a,b,c){return a+b+c;} var ar=[1,2]; var s=0; for(var i=0;i<1000;i=i+1){ s=s+g(i,...ar); } return s; })()`},
		{"closure_counter", `(function(){ function mk(){ var c=0; return function(){ c=c+1; return c; }; } var f=mk(); var s=0; for(var i=0;i<1000;i=i+1){ s=s+f(); } return s; })()`},
		// RegExp shapes: each is 16 calls into one RegExp builtin over a short
		// subject. The literal sits INSIDE the loop, as real code writes it, so each iteration also
		// evaluates a regexp literal (a fresh RegExp object per ES spec, a cached compiled program here).
		{"re_test_literal", `(function(){ var s="abcdefghij".repeat(20)+"foo"; var n=0; for(var i=0;i<16;i=i+1){ if(/foo/.test(s)){ n=n+1; } } return n; })()`},
		{"re_test_class", `(function(){ var s="abcdefghij".repeat(20)+"7x"; var n=0; for(var i=0;i<16;i=i+1){ if(/[0-9]+/.test(s)){ n=n+1; } } return n; })()`},
		{"re_exec_groups", `(function(){ var s="please write to john.smith_42@example.com before friday"; var n=0; for(var i=0;i<16;i=i+1){ var m=/(\w+)@(\w+)\.com/.exec(s); n=n+m[1].length+m[2].length; } return n; })()`},
		{"re_replace_g", `(function(){ var s="banana ".repeat(28); var n=0; for(var i=0;i<16;i=i+1){ n=n+s.replace(/a/g,"b").length; } return n; })()`},
		{"re_split", `(function(){ var s="alpha,beta,gamma,delta,".repeat(9); var n=0; for(var i=0;i<16;i=i+1){ n=n+s.split(/,/).length; } return n; })()`},
		{"re_anchored", `(function(){ var p=["555-1234","5551234","555-12345","123-4567"]; var n=0; for(var i=0;i<16;i=i+1){ if(/^\d{3}-\d{4}$/.test(p[i&3])){ n=n+1; } } return n; })()`},
		{"re_alternation", `(function(){ var s="the quick brown fox jumps over the lazy ".repeat(5)+"bird"; var n=0; for(var i=0;i<16;i=i+1){ if(/cat|dog|bird/.test(s)){ n=n+1; } } return n; })()`},
		// pop_refill_alen is the `pop_refill` shape refilled by `a[a.length]=1`; the name differs from the
		// in-process list's `pop_refill` (refilled by `a.push(9)`) so both stay measurable.
		{"push8_call", `(function(){ var s=0; for(var k=0;k<32;k=k+1){ var a=[]; for(var i=0;i<8;i=i+1){ a.push(i+1); } s=s+a[7]; } return s; })()`},
		{"pop_refill_alen", `(function(){ var a=[1,2,3,4,5,6,7,8]; var s=0; for(var i=0;i<128;i=i+1){ s=s+a.pop(); a[a.length]=1; } return s; })()`},
		{"indexof_scan", `(function(){ var a=[1,2,3,4,5,6,7,8]; var s=0; for(var k=0;k<64;k=k+1){ s=s+a.indexOf(8)+1; } return s; })()`},
		{"cons_length_svc", `(function(){ var s="abcdefghijklmnopqrstuvwxyz012345"; var n=0; for(var i=0;i<250;i=i+1){ s=s+"x"; n=n+s.length; } return n; })()`},
		{"literal_9keys", `(function(){ var keep=[0]; var s=0; for(var i=0;i<200;i=i+1){ var o={a:1,b:2,c:3,d:4,e:5,f:6,g:7,h:8,z:i}; keep[0]=o; s=s+o.z; } return s; })()`},
		// A factory call and a key added to a literal right after it: both exercise the call/service path
		// rather than the literal's layout.
		{"lit_ret_xy", `(function(){ function mk(a,b){ return {x:a, y:b}; } var keep; var s=0; for(var i=0;i<200;i=i+1){ var o=mk(i,i+1); keep=o; s=s+o.x+o.y; } return s; })()`},
		{"lit9_grow", `(function(){ var keep=[0]; var s=0; for(var i=0;i<200;i=i+1){ var o={a:1,b:2,c:3,d:4,e:5,f:6,g:7,h:8,z:i}; o.w=i; keep[0]=o; s=s+o.z+o.w; } return s; })()`},
	}
}

// gapMapBlocks is the number of timing blocks each shape is minimised over (ZZ_GAPMAP_BLOCKS).
func gapMapBlocks() int {
	if v := os.Getenv("ZZ_GAPMAP_BLOCKS"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			return n
		}
	}
	return 24
}

// zzBigArr is the source of a 1000-element (or n-element) array literal of small integers, shared by
// the gap map's flat shapes, the in-process A/B and the bound-shape tests.
func zzBigArr(n int) string {
	s := "["
	for i := 0; i < n; i++ {
		if i > 0 {
			s += ","
		}
		s += string(rune('0' + i%8))
	}
	return s + "]"
}
