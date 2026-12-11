package runtime

import "testing"

// A sloppy function's own arguments and caller are V8's: data properties to reflection (non-writable,
// non-enumerable, non-configurable), before .prototype, whose value is read live; a write fails as a
// read-only one does, a delete fails, a redefine to the same state succeeds, __lookupGetter__ passes
// over them, an object inheriting from the function reads the function's, and a proxy over the
// function holds to the read-only invariants. The want is node's output.
func TestLegacyFunctionProperties(t *testing.T) {
	const src = `(() => {
  const r = (fn) => { try { return String(fn()); } catch (e) { return e.constructor.name + ':' + e.message; } };
  const d = (o, k) => JSON.stringify(Object.getOwnPropertyDescriptor(o, k), (k2, v) => typeof v === 'function' ? 'fn' : v);
  const f = function () {}; f.a = 1;
  const g0 = function () {};
  const o = Object.create(f);
  const strictFn = function () { 'use strict'; };
  return [
    Object.getOwnPropertyNames(f).join(), Object.getOwnPropertyNames(g0).join(), d(f, 'arguments'), d(f, 'caller'), f.caller, f.arguments,
    Reflect.ownKeys(function g() {}).join(), Object.getOwnPropertyNames(function* q() {}).join(), Object.getOwnPropertyNames(async function rr() {}).join(),
    Object.getOwnPropertyNames(class C {}).join(), Object.getOwnPropertyNames(strictFn).join(), Object.getOwnPropertyNames(() => 1).join(),
    r(() => { f.caller = 5; return f.caller; }), r(() => delete f.caller), Object.getOwnPropertyNames(f).join(),
    d(Function.prototype, 'caller'), r(() => strictFn.caller),
    r(() => o.caller), r(() => o.arguments), r(() => { o.caller = 5; return o.caller + ':' + Object.hasOwn(o, 'caller'); }),
    r(() => Reflect.set(o, 'caller', 1)), r(() => Reflect.set(f, 'caller', 1)), r(() => { 'use strict'; f.caller = 1; }), r(() => { 'use strict'; o.arguments = 1; }),
    r(() => Object.defineProperty(f, 'caller', { value: null }) === f), r(() => Object.defineProperty(f, 'caller', { value: 1 })),
    r(() => Object.defineProperty(f, 'arguments', { get() {} })), r(() => Object.defineProperty(f, 'caller', { writable: false, enumerable: false, configurable: false }) === f),
    r(() => Reflect.defineProperty(f, 'caller', { writable: true })), d(f, 'caller'),
    r(() => f.__lookupGetter__('caller') === Object.getOwnPropertyDescriptor(Function.prototype, 'caller').get), r(() => f.__lookupSetter__('arguments') === Object.getOwnPropertyDescriptor(Function.prototype, 'arguments').set),
    r(() => Object.isFrozen(Object.freeze(function () {}))), r(() => Object.isSealed(function () {})), r(() => { 'use strict'; delete f.caller; }),
    r(() => JSON.stringify(Object.getOwnPropertyDescriptors(f).arguments)),
    r(() => { function g(a) { return [g.caller === h, d(g, 'caller') === d(f, 'caller')]; } function h() { return g(1, 2); } return h().join(); }),
    r(() => Object.getOwnPropertyNames(new Function('a', 'return a')).join()),
    r(() => { const p = new Proxy(f, {}); return d(p, 'caller'); }),
    r(() => new Proxy(f, { get() { return 5; } }).caller), r(() => new Proxy(f, { get() { return null; } }).caller),
    r(() => { 'use strict'; new Proxy(f, { set() { return true; } }).caller = 7; return 'set ok'; }),
    r(() => { 'use strict'; new Proxy(f, { set() { return true; } }).caller = null; return 'set ok'; }),
    r(() => { const h2 = function () {}; Object.setPrototypeOf(strictFn, h2); return strictFn.caller; }),
    r(() => { const k = function () {}; k.x = 1; k.prototype; return Object.getOwnPropertyNames(k).join(); }),
    r(() => { const k = function () {}; for (const p in k) return p; return 'none'; }),
  ].join('\n');
})()`
	const want = `length,name,arguments,caller,prototype,a
length,name,arguments,caller,prototype
{"value":null,"writable":false,"enumerable":false,"configurable":false}
{"value":null,"writable":false,"enumerable":false,"configurable":false}


length,name,arguments,caller,prototype
length,name,prototype
length,name
length,name,prototype
length,name,prototype
length,name
null
false
length,name,arguments,caller,prototype,a
{"get":"fn","set":"fn","enumerable":false,"configurable":true}
TypeError:'caller', 'callee', and 'arguments' properties may not be accessed on strict mode functions or the arguments objects for calls to them
null
null
null:false
false
false
TypeError:Cannot assign to read only property 'caller' of function 'function () {}'
TypeError:Cannot assign to read only property 'arguments' of object '[object Object]'
true
TypeError:Cannot redefine property: caller
TypeError:Cannot redefine property: arguments
true
false
{"value":null,"writable":false,"enumerable":false,"configurable":false}
true
true
true
false
TypeError:Cannot delete property 'caller' of function () {}
{"value":null,"writable":false,"enumerable":false,"configurable":false}
true,false
length,name,arguments,caller,prototype
{"value":null,"writable":false,"enumerable":false,"configurable":false}
TypeError:'get' on proxy: property 'caller' is a read-only and non-configurable data property on the proxy target but the proxy did not return its actual value (expected 'null' but got '5')
null
TypeError:'set' on proxy: trap returned truish for property 'caller' which exists in the proxy target as a non-configurable and non-writable data property with a different value
set ok
null
length,name,arguments,caller,prototype,x
none`
	bc, nat := runStringTiers(t, src)
	if bc != want {
		t.Errorf("bytecode:\n got %s\nwant %s", bc, want)
	}
	if nat != want {
		t.Errorf("native:\n got %s\nwant %s", nat, want)
	}
}

