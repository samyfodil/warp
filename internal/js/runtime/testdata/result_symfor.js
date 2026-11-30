(function () {
var first = [], out = [];
function text(cs) { return cs.join(''); }
var collide = Symbol.for(text(['q', 'a', 'k', 'p', 'f', 'o']));
var other = Symbol.for(text(['q', 'a', '3', 'r', 'j', 'a']));
var prefix = text(['a-long-registered-symbol-key-', 'prefix']), pre = Symbol.for(prefix);
out.push([collide === other, Symbol.keyFor(other), Symbol.keyFor(collide)].join());
for (var i = 0; i < 60; i++) first.push(Symbol.for('key' + i));
for (var r = 0; r < 300; r++) {
  var row = [];
  for (var i = 0; i < 60; i += 7) {
    var s = Symbol.for('key' + i);
    row.push((s === first[i]) + Symbol.keyFor(s) + String(s.description === 'key' + i));
  }
  var lit = Symbol.for('react.element');
  row.push(lit === Symbol.for('react.' + 'element'), Symbol.keyFor(lit), lit.toString());
  row.push(Symbol.for('0') === Symbol.for(0), Symbol.keyFor(Symbol.for(0)), Symbol.for() === Symbol.for('undefined'), Symbol.keyFor(Symbol.for()));
  row.push(Symbol.for('') === Symbol.for(''), JSON.stringify(Symbol.keyFor(Symbol.for(''))));
  row.push(Symbol.keyFor(Symbol('key1')), Symbol.keyFor(Symbol.iterator), Symbol.keyFor(Symbol.for('key1')));
  row.push(Symbol.for({toString: function () { return 'key2'; }}) === first[2]);
  row.push(Symbol.for(text(['q', 'a', '3', 'r', 'j', 'a'])) === other, Symbol.for(text(['q', 'a', 'k', 'p', 'f', 'o'])) === collide);
  var rope = prefix + '-tail-' + (r & 3);
  row.push(Symbol.for(rope) === pre, Symbol.keyFor(Symbol.for(rope)), Symbol.for(prefix + '') === pre, Symbol.for(prefix + (r & 3)) === pre);
  [1, 'key1', undefined, {}].forEach(function (v) {
    try { Symbol.keyFor(v); row.push('ok'); } catch (e) { row.push(e.name + ':' + e.message); }
  });
  try { Symbol.for(Symbol('x')); row.push('ok'); } catch (e) { row.push(e.name); }
  try { Symbol.keyFor(s); row.push(String(Symbol.keyFor())); } catch (e) { row.push(e.name + ':' + e.message); }
  var u = Symbol.for('key5'); u = Symbol.for();
  row.push(u === Symbol.for('undefined'));
  try { u = Symbol.keyFor(first[3]); u = Symbol.keyFor(); row.push(u); } catch (e) { row.push(e.name); }
  if (r === 0 || r === 299) out.push(row.join());
}
return out.join('\n');
})()
