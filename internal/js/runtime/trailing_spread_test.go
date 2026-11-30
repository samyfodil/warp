package runtime

import "testing"

// A call whose only spread is its last argument dispatches to a fixed-arity call when x passes the
// for-of entry guard and OpArrayPlainLen (compiler/arraymethod.go compileTrailingSpreadCall). The
// count must be the iterator's; every value is node's, inside a function so native compiles it.
func TestTrailingSpreadCall(t *testing.T) {
	runTierStringCases(t, []tierStringCase{
		{"T1", `(function(){ function g(a,b,c){ return a+b+c } var ar=[1,2]; var s=0; for (var i=0;i<10;i++) s += g(i, ...ar); return s })()`, "75"},
		{"T2", `(function(){ function n(){ return arguments.length } var r=[]; for (var k=0;k<6;k++){ var a=[]; for (var j=0;j<k;j++) a.push(j); r.push(n(9, ...a)) } return r.join() })()`, "1,2,3,4,5,6"},
		{"T3", `(function(){ function f(){ return Array.prototype.join.call(arguments) } return f(0, ...[1,,3]) })()`, "0,1,,3"},
		{"T4", `(function(){ var a=[1,2,3]; Object.defineProperty(a, 0, {get(){ a.length=1; return 'g' }}); function f(){ return arguments.length } return f(0, ...a) })()`, "2"},
		{"T5", `(function(){ function f(){ return arguments.length } return f(0, ..."abc") })()`, "4"},
		{"T6", `(function(){ function f(){ return [].slice.call(arguments).join() } return f(0, ...new Set([5,6])) })()`, "0,5,6"},
		{"T7", `(function(){ var a=[1,2]; a[Symbol.iterator]=function*(){ yield 'x' }; function f(){ return [].slice.call(arguments).join() } return f(0, ...a) })()`, "0,x"},
		{"T8", `(function(){ var o={v:10, m(a,b){ return this.v+a+b }}; return o.m(1, ...[2]) })()`, "13"},
		{"T9", `(function(){ var f=null; return f?.(1, ...[2]) === undefined })()`, "true"},
		{"T10", `(function(){ var a=[]; for (var i=0;i<10;i++) a.push(i); return Math.max(...a) })()`, "9"},
		{"T11", `(function(){ function f(a,b){ return a.x+b.x } return f(...[{x:1},{x:2}]) })()`, "3"},
		{"T12", `(function(){ var log=[]; function f(){} f((log.push('a'),1), ...(log.push('x'), [2])); return log.join() })()`, "a,x"},
		{"T13", `(function(){ function f(){ return [].slice.call(arguments).join() } var r=[]; for (var i=0;i<3;i++) r.push(f(...[i, i+1])); return r.join('|') })()`, "0,1|1,2|2,3"},
		{"T14", `(function(){ var a=[1,2]; Array.prototype[Symbol.iterator]; function f(){ return arguments.length } var x = f(...a); var saved = Array.prototype[Symbol.iterator]; Array.prototype[Symbol.iterator] = function*(){ yield 1 }; var y = f(...a); Array.prototype[Symbol.iterator] = saved; return x+':'+y })()`, "2:1"},
	})
}
