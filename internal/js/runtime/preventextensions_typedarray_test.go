package runtime

import "testing"

// TestPreventExtensionsOnResizableBackedTypedArray: a TypedArray's [[PreventExtensions]] returns
// false unless IsTypedArrayFixedLength — its indices are non-configurable own properties whose very
// existence changes under a resize, which non-extensibility must not permit. So freeze/seal/
// preventExtensions on any view over a resizable ArrayBuffer is a TypeError, length-tracking or not,
// while a growable SharedArrayBuffer is exempt (it only grows, so no index ever disappears).
// Ablate by dropping the isTypedArrayFixedLength branch in doPreventExtensions.
func TestPreventExtensionsOnResizableBackedTypedArray(t *testing.T) {
	const try = `function t(f){ try { f(); return 'no-throw'; } catch(e){ return e.constructor.name; } } `
	for _, c := range []struct{ name, src, want string }{
		{"freeze_fixed_len_over_resizable",
			`var rab=new ArrayBuffer(4,{maxByteLength:8}); t(function(){ Object.freeze(new Uint8Array(rab,0,4)); })`, "TypeError"},
		{"freeze_length_tracking",
			`var rab=new ArrayBuffer(4,{maxByteLength:8}); t(function(){ Object.freeze(new Uint8Array(rab)); })`, "TypeError"},
		{"freeze_zero_length_over_resizable",
			`var rab=new ArrayBuffer(4,{maxByteLength:8}); t(function(){ Object.freeze(new Uint8Array(rab,0,0)); })`, "TypeError"},
		{"seal_over_resizable",
			`var rab=new ArrayBuffer(4,{maxByteLength:8}); t(function(){ Object.seal(new Uint8Array(rab)); })`, "TypeError"},
		{"preventExtensions_over_resizable",
			`var rab=new ArrayBuffer(4,{maxByteLength:8}); t(function(){ Object.preventExtensions(new Uint8Array(rab)); })`, "TypeError"},
		// The controls have to be ZERO-LENGTH views. [[PreventExtensions]] is only step 1 of
		// SetIntegrityLevel; step 4/5 then redefines every own key with [[Configurable]]: false, which
		// an element index always rejects (see taIntegrityIndexCount). So a length-4 view throws
		// whatever its buffer is, and only a view with no index key isolates the step-1 predicate this
		// test is about. node 23.11 and bun 1.3.13 both answer TypeError at length 4.
		{"freeze_over_fixed_buffer",
			`t(function(){ Object.freeze(new Uint8Array(new ArrayBuffer(0))); })`, "no-throw"},
		{"freeze_non_empty_over_fixed_buffer",
			`t(function(){ Object.freeze(new Uint8Array(new ArrayBuffer(4))); })`, "TypeError"},
		// IsTypedArrayFixedLength tests auto-length FIRST, so a length-tracking view is non-fixed even
		// over a growable SharedArrayBuffer; only an explicit-length view there is exempt.
		{"freeze_tracking_over_growable_sab",
			`var sab=new SharedArrayBuffer(4,{maxByteLength:8}); t(function(){ Object.freeze(new Uint8Array(sab)); })`, "TypeError"},
		{"freeze_fixed_len_over_growable_sab",
			`var sab=new SharedArrayBuffer(4,{maxByteLength:8}); t(function(){ Object.freeze(new Uint8Array(sab,0,0)); })`, "no-throw"},
		{"freeze_non_empty_fixed_len_over_growable_sab",
			`var sab=new SharedArrayBuffer(4,{maxByteLength:8}); t(function(){ Object.freeze(new Uint8Array(sab,0,4)); })`, "TypeError"},
		{"freeze_plain_object_unaffected", `t(function(){ Object.freeze({a:1}); })`, "no-throw"},
	} {
		if got := evalStr(t, try+c.src); got != c.want {
			t.Errorf("%s: got %q, want %q", c.name, got, c.want)
		}
	}
}

// TestProxyOwnKeysAcceptsAnyArrayLike: the ownKeys trap result goes through
// CreateListFromArrayLike, so a plain object with length/index getters is a valid result. Reading it
// as a real Array only made every key vanish — Object.keys(proxy) returned []. Ablate by restoring
// arrayToValues in proxyOwnKeys.
func TestProxyOwnKeysAcceptsAnyArrayLike(t *testing.T) {
	const src = `
		var reads = [];
		var arrayLike = { get length(){ reads.push('length'); return 2; },
		                  get 0(){ reads.push('0'); return 'a'; },
		                  get 1(){ reads.push('1'); return 'b'; } };
		var p = new Proxy({a:1,b:2}, { ownKeys: function(){ return arrayLike; } });
		Object.keys(p).join(',') + ' / ' + reads.join(',')`
	if got, want := evalStr(t, src), "a,b / length,0,1"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}
