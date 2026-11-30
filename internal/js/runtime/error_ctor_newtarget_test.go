package runtime

import "testing"

// TestErrorCtorUsesNewTargetNotReceiver: a built-in constructor's "was I called with new?" test is
// NewTarget, never the receiver.
//
//	var o = {}; var e = Error.call(o, "m");
//	e === o                                  // false in node 23.11 / bun 1.3.13
//	Object.prototype.toString.call(o)        // "[object Object]"
//
// MECHANISM. 20.5.1.1 Error(message, options) step 1 is "If NewTarget is undefined, let newTarget be
// the active function object; else let newTarget be NewTarget", and step 2 builds O with
// OrdinaryCreateFromConstructor(newTarget, "%Error.prototype%", « [[ErrorData]] »). The `this` value
// is never read. 20.5.6.1.1 (NativeError), 20.5.7.1.1 (AggregateError) and 20.5.8.1.1
// (SuppressedError) repeat those two steps verbatim.
// The "was I called with new?" test must key on vm.hostNewTarget (errorCreateO in builtins.go), not on
// object-likeness of the RECEIVER: `Error.call(o, "m")` must not adopt the caller's object as O (an own
// .message on a subclass instance from the ES5 idiom `Error.call(this, msg)`, [[ErrorData]] stamped on an
// arbitrary object, a frozen receiver throwing a TypeError the algorithm cannot reach, or
// `Error.call(Error.prototype, "x")` overwriting the realm's %Error.prototype%.message). On [[Construct]]
// construct() has already run OrdinaryCreateFromConstructor and passes O in as `this`; on [[Call]] O is
// built from the kind's intrinsic prototype, which is what Get(activeFunction, "prototype") yields
// because a built-in constructor's .prototype is non-writable and non-configurable.
//
// The same holds for constructors with NO [[Call]] behaviour — Map 24.1.1.1, Set 24.2.1.1, WeakMap
// 24.3.1.1, WeakSet 24.4.1.1, WeakRef 26.1.1.1, FinalizationRegistry 26.2.1.1, DisposableStack,
// AsyncDisposableStack, ShadowRealm — whose step 1 is "If NewTarget is undefined, throw a TypeError
// exception" (requireNewTarget, func.go). BigInt 21.2.1.1 step 1 is the mirror image: "If NewTarget is
// NOT undefined, throw".
//
// Error.captureStackTrace and Error.stackTraceLimit are the last row: not ECMA-262 (it is
// proposal-error-capturestacktrace) but shipped by V8, JSC and SpiderMonkey, and the first statement
// of the canonical custom-error constructor, so its absence turned that idiom into a TypeError.
//
// Every row below was run against node 23.11 AND bun 1.3.13 and matches both, except three that node
// 23.11 cannot answer at all and where bun is therefore the only oracle — suppressed_call_object_receiver
// (no SuppressedError), is_error_brand (no Error.isError) and resource_stacks_require_new (no
// DisposableStack / AsyncDisposableStack / ShadowRealm). Three engine-specific values are deliberately
// kept OUT of every row because the oracles disagree with each other: the "stack" descriptor shape
// (node: accessor; bun and warp: data property), Error.stackTraceLimit's value (node 10, bun 100) and
// Error.captureStackTrace.length (node 2, bun 0; warp uses 1, the count of non-optional parameters).
func TestErrorCtorUsesNewTargetNotReceiver(t *testing.T) {
	for _, c := range []struct{ name, src, want string }{
		// ── the reported bugs ────────────────────────────────────────────────────────────────
		// O is a fresh object; the receiver is untouched (no own props, no [[ErrorData]] brand).
		{"err_call_object_receiver",
			`var o = {};
			 var e = Error.call(o, "m");
			 [e === o, e instanceof Error, Object.prototype.toString.call(o),
			  Object.getOwnPropertyNames(o).length, e.message].join("|");`,
			"false|true|[object Object]|0|m"},
		// The ES5 subclass idiom: Error.call(this, msg) must NOT give the instance an own message.
		{"es5_subclass_idiom",
			`function AppError(msg){ Error.call(this, msg); this.name = "AppError"; }
			 AppError.prototype = Object.create(Error.prototype);
			 var e = new AppError("bad");
			 [e.message, Object.prototype.hasOwnProperty.call(e, "message"), e instanceof Error, e.name].join("|");`,
			"|false|true|AppError"},
		// Nothing in steps 1-3 can observe the receiver's extensibility: a fresh O always takes .message.
		{"frozen_receiver_no_throw",
			`var out = "ok";
			 try { Error.call(Object.freeze({}), "m"); } catch (x) { out = x.constructor.name; }
			 var out2 = "ok";
			 try { TypeError.call(Object.preventExtensions({}), "m"); } catch (x) { out2 = x.constructor.name; }
			 [out, out2].join("|");`,
			"ok|ok"},
		// The realm-corrupting form: %Error.prototype%.message (20.5.3.3, "") and globalThis stay clean.
		{"intrinsic_proto_not_corrupted",
			`Error.call(Error.prototype, "CORRUPT");
			 TypeError.call(TypeError.prototype, "CORRUPT2");
			 Error.call(globalThis, "G");
			 [new Error().message, new TypeError().message, typeof globalThis.message, Error.prototype.message].join("|");`,
			"||undefined|"},
		// AggregateError's step 6 DefinePropertyOrThrow(O, "errors") targets the fresh O too.
		{"aggregate_call_object_receiver",
			`var o = {};
			 var e = AggregateError.call(o, [1, 2], "m");
			 [e === o, e instanceof AggregateError, Object.prototype.hasOwnProperty.call(o, "errors"),
			  e.errors.join("+"), e.message].join("|");`,
			"false|true|false|1+2|m"},
		// SuppressedError shares the shape (bun-only oracle: node 23.11 does not have it).
		{"suppressed_call_object_receiver",
			`var o = {};
			 var e = SuppressedError.call(o, 1, 2, "m");
			 var n = new SuppressedError(3, 4, "nm");
			 [e === o, e instanceof SuppressedError, Object.prototype.hasOwnProperty.call(o, "error"),
			  e.error, e.suppressed, e.message, n.error, n.suppressed, n.message, n.name].join("|");`,
			"false|true|false|1|2|m|3|4|nm|SuppressedError"},
		// The custom-error idiom: captureStackTrace exists, and "stack" is a non-enumerable own prop.
		{"captures_stack_trace",
			`var out = "ok";
			 function AppError(m){ Error.captureStackTrace(this, AppError); this.message = m; }
			 AppError.prototype = Object.create(Error.prototype);
			 try { var e = new AppError("x"); out = [typeof e.stack, e.message, Object.keys(e).indexOf("stack")].join("/"); }
			 catch (x) { out = x.constructor.name; }
			 out;`,
			"string/x/-1"},
		// captureStackTrace returns undefined, defines exactly "stack", and does NOT brand the target
		// as an error — Object.prototype.toString stays "[object Object]" on both oracles.
		{"capture_stack_trace_shape",
			`var o = {};
			 var r = Error.captureStackTrace(o);
			 var d = Object.getOwnPropertyDescriptor(o, "stack");
			 [String(r), typeof o.stack, Object.getOwnPropertyNames(o).join("+"), Object.keys(o).length,
			  d.enumerable, d.configurable, Object.prototype.toString.call(o), o instanceof Error,
			  typeof Error.stackTraceLimit].join("|");`,
			"undefined|string|stack|0|false|true|[object Object]|false|number"},
		// Step 1 of captureStackTrace: a non-Object target is a TypeError.
		{"capture_stack_trace_non_object",
			`var r = [];
			 [undefined, null, 1, "s", true].forEach(function (v) {
			   try { Error.captureStackTrace(v); r.push("no-throw"); } catch (e) { r.push(e.constructor.name); }
			 });
			 r.join(",");`,
			"TypeError,TypeError,TypeError,TypeError,TypeError"},
		// BigInt 21.2.1.1 step 1: the throw PRECEDES ToPrimitive, so the valueOf below never runs
		// (built-ins/BigInt/is-a-constructor.js asserts exactly that, and that IsConstructor stays true).
		{"bigint_not_constructable",
			`var r = [];
			 try { new BigInt(1); r.push("no-throw"); } catch (e) { r.push(e.constructor.name); }
			 try { Reflect.construct(BigInt, [1]); r.push("no-throw"); } catch (e) { r.push(e.constructor.name); }
			 try { new BigInt({ valueOf: function () { throw new RangeError("side"); } }); r.push("no-throw"); }
			 catch (e) { r.push(e.constructor.name); }
			 r.push(String(BigInt(7)));
			 r.push(typeof BigInt("0x10"));
			 r.join(",");`,
			"TypeError,TypeError,TypeError,7,bigint"},
		// The no-[[Call]] collections: an object receiver (even one already on the right prototype)
		// must not stand in for new.target.
		{"collections_require_new",
			`var r = [];
			 [["Map", Map], ["Set", Set], ["WeakMap", WeakMap], ["WeakSet", WeakSet], ["WeakRef", WeakRef],
			  ["FinalizationRegistry", FinalizationRegistry]].forEach(function (p) {
			   try { p[1].call({}, undefined); r.push(p[0] + ":no-throw"); } catch (e) { r.push(p[0] + ":" + e.constructor.name); }
			   try { p[1].apply(Object.create(p[1].prototype), []); r.push("proto:no-throw"); } catch (e) { r.push("proto:" + e.constructor.name); }
			 });
			 r.join(",");`,
			"Map:TypeError,proto:TypeError,Set:TypeError,proto:TypeError,WeakMap:TypeError,proto:TypeError," +
				"WeakSet:TypeError,proto:TypeError,WeakRef:TypeError,proto:TypeError,FinalizationRegistry:TypeError,proto:TypeError"},
		// DisposableStack/AsyncDisposableStack/ShadowRealm carry the identical step 1. bun is the only
		// oracle (node 23.11 ships none of the three); it answers TypeError for all three.
		{"resource_stacks_require_new",
			`var r = [];
			 [["DisposableStack", DisposableStack], ["AsyncDisposableStack", AsyncDisposableStack],
			  ["ShadowRealm", ShadowRealm]].forEach(function (p) {
			   try { p[1].call({}); r.push(p[0] + ":no-throw"); } catch (e) { r.push(p[0] + ":" + e.constructor.name); }
			 });
			 r.join(",");`,
			"DisposableStack:TypeError,AsyncDisposableStack:TypeError,ShadowRealm:TypeError"},

		// ── negative rows: everything the fix must NOT move ──────────────────────────────────
		// The row that keying off `this` instead of newTarget would break the other way. super()
		// reaches errorCtorBody with newTarget = E and the O construct() already made from
		// E.prototype: the message must land on THAT object, not on a fresh %Error.prototype% one.
		// Reflect.construct's explicit newTarget is the same seam without a class.
		{"construct_paths_unchanged",
			`var r = [];
			 class E extends Error { constructor(m) { super(m); this.tag = "E"; } }
			 var e = new E("hi");
			 r.push([e.message, e instanceof E, e instanceof Error, e.name, e.tag,
			         Object.prototype.hasOwnProperty.call(e, "message")].join("/"));
			 var t = Reflect.construct(Error, ["z"], TypeError);
			 r.push([t.message, Object.getPrototypeOf(t) === TypeError.prototype, Object.prototype.toString.call(t)].join("/"));
			 r.push([new Error("x").message, TypeError("q").message, TypeError("q") instanceof TypeError,
			         Object.prototype.toString.call(Error("y"))].join("/"));
			 r.push([new Error("c", { cause: 7 }).cause, Error("c", { cause: 8 }).cause].join("/"));
			 var B = Error.bind(null);
			 r.push([new B("bm").message, B("bc").message, new B("bm") instanceof Error].join("/"));
			 r.join(",");`,
			"hi/true/true/Error/E/true,z/true/[object Error],x/q/true/[object Error],7/8,bm/bc/true"},
		// The collections still construct, subclass and fill exactly as before.
		{"collections_construct_unchanged",
			`var r = [];
			 var m = new Map([[1, "a"]]);
			 r.push([m.get(1), m.size, m instanceof Map].join("/"));
			 var s = new Set([1, 2, 2]);
			 r.push([s.size, s.has(2)].join("/"));
			 var k = {};
			 var wm = new WeakMap([[k, 9]]);
			 r.push([wm.get(k), wm.has(k)].join("/"));
			 var ws = new WeakSet([k]);
			 r.push(String(ws.has(k)));
			 r.push(String(new WeakRef(k).deref() === k));
			 class MyMap extends Map {}
			 var mm = new MyMap([[2, "b"]]);
			 r.push([mm.get(2), mm instanceof MyMap, mm instanceof Map].join("/"));
			 var a = new AggregateError([1, 2], "am");
			 r.push([a.errors.join("+"), a.message, a.name, a instanceof Error].join("/"));
			 r.join(",");`,
			"a/1/true,2/true,9/true,true,true,b/true/true,1+2/am/AggregateError/true"},
		// A bare call with no receiver at all must stay correct, and the [[ErrorData]] brand must follow the
		// fresh O rather than the caller's object.
		{"bare_call_and_brand",
			`var o = {};
			 Error.call(o, "m");
			 [Object.prototype.toString.call(Error("a")), Object.prototype.toString.call(new RangeError("b")),
			  Object.prototype.toString.call(o), Error("a") instanceof Error, RangeError("b").name].join("|");`,
			"[object Error]|[object Error]|[object Object]|true|RangeError"},
		// Error.isError reads the same [[ErrorData]] slot directly (bun-only oracle: node 23.11 has no
		// Error.isError). It is the sharpest statement of what the receiver must NOT acquire.
		{"is_error_brand",
			`var o = {};
			 Error.call(o, "m");
			 var c = {};
			 Error.captureStackTrace(c);
			 [Error.isError(Error("a")), Error.isError(new RangeError("b")), Error.isError(o),
			  Error.isError(c), Error.isError({})].join("|");`,
			"true|true|false|false|false"},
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
