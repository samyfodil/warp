package runtime

import "testing"

// TestJSONParseReviverRecords: the reviver's parse records (json-parse-with-source) on the VM's
// stacks: an escaped key beside an escaped value, a duplicate key (the last wins), sources of -0,
// 1e400 and an escaped string, a container's none, keys the reviver deleted and added, an index past
// the interned-key cache, a JSON.parse inside the reviver stacking its records above, and a value the
// reviver changed ahead of its visit losing its source. The `want` is what node v26.0.0 prints.
func TestJSONParseReviverRecords(t *testing.T) {
	runTierStringCases(t, []tierStringCase{{"records", `(function(){
var out = [];
var txt = '{"a\\u0062":"x\\ny","dup":1,"dup":2,"n":[-0,1e400,0.5,"q\\"r"],"o":{"k":true,"z":null},"big":[' + Array.from({length: 1100}, (_, i) => i).join() + ']}';
var r = JSON.parse(txt, function (k, v, ctx) {
  if (k === "1099" || k === "0" || k === "n" || k === "k" || k === "z" || k === "ab" || k === "dup" || k === "3")
    out.push(k + "=" + (ctx && ctx.source !== undefined ? ctx.source : "-"));
  if (k === "o") { this.n = 7; }
  if (k === "k") { var inner = JSON.parse('{"p":[1,"\\u0041"]}', function (k2, v2, c2) { return k2 === "1" ? c2.source + "!" : v2; }); out.push("inner " + JSON.stringify(inner)); this.added = 1; delete this.z; }
  if (k === "added") out.push("added seen");
  if (k === "big") return v.length;
  return v;
});
out.push(JSON.stringify(r));
var fwd = JSON.parse('[1,2]', function (k, v, ctx) { if (k === "0") this[1] = 2; if (k !== "") out.push(k + ":" + (ctx.source === undefined ? "-" : ctx.source)); return v; });
var fwd2 = JSON.parse('[1,2]', function (k, v, ctx) { if (k === "0") this[1] = 3; if (k !== "") out.push(k + ":" + (ctx.source === undefined ? "-" : ctx.source)); return v; });
return out.join(" | ");
})()`,
		`ab="x\ny" | dup=2 | 0=-0 | 3="q\"r" | n=- | k=true | inner {"p":[1,"\"\\u0041\"!"]} | z=- | 0=0 | 3=3 | 1099=1099 | {"ab":"x\ny","dup":2,"n":7,"o":{"k":true,"added":1},"big":1100} | 0:1 | 1:2 | 0:1 | 1:-`}})
}

// TestJSONParseReviverContextSeen: a reviver that cannot observe its third argument gets no context
// built (argUnseen), and every one that can still sees it: through arguments, a rest parameter, a
// declared parameter, or a direct eval. The `want` is what node v26 prints.
func TestJSONParseReviverContextSeen(t *testing.T) {
	runTierStringCases(t, []tierStringCase{{"seen", `(function(){
"use strict";
var out = [];
JSON.parse('{"a":1}', function (k, v) { out.push(k + ":" + arguments.length + typeof arguments[2]); return v; });
JSON.parse('{"a":1}', function (k, v, ...r) { out.push(k + ":" + r.length + typeof r[0]); return v; });
JSON.parse('{"a":1}', function (k, v) { out.push(k + ":" + typeof v); return v; });
JSON.parse('{"a":1}', function (k, v, c) { out.push(k + ":" + (c.source === undefined ? "-" : c.source)); return v; });
JSON.parse('{"a":1}', function (k, v) { out.push(k + ":" + eval("typeof arguments[2]")); return v; });
JSON.parse('{"a":[2]}', (k, v) => { out.push(k + ":" + JSON.stringify(v)); return v; });
return out.join(" | ");
})()`,
		`a:3object | :3object | a:1object | :1object | a:number | :object | a:1 | :- | a:object | :object | 0:2 | a:[2] | :{"a":[2]}`}})
}
