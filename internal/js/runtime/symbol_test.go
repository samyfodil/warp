package runtime

import (
	"testing"

	"github.com/samyfodil/warp/internal/value"
)

func TestRunSymbolNumeric(t *testing.T) {
	cases := []struct {
		name string
		src  string
		want float64
	}{
		{"symbol key get/set", `var s = Symbol(); var o = {}; o[s] = 42; o[s]`, 42},
		{"distinct symbol keys", `var a = Symbol(), b = Symbol(); var o = {}; o[a] = 1; o[b] = 2; o[a] + o[b] * 10`, 21},
		{"computed symbol key literal", `var s = Symbol(); var o = {[s]: 7}; o[s]`, 7},
		{"custom iterable for-of", `var o = { [Symbol.iterator]() { return { i: 0, next() { var d = this.i >= 3; var v = this.i; this.i++; return {value: v, done: d}; } }; } }; var sum = 0; for (var x of o) sum += x; sum`, 3},
		{"custom iterable spread", `var o = { [Symbol.iterator]() { return { i: 0, next() { var d = this.i >= 3; var v = this.i; this.i++; return {value: v, done: d}; } }; } }; var a = [...o]; a.length`, 3},
		{"array for-of still works", `var s = 0; for (var x of [1, 2, 3]) s += x; s`, 6},
		{"array spread still works", `var a = [...[1, 2, 3]]; a.length`, 3},
		{"symbol-keyed method", `var s = Symbol(); var o = { [s]() { return 9; } }; o[s]()`, 9},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			wantNumber(t, tc.src, runClass(t, tc.src), tc.want)
		})
	}
}

func TestRunSymbolBooleans(t *testing.T) {
	cases := []struct {
		name string
		src  string
		want bool
	}{
		{"typeof symbol", `typeof Symbol() === "symbol"`, true},
		{"symbol equals self", `var s = Symbol(); s === s`, true},
		{"distinct symbols differ", `Symbol() === Symbol()`, false},
		{"symbol truthy", `Symbol() ? true : false`, true},
		{"not in Object.keys", `var s = Symbol(); var o = {a: 1}; o[s] = 2; Object.keys(o).length === 1`, true},
		{"not in for-in", `var s = Symbol(); var o = {a: 1}; o[s] = 2; var n = 0; for (var k in o) n++; n === 1`, true},
		{"not in getOwnPropertyNames", `var s = Symbol(); var o = {a: 1}; o[s] = 2; Object.getOwnPropertyNames(o).length === 1`, true},
		{"getOwnPropertySymbols finds it", `var s = Symbol(); var o = {}; o[s] = 1; Object.getOwnPropertySymbols(o)[0] === s`, true},
		{"description", `Symbol("hi").description === "hi"`, true},
		{"toString", `Symbol("hi").toString() === "Symbol(hi)"`, true},
		{"Symbol.iterator is a symbol", `typeof Symbol.iterator === "symbol"`, true},
		{"Symbol.iterator stable", `Symbol.iterator === Symbol.iterator`, true},
		{"array has @@iterator", `typeof [][Symbol.iterator] === "function"`, true},
		// ToString/ToNumber of a symbol is a TypeError across the coercion paths (but String() /
		// .toString() render it, and == does not throw).
		{"string + symbol throws", `var t=false; try { ''+Symbol() } catch(e){ t = e instanceof TypeError } t`, true},
		{"template symbol throws", "var t=false; try { `${Symbol()}` } catch(e){ t = e instanceof TypeError } t", true},
		{"symbol * 1 throws", `var t=false; try { Symbol()*1 } catch(e){ t = e instanceof TypeError } t`, true},
		{"symbol < 1 throws", `var t=false; try { Symbol()<1 } catch(e){ t = e instanceof TypeError } t`, true},
		{"symbol & 1 throws", `var t=false; try { Symbol()&1 } catch(e){ t = e instanceof TypeError } t`, true},
		{"Number(symbol) throws", `var t=false; try { Number(Symbol()) } catch(e){ t = e instanceof TypeError } t`, true},
		{"String(symbol) does not throw", `String(Symbol("x")) === "Symbol(x)"`, true},
		{"symbol == number is false, no throw", `Symbol() == 1`, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, want := runClass(t, tc.src), value.Bool(tc.want)
			if got != want {
				t.Errorf("run(%q) = %v, want %v", tc.src, got, want)
			}
		})
	}
}
