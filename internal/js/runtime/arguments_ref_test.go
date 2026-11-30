package runtime

import "testing"

// Whether a function references `arguments`, and whether every reference is a plain read of `arguments.length`
// (FuncProto.ArgsLengthOnly, where the slot holds the count): references reached through a pattern (R1-R6) still
// need the binding, and writes of `arguments.length` (R7-R13) are not count reads. R14/R19 assign the binding itself.
func TestArgumentsReferencesAreFoundEverywhere(t *testing.T) {
	runTierStringCases(t, []tierStringCase{
		{"R1 var pattern default length", `(function(){ function f(){ var {a = arguments.length} = {}; return a } return f(1,2,3) })()`, "3"},
		{"R2 var pattern default elem", `(function(){ function f(){ var {a = arguments[0]} = {}; return a } return f(5) })()`, "5"},
		{"R3 for-of pattern default", `(function(){ function f(){ for (var [x = arguments[1]] of [[]]) return x } return f(1,6) })()`, "6"},
		{"R4 catch pattern default", `(function(){ function f(){ try { throw {} } catch ({e = arguments[0]}) { return e } } return f(9) })()`, "9"},
		{"R5 let pattern default", `(function(){ function f(){ let {a = arguments.length} = {}; return a } return f(1,2) })()`, "2"},
		{"R6 param pattern default", `(function(){ function f({a = arguments[1]}){ return a } return f({},7) })()`, "7"},
		{"R7 delete length", `(function(){ function f(){ delete arguments.length; return String(arguments.length) } return f(1,2) })()`, "undefined"},
		{"R8 postinc length", `(function(){ function f(){ arguments.length++; return arguments.length } return f(1,2) })()`, "3"},
		{"R9 preinc length", `(function(){ function f(){ ++arguments.length; return arguments.length } return f(1,2) })()`, "3"},
		{"R10 array pattern target", `(function(){ function f(){ [arguments.length] = [7]; return arguments.length } return f(1,2) })()`, "7"},
		{"R11 object pattern target", `(function(){ function f(){ ({a: arguments.length} = {a: 8}); return arguments.length } return f(1,2) })()`, "8"},
		{"R12 for-in target", `(function(){ function f(){ for (arguments.length in {q:1}); return arguments.length } return f(1,2) })()`, "q"},
		{"R13 for-of target", `(function(){ function f(){ for (arguments.length of [4]); return arguments.length } return f(1,2) })()`, "4"},
		{"R14 assign binding", `(function(){ function f(){ arguments = {length: 9}; return arguments.length } return f(1,2) })()`, "9"},
		{"R15 plain length read", `(function(){ function f(){ return arguments.length } return f(1,2) })()`, "2"},
		{"R16 arrow lexical", `(function(){ function f(){ var g = () => arguments[0]; return g() } return f(4) })()`, "4"},
		{"R17 class computed key", `(function(){ function f(){ var C = class { [arguments.length]() { return 1 } }; return Object.getOwnPropertyNames(C.prototype).join() } return f(1,2,3) })()`, "3,constructor"},
		{"R18 no arguments at all", `(function(){ function f(a){ return a+1 } return f(1) })()`, "2"},
		{"R19 compound on binding", `(function(){ function f(){ arguments += 'x'; return typeof arguments } return f(1) })()`, "string"},
	})
}