// The legacy caller stays live: read through an object inheriting from the running function, in its
// descriptor, and after a redefine to its own state.
func TestLegacyCallerLive(t *testing.T) {
	const src = `(() => {
  const out = [];
  function g() { const o = Object.create(g); return [o.caller === h, Object.getOwnPropertyDescriptor(g, 'caller').value === h]; }
  function h() { return g(); }
  out.push(h().join());
  function k() { return k.caller === m; }
  Object.defineProperty(k, 'caller', { value: null });
  Object.defineProperty(k, 'arguments', { writable: false });
  function m() { return k(); }
  out.push(m(), Object.getOwnPropertyNames(k).join());
  return out.join(' | ');
})()`
	const want = `true,true | true | length,name,arguments,caller,prototype`
	bc, nat := runStringTiers(t, src)
	if bc != want {
		t.Errorf("bytecode:\n got %s\nwant %s", bc, want)
	}
	if nat != want {
		t.Errorf("native:\n got %s\nwant %s", nat, want)
	}
}

// Two closures of one function share its code but not their activations: while one runs, the other
// has no caller, named or not, called directly, by apply, from a getter or a builtin's callback,
// nested in each other, and once the calls are hot. node's answers.
func TestLegacyCallerClosureIdentity(t *testing.T) {
	const src = `(() => {
  const out = [];
  const name = (f) => f === null ? 'null' : (f.name || 'anon');
  for (const mk of [() => function inner(x, k) { return k(x); }, () => function (x, k) { return k(x); }]) {
    const f1 = mk(), f2 = mk();
    const rec = (tag) => () => { out.push(tag + ':' + name(f1.caller) + ',' + name(f2.caller)); return 0; };
    function direct() { return f1(1, rec('direct')); }
    function viaApply() { return f1.apply(null, [1, rec('apply')]); }
    function viaGetter() { const o = {}; Object.defineProperty(o, 'x', { get() { return f1(1, rec('getter')); } }); return o.x; }
    function viaMap() { return [1].map((v) => f1(v, rec('map'))); }
    function nested() { return f1(1, () => f2(2, rec('nested'))); }
    for (const run of [direct, viaApply, viaGetter, viaMap, nested]) run();
    const before = out.length;
    for (let i = 0; i < 300; i++) { direct(); nested(); }
    out.push('hot:' + out.slice(-2).join('/'));
    out.splice(before, out.length - before - 1);
  }
  return out.join(' ');
})()`
	const want = `direct:direct,null apply:viaApply,null getter:get,null map:anon,null nested:nested,anon hot:direct:direct,null/nested:nested,anon ` +
		`direct:direct,null apply:viaApply,null getter:get,null map:anon,null nested:nested,anon hot:direct:direct,null/nested:nested,anon`
	bc, nat := runStringTiers(t, src)
	if bc != want {
		t.Errorf("bytecode:\n got %s\nwant %s", bc, want)
	}
	if nat != want {
		t.Errorf("native:\n got %s\nwant %s", nat, want)
	}
}

