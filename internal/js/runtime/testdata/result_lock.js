(function () {
class P { #x = 1; a = 2; bump() { this.#x++; return this.#x; } }
var s = Symbol("s");
function make() {
  return [{}, {a: 1, b: 's'}, {a: 1, get g() { return 1; }, set h(v) {}}, Object.defineProperty({a: 1}, 'b', {value: 2}), {[s]: 1, z: 2}, new P(),
    (function () { var o = {a: 1, b: 2}; delete o.a; return o; })(), Object.create({p: 1})];
}
function desc(o) {
  return Reflect.ownKeys(o).map(function (k) { var d = Object.getOwnPropertyDescriptor(o, k); return String(k) + ':' + ('value' in d ? 'v' : 'a') + (d.writable ? 'w' : '') + (d.enumerable ? 'e' : '') + (d.configurable ? 'c' : ''); }).join(' ');
}
var out = [];
for (var i = 0; i < 300; i++) {
  var row = [];
  [['pe', Object.preventExtensions], ['seal', Object.seal], ['freeze', Object.freeze]].forEach(function (m) {
    make().forEach(function (o) {
      var r = m[1](o);
      o.a = 9; o.added = 1; delete o.b;
      var strict = (function () { 'use strict'; try { o.a = 10; return 'ok'; } catch (e) { return e.name; } })();
      row.push(m[0] + (r === o) + Object.isExtensible(o) + Object.isSealed(o) + Object.isFrozen(o) + '|' + desc(o) + '|' + o.a + '|' + ('added' in o) + strict + (o instanceof P ? o.bump() : ''));
    });
  });
  if (i === 0 || i === 299) out.push(row.join('\n'));
}
var proto = {x: 1};
function mk() { var o = Object.create(proto); o.x = 2; o.y = 3; return o.x + ',' + o.y + ',' + Object.keys(o).join(''); }
var before = '';
for (var i = 0; i < 300; i++) before = mk();
Object.freeze(proto);
var after = '';
for (var i = 0; i < 300; i++) after = mk();
out.push(before + '/' + after);
function setTS(o) { o.toString = 1; o.valueOf = 2; return typeof o.toString + Object.keys(o).length; }
function strictSet() { 'use strict'; try { var q = {}; q.toString = 1; return 'ok' + Object.keys(q).length; } catch (e) { return e.name; } }
function reRun() { var re = /a/g; re.exec('aa'); return re.lastIndex + String(re.flags); }
function iter() { var t = 0; for (var x of [1, 2, 3]) t += x; for (var y of new Map([[1, 2]])) t += y[1]; return t; }
function thenOf() { return typeof Promise.resolve(1).then + typeof Promise.prototype.then; }
var w = [];
for (var i = 0; i < 300; i++) w[0] = setTS({}) + strictSet() + reRun() + iter() + thenOf();
[Promise.prototype, RegExp.prototype, Object.getPrototypeOf([][Symbol.iterator]()), Map.prototype, Object.prototype].forEach(function (p) {
  w.push(Object.freeze(p) === p, Object.isFrozen(p));
});
Promise.prototype.then = 1;
for (var i = 0; i < 300; i++) w[1] = setTS({}) + strictSet() + reRun() + iter() + thenOf();
out.push(w.join());
out.push([Object.freeze(1), Object.seal('s'), Object.preventExtensions(null), Object.freeze(), typeof Object.freeze(s)].map(String).join());
return out.join('\n');
})()
