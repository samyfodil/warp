package runtime

// Tests for array-only for-of (ForOfStmt). The general iterator protocol (strings, custom
// Symbol.iterator) is deferred — for-of over a non-array throws a TypeError.

import (
	"testing"

	"github.com/samyfodil/warp/internal/mem"
)

func TestRunForOf(t *testing.T) {
	cases := []struct {
		name string
		src  string
		want float64
	}{
		{"sum elements", `var s = 0; for (var x of [1, 2, 3, 4]) { s += x; } s`, 10},
		{"count iterations", `var n = 0; for (var x of [10, 20, 30]) { n++; } n`, 3},
		{"empty array no iterations", `var n = 0; for (var x of []) { n++; } n`, 0},
		{"binds each value", `var last = 0; for (var x of [5, 6, 7]) { last = x; } last`, 7},
		{"break", `var s = 0; for (var x of [1, 2, 3, 4]) { if (x === 3) break; s += x; } s`, 3},
		{"continue", `var s = 0; for (var x of [1, 2, 3, 4]) { if (x === 2) continue; s += x; } s`, 8},
		{"nested for-of", `var s = 0; for (var a of [1, 2]) { for (var b of [10, 20]) { s += a * b; } } s`, 90},
		{"existing binding (no var)", `var x; var s = 0; for (x of [1, 2, 3]) { s += x; } s + x`, 9},
		{"over an expression result", `function pair() { return [3, 4]; } var s = 0; for (var x of pair()) { s += x; } s`, 7},
		{"over arguments", `function f() { var s = 0; for (var x of arguments) { s += x; } return s; } f(1, 2, 3)`, 6},
		{"strings inside array", `var n = 0; for (var x of ["a", "b", "c"]) { n += x.length; } n`, 3},
		{"object element access", `var s = 0; for (var o of [{v: 1}, {v: 2}]) { s += o.v; } s`, 3},
		{"completion value undefined", `for (var x of [1]) {} 42`, 42},

		// Destructuring for-of targets: for (const [a,b] of pairs) / for (const {k} of objs).
		{"array pattern target", `var s = 0; for (var [a, b] of [[1, 2], [3, 4]]) { s += a * 10 + b; } s`, 46},
		{"object pattern target", `var s = 0; for (var {v} of [{v: 1}, {v: 2}, {v: 3}]) { s += v; } s`, 6},
		{"pattern with default", `var s = 0; for (var [a, b = 10] of [[1], [2, 3]]) { s += a + b; } s`, 16},
		{"object rename in for-of", `var s = 0; for (var {n: x} of [{n: 5}, {n: 6}]) { s += x; } s`, 11},
		{"nested pattern target", `var s = 0; for (var [[a], b] of [[[1], 2], [[3], 4]]) { s += a * 10 + b; } s`, 46},
		{"assignment pattern target", `var a, b, s = 0; for ([a, b] of [[1, 2], [3, 4]]) { s += a * 10 + b; } s`, 46},
		{"pattern with break", `var s = 0; for (var [a, b] of [[1, 2], [3, 4], [5, 6]]) { if (a === 3) break; s += a + b; } s`, 3},

		// Non-array sources throw a TypeError (general iterables deferred).
		{"number is not iterable", `var r = 0; try { for (var x of 5) {} } catch (e) { if (e instanceof TypeError) r = 1; } r`, 1},
		{"plain object is not iterable", `var r = 0; try { for (var x of {}) {} } catch (e) { if (e instanceof TypeError) r = 1; } r`, 1},
		{"undefined is not iterable", `var r = 0; try { for (var x of undefined) {} } catch (e) { if (e instanceof TypeError) r = 1; } r`, 1},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			m := mem.New(1<<20, 1<<16)
			v := loadVM(t, m, tc.src)
			if err := v.InstallBuiltins(); err != nil {
				t.Fatalf("InstallBuiltins: %v", err)
			}
			got, err := v.Run()
			if err != nil {
				t.Fatalf("run %q: %v", tc.src, err)
			}
			wantNumber(t, tc.src, got, tc.want)
		})
	}
}

// TestForOfIteratorClose: an abrupt exit (break / labeled exit / return / throw) from a for-of calls
// the iterator's return() (IteratorClose); a normal `continue` or natural exhaustion does not. A
// present-but-non-callable / non-object-returning return() makes the close throw a TypeError.
func TestForOfIteratorClose(t *testing.T) {
	// inf: an endless iterable whose return() bumps rc. fin: a 2-element iterable, same return().
	inf := `var rc=0; var it={}; it[Symbol.iterator]=function(){return {next:function(){return {done:false,value:1};},return:function(){rc++;return {};}};};`
	fin := `var rc=0; var i=0; var it={}; it[Symbol.iterator]=function(){return {next:function(){return i++<2?{done:false,value:i}:{done:true};},return:function(){rc++;return {};}};};`
	cases := []struct {
		name, src string
		want      float64
	}{
		{"break closes", inf + `for(var x of it){break;} rc`, 1},
		{"return closes", inf + `(function(){for(var x of it){return;}})(); rc`, 1},
		{"throw closes", inf + `try{for(var x of it){throw 0;}}catch(e){} rc`, 1},
		{"labeled continue to outer closes", inf + `L: do { for(var x of it){continue L;} } while(false); rc`, 1},
		{"labeled break to outer closes", inf + `L: for(var y of [1]){ for(var x of it){break L;} } rc`, 1},
		{"continue does not close", fin + `for(var x of it){continue;} rc`, 0},
		{"exhaustion does not close", fin + `for(var x of it){} rc`, 0},
		{"non-object return throws", `var it={};it[Symbol.iterator]=function(){return {next:function(){return {done:false,value:1};},return:function(){return 5;}};}; var r=0; try{for(var x of it){break;}}catch(e){r=e instanceof TypeError?1:0;} r`, 1},
		{"non-callable return throws", `var it={};it[Symbol.iterator]=function(){return {next:function(){return {done:false,value:1};},return:1};}; var r=0; try{for(var x of it){break;}}catch(e){r=e instanceof TypeError?1:0;} r`, 1},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			m := mem.New(1<<20, 1<<16)
			v := loadVM(t, m, tc.src)
			if err := v.InstallBuiltins(); err != nil {
				t.Fatalf("InstallBuiltins: %v", err)
			}
			got, err := v.Run()
			if err != nil {
				t.Fatalf("run %q: %v", tc.src, err)
			}
			wantNumber(t, tc.src, got, tc.want)
		})
	}
}
