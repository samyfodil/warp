//go:build amd64 || arm64

package runtime

// shapeDiagSrcs mirrors the shapes the lever targeted (this_method, obj_own_method,
// getter_call, closure_read, closure_write, proto_scan, loop_sum), each with enough iterations to
// cross pgoHotThreshold and trigger the mid-loop OSR / between-run relower.
var shapeDiagSrcs = map[string]string{
	"this_method": `class C { constructor(x){ this.x = x } m(){ return this.x } }
		var o = new C(7);
		(function(){ var s = 0; for (var i=0;i<4000;i=i+1){ s = s + o.m() } return s })()`,
	"obj_own_method": `(function(){ var o = { m(){ return 5 } };
		var s = 0; for (var i=0;i<4000;i=i+1){ s = s + o.m() } return s })()`,
	"getter_call":   `function get(o){ return o.x } function run(){ var o = {x: 1, y: 2}; var s = 0; for (var i = 0; i < 4000; i = i + 1) { s = s + get(o) } return s } run()`,
	"closure_read":  `(function(){ var x = 42; var f = function() { return x; }; var s = 0; for (var i = 0; i < 4000; i = i + 1) s = s + f(); return s; })()`,
	"closure_write": `(function(){ var n = 0; var inc = function() { n = n + 1; }; for (var i = 0; i < 4000; i = i + 1) inc(); return n; })()`,
	"proto_scan": `(function(){ var proto = {p0: 7}; var o = Object.create(proto); var s = 0;
		for (var i = 0; i < 4000; i = i + 1) { s = s + o.p0; } return s; })()`,
	"loop_sum": `(function(){ var s=0; for(var i=0;i<4000;i=i+1){ s=s+i; } return s; })()`,
	// static_seed/array_sum mirror bench_lowered_test.go's static_seed_accumulator / osr_test.go's
	// array_sum shapes, with the loop bound raised to 4000 to match the COPYCHAIN_PROBE "4000"
	// substitution convention.
	"static_seed": `(function(){ var o = {x: 1}; var s = 0; for (var i = 0; i < 4000; i = i + 1) { s = s + o.x; } return s })()`,
	"array_sum":   `(function(){ var a=[1,2,3,4,5,6,7,8]; var s=0; for(var i=0;i<4000;i=i+1){ s=s+a[i&7]; } return s; })()`,
	// dense-read guard collapse: a BARE a[i] over a counter with bound<=cap, so the hoist clone is entered
	// and G3(canonical)+G4(cap) are dropped (only G5/G6 kind guards remain).
	"dense_read": `(function(){ var a=[]; for(var j=0;j<4096;j=j+1){ a[j]=j; } var s=0; for(var i=0;i<4000;i=i+1){ s=s+a[i]; } return s; })()`,
	"alen_idiom": `(function(){ var a=[]; for(var j=0;j<4096;j=j+1){ a[j]=j; } var s=0; for(var i=0;i<a.length;i=i+1){ s=s+a[i]; } return s; })()`,
	// NESTED forms, which the gap map and zzInProcCases actually measure: in the FLAT shapes the clone
	// seam is entered ONCE and amortised over 4096 elements, so a dump of them cannot price per-entry
	// work. Here the 8-element inner loop is re-entered on every one of 125 outer iterations.
	"alen_nest":  `(function(){ var a=[1,2,3,4,5,6,7,8]; var s=0; for(var k=0;k<125;k=k+1){ for(var i=0;i<a.length;i=i+1){ s=s+a[i]; } } return s; })()`,
	"dense_nest": `(function(){ var a=[1,2,3,4,5,6,7,8]; var s=0; for(var k=0;k<125;k=k+1){ for(var i=0;i<8;i=i+1){ s=s+a[i]; } } return s; })()`,
	// KILL-mode canaries: boxed_index_write is the copy-gate bisect's detector shape; upval_loop must not
	// regress.
	"boxed_index_write": `(function(){ var a = [0,0,0,0,0,0,0,0]; var f = function(){ return a; }; for (var i = 0; i < 4000; i = i + 1) { a[i & 7] = i; } f(); return a[7] })()`,
	"upval_loop":        `(function(){ var s = 0; var f = function(){ for (var i = 0; i < 4000; i = i + 1) { s = s + i } }; f(); return s })()`,
	// for-of->indexed: the fast-path indexed loop vs the equivalent C-for indexed loop. Nested 4000x outer
	// to drive native + OSR; the INNER loop's hot block is the comparison target.
	"forof_probe":   `(function(){ var a=[1,2,3,4,5,6,7,8]; var s=0; for(var k=0;k<4000;k=k+1){ for(const x of a){ s=s+x; } } return s; })()`,
	"indexed_probe": `(function(){ var a=[1,2,3,4,5,6,7,8]; var s=0; for(var k=0;k<4000;k=k+1){ for(var i=0;i<a.length;i=i+1){ s=s+a[i]; } } return s; })()`,
	// FLAT controls (single loop, no outer trip) for the write-through-elision map.
	"forof_flat_probe":   `(function(){ var a=[]; for(var j=0;j<4000;j=j+1){ a[j]=j; } var s=0; for(const x of a){ s=s+x; } return s; })()`,
	"indexed_flat_probe": `(function(){ var a=[]; for(var j=0;j<4000;j=j+1){ a[j]=j; } var s=0; for(var i=0;i<a.length;i=i+1){ s=s+a[i]; } return s; })()`,
	// XBENCH shapes verbatim: wall clock is unusable on a loaded box, so these get perf-probed for
	// instructions/Run, deterministic and load-independent.
	"x_alen_sum":          `(function(){ var a=[1,2,3,4,5,6,7,8]; var s=0; for(var k=0;k<125;k=k+1){ for(var i=0;i<a.length;i=i+1){ s=s+a[i]; } } return s; })()`,
	"x_reg_bound":         `(function(){ var a=[1,2,3,4,5,6,7,8]; var n=a.length; var s=0; for(var k=0;k<125;k=k+1){ for(var i=0;i<n;i=i+1){ s=s+a[i]; } } return s; })()`,
	"x_dense_read":        `(function(){ var a=[1,2,3,4,5,6,7,8]; var s=0; for(var k=0;k<125;k=k+1){ for(var i=0;i<8;i=i+1){ s=s+a[i]; } } return s; })()`,
	"x_indexed_sum":       `(function(){var a=[1,2,3,4,5,6,7,8];var s=0;for(var k=0;k<125;k++){for(var i=0;i<a.length;i++){s+=a[i];}}return s;})()`,
	"x_forof_sum":         `(function(){var a=[1,2,3,4,5,6,7,8];var s=0;for(var k=0;k<125;k++){for(const x of a){s+=x;}}return s;})()`,
	"x_forof_flat":        `(function(){var a=` + bigArrLit(1000) + `;var s=0;for(const x of a){s+=x;}return s;})()`,
	"x_indexed_flat":      `(function(){var a=` + bigArrLit(1000) + `;var s=0;for(var i=0;i<a.length;i++){s+=a[i];}return s;})()`,
	"x_boxed_index_write": `(function(){ var a = [0,0,0,0,0,0,0,0]; var f = function(){ return a; }; for (var i = 0; i < 4000; i = i + 1) { a[i & 7] = i; } f(); return a[7] })()`,
	// The gap map's median shape (array_index_read): x_dense_read is NOT a control for read cost, because
	// SRA deletes its array: its fn1 disassembly contains no element load, and the 8-trip inner loop is
	// unrolled into eight integer adds. The honest controls keep construction identical in both arms so it
	// cancels: same 1024-element array, same 1024 trips, only the index expression differs (plain,
	// masked, and each with `- 0`). The mask and the `- 0` are free; array_index_read's per-element cost
	// is a real element read sitting on the addsd latency floor.
	"x_array_index_read": `(function(){ var a=[1,2,3,4,5,6,7,8]; var s=0; for(var i=0;i<1000;i=i+1){ s=s+(a[i&7]-0); } return s; })()`,
	// The same masked read nested 125x8. The plain twin's unrolled index is an AST NumberLit so SRA
	// deletes the array, while `i&7` is not, so the array survives and the reads are real.
	"x_aix_nested_mask": `(function(){ var a=[1,2,3,4,5,6,7,8]; var s=0; for(var k=0;k<125;k=k+1){ for(var i=0;i<8;i=i+1){ s=s+a[i&7]; } } return s; })()`,
	// arr.push fold over a packed cell (lowerArrayPush).
	"push_loop":   `(function(){ var a=[]; for(var i=0;i<4000;i=i+1){ a.push(i); } return a.length })()`,
	"push_inner":  `(function(){ var n=0; for(var k=0;k<500;k=k+1){ var a=[]; for(var i=0;i<8;i=i+1){ a.push(i); } n=n+a.length; } return n })()`,
	"mixed_read":  `(function(){ var a=[1,"b",3,4,5,6,7,8]; var s=0; for(var k=0;k<500;k=k+1){ for(var i=2;i<a.length;i=i+1){ s=s+a[i]; } } return s })()`,
	"holey_read":  `(function(){ var a=[1,,3,4,5,6,7,8]; var s=0; for(var k=0;k<500;k=k+1){ for(var i=2;i<a.length;i=i+1){ s=s+a[i]; } } return s })()`,
	"string_read": `(function(){ var a=["a","b","c","d","e","f","g","h"]; var s=""; for(var k=0;k<500;k=k+1){ for(var i=0;i<a.length;i=i+1){ s=a[i]; } } return s.length })()`,
	// build-only controls: isolate the 1000-element literal BIRTH from the loop that reads it.
	"x_lit_build_only": `(function(){var a=` + bigArrLit(1000) + `;return a.length;})()`,
	"x_lit_build_8":    `(function(){var a=[1,2,3,4,5,6,7,8];return a.length;})()`,
	"x_counted_reads8": `(function(){ var a=[1,2,3,4,5,6,7,8]; var s=0; for(var k=0;k<125;k=k+1){ for(var i=0;i<8;i=i+1){ s=s+a[i]+a[i]+a[i]+a[i]+a[i]+a[i]+a[i]+a[i]; } } return s; })()`,
	"x_cr8_flat4":      `(function(){var a=` + bigArrLit(1000) + `;var s=0;for(var i=0;i<a.length;i++){s=s+a[i]+a[i]+a[i]+a[i];}return s;})()`,
	"x_obj_len_hoist":  `(function(){ var o={length:8}; var n=o.length; var s=0; for(var k=0;k<125;k=k+1){ for(var i=0;i<n;i=i+1){ s=s+1; } } return s; })()`,
	"x_scal_const":     `(function(){ var s=0; for(var k=0;k<125;k=k+1){ for(var i=0;i<8;i=i+1){ s=s+1; } } return s; })()`,
	"x_scal_reg":       `(function(){ var o={length:8}; var n=o.length; var s=0; for(var k=0;k<125;k=k+1){ for(var i=0;i<n;i=i+1){ s=s+1; } } return s; })()`,
	"x_obj_receiver":   `(function(){ var o={x:1}; var s=0; for(var i=0;i<1000;i=i+1){ s=s+(o.x-0); } return s })()`,
	"x_scal_alen":      `(function(){ var a=[1,2,3,4,5,6,7,8]; var n=a.length; var s=0; for(var k=0;k<125;k=k+1){ for(var i=0;i<n;i=i+1){ s=s+1; } } return s; })()`,
}
