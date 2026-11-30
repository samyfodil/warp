package runtime

import (
	"strings"
	"testing"
)

// spreadTiers is the three-tier sweep both tests below run every row through. Only some spread sites
// lower: compile/lower_ops.go refuses an OpSpread carrying excluded keys (C != 0), and the compiler emits
// object rest's OpSpread with an excluded-keys register unconditionally, so every object rest stays on the
// bytecode opcode even under WithNative, while a plain `{...src}` in an object literal lowers to
// visa.SvcSpread. Sweeping the tiers keeps a fix on one path from reading as a fix.
var spreadTiers = []struct {
	name string
	opts []Option
}{{"bytecode", nil}, {"native", []Option{WithNative()}}}

// TestSpreadThrowIsCatchable: CopyDataProperties (7.3.25) runs user code (a getter body at step 6.c.ii.1's
// `? Get(from, nextKey)`, or a proxy's ownKeys / getOwnPropertyDescriptor / get trap), and every one of
// those steps is spread with `?`. An abrupt completion there is an ordinary JS throw, so 14.15
// TryStatement requires the enclosing Catch (and Finally) to receive it.
//
// The bytecode dispatch of OpSpread must offer the error to the frame's handler chain via catch(err), like
// OpAppendSpread, OpSetProto, OpInstanceof and OpIn do; otherwise the throw is uncatchable, skips `finally`
// and terminates the script. `{...src}` on native lowers to SvcSpread, whose service-exit error path goes
// through the handler machinery, while object rest runs the bytecode opcode on all three tiers.
//
// Ablate: drop the `if catch(err) { continue }` from `case bytecode.OpSpread:` in vm.go; every catch/finally
// row comes back as "<threw> uncaught exception" instead of its string.
// Every row checked against node and bun.
func TestSpreadThrowIsCatchable(t *testing.T) {
	for _, c := range []struct{ name, src, want string }{
		{"spread_getter_throw_is_caught",
			`var src = {a: 1, get b() { throw new RangeError("x") }};
			 var log = ""; try { var o = {...src} } catch (e) { log += "C:" + e.constructor.name }
			 log + "|after"`, "C:RangeError|after"},
		{"rest_getter_throw_is_caught",
			`var r = ""; try { var {...o} = {get a() { throw new Error("x") }} } catch (e) { r += "caught" }
			 r + "|after"`, "caught|after"},
		// Object rest never lowers, so this row exercises the bytecode opcode itself on all three tiers.
		{"rest_with_excluded_names_throw_is_caught",
			`var src = {b: 1, get a() { throw new Error("x") }};
			 var r = ""; try { var {b, ...o} = src } catch (e) { r += "caught" }
			 r + "|after"`, "caught|after"},
		{"finally_still_runs",
			`var src = {get b() { throw new RangeError("x") }};
			 var log = ""; try { var o = {...src} } catch (e) { log += "C" } finally { log += "F" }
			 log + "|after"`, "CF|after"},
		{"inner_finally_then_outer_catch",
			`var log = ""; var src = {get a() { throw new RangeError("r") }};
			 try { try { var o = {...src} } finally { log += "F1" } }
			 catch (e) { log += "C:" + e.constructor.name } finally { log += "F2" }
			 log`, "F1C:RangeErrorF2"},
		// A throwing proxy trap reaches the same handler chain.
		{"proxy_get_trap_throw_is_caught",
			`var p = new Proxy({a: 1}, {get: function () { throw new TypeError("t") }});
			 var r = ""; try { var o = {...p} } catch (e) { r += "caught:" + e.constructor.name }
			 r + "|after"`, "caught:TypeError|after"},
		{"proxy_own_keys_trap_throw_is_caught",
			`var p = new Proxy({}, {ownKeys: function () { throw new TypeError("k") }});
			 var r = ""; try { var o = {...p} } catch (e) { r += "caught" }
			 r + "|after"`, "caught|after"},
		// The handler may live in a caller frame: catchThrow unwinds across frames.
		{"handler_in_a_caller_frame",
			`function copy(s) { return {...s} }
			 var out; try { out = copy({get a() { throw new TypeError("t") }}) } catch (e) { out = "caught" }
			 out + "|" + copy({b: 1}).b`, "caught|1"},
		{"execution_resumes_after_the_catch",
			`var log = ""; try { var o = {...{get a() { throw new Error("e") }}} } catch (e) { log += "C" }
			 var p = {...{x: 1, y: 2}}; log + Object.keys(p).join(",")`, "Cx,y"},
		// Offering the error to the handler chain must not swallow it: with no handler in range it still propagates.
		{"uncaught_throw_still_propagates",
			`var o = {...{get a() { throw new RangeError("boom") }}}; "unreachable"`, "<threw>"},
		// Array spread must stay catchable.
		{"array_spread_still_catchable",
			`var log = ""; try { var a = [...{[Symbol.iterator]: function () { throw new RangeError("i") }}] }
			 catch (e) { log += "C" } log + "|after"`, "C|after"},
		{"non_throwing_spread_unaffected",
			`var o = {...{a: 1, b: 2}, c: 3}; Object.keys(o).join(",") + ";" + (o.a + o.b + o.c)`, "a,b,c;6"},
	} {
		for _, tr := range spreadTiers {
			got := evalStrTier(t, c.src, tr.opts...)
			if c.want == "<threw>" { // the uncaught row pins the PREFIX; the message text is not the point
				if !strings.HasPrefix(got, "<threw>") {
					t.Errorf("%s [%s]: got %q, want an uncaught throw", c.name, tr.name, got)
				}
				continue
			}
			if got != c.want {
				t.Errorf("%s [%s]: got %q, want %q", c.name, tr.name, got, c.want)
			}
		}
	}
}

