package runtime

import (
	"testing"

	"github.com/samyfodil/warp/internal/mem"
)

// TestJSON exercises JSON.parse and JSON.stringify end to end. Each case is a JS expression that
// evaluates to 1 on success (string comparisons inside JS keep the Go side simple).
func TestJSON(t *testing.T) {
	cases := []struct {
		name string
		src  string
	}{
		// stringify — scalars
		{"number", `JSON.stringify(42) === "42" ? 1 : 0`},
		{"string", `JSON.stringify("hi\n") === "\"hi\\n\"" ? 1 : 0`},
		{"bool", `JSON.stringify(true) === "true" ? 1 : 0`},
		{"null", `JSON.stringify(null) === "null" ? 1 : 0`},
		{"undefined omitted", `JSON.stringify(undefined) === undefined ? 1 : 0`},
		{"NaN to null", `JSON.stringify(NaN) === "null" ? 1 : 0`},
		// stringify — structures
		{"array", `JSON.stringify([1,2,3]) === "[1,2,3]" ? 1 : 0`},
		{"object", `JSON.stringify({a:1,b:2}) === '{"a":1,"b":2}' ? 1 : 0`},
		{"nested", `JSON.stringify({a:[1,{b:2}]}) === '{"a":[1,{"b":2}]}' ? 1 : 0`},
		{"undefined member dropped", `JSON.stringify({a:1,b:undefined,c:3}) === '{"a":1,"c":3}' ? 1 : 0`},
		{"undefined array elem to null", `JSON.stringify([1,undefined,3]) === "[1,null,3]" ? 1 : 0`},
		{"function dropped", `JSON.stringify({a:1,f:function(){}}) === '{"a":1}' ? 1 : 0`},
		// stringify — gap
		{"indent number", `JSON.stringify({a:1}, null, 2) === '{\n  "a": 1\n}' ? 1 : 0`},
		{"indent string", `JSON.stringify([1], null, "\t") === '[\n\t1\n]' ? 1 : 0`},
		// stringify — replacer
		{"replacer array", `JSON.stringify({a:1,b:2,c:3}, ["a","c"]) === '{"a":1,"c":3}' ? 1 : 0`},
		{"replacer fn", `JSON.stringify({a:1,b:2}, function(k,v){ return typeof v==="number" ? v*10 : v; }) === '{"a":10,"b":20}' ? 1 : 0`},
		// stringify — toJSON
		{"toJSON", `JSON.stringify({toJSON:function(){ return "x"; }}) === '"x"' ? 1 : 0`},
		// stringify — wrappers
		{"number wrapper", `JSON.stringify(new Number(5)) === "5" ? 1 : 0`},
		{"string wrapper", `JSON.stringify(new String("a")) === '"a"' ? 1 : 0`},
		// stringify — cycle
		{"cycle throws", `var o={}; o.self=o; var r=0; try { JSON.stringify(o); } catch(e){ r = e instanceof TypeError ? 1 : 0; } r`},

		// parse — scalars
		{"parse number", `JSON.parse("42") === 42 ? 1 : 0`},
		{"parse negative exp", `JSON.parse("-1.5e2") === -150 ? 1 : 0`},
		{"parse string", `JSON.parse("\"a\\nb\"") === "a\nb" ? 1 : 0`},
		{"parse true", `JSON.parse("true") === true ? 1 : 0`},
		{"parse null", `JSON.parse(" null ") === null ? 1 : 0`},
		{"parse unicode escape", `JSON.parse('"\\u0041"') === "A" ? 1 : 0`},
		// parse — structures
		{"parse array", `var a=JSON.parse("[1,2,3]"); a.length===3 && a[2]===3 ? 1 : 0`},
		{"parse object", `var o=JSON.parse('{"a":1,"b":[2,3]}'); o.a===1 && o.b[1]===3 ? 1 : 0`},
		{"parse empty", `var o=JSON.parse("{}"); Object.keys(o).length===0 ? 1 : 0`},
		{"key order preserved", `Object.keys(JSON.parse('{"b":1,"a":2,"c":3}')).join("") === "bac" ? 1 : 0`},
		{"duplicate key last wins", `JSON.parse('{"a":1,"a":2}').a === 2 ? 1 : 0`},
		// parse — reviver
		{"reviver transforms", `JSON.parse("[1,2,3]", function(k,v){ return typeof v==="number" ? v*2 : v; })[1] === 4 ? 1 : 0`},
		{"reviver deletes", `var o=JSON.parse('{"a":1,"b":2}', function(k,v){ return k==="b" ? undefined : v; }); ("b" in o) ? 0 : 1`},
		// parse — errors
		{"trailing garbage throws", `var r=0; try { JSON.parse("1 2"); } catch(e){ r = e instanceof SyntaxError ? 1 : 0; } r`},
		{"leading zero throws", `var r=0; try { JSON.parse("01"); } catch(e){ r = e instanceof SyntaxError ? 1 : 0; } r`},
		{"single quotes throw", `var r=0; try { JSON.parse("'a'"); } catch(e){ r = e instanceof SyntaxError ? 1 : 0; } r`},
		{"unterminated throws", `var r=0; try { JSON.parse('"abc'); } catch(e){ r = e instanceof SyntaxError ? 1 : 0; } r`},

		// roundtrip
		{"roundtrip", `JSON.stringify(JSON.parse('{"x":[1,2,{"y":3}],"z":"w"}')) === '{"x":[1,2,{"y":3}],"z":"w"}' ? 1 : 0`},
		// metadata
		{"stringify length", `JSON.stringify.length === 3 ? 1 : 0`},
		{"parse length", `JSON.parse.length === 2 ? 1 : 0`},
		{"toStringTag", `JSON[Symbol.toStringTag] === "JSON" ? 1 : 0`},
		// Object.prototype.toString tags (the @@toStringTag + builtin-tag path)
		{"toString JSON", `Object.prototype.toString.call(JSON) === "[object JSON]" ? 1 : 0`},
		{"toString function", `Object.prototype.toString.call(JSON.parse) === "[object Function]" ? 1 : 0`},
		{"toString array", `Object.prototype.toString.call([]) === "[object Array]" ? 1 : 0`},
		{"toString object", `Object.prototype.toString.call({}) === "[object Object]" ? 1 : 0`},
		{"toString number prim", `Object.prototype.toString.call(1) === "[object Number]" ? 1 : 0`},
		{"toString null", `Object.prototype.toString.call(null) === "[object Null]" ? 1 : 0`},
		{"toString undefined", `Object.prototype.toString.call(undefined) === "[object Undefined]" ? 1 : 0`},
		// WTF-8 surrogate preservation: storage -> length/charCodeAt/iteration -> stringify
		{"lone surrogate stringify", `JSON.stringify("\uD834") === "\"\\ud834\"" ? 1 : 0`},
		{"valid pair stringify", `JSON.stringify("𝌆") === '"\u{1D306}"' ? 1 : 0`},
		{"lone surrogate length", `"\uD834".length === 1 ? 1 : 0`},
		{"pair length", `"𝌆".length === 2 ? 1 : 0`},
		{"charCodeAt surrogate", `"𝌆".charCodeAt(0) === 0xD834 && "𝌆".charCodeAt(1) === 0xDF06 ? 1 : 0`},
		{"charAt lone", `"a\uD834b".charCodeAt(1) === 0xD834 ? 1 : 0`},
		{"code-point iteration", `[..."𝌆"].length === 1 ? 1 : 0`},
		{"lone in iteration", `[..."𝌆\uD834"].length === 2 ? 1 : 0`},
		{"parse-stringify surrogate roundtrip", `JSON.stringify(JSON.parse('"\\uD834"')) === "\"\\ud834\"" ? 1 : 0`},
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
			wantNumber(t, tc.src, got, 1)
		})
	}
}
