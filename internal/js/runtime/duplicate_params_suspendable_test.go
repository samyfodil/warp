package runtime

import "testing"

// TestDuplicateParametersInSloppySuspendableFunctions: only UniqueFormalParameters contexts — arrows,
// methods and accessors — plus strict-mode code and any non-simple parameter list forbid duplicate
// parameter names. GeneratorDeclaration, GeneratorExpression, AsyncFunctionDeclaration/Expression and
// the async-generator forms all take plain FormalParameters, and 15.5.1 / 15.6.1 / 15.8.1 apply the
// UniqueFormalParameters early errors to them only "if the source text matched by FormalParameters is
// strict mode code". So sloppy `function* g(a, a) { yield a }` is legal and the later binding wins.
//
// compileFunc's guard is `fc.strict || noPrototype || !simpleParams`; noPrototype already covers the
// genuine UniqueFormalParameters cases, including generator and async methods (compileClass and
// compileFuncLit both set it), so the method rows below stay SyntaxErrors.
//
// Every row checked against node 23.11 and bun 1.3.13.
func TestDuplicateParametersInSloppySuspendableFunctions(t *testing.T) {
	for _, c := range []struct{ name, src, want string }{
		{"generator_decl", `function* g(a, a) { yield a } String(g(1, 2).next().value)`, "2"},
		{"generator_expr", `String((function*(a, a) { yield a })(1, 2).next().value)`, "2"},
		{"async_decl", `async function h(a, a) { return a } typeof h`, "function"},
		{"async_expr", `var f = async function(a, a) { return a }; typeof f`, "function"},
		{"async_gen_decl", `async function* i(a, a) { return a } typeof i`, "function"},
		{"async_gen_expr", `var f = async function*(a, a) { return a }; typeof f`, "function"},
		{"generator_three", `function* g(a, a, a) { yield a } String(g(1, 2, 3).next().value)`, "3"},
		{"generator_named_expr", `var f = function* nm(a, a) { yield a }; String(f(4, 5).next().value)`, "5"},
		{"generator_interleaved", `function* g(a, b, a) { yield a + ":" + b } String(g(1, 2, 3).next().value)`, "3:2"},
		// CreateMappedArgumentsObject maps only the LAST occurrence of a duplicated name, so writing
		// the binding moves arguments[1] and leaves arguments[0] holding the original argument.
		{"generator_arguments_map",
			`function* g(a, a) { var pre = String(a); a = "z"; yield pre + "|" + arguments[0] + "|" + arguments[1] }
			 String(g(1, 2).next().value)`, "2|1|z"},
		{"dynamic_function", `String(new Function("a", "a", "return a")(1, 2))`, "2"},

		// ── NEGATIVE rows: what must NOT change ──────────────────────────────────────────
		{"plain_function", `function f(a, a) { return a } String(f(1, 2))`, "2"},
		// UniqueFormalParameters: every method and accessor form, generator ones included.
		{"object_generator_method",
			`var r; try { r = String(eval("var o = {*m(a, a){}}; 1")) } catch (e) { r = "E:" + e.name } r`, "E:SyntaxError"},
		{"object_method",
			`var r; try { r = String(eval("var o = {m(a, a){}}; 1")) } catch (e) { r = "E:" + e.name } r`, "E:SyntaxError"},
		{"object_async_method",
			`var r; try { r = String(eval("var o = {async m(a, a){}}; 1")) } catch (e) { r = "E:" + e.name } r`, "E:SyntaxError"},
		{"class_method",
			`var r; try { r = String(eval("class C { m(a, a){} } 1")) } catch (e) { r = "E:" + e.name } r`, "E:SyntaxError"},
		{"class_generator_method",
			`var r; try { r = String(eval("class C { *m(a, a){} } 1")) } catch (e) { r = "E:" + e.name } r`, "E:SyntaxError"},
		{"arrow",
			`var r; try { r = String(eval("((a, a) => a)")) } catch (e) { r = "E:" + e.name } r`, "E:SyntaxError"},
		{"async_arrow",
			`var r; try { r = String(eval("(async (a, a) => a)")) } catch (e) { r = "E:" + e.name } r`, "E:SyntaxError"},
		// Strict-mode code, in any function form.
		{"strict_function",
			`var r; try { r = String(eval("'use strict'; function f(a, a){}")) } catch (e) { r = "E:" + e.name } r`,
			"E:SyntaxError"},
		{"strict_generator",
			`var r; try { r = String(eval("'use strict'; function* g(a, a){}")) } catch (e) { r = "E:" + e.name } r`,
			"E:SyntaxError"},
		// A class body is strict, so a generator DECLARED inside a method is still rejected.
		{"class_body_generator",
			`var r; try { r = String(eval("class C { m() { function* g(a, a) { yield a } return g(1,2).next().value } } String(new C().m())")) } catch (e) { r = "E:" + e.name } r`,
			"E:SyntaxError"},
		// A non-simple parameter list (a default or a rest) forbids duplicates in every mode.
		{"nonsimple_generator",
			`var r; try { r = String(eval("function* g(a, a = 1){}")) } catch (e) { r = "E:" + e.name } r`, "E:SyntaxError"},
		{"nonsimple_function",
			`var r; try { r = String(eval("function f(a, a = 1){}")) } catch (e) { r = "E:" + e.name } r`, "E:SyntaxError"},
		{"rest_generator",
			`var r; try { r = String(eval("function* g(a, a, ...b){}")) } catch (e) { r = "E:" + e.name } r`, "E:SyntaxError"},
	} {
		if got := evalStr(t, c.src); got != c.want {
			t.Errorf("%s: got %q, want %q", c.name, got, c.want)
		}
	}
}
