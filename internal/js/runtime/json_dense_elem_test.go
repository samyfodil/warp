package runtime

import "testing"

// TestJSONDenseElemFastPaths: the JSON fast paths that read or write an array element in place
// (plainDenseElem) leave every element that is not a plain slot below length and capacity to the
// generic path: a reviver that empties an array and regrows its length past the capacity, holes that
// inherit an index from Object.prototype, and an accessor element. The want is what node v26.0.0
// prints.
func TestJSONDenseElemFastPaths(t *testing.T) {
	runTierStringCases(t, []tierStringCase{{"dense", `(function () {
var out = [];
out.push(JSON.stringify(JSON.parse('[1,2,3,4]', function (k, v) { if (k === "0") { this.length = 0; this.length = 4; } return typeof v === "number" ? v * 2 : v; })));
out.push(JSON.stringify(JSON.parse('{"a":[1,2,3,4]}', function (k, v) { if (k === "0") { this.length = 0; this.length = 4; this[3] = 9; } return typeof v === "number" ? v * 2 : v; })));
var a = [1, 2, 3, 4]; a.length = 0; a.length = 4; a[2] = 5; out.push(JSON.stringify(a), JSON.stringify(a, function (k, v) { return v; }));
var b = [1, , 3]; Object.prototype[1] = "proto"; out.push(JSON.stringify(b)); delete Object.prototype[1];
var c = [1, 2]; Object.defineProperty(c, "1", {get: function () { return "got"; }, enumerable: true}); out.push(JSON.stringify(c));
return out.join("\n");
})()`,
		`[2,null,null,null]
{"a":[2,null,null,18]}
[null,null,5,null]
[null,null,5,null]
[1,"proto",3]
[1,"got"]`}})
}