// TestFnCaller: f.caller is the function of the first frame below f's innermost activation that is
// not top-level code, across new, super(), Reflect.construct, bound functions, getters, coercions,
// proxy traps and the builtins V8 runs as C++ or with no frame; any other builtin V8 runs as a
// strict JS function, which hides the caller. The want is node's output (node
// testdata/fn_caller.js).
//
// Ablate: stop at every builtin frame (viaJSON, jsonParse, jsonReplacer, toJSON and
// definePropertyDesc go null); pass every builtin frame (map, sort and the other JS builtins' callers
// show); take top-level code as a caller (viaEvalTop goes null).
func TestFnCaller(t *testing.T) { checkNodeFixture(t, "fn_caller") }

// TestLegacyArguments: f.arguments is a fresh unmapped arguments object of f's innermost activation on
// every read, null while f does not run: the arguments the call passed, through call, apply,
// Reflect.apply, bound functions, spread, new, super(), the builtins' callbacks, accessors and an
// inlined call, each formal parameter V8 keeps in the frame showing its current value. The want is
// node's output (node testdata/legacy_arguments.js).
//
// Ablate: skip the current values (direct, dup, call and apply show what was passed); take the
// parameters for the arguments (direct shows 2 of 3, direct0 2 of none, mapped and fresh lose their
// extra); drop the inlined run's frame (hot goes null); drop callIn's entry record (apply, bound2,
// spreadMix, from and replace show only the parameter on the native tier); ignore CapturedParams
// (captured and capturedSet show the spliced closure's write).
func TestLegacyArguments(t *testing.T) { checkNodeFixture(t, "legacy_arguments") }

// A proxy whose get trap disagrees with a read-only, non-configurable data property of its target
// names both values in V8's words.
func TestProxyGetInvariantMessage(t *testing.T) {
	const src = `(() => {
  const r = (fn) => { try { return String(fn()); } catch (e) { return e.message; } };
  const t = {}; Object.defineProperty(t, 'x', { value: { a: 1 } }); Object.defineProperty(t, 'y', { value: 'str' }); Object.defineProperty(t, 's', { value: Symbol('q') });
  return [r(() => new Proxy(t, { get() { return 'str'; } }).x), r(() => new Proxy(t, { get() { return [1, 2]; } }).y), r(() => new Proxy(t, { get() { return undefined; } }).s), r(() => new Proxy(t, { get() { return () => 1; } }).y)].join('\n');
})()`
	const want = `'get' on proxy: property 'x' is a read-only and non-configurable data property on the proxy target but the proxy did not return its actual value (expected '#<Object>' but got 'str')
'get' on proxy: property 'y' is a read-only and non-configurable data property on the proxy target but the proxy did not return its actual value (expected 'str' but got '[object Array]')
'get' on proxy: property 's' is a read-only and non-configurable data property on the proxy target but the proxy did not return its actual value (expected 'Symbol(q)' but got 'undefined')
'get' on proxy: property 'y' is a read-only and non-configurable data property on the proxy target but the proxy did not return its actual value (expected 'str' but got '() => 1')`
	bc, nat := runStringTiers(t, src)
	if bc != want {
		t.Errorf("bytecode:\n got %s\nwant %s", bc, want)
	}
	if nat != want {
		t.Errorf("native:\n got %s\nwant %s", nat, want)
	}
}
