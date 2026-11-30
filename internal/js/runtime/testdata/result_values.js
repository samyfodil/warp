(function () {
var s = Symbol("s"), log = [];
var objs = [{}, {a: 1, b: 's', c: null, d: [1], e: undefined, f: 2.5, [s]: 2}, {1: 'x', a: 2, 0: 'y'}, {a: 1, get b() { log.push('g'); return 2; }, c: 3},
  Object.defineProperty({a: 1, c: 3}, 'b', {value: 2, enumerable: false}), (function (a) { a = 5; return arguments; })(1), new (class { #x = 1; a = 2; b = 3; })(),
  Object.create({p: 1}, {a: {value: 2, enumerable: true}}), Object.fromEntries(Array.from({length: 40}, function (_, i) { return ['k' + i, i]; })),
  {'': 1, 'x y': 2, 'ü': 3}, (function () { var o = {a: 1, b: 2, c: 3}; delete o.b; return o; })(), {a: -0, b: NaN, d: s}, [7, 8], 'str', Object.freeze({z: 26})];
var out = [];
for (var i = 0; i < 300; i++) {
  var row = [];
  for (var j = 0; j < objs.length; j++) {
    var v = Object.values(objs[j]), e = Object.entries(objs[j]);
    row.push(v.length + ':' + v.map(String).join(';') + '|' + e.map(function (p) { return Array.isArray(p) + p.length + String(p[0]) + '=' + String(p[1]); }).join(';')
      + '|' + (Object.getPrototypeOf(v) === Array.prototype) + (e.length ? Object.getPrototypeOf(e[0]) === Array.prototype : '') + Object.is(v[0], -0));
  }
  if (i === 0 || i === 299) out.push(row.join('\n'));
}
out.push(log.length);
try { Object.values(null); } catch (x) { out.push(x.name); }
try { Object.entries(); } catch (x) { out.push(x.name); }
var big = {}; for (var k = 0; k < 2000; k++) big['p' + k] = k;
out.push(Object.values(big).length, Object.entries(big)[1999].join());
return out.join('\n');
})()
