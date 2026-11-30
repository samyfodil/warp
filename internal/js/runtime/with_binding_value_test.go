package runtime

import (
	"testing"

	"github.com/samyfodil/warp/internal/value"
)

// An object Environment Record re-checks HasProperty between HasBinding and the access.
//
//	ObjectEnvRec.GetBindingValue(N, S)          ObjectEnvRec.SetMutableBinding(N, V, S)
//	  1. bindingObject                            1. bindingObject
//	  2. ? HasProperty(bindingObject, N)   ←       2. ? HasProperty(bindingObject, N)   ←
//	  3. if false: S ? throw ReferenceError        3. if false and S: throw ReferenceError
//	          : return undefined                   4. ? Set(bindingObject, N, V, S)  ← ALWAYS
//	  4. ? Get(bindingObject, N)
//
// HasBinding has already run HasProperty and then Get(@@unscopables), and that getter can delete
// the property, so the re-check is the only thing between a vanished binding and a silent read of
// undefined (or, on the write side, a fall-through to the global).
//
// It is observable on a proxy `with` object, which sees `has` twice per access (test262
// statements/with/*-with-proxy-env).
func TestWithObjectEnvRechecksHasProperty(t *testing.T) {
	// trap logs only the trap NAME so the expectation does not depend on symbol formatting.
	const proxyEnv = `var log = [];
		var env = { p: 0 };
		var proxy = new Proxy(env, {
			has: function(t, k) { log.push("has"); return Reflect.has(t, k) },
			get: function(t, k, r) { log.push(typeof k === "symbol" ? "unsc" : "get"); return Reflect.get(t, k, r) },
			set: function(t, k, v, r) { log.push("set"); return Reflect.set(t, k, v, r) },
		});`
	cases := []struct {
		name, src string
		want      value.Value
	}{
		// GetBindingValue step 2: `has` fires a SECOND time before the Get.
		{"a read re-checks HasProperty", `(function(){ ` + proxyEnv + `
			with (proxy) { p; }
			return log.join(",") === "has,unsc,has,get" ? 1 : 0 })()`, value.Number(1)},
		// SetMutableBinding step 2: likewise before the Set.
		{"a write re-checks HasProperty", `(function(){ ` + proxyEnv + `
			with (proxy) { p = 1; }
			return log.join(",") === "has,unsc,has,set" ? 1 : 0 })()`, value.Number(1)},
		// A call callee resolves through the same GetBindingValue. The call is a bare expression
		// statement: assigning its result would resolve the TARGET through the proxy too and add its
		// own trap entries.
		{"a callee read re-checks HasProperty", `(function(){ var log = [];
			var called = 0;
			var env = { f: function(){ called++; return 7 } };
			var proxy = new Proxy(env, {
				has: function(t, k) { log.push("has"); return Reflect.has(t, k) },
				get: function(t, k, r) { log.push(typeof k === "symbol" ? "unsc" : "get"); return Reflect.get(t, k, r) },
			});
			with (proxy) { f(); }
			return called === 1 && log.join(",") === "has,unsc,has,get" ? 1 : 0 })()`, value.Number(1)},

		// THE BUG the re-check exists for: @@unscopables' getter deletes the binding. Strict code
		// throws a ReferenceError instead of reading undefined (test262
		// with/get-mutable-binding-binding-deleted-in-get-unscopables-strict-mode.js).
		{"strict read of a binding deleted by @@unscopables throws", `(function(){
			var calls = 0;
			var env = { binding: 0, get [Symbol.unscopables]() { calls++; delete env.binding; return null } };
			var out = -1;
			with (env) {
				try { (function(){ "use strict"; out = binding })() } catch (e) { out = e instanceof ReferenceError ? 1 : 0 }
			}
			return out * 10 + calls })()`, value.Number(11)},
		// Sloppy code reads undefined rather than throwing (step 3.a).
		{"sloppy read of a deleted binding is undefined", `(function(){
			var env = { binding: 5, get [Symbol.unscopables]() { delete env.binding; return null } };
			var out; with (env) { out = binding }
			return out === undefined ? 1 : 0 })()`, value.Number(1)},
		// The write still happens (step 4 is unconditional), recreating the property on the object —
		// NOT falling through to a global.
		{"sloppy write recreates a deleted binding", `(function(){
			var env = { p: 1, get [Symbol.unscopables]() { delete env.p; return null } };
			with (env) { p = 9 }
			return env.p === 9 && typeof p === "undefined" ? 1 : 0 })()`, value.Number(1)},
		{"strict write to a deleted binding throws", `(function(){
			var env = { p: 1, get [Symbol.unscopables]() { delete env.p; return null } };
			var out = -1;
			with (env) { try { (function(){ "use strict"; p = 9 })() } catch (e) { out = e instanceof ReferenceError ? 1 : 0 } }
			return out })()`, value.Number(1)},

		// The controls — ordinary `with` access is unchanged.
		{"a plain with read still works", `(function(){ var o = {x: 4}; var r; with (o) { r = x } return r })()`, value.Number(4)},
		{"a plain with write still works", `(function(){ var o = {x: 4}; with (o) { x = 7 } return o.x })()`, value.Number(7)},
		{"a name not on the with object falls through", `(function(){ var o = {}; var y = 3; var r; with (o) { r = y } return r })()`, value.Number(3)},
		{"a write to a name not on the object falls through", `(function(){ var o = {}; var y = 3; with (o) { y = 8 } return y })()`, value.Number(8)},
		{"@@unscopables blocking still falls through", `(function(){
			var y = 3; var o = { y: 99 }; o[Symbol.unscopables] = { y: true };
			var r; with (o) { r = y } return r })()`, value.Number(3)},
		{"a with method call still binds this", `(function(){
			var o = { n: 5, m: function(){ return this.n } }; var r; with (o) { r = m() } return r })()`, value.Number(5)},
		{"a compound assignment through with still works", `(function(){
			var o = {x: 4}; with (o) { x += 3 } return o.x })()`, value.Number(7)},
	}
	runTierCases(t, cases)
}
