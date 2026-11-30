(function () {
var keys = ['value', 'done', 'writable', 'enumerable', 'configurable', 'get', 'set', 'read', 'written'], log = [];
keys.forEach(function (k) { Object.defineProperty(Object.prototype, k, {__proto__: null, set: function () { log.push(k); }, get: function () { return 'inherited'; }, configurable: true}); });
function* g() { yield 1; }
var out = [];
for (var i = 0; i < 300; i++) {
  var it = g(), r = it.next(), e = it.next();
  var d = Object.getOwnPropertyDescriptors({a: 1, get b() { return 2; }});
  var row = [Object.keys(r).join(), r.value, r.done, Object.keys(e).join(), e.value, e.done,
    Object.keys(d.a).join(), d.a.value, d.a.writable, Object.keys(d.b).join(), typeof d.b.get, d.b.set, log.length];
  if (i === 0 || i === 299) out.push(row.join('|'));
}
keys.forEach(function (k) { delete Object.prototype[k]; });
return out.join('\n');
})()
