(function () {
// Sloppy functions are left out: their own caller and arguments are warp's (an allowed extension), not V8's.
function strictFn() { 'use strict'; return function f(a, b) {}; }
class P { #x = 1; a = 2; static #s = 3; get #g() { return 1; } }
var s = Symbol("s"), t = Symbol.for("t");
function big() { var o = {}; for (var i = 0; i < 40; i++) o['k' + i] = i; o[s] = 1; return o; }
function make() {
  return [{}, {a: 1, b: 2}, {[s]: 1, z: 2, [t]: 3, y: 4}, {a: 1, get g() { return 1; }, set h(v) {}},
    Object.defineProperty({a: 1}, 'hidden', {value: 2}), {2: 'x', 1: 'y', b: 1, a: 2}, {b: 1, 10: 2},
    (function () { var o = {a: 1, b: 2, c: 3}; delete o.b; o.d = 4; return o; })(), new P(), Object.create({p: 1, [s]: 2}),
    Object.freeze({f: 1, [s]: 2}), big(), [1, 2], strictFn(), (function () { return arguments; })(1, 2),
    new Map(), 'ab', 7, true, s];
}
function show(k) { return k.map(String).join(' '); }
function run(f) { try { return show(f()); } catch (e) { return e.name; } }
var out = [];
for (var i = 0; i < 300; i++) {
  var row = [];
  make().forEach(function (o) {
    row.push(run(function () { return Object.getOwnPropertyNames(o); }) + '|' + run(function () { return Object.getOwnPropertySymbols(o); }) +
      '|' + run(function () { return Reflect.ownKeys(o); }));
  });
  var bad = [];
  [undefined, null].forEach(function (v) {
    bad.push(run(function () { return Object.getOwnPropertyNames(v); }), run(function () { return Object.getOwnPropertySymbols(v); }),
      run(function () { return Reflect.ownKeys(v); }));
  });
  bad.push(run(function () { return Object.getOwnPropertyNames(); }), run(function () { return Reflect.ownKeys(); }));
  bad.push(run(function () { Object.getOwnPropertyNames({x: 1}); return Object.getOwnPropertyNames(); }),
    run(function () { Object.getOwnPropertySymbols({[s]: 1}); return Object.getOwnPropertySymbols(); }),
    run(function () { Reflect.ownKeys({x: 1}); return Reflect.ownKeys(); }));
  row.push(bad.join());
  var names = Object.getOwnPropertyNames({q: 1});
  names.push('w');
  row.push(names.join() + Array.isArray(names) + names.length);
  if (i === 0 || i === 299) out.push(row.join('\n'));
}
for (var i = 0; i < 300; i++) {
  var row = [];
  [{}, {a: 1}, Object.freeze({b: 1}), [1], strictFn(), new P()].forEach(function (o) {
    var r = Reflect.preventExtensions(o);
    o.added = 1;
    row.push(r + '' + Object.isExtensible(o) + ('added' in o) + Reflect.ownKeys(o).length);
  });
  [1, 's', null, undefined].forEach(function (v) {
    try { Reflect.preventExtensions(v); row.push('ok'); } catch (e) { row.push(e.name + ':' + e.message); }
  });
  try { Reflect.preventExtensions(); } catch (e) { row.push(e.name); }
  [Object.preventExtensions, Object.seal, Object.freeze, Reflect.preventExtensions].forEach(function (lock) {
    var F = function () { this.v = 1; };
    lock(F);
    var d = Object.getOwnPropertyDescriptor(F, 'prototype');
    row.push(typeof F.prototype + (new F() instanceof F) + d.writable + d.configurable + (F.prototype.constructor === F));
  });
  if (i === 0 || i === 299) out.push(row.join());
}
function add(o) { o.added = 1; return 'added' in o; }
var shaped = [];
[Reflect.preventExtensions, Object.preventExtensions, Object.seal, Object.freeze].forEach(function (lock) {
  for (var i = 0; i < 300; i++) add({m: 1, n: 2});
  var o = {m: 1, n: 2};
  lock(o);
  shaped.push(add(o), Object.keys(o).join(''));
});
out.push(shaped.join());
return out.join('\n');
})()
