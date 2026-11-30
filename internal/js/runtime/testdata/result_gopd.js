(function () {
var log = [];
var s = Symbol("s"), g = function () { return 1; }, st = function (v) {};
var objs = [{a: 1, b: "x"}, {get a() { return 2; }, set b(v) {}}, Object.freeze({a: 1, b: null}), Object.defineProperty({b: 0}, "a", {get: g, set: st}),
  {[s]: 1, a: -0, b: 2n}, Object.create(null, {a: {value: 3, enumerable: true}, b: {value: 4, writable: true}}), (function () { var o = {a: 1, b: 2, c: 3}; delete o.b; return o; })()];
var keys = ["a", "b", s, "c", "z"], out = [];
["value", "writable", "get", "set", "enumerable", "configurable"].forEach(function (k) {
  var d = Object.create(null);
  d.set = function (v) { log.push(k); };
  d.configurable = true;
  Object.defineProperty(Object.prototype, k, d);
});
function show(d) {
  if (d === undefined) return "u";
  var own = Object.getOwnPropertyNames(d).join("|");
  var v = Object.getOwnPropertyDescriptor(d, "value"), gg = Object.getOwnPropertyDescriptor(d, "get");
  return own + ":" + (v ? String(v.value) + (Object.is(v.value, -0) ? "(-0)" : "") : "") + (gg ? (gg.value === g ? "G" : String(gg.value)) : "") + ":" + Object.values(d).filter(function (x) { return typeof x === "boolean"; }).join("") + ":" + (Object.getPrototypeOf(d) === Object.prototype);
}
for (var i = 0; i < 400; i++) {
  for (var j = 0; j < objs.length; j++) {
    for (var k = 0; k < keys.length; k++) {
      var d = Object.getOwnPropertyDescriptor(objs[j], keys[k]);
      if (i === 0 || i === 399) out.push(j + "." + String(keys[k]) + "=" + show(d));
    }
  }
}
["value", "writable", "get", "set", "enumerable", "configurable"].forEach(function (k) { delete Object.prototype[k]; });
out.push(log.length);
return out.join("\n");
})()