// TestSpreadRechecksGetOwnPropertyPerKey: CopyDataProperties calls [[OwnPropertyKeys]] once (7.3.25 step 5)
// but re-performs `? from.[[GetOwnProperty]](nextKey)` inside the per-key loop (step 6.c.i), after every
// preceding Get has run. So the key list is a snapshot but presence and [[Enumerable]] are read live: a key
// an earlier getter deleted is skipped, one it made non-enumerable is skipped, and one it made enumerable is
// copied. `{get a(){delete src.b; return 1}, b: 2}` must spread to {a}. Object.assign does the same.
//
// Ablate: move the PropEnumerable test back into the forEachEntry callback in copyDataProperties and drop
// the ownEntry re-check in the copy loop; the getter_* rows fail.
// Every row checked against node and bun.
func TestSpreadRechecksGetOwnPropertyPerKey(t *testing.T) {
	for _, c := range []struct{ name, src, want string }{
		{"getter_deleting_a_later_key_drops_it",
			`var src = {get a() { delete src.b; return 1 }, b: 2};
			 var c = {...src}; Object.keys(c).join(",") + ";" + ("b" in c)`, "a;false"},
		{"getter_deleting_a_middle_key_drops_only_it",
			`var src = {a: 1, get b() { delete src.c; return 2 }, c: 3, d: 4};
			 var o = {...src}; Object.keys(o).join(",") + ";" + o.d`, "a,b,d;4"},
		{"getter_making_a_later_key_non_enumerable_drops_it",
			`var src = {get a() { Object.defineProperty(src, "b", {enumerable: false}); return 1 }, b: 2, c: 3};
			 var o = {...src}; Object.keys(o).join(",") + ";" + o.b`, "a,c;undefined"},
		// The key list comes from [[OwnPropertyKeys]], which lists non-enumerable keys too, so one promoted to
		// enumerable mid-copy is copied.
		{"getter_making_a_later_key_enumerable_copies_it",
			`var src = {};
			 Object.defineProperty(src, "a", {enumerable: true, configurable: true,
			   get: function () { Object.defineProperty(src, "b", {enumerable: true}); return 1 }});
			 Object.defineProperty(src, "b", {value: 2, enumerable: false, configurable: true});
			 src.c = 3;
			 var o = {...src}; Object.keys(o).join(",") + ";" + o.b`, "a,b,c;2"},
		{"getter_deleting_a_later_symbol_key_drops_it",
			`var s = Symbol("s"); var src = {get a() { delete src[s]; return 1 }};
			 src[s] = 7; var o = {...src};
			 Object.getOwnPropertySymbols(o).length + ";" + Object.keys(o).join(",")`, "0;a"},
		{"object_rest_rechecks_too",
			`var src = {get a() { delete src.b; return 1 }, b: 2};
			 var {...r} = src; Object.keys(r).join(",") + ";" + ("b" in r)`, "a;false"},
		{"object_rest_with_excluded_names_rechecks_too",
			`var src = {z: 0, get a() { delete src.b; return 1 }, b: 2};
			 var {z, ...r} = src; Object.keys(r).join(",") + ";" + ("b" in r)`, "a;false"},
		// A deleted key must be skipped, never Get: a Get would walk the prototype chain and copy an inherited value.
		{"deleted_key_is_not_read_from_the_prototype",
			`Object.prototype.b = "inherited";
			 var src = {get a() { delete src.b; return 1 }, b: 2};
			 var o = {...src}; var out = Object.keys(o).join(",") + ";" + Object.prototype.hasOwnProperty.call(o, "b");
			 delete Object.prototype.b; out`, "a;false"},
		// The key list is a one-shot snapshot: a key a getter adds is not visited.
		{"getter_adding_a_key_does_not_copy_it",
			`var src = {get a() { src.z = 9; return 1 }, b: 2};
			 var o = {...src}; Object.keys(o).join(",")`, "a,b"},
		// The re-check is [[GetOwnProperty]], not "has a getter": a set-only accessor is enumerable, so the key is
		// copied with the undefined that Get returns.
		{"setter_only_key",
			`var src = {};
			 Object.defineProperty(src, "a", {set: function (v) {}, enumerable: true, configurable: true});
			 src.b = 1; var o = {...src};
			 Object.keys(o).join(",") + ";" + String(o.a) + ";" + Object.getOwnPropertyDescriptor(o, "a").writable`,
			"a,b;undefined;true"},
		// A getter that deletes itself still yields its return value: the re-check runs before the Get.
		{"getter_deleting_itself_still_copies_its_value",
			`var src = {get a() { delete src.a; return 5 }, b: 2}; var o = {...src};
			 Object.keys(o).join(",") + ";" + o.a + ";" + ("a" in src)`, "a,b;5;false"},
		// A key that is non-enumerable throughout is still never copied and its getter never runs.
		{"static_non_enumerable_still_skipped",
			`var log = ""; var src = {a: 1};
			 Object.defineProperty(src, "hidden", {enumerable: false, get: function () { log += "H"; return 9 }});
			 src.b = 2; var o = {...src};
			 Object.keys(o).join(",") + ";" + ("hidden" in o) + ";" + log`, "a,b;false;"},
		// A function's own length/name/prototype are non-enumerable and must not be copied.
		{"function_source_copies_only_its_own_enumerables",
			`function f(a, b) { return a + b } f.own = 1; var o = {...f};
			 Object.keys(o).join(",") + ";" + ("length" in o) + ";" + ("prototype" in o)`, "own;false;false"},
		// A private field is not an own property, and no live re-check can resurrect it.
		{"private_field_never_copied",
			`class C { #p = 1; m() { return {...this} } get pub() { return 2 } }
			 var o = new C(); o.q = 3; Object.keys(o.m()).join(",")`, "q"},
		{"key_order_unchanged",
			`var s1 = Symbol("s1"); var src = {z: 1, 2: "two", a: 3, 0: "zero"}; src[s1] = 4;
			 var o = {...src}; Object.keys(o).join(",") + ";" + o[Object.getOwnPropertySymbols(o)[0]]`,
			"0,2,z,a;4"},
		{"getters_run_once_in_key_order",
			`var log = ""; var src = {get a() { log += "a"; return 1 }, get b() { log += "b"; return 2 }, c: 3};
			 var o = {...src}; log + ";" + (o.a + o.b + o.c)`, "ab;6"},
		// Object.assign re-performs [[GetOwnProperty]] per key and is written on [[Set]]: the control.
		{"object_assign_unaffected",
			`var src = {get a() { delete src.b; return 1 }, b: 2};
			 var o = Object.assign({}, src); Object.keys(o).join(",")`, "a"},
		// The re-check asks ownEntry for flags, which above propHashThreshold (32) answers from the property hash
		// index and treats an index miss as authoritative. So spread relies on every entry of an indexed object
		// being in its index; an unindexed entry would silently drop that key. These sources cross the threshold,
		// and the second crosses it again after a delete pass compacted the entry array and re-grew it.
		{"large_indexed_source_copies_every_key",
			`var src = {}; for (var i = 0; i < 200; i++) { src["k" + i] = i }
			 var o = {...src}; Object.keys(o).length + ";" + o.k0 + ";" + o.k199 + ";" + Object.keys(o)[57]`,
			"200;0;199;k57"},
		{"large_source_survives_delete_then_regrow",
			`var src = {}; for (var i = 0; i < 120; i++) { src["k" + i] = i }
			 for (var j = 0; j < 120; j += 3) { delete src["k" + j] }
			 for (var n = 0; n < 40; n++) { src["z" + n] = n }
			 var o = {...src}; var keys = Object.keys(o);
			 keys.length + ";" + o.k1 + ";" + o.z39 + ";" + ("k0" in o)`, "120;1;39;false"},
		{"large_source_object_rest_copies_every_key",
			`var src = {}; for (var i = 0; i < 90; i++) { src["k" + i] = i }
			 var {k0, k89, ...rest} = src;
			 Object.keys(rest).length + ";" + ("k0" in rest) + ";" + ("k89" in rest) + ";" + rest.k45`,
			"88;false;false;45"},
		// Indexed builtin namespaces are all non-enumerable throughout, so they copy to {}.
		{"builtin_namespaces_copy_nothing",
			`Object.keys({...Math}).length + ";" + Object.keys({...JSON}).length + ";" +
			 Object.keys({...Object.prototype}).length`, "0;0;0"},
		{"exotic_sources_unaffected",
			`JSON.stringify({...[1, , 3]}) + ";" + JSON.stringify({...Object("ab")}) + ";" +
			 JSON.stringify({...new Uint8Array([7, 8])})`,
			`{"0":1,"2":3};{"0":"a","1":"b"};{"0":7,"1":8}`},
	} {
		for _, tr := range spreadTiers {
			if got := evalStrTier(t, c.src, tr.opts...); got != c.want {
				t.Errorf("%s [%s]: got %q, want %q", c.name, tr.name, got, c.want)
			}
		}
	}
}
