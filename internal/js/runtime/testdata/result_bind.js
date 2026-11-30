(function () {
'use strict';
var out = [];
function own(f) {
  return Object.getOwnPropertyNames(f).map(function (k) {
    var d = Object.getOwnPropertyDescriptor(f, k);
    return k + ':' + (typeof d.value === 'number' || typeof d.value === 'string' ? JSON.stringify(d.value) : typeof d.value) + (d.writable ? 'w' : '') + (d.enumerable ? 'e' : '') + (d.configurable ? 'c' : '');
  }).join(' ');
}
function f3(a, b, c) { return [this === undefined ? 'u' : typeof this === 'object' && this !== null ? JSON.stringify(this) : String(this), a, b, c].join('/'); }
class A { constructor(x) { this.x = x; } static make() { return 'made'; } }
class B extends A {}
var hold = [];
[Math.max, JSON.parse, Array.prototype.map, Object.getOwnPropertyDescriptor(Object.prototype, '__proto__').get, Symbol.prototype[Symbol.toPrimitive],
  Object.getOwnPropertyDescriptor(Map.prototype, 'size').get, Proxy, Proxy.revocable, Function.prototype.bind, String.prototype.replace].forEach(function (f) {
  out.push(f.name + ' ' + Object.getOwnPropertyNames(f).join() + ' ' + Object.getOwnPropertyNames(f.bind()).join() + ' ' + f.bind(null, 1).length);
});
for (var r = 0; r < 400; r++) {
  var row = [];
  var b0 = f3.bind(), b1 = f3.bind({k: r & 3}), b2 = f3.bind(null, 'p'), b4 = f3.bind(1, 2, 3, 4, 5);
  row.push(b0(1, 2, 3), b1('a', 'b'), b2('q', 'r', 's'), b4(), b0.length, b1.length, b2.length, b4.length, b0.name, b4.name);
  row.push(own(b2), Object.getPrototypeOf(b2) === Function.prototype, 'prototype' in b2);
  var bb = b2.bind(7, 'z');
  row.push(bb('w'), bb.name, bb.length);
  var bc = B.bind(null, r);
  var o = new bc();
  row.push(o.x, o instanceof B, o instanceof bc, bc.make(), Object.getPrototypeOf(bc) === A, bc.name, bc.length);
  var anon = (function () { return function () { return this; }; })();
  row.push(JSON.stringify(anon.bind(r & 1).name), anon.bind(5)() === 5, anon.bind(r)() === r);
  var arrow = (x, y) => x + y;
  row.push(arrow.bind(null, r)(1), arrow.bind().length, arrow.bind(null, 1, 2, 3).length);
  [2.5, -3, Infinity, -Infinity, NaN, '3', 2 ** 31, 2 ** 31 - 1, 2 ** 53, -0, 0, 1].forEach(function (v) {
    var g = function g(a, b) {};
    Object.defineProperty(g, 'length', {value: v});
    var bg = g.bind(null, 1);
    row.push(String(bg.length) + Object.is(bg.length, -0) + bg.name);
  });
  [42, 'é', undefined, 'n'.repeat(r & 3) + 'm' + r, Symbol('s'), '', 'x'.repeat(100)].forEach(function (v) {
    var h = function h() {};
    Object.defineProperty(h, 'name', {value: v});
    row.push(JSON.stringify(h.bind().name));
  });
  var named = function n2() {};
  delete named.name;
  row.push(JSON.stringify(named.bind().name), own(named.bind()));
  var late = function late(a, b) {};
  delete late.name;
  late.x = 1;
  Object.defineProperty(late, 'name', {value: 'later'});
  row.push(late.bind(0, 1).name, late.bind(0, 1).length);
  row.push(Math.max.bind(null, 5)(3, r), Math.max.bind().name, Math.max.bind(null, 1).length);
  var px = new Proxy(function p(a) { return a; }, {});
  row.push(px.bind(null, 9)(), px.bind().name);
  var many = f3.bind.apply(f3, [null].concat(Array.from({length: 70}, function (_, i) { return i; })));
  var some = f3.bind.apply(f3, [null].concat(Array.from({length: 40}, function (_, i) { return 'v' + i; })));
  row.push(many(), many.length, some(), some.length);
  try { Function.prototype.bind.call({}, 1); row.push('ok'); } catch (e) { row.push(e.name + ':' + e.message); }
  var lg = function lg() {};
  Object.defineProperty(lg, 'length', {get: function () { row.push('getter'); return 3; }});
  row.push(lg.bind(null, 1).length);
  Object.setPrototypeOf(lg, null);
  row.push(Object.getPrototypeOf(Function.prototype.bind.call(lg)) === null);
  hold.push(f3.bind(hold, r, {r: r}, 'x' + r));
  if (hold.length > 50) hold.shift();
  if (r === 0 || r === 399) out.push(row.join());
}
out.push(hold.map(function (b) { return b().length; }).join());
return out.join('\n');
})()
