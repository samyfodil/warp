(function () {
class A {} class B extends A {}
var s = Symbol("s");
var objs = [{}, {a: 1, [s]: 2}, Object.freeze({a: 1}), Object.seal({a: 1}), Object.preventExtensions({a: 1}), Object.defineProperty({}, "h", {value: 1}),
  Object.preventExtensions(Object.defineProperty({}, "x", {value: 1, writable: true})), Object.freeze({get g() { return 1; }}), Object.create(null), [], [1], B,
  function () {}, new Proxy({a: 1}, {}), Object.create(Object.create({z: 1})), (function () { var o = {a: 1, b: 2}; delete o.a; return o; })(),
  Object.setPrototypeOf({a: 1}, new Proxy(function () {}, {})), Object.create(new Proxy({}, {getPrototypeOf() { return A.prototype; }})),
  Object.freeze(new (class { #x = 1; a = 2; })()), Object.seal(new (class { #y = 1; a = 2; get h() { return 1; } })())];
var out = [];
for (var i = 0; i < 300; i++) {
  var row = [];
  for (var j = 0; j < objs.length; j++) {
    var o = objs[j];
    row.push([Object.isExtensible(o), Reflect.isExtensible(o), Object.isSealed(o), Object.isFrozen(o), typeof Reflect.getPrototypeOf(o),
      Reflect.getPrototypeOf(o) === Object.getPrototypeOf(o), Object.prototype.isPrototypeOf.call(Object.prototype, o), A.isPrototypeOf(o),
      A.prototype.isPrototypeOf(o), Object.prototype.propertyIsEnumerable.call(o, "a"), Object.prototype.propertyIsEnumerable.call(o, s),
      Object.prototype.propertyIsEnumerable.call(o, "h"), Object.prototype.valueOf.call(o) === o,
      JSON.stringify(Reflect.getOwnPropertyDescriptor(o, "a")), JSON.stringify(Reflect.getOwnPropertyDescriptor(o, "h"))].join(","));
  }
  if (i === 0 || i === 299) out.push(row.join("\n"));
}
var mapped = (function (a) { a = 5; return arguments; })(1), md = [];
for (var i = 0; i < 300; i++) md = [JSON.stringify(Object.getOwnPropertyDescriptor(mapped, '0')), JSON.stringify(Reflect.getOwnPropertyDescriptor(mapped, '0')),
  Object.isFrozen(mapped), Object.prototype.propertyIsEnumerable.call(mapped, '0')];
out.push(md.join());
for (var v of [1, "s", null, undefined, Symbol()]) {
  out.push([Object.isExtensible(v), Object.isSealed(v), Object.isFrozen(v), Object.prototype.isPrototypeOf.call(Object.prototype, v)].join());
  try { out.push(typeof Object.prototype.valueOf.call(v)); } catch (e) { out.push(e.name); }
  for (var f of [Reflect.isExtensible, Reflect.getPrototypeOf, Reflect.getOwnPropertyDescriptor]) { try { f(v, "a"); out.push("no throw"); } catch (e) { out.push(e.name); } }
}
out.push(Reflect.getPrototypeOf(B) === A, typeof Reflect.getPrototypeOf(B));
return out.join("\n");
})()
