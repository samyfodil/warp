(function () {
var out = [];
function show(r) { return r === undefined ? 'u' : JSON.stringify(r.value === undefined ? 'U' : r.value) + (r.done ? '!' : '') + Object.keys(r).join('') ; }
function drain(it, n) { var s = []; for (var k = 0; k < n; k++) s.push(show(it.next())); return s.join(' '); }
var holey = [0, , 2], proto = Object.setPrototypeOf([0, , 2], {1: 'p'}), named = Object.assign([0, , 2], {q: 1});
var shrink = [1, 2, 3, 4];
var res = [];
for (var r = 0; r < 300; r++) {
  var row = [];
  row.push(drain([1, 'b', null].values(), 5), drain([1, 2].keys(), 4), drain(['x', 1.5, {}].entries(), 4));
  row.push(drain(holey.values(), 4), drain(Array.prototype.values.call(proto), 4), drain(named.entries(), 4), drain([1.5, -0, NaN].values(), 4));
  var it = shrink.values(); it.next(); shrink.length = 1; row.push(drain(it, 2)); shrink.length = 4; shrink[1] = 2; shrink[2] = 3; shrink[3] = 4;
  var gi = Object.defineProperty([1, 2], 0, {get: function () { return 'g' + r % 2; }}).values();
  row.push(drain(gi, 3), drain(new Uint8Array([4, 5]).values(), 3), drain(Array.prototype.values.call({length: 2, 0: 'a'}), 3));
  var arr = Array.from({length: 40}, function (_, i) { return i * (r % 2 + 1); });
  var sum = 0, ai = arr.values();
  for (var s = ai.next(); !s.done; s = ai.next()) sum += s.value;
  row.push(sum);
  var e = [7, 8].entries(), p = e.next().value; row.push(Array.isArray(p), p.length, p.join('|'));
  try { [].values().next.call({}); } catch (x) { row.push(x.constructor.name); }
  var re = r % 2 ? /a\/b/dgimsuy : new RegExp('x[\\/]', 'v');
  row.push(re.global, re.ignoreCase, re.multiline, re.dotAll, re.unicode, re.sticky, re.hasIndices, re.unicodeSets, re.source, re.flags);
  row.push(/é😀/u.source, new RegExp('').source, new RegExp('a\nb').source, new RegExp(' ').source, /plain/.source);
  try { Object.getOwnPropertyDescriptor(RegExp.prototype, 'global').get.call({}); } catch (x) { row.push(x.constructor.name); }
  row.push(Object.getOwnPropertyDescriptor(RegExp.prototype, 'sticky').get.call(RegExp.prototype), RegExp.prototype.source);
  row.push(Array[Symbol.species] === Array, Map[Symbol.species] === Map, Set[Symbol.species] === Set, Promise[Symbol.species] === Promise,
    RegExp[Symbol.species] === RegExp, ArrayBuffer[Symbol.species] === ArrayBuffer, SharedArrayBuffer[Symbol.species] === SharedArrayBuffer,
    Object.getPrototypeOf(Int8Array)[Symbol.species] === Object.getPrototypeOf(Int8Array));
  var sp = Object.getOwnPropertyDescriptor(Array, Symbol.species).get;
  row.push(sp.call(7), sp.call('s'), sp.call(undefined) === undefined, sp.name, sp.length);
  var ip = Object.getPrototypeOf(Object.getPrototypeOf([].values()));
  row.push(ip[Symbol.iterator].call(5), ip[Symbol.iterator].name);
  row.push(Atomics.pause(), Atomics.pause(3), Atomics.pause(-2), Atomics.pause(2 ** 60));
  for (var bad of [1.5, NaN, Infinity, '1', null, 1n]) { try { Atomics.pause(bad); row.push('ok'); } catch (x) { row.push(x.constructor.name); } }
  res.push(row.join(','));
}
out.push(res[0], res[1], res[299] === res[1], res[298] === res[0]);
return out.join('\n');
})()
