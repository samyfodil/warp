package runtime

import "testing"

// TestJSONStringifyDirect: JSON.stringify reads an untouched object's own data entries and a dense
// array's plain elements in place and skips the toJSON lookup when the prototypes have none -- and
// leaves both the moment anything may have run JS: getters that add a toJSON to Object.prototype,
// delete or change a later key, or grow the array; prototype and own toJSON methods; holes read
// through Array.prototype; index keys; symbol and non-enumerable keys; a String top value with each
// kind of replacer and space; wrappers, class instances, null-prototype objects, proxies, dates,
// cycles, indentation. The want is what node v26.0.0 prints.
func TestJSONStringifyDirect(t *testing.T) {
	runTierStringCases(t, []tierStringCase{{"stringify direct", `(function () {
var out = [];
out.push(JSON.stringify({a: 1, b: "two", c: [1, 2.5, -0, NaN, null, true], d: {e: "x", f: null, g: undefined, h: function () {}}}));
out.push(JSON.stringify({a: {b: 1}, get c() { Object.prototype.toJSON = function () { return "T"; }; return 2; }, d: {e: 3}, f: [4]}));
delete Object.prototype.toJSON;
out.push(JSON.stringify({a: 1, get b() { delete this.c; return 2; }, c: 3}));
out.push(JSON.stringify({get a() { this.b = 9; return 1; }, b: 2}));
var arr = [1, 2, 3]; Object.defineProperty(arr, 1, {get: function () { arr[2] = "x"; return 5; }, enumerable: true}); out.push(JSON.stringify(arr));
Array.prototype.toJSON = function () { return "A" + this.length; }; out.push(JSON.stringify({x: [1, 2], y: [[3]]})); delete Array.prototype.toJSON;
out.push(JSON.stringify([1, , 3])); Array.prototype[1] = "p"; out.push(JSON.stringify([1, , 3])); delete Array.prototype[1];
out.push(JSON.stringify({toJSON: function () { return 7; }}), JSON.stringify({a: {toJSON: function (k) { return k; }}}), JSON.stringify([{toJSON: function (k) { return typeof k + k; }}]));
out.push(JSON.stringify({1: "a", b: 2, 0: "z"}));
var o = {a: 1}; o[Symbol("s")] = 2; Object.defineProperty(o, "hid", {value: 3, enumerable: false}); out.push(JSON.stringify(o));
out.push(JSON.stringify("a\"b \ud800\n"), JSON.stringify("x", null, 2), JSON.stringify("x", function (k, v) { return v + "!"; }), JSON.stringify("x", ["a"]), JSON.stringify(""));
out.push(JSON.stringify(new String("s")), JSON.stringify({s: new String("w"), n: new Number(3)}));
class P { constructor() { this.x = 1; } } out.push(JSON.stringify(new P()), JSON.stringify([new P()]));
var nul = Object.create(null); nul.a = 1; out.push(JSON.stringify(nul));
out.push(JSON.stringify(new Proxy({a: 1, b: [2]}, {})), JSON.stringify(new Date(0)));
var c = {}; c.self = c; try { JSON.stringify(c); } catch (e) { out.push(e.constructor.name); }
var ca = [1]; ca.push(ca); try { JSON.stringify(ca); } catch (e) { out.push(e.constructor.name); }
out.push(JSON.stringify({a: [1, {b: 2}], c: "d"}, null, 2));
var big = []; for (var i = 0; i < 20; i++) big.push({i: i, s: "v" + i}); out.push(JSON.stringify(big).length);
var sh = [1, 2, 3]; sh.length = 5; out.push(JSON.stringify(sh));
var ext = [1, 2]; ext.toJSON = function () { return "own"; }; out.push(JSON.stringify([ext]));
var dyn = {a: 1}; dyn.b = 2; delete dyn.a; dyn.c = 3; dyn.a = 4; out.push(JSON.stringify(dyn));
var mut = {a: {toJSON: function () { mut.b = "changed"; return 1; }}, b: "orig"}; out.push(JSON.stringify(mut));
var ma = [{toJSON: function () { ma[1] = "changed"; ma.push("more"); return 0; }}, "orig"]; out.push(JSON.stringify(ma));
out.push(JSON.stringify({u: "é\u{1F600}", k: {"é": 1}}));
return out.join("\n");
})()`,
		`{"a":1,"b":"two","c":[1,2.5,0,null,null,true],"d":{"e":"x","f":null}}
{"a":{"b":1},"c":2,"d":"T","f":"T"}
{"a":1,"b":2}
{"a":1,"b":9}
[1,5,"x"]
{"x":"A2","y":"A1"}
[1,null,3]
[1,"p",3]
7
{"a":"a"}
["string0"]
{"0":"z","1":"a","b":2}
{"a":1}
"a\"b \ud800\n"
"x"
"x!"
"x"
""
"s"
{"s":"w","n":3}
{"x":1}
[{"x":1}]
{"a":1}
{"a":1,"b":[2]}
"1970-01-01T00:00:00.000Z"
TypeError
TypeError
{
  "a": [
    1,
    {
      "b": 2
    }
  ],
  "c": "d"
}
361
[1,2,3,null,null]
["own"]
{"b":2,"c":3,"a":4}
{"a":1,"b":"changed"}
[0,"changed"]
{"u":"é😀","k":{"é":1}}`}})
}
