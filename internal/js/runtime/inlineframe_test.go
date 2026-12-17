package runtime

import "testing"

// TestInlinedCalls: a call the compiler inlined with its frame kept (bytecode.InlineRun.Framed) is a
// frame of its own to the CallSite API, to Error.captureStackTrace, and to the legacy caller and
// arguments of what its body calls, sloppy or strict, against node (node testdata/inlined_calls.js).
// The method, getter and trace lines are calls the compiler does not inline, for comparison.
//
// Ablate: skip the r.Framed block in emitInlined (call's getFunction fails, caller and callerGetter go
// false, arguments null, capture finds no frame); give an inlined frame the strictness of the function
// it runs in, in frameFnStrict (strictOuter's sloppy callee hides its function and receiver).
func TestInlinedCalls(t *testing.T) { checkNodeFixture(t, "inlined_calls") }

// TestInlinedFrames: a trace shows the frames of calls that never ran as calls, as V8's do: an
// Array.prototype method the compiler ran in place ("at Array.map (<anonymous>)" between the callback
// and its caller, the caller at the position of its call), a spliced callback's frame, String(x) and
// Number(x) folded to their conversions, the ArrayIterator a for-of or a destructuring over an array
// never made, and a generator's step ("at gen.next (<anonymous>)") however it was resumed, with the
// builtin that resumed it through next under it. A builtin V8 shows no frame for (Error, next) leaves
// the builtin that called it on top; Array.isArray folded to its predicate still shows its frame over
// a revoked proxy's throw. The want is node 26's output.
//
// Ablate: return emit(f) at the top of emitInlined (the inlined-call lines fail); return false from
// genStepFrame (the generator lines fail); have pushHostAct push the call of a builtin without a frame
// too (map-cb, filter and the other lines that make an Error show "new Error" on top); leave out
// predUnary's real call for a proxy (the isArray-revoked lines lose Array.isArray on bytecode).
func TestInlinedFrames(t *testing.T) {
	const src = `(() => {
  const out = [];
  const fr = (e) => e.stack.split('\n').slice(1, 4).map((l) => l.trim().slice(3).replace(/\(?[^ ()]*:(\d+):(\d+)\)?$/, '$1:$2')).join(' | ');
  const t = (label, f) => { try { f(); out.push(label + ' -> none'); } catch (e) { out.push(label + ' -> ' + fr(e)); } };
  function g0() { throw new Error('g'); }
  function* gen() { throw new Error('gen'); }
  t('map-cb', () => [1].map(function cb() { throw new Error('x'); }));
  t('map-arrow', () => [1].map((x) => x.a.b));
  t('forEach-decl', () => { function each() { throw new Error('e'); } [1].forEach(each); });
  t('reduce-empty', () => [].reduce((a) => a));
  t('map-notfn', () => [1].map(5));
  t('nested', () => [[1]].map((a) => a.map((b) => b.c.d)));
  t('map-call', () => [1].map((x) => g0(x)));
  t('filter', () => [1].filter(function f2() { throw new Error('f'); }));
  t('String', () => String({ toString() { throw new Error('s'); } }));
  t('String-len', () => String({ toString() { throw new Error('l'); } }).length);
  t('Number', () => Number({ valueOf() { throw new Error('n'); } }));
  t('forof-gen', () => { for (const x of gen()) ; });
  t('spread-gen', () => [...gen()]);
  t('next-gen', () => { const it = gen(); it.next(); });
  t('from-gen', () => Array.from(gen()));
  t('destr-gen', () => { const [a] = gen(); });
  t('forof-getter', () => { const a = [1]; Object.defineProperty(a, 0, { get() { throw new Error('ag'); } }); for (const x of a) ; });
  t('destr-getter', () => { const a = [1]; Object.defineProperty(a, 0, { get() { throw new Error('dg'); } }); const [q] = a; });
  t('map-Error', () => { throw [1].map(Error)[0]; });
  t('iter-nonobj', () => { for (const x of { [Symbol.iterator]() { return { next() { return 1; } }; } }) ; });
  t('isArray-revoked', () => { const { proxy, revoke } = Proxy.revocable([], {}); revoke(); Array.isArray(proxy); });
  t('isArray-revoked-deep', () => { const { proxy, revoke } = Proxy.revocable([], {}); revoke(); Array.isArray(new Proxy(proxy, {})); });
  const o = Error.prepareStackTrace;
  Error.prepareStackTrace = (_, s) => s;
  let cs;
  try { [1].map((x) => x.a.b); } catch (e) { cs = e.stack; }
  Error.prepareStackTrace = o;
  out.push('cs -> ' + cs.slice(0, 2).map((c) => [c.getTypeName(), c.getMethodName(), c.getFunctionName(), c.isToplevel(), typeof c.getThis(), c.isNative()].join(',')).join(' | '));
  return out.join('\n');
})()`
	const want = `map-cb -> cb 7:51 | Array.map (<anonymous>) | 7:25
map-arrow -> 8:43 | Array.map (<anonymous>) | 8:28
forEach-decl -> each 9:53 | Array.forEach (<anonymous>) | 9:75
reduce-empty -> Array.reduce (<anonymous>) | 10:30 | t 4:35
map-notfn -> Array.map (<anonymous>) | 11:28 | t 4:35
nested -> 12:55 | Array.map (<anonymous>) | 12:40
map-call -> g0 5:25 | 13:38 | Array.map (<anonymous>)
filter -> f2 14:54 | Array.filter (<anonymous>) | 14:25
String -> Object.toString 15:49 | String (<anonymous>) | 15:21
String-len -> Object.toString 16:53 | String (<anonymous>) | 16:25
Number -> Object.valueOf 17:48 | Number (<anonymous>) | 17:21
forof-gen -> gen 6:27 | gen.next (<anonymous>) | 18:37
spread-gen -> gen 6:27 | gen.next (<anonymous>) | 19:29
next-gen -> gen 6:27 | gen.next (<anonymous>) | 20:46
from-gen -> gen 6:27 | gen.next (<anonymous>) | Array.from (<anonymous>)
destr-gen -> gen 6:27 | gen.next (<anonymous>) | 22:33
forof-getter -> Array.get 23:88 | Array Iterator.next (<anonymous>) | 23:122
destr-getter -> Array.get 24:88 | Array Iterator.next (<anonymous>) | 24:118
map-Error -> Array.map (<anonymous>) | 25:36 | t 4:35
iter-nonobj -> 26:39 | t 4:35 | 26:3
isArray-revoked -> Array.isArray (<anonymous>) | 27:99 | t 4:35
isArray-revoked-deep -> Array.isArray (<anonymous>) | 28:104 | t 4:35
cs -> ,,,true,object,false | Array,map,map,false,undefined,false`
	bc, nat := runStringTiers(t, src)
	if d := lineDiff(want, bc); d != "" {
		t.Errorf("bytecode:%s", d)
	}
	if d := lineDiff(want, nat); d != "" {
		t.Errorf("native:%s", d)
	}
}
