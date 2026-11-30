package runtime

import "testing"

// TestPrivateElementOnNonExtensible pins that [[Extensible]] has NO say over private elements.
//
// The TC39 proposal "Non-extensible Applies to Private" is not implemented. PrivateFieldAdd (7.3.28) and
// PrivateMethodOrAccessorAdd (7.3.29) as they stand in ECMA-262 have exactly two steps before the
// append: the browser-only HostEnsureCanAddPrivateElement, and PrivateElementFind → TypeError on a
// duplicate. A private element is not a property, so freeze/seal/preventExtensions cannot block one.
// The whole table below was diffed against node 23.11 and bun 1.3.13, which agree on every row.
//
// The proposal is stage 3 and SpiderMonkey implements it, but ECMA-262 does not have it and V8/JSC
// have not shipped it, so this table is warp's ECMA-262 behaviour and V8 parity. See privateAddGuard's
// comment for the three corpus files this costs and the change that would close them.
//
// Removing the throw exposed two more places that treated a private entry as an own property, both
// fixed here and pinned below — without them the fix is only half true:
//
//   - SetIntegrityLevel/TestIntegrityLevel (Object.freeze/seal/isFrozen/isSealed, builtins_props.go)
//     walked every entry, so a `#x` stamped onto an already-frozen object made Object.isFrozen(o)
//     report FALSE, and Object.freeze cleared the private entry's [[Writable]];
//   - ownKeyList ([[OwnPropertyKeys]], proxy.go) listed it, so Reflect.ownKeys handed user code the
//     unforgeable compile-time-mangled `#x` name as a plain string. (Object.getOwnPropertyNames had
//     its own PropPrivate filter, which is why this one hid: only the Reflect spelling leaked.)
//
// ABLATION: restore the `if !vm.isExtensible(objRef)` throw in privateAddGuard and the rows below
// fail with a TypeError out of evalStr's run step; restore the unfiltered entry walks in
// hostObjectIsFrozen / ownKeyList and "isFrozen after stamp" / "ownKeys hides private" fail on the
// value. ZZ_TIER=native / =emulator re-run the whole table on the lowered tiers (evalStr).
func TestPrivateElementOnNonExtensible(t *testing.T) {
	for _, c := range []struct{ name, src, want string }{
		// A base constructor that freezes/seals/prevents-extensions on `this` before the derived
		// class's field initializers run — the idiomatic shape, and the one a non-extensible check would reject.
		{"frozen this, private field", `class B { constructor(){ Object.freeze(this) } }
			class D extends B { #p = 1; static get(o){ return o.#p } }
			"" + D.get(new D())`, "1"},
		{"sealed this, private accessor", `class B { constructor(){ Object.seal(this) } }
			class D extends B { get #g(){ return 6 } static get(o){ return o.#g } }
			"" + D.get(new D())`, "6"},
		{"preventExtensions this, private method", `class B { constructor(){ Object.preventExtensions(this) } }
			class D extends B { #m(){ return 7 } static run(o){ return o.#m() } }
			"" + D.run(new D())`, "7"},
		// Return-override: the base hands back an object frozen long before the class existed.
		{"frozen return override", `var f = Object.freeze({});
			class B { constructor(){ return f } }
			class D extends B { #p = 3; static get(o){ return o.#p } }
			var d = new D(); "" + D.get(d) + "|" + (d === f)`, "3|true"},
		// Every level of a derived chain adds its own element to the same non-extensible object.
		{"deep chain", `class B { constructor(){ Object.preventExtensions(this) } }
			class M extends B { #a = 1; static a(o){ return o.#a } }
			class L extends M { #b = 2; static b(o){ return o.#b } }
			var l = new L(); "" + M.a(l) + "," + L.b(l)`, "1,2"},
		// A private element added to a frozen object is still WRITABLE, and the object is still frozen.
		{"isFrozen after stamp", `class B { constructor(){ Object.freeze(this) } }
			class D extends B { #p = 1; static get(o){ return o.#p } static inc(o){ o.#p++ } }
			var d = new D(); D.inc(d);
			"" + D.get(d) + "|" + Object.isFrozen(d) + "|" + Object.isSealed(d)`, "2|true|true"},
		// …and freezing AFTER the stamp must not clear the private element's [[Writable]] either.
		{"write after freeze", `class O { constructor(o){ return o } }
			class A extends O { #a = 1; static gs(o){ return o.#a } static inc(o){ o.#a++ } }
			var o = {}; new A(o); Object.freeze(o); A.inc(o);
			"" + A.gs(o) + "|" + Object.isFrozen(o)`, "2|true"},
		// A private element carries no property key: no own-key listing may show it.
		{"ownKeys hides private", `class D { #p = 1; static get(o){ return o.#p } }
			var d = new D();
			"" + Reflect.ownKeys(d).length + "," + Object.getOwnPropertyNames(d).length +
				"," + Object.getOwnPropertySymbols(d).length + "," + Object.keys(d).length +
				"," + JSON.stringify(d)`, "0,0,0,0,{}"},

		// ── NEGATIVE rows: what must NOT change ─────────────────────────────────────────────────
		// The DUPLICATE check is the guard's real content and still throws: a base that returns an
		// object this same class already stamped hits PrivateElementFind → TypeError.
		{"duplicate still throws", `var o = {};
			class B { constructor(){ return o } }
			class D extends B { #p = 1 }
			new D(); try { new D(); "no-throw" } catch (e) { "ERR:" + e.name }`, "ERR:TypeError"},
		// The brand check is untouched: a foreign object still has no #p.
		{"brand check still throws", `class D { #p = 1; static get(o){ return o.#p } }
			try { D.get({}); "no-throw" } catch (e) { "ERR:" + e.name }`, "ERR:TypeError"},
		// Non-extensibility still blocks ordinary PROPERTIES — that is the part the spec does gate.
		{"public prop still blocked", `class B { constructor(){ Object.preventExtensions(this) } }
			class D extends B { #p = 1 }
			var d = new D(); d.pub = 9;
			"" + d.pub + "|" + Object.isExtensible(d)`, "undefined|false"},
		// A plain (private-free) object's integrity reporting is unchanged.
		{"plain object integrity", `var o = {a: 1};
			var a = "" + Object.isSealed(o) + Object.isFrozen(o);
			Object.seal(o); var b = "" + Object.isSealed(o) + Object.isFrozen(o);
			Object.freeze(o); a + "|" + b + "|" + Object.isSealed(o) + Object.isFrozen(o)`,
			"falsefalse|truefalse|truetrue"},
		// An object carrying BOTH a public property and a private element still reports honestly:
		// the public property alone decides sealed/frozen.
		{"mixed public + private", `class D { #p = 1; constructor(){ this.pub = 2 } }
			var d = new D();
			var a = "" + Object.isSealed(d) + Object.isFrozen(d);
			Object.seal(d); var b = "" + Object.isSealed(d) + Object.isFrozen(d);
			Object.freeze(d); a + "|" + b + "|" + Object.isSealed(d) + Object.isFrozen(d)`,
			"falsefalse|truefalse|truetrue"},
		// Reflect.ownKeys still reports real own keys, in spec order, for an object that also has one.
		{"ownKeys still lists real keys", `class D { #p = 1; constructor(){ this.b = 1; this[0] = 1; this.a = 1 } }
			Reflect.ownKeys(new D()).join(",")`, "0,b,a"},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := evalStr(t, c.src); got != c.want {
				t.Fatalf("got %q, want %q\nsrc: %s", got, c.want, c.src)
			}
		})
	}
}
