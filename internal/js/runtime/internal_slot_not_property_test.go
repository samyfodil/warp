package runtime

import "testing"

// TestInternalSlotIsNotAProperty: the VM's own internal slots must be unreachable from script through
// the ordinary property operations (ECMA-262 9.1/10.1: an internal slot is never a property key).
// warp keeps its slots (iterator state, [[WeakRefTarget]], FinalizationRegistry cells, boxed Intl
// data, iterator-helper state) as PropPrivate entries keyed by an interned string such as
// "\u0000WeakRefTarget", so ownEntry (including objHashLookup) and getOwnProp skip PropPrivate
// entries and continue: an object may carry two entries under one key ref, the invisible slot and an
// ordinary property. ownEntryAny stays for paths that want a private element. deleteProp's
// small-object shift anchors on the entry locator for the same reason, and
// OpDefinePrivateGetter/Setter use definePrivateAccessorHalf because the ordinary half-merge no
// longer sees the getter half flagged private. The private-element rows are the negatives.
// Every row agrees across node and bun.
func TestInternalSlotIsNotAProperty(t *testing.T) {
	for _, c := range []struct{ name, src, want string }{
		// ── the reported bug: [[WeakRefTarget]] readable, writable, and invisible to ownKeys ──
		{"weakref_read_write",
			`var NUL = String.fromCharCode(0); var o = { v: 42 }; var r = new WeakRef(o);` +
				` var leaked = r[NUL + "WeakRefTarget"] === o; r[NUL + "WeakRefTarget"] = 123;` +
				` "leaked=" + leaked + ",deref=" + r.deref() + ",ownKeys=" + Reflect.ownKeys(r).length;`,
			"leaked=false,deref=[object Object],ownKeys=1"},
		// A SOURCE-LITERAL key takes the compiler's constant-name path (the lowered tiers' inline IC);
		// the computed key above takes the service. Both must miss. The loop warms the IC.
		{"weakref_literal_key",
			`var o = { v: 42 }; var r = new WeakRef(o); var a = r["\u0000WeakRefTarget"] === o; var b = false;` +
				` for (var i = 0; i < 5; i++) { b = r["\u0000WeakRefTarget"] === o; } "a=" + a + ",b=" + b;`,
			"a=false,b=false"},
		{"weakref_hot_write",
			`function put(x, v) { x["\u0000WeakRefTarget"] = v; } var o = { v: 1 }; var r = new WeakRef(o);` +
				` for (var i = 0; i < 200; i++) { put(r, i); }` +
				` "deref=" + (r.deref() === o) + ",read=" + r["\u0000WeakRefTarget"] + ",keys=" + Reflect.ownKeys(r).length;`,
			"deref=true,read=199,keys=1"},
		// [[HasProperty]] / [[Delete]] / [[GetOwnProperty]] must all report "absent".
		{"weakref_has_delete_desc",
			`var o = { v: 1 }; var r = new WeakRef(o); var h = ("\u0000WeakRefTarget" in r);` +
				` var d = delete r["\u0000WeakRefTarget"]; var g = Object.getOwnPropertyDescriptor(r, "\u0000WeakRefTarget");` +
				` "in=" + h + ",del=" + d + ",desc=" + (g === undefined ? "undef" : "present") + ",deref=" + (r.deref() === o);`,
			"in=false,del=true,desc=undef,deref=true"},
		// [[DefineOwnProperty]]: the descriptor lands on a NEW ordinary property, not the slot's flags.
		{"weakref_define_property",
			`var o = { v: 1 }; var r = new WeakRef(o);` +
				` Object.defineProperty(r, "\u0000WeakRefTarget", { value: 5, enumerable: true, configurable: true, writable: true });` +
				` var d = Object.getOwnPropertyDescriptor(r, "\u0000WeakRefTarget");` +
				` "val=" + d.value + ",enum=" + d.enumerable + ",deref=" + (r.deref() === o) + ",n=" + Reflect.ownKeys(r).length;`,
			"val=5,enum=true,deref=true,n=1"},
		// Past propHashThreshold the object carries a hash index, so the skip has to happen inside
		// objHashLookup's probe — and it must CONTINUE probing to reach the public entry of that name.
		{"weakref_hash_indexed",
			`var o = { v: 1 }; var r = new WeakRef(o); for (var i = 0; i < 40; i++) { r["k" + i] = i; }` +
				` r["\u0000WeakRefTarget"] = "pub"; var read = ""; for (var i = 0; i < 100; i++) { read = "" + r["\u0000WeakRefTarget"]; }` +
				` "read=" + read + ",in=" + ("\u0000WeakRefTarget" in r) + ",deref=" + (r.deref() === o) + ",n=" + Reflect.ownKeys(r).length;`,
			"read=pub,in=true,deref=true,n=41"},
		// A frozen object is non-extensible, so the assignment is a silent no-op — and the slot, which
		// SetIntegrityLevel must not touch either, still answers deref.
		{"weakref_frozen",
			`var o = { v: 1 }; var r = new WeakRef(o); Object.freeze(r); try { r["\u0000WeakRefTarget"] = 7; } catch (e) { }` +
				` "deref=" + (r.deref() === o) + ",frozen=" + Object.isFrozen(r);`,
			"deref=true,frozen=true"},
		// The same slot family on an Array Iterator: reading the array leaks the iterated object, and
		// writing the cursor forges the iteration position.
		{"array_iterator_slots",
			`var it = [10, 20, 30][Symbol.iterator](); var arr = it["\u0000ArrayIterator.array"];` +
				` it["\u0000ArrayIterator.index"] = 2;` +
				` "arr=" + (arr === undefined ? "undef" : "leaked") + ",first=" + it.next().value;`,
			"arr=undef,first=10"},
		// …and on a Map Iterator, under names no slot uses any more: those are ordinary properties.
		{"map_iterator_slots",
			`var m = new Map([[1, "a"], [2, "b"]]); var it = m.entries();` +
				` var t = it["\u0000CollectionIterator.target"]; it["\u0000CollectionIterator.index"] = 1;` +
				` var e = it.next(); "t=" + (t === m) + ",v=" + (e.done ? "done" : e.value[0]);`,
			"t=false,v=1"},
		// The LIVE Map/Set Iterator slot names (mapIterSlots / setIterSlots); the retired-name row
		// above would pass vacuously on its own.
		{"map_iterator_live_slots",
			`var m = new Map([[1, "a"], [2, "b"]]); var it = m.entries();` +
				` var t = it["\u0000MapIterator.map"]; it["\u0000MapIterator.nextIndex"] = 1;` +
				` var e = it.next(); "t=" + (t === undefined) + ",v=" + e.value[0] + ",n=" + Reflect.ownKeys(it).length;`,
			"t=true,v=1,n=1"},
		{"set_iterator_live_slots",
			`var s = new Set([5, 6]); var si = s.values();` +
				` var d = si["\u0000SetIterator.setData"]; si["\u0000SetIterator.nextIndex"] = 1;` +
				` "d=" + (d === undefined) + ",v=" + si.next().value + ",n=" + Reflect.ownKeys(si).length;`,
			"d=true,v=5,n=1"},
		// A forged cursor must not survive into the lowered dense for-of fast step either.
		{"array_iterator_forge_forof",
			`var a = [1, 2, 3, 4, 5]; var it = a[Symbol.iterator](); it["\u0000ArrayIterator.index"] = 3;` +
				` var sum = 0, n = 0; for (var v of it) { sum += v; if (++n > 10) break; } "sum=" + sum + ",n=" + n;`,
			"sum=15,n=5"},
		// A slot NAME found on the PROTOTYPE is an ordinary inherited property and must stay readable —
		// the receiver's own slot does not shadow it.
		{"slot_name_on_prototype",
			`var o = { v: 1 }; var r = new WeakRef(o); Object.getPrototypeOf(r)["\u0000WeakRefTarget"] = "fromProto";` +
				` var out = ""; for (var i = 0; i < 200; i++) { out = "" + r["\u0000WeakRefTarget"]; }` +
				` "read=" + out + ",deref=" + (r.deref() === o);`,
			"read=fromProto,deref=true"},

		// ── negative rows: class private elements share the storage and must not move ────────
		{"private_fields_and_brand",
			`class A { #x = 1; #y; constructor() { this.#y = 2; } get sum() { return this.#x + this.#y; }` +
				` bump() { this.#x++; return this.#x; } has(o) { return #x in o; } }` +
				` var a = new A(); var b = { };` +
				` "sum=" + a.sum + ",bump=" + a.bump() + ",has=" + a.has(a) + ",hasOther=" + a.has(b) + ",keys=" + Reflect.ownKeys(a).length;`,
			"sum=3,bump=2,has=true,hasOther=false,keys=0"},
		// The STATIC private accessor: the getter half is flagged private first, then the setter half
		// must MERGE onto it; a filtered lookup in defineAccessorHalf would drop the getter.
		{"private_static_accessor",
			`class B { static #v = 0; static get #x() { return B.#v + 100; } static set #x(n) { B.#v = n; }` +
				` static go() { B.#x = 7; return B.#x; } } "go=" + B.go() + ",keys=" + Reflect.ownKeys(B).length;`,
			"go=107,keys=4"},
		{"private_instance_accessor",
			`class C { #v = 1; get #x() { return this.#v * 10; } set #x(n) { this.#v = n; } run() { this.#x = 4; return this.#x; } }` +
				` "run=" + new C().run();`,
			"run=40"},
		{"private_methods",
			`class D { #m() { return "d"; } call() { return this.#m(); } static #s() { return "s"; } static go() { return D.#s(); } }` +
				` class E extends D { } var e = new E(); var r1 = e.call(); var r2 = D.go(); var r3;` +
				` try { r3 = E.go(); } catch (err) { r3 = "threw:" + err.constructor.name; } "r1=" + r1 + ",r2=" + r2 + ",r3=" + r3;`,
			"r1=d,r2=s,r3=s"},
		// A NUL-prefixed name on a plain object was always an ordinary property and still is — the
		// filter keys on the PropPrivate FLAG, never on the name's shape.
		{"nul_name_on_plain_object",
			`var p = {}; p["\u0000zz"] = 1; Object.defineProperty(p, "\u0000yy", { value: 2, enumerable: true, configurable: true, writable: true });` +
				` "a=" + p["\u0000zz"] + ",b=" + p["\u0000yy"] + ",n=" + Reflect.ownKeys(p).length + ",del=" + (delete p["\u0000zz"]) + ",n2=" + Reflect.ownKeys(p).length;`,
			"a=1,b=2,n=2,del=true,n2=1"},
	} {
		for _, tr := range []struct {
			name string
			opts []Option
		}{{"bytecode", nil}, {"native", []Option{WithNative()}}} {
			if got := evalStrTier(t, c.src, tr.opts...); got != c.want {
				t.Errorf("%s [%s]: got %q, want %q", c.name, tr.name, got, c.want)
			}
		}
	}
}
