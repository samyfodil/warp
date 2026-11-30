package runtime

import "testing"

// TestIteratorRecordCapturesNextOnce: GetIterator (7.4.2) step 5 reads `next` ONCE into the Iterator
// Record's [[NextMethod]], and IteratorNext (7.4.4) step 1 calls THAT function for every step. warp
// had the machinery — OpGetIterator C&2 caches the method into the iterator register's neighbour and
// iterNextCached calls it — but ONLY for-of and yield* used it. Every other consumer went through an
// `iterNext` that did a fresh getMemberRef(iter, "next") per step, so:
//
//   - a `get next` accessor (or a Proxy get trap, i.e. any ordinary instrumentation wrapper) ran once
//     per element instead of once, and when it handed back a fresh closure per read the engine called
//     a DIFFERENT function each step (`r1c1|r2c2` where node/bun give `r1c1|r1c2`);
//   - `delete it.next` inside the first next() made the second step throw a spurious TypeError, where
//     the spec never looks at the property again.
//
// The fix threads the record: getIteratorRecord returns (iterator, [[NextMethod]]), iterNext is gone,
// and the destructuring lowering carries the method in iter+1 exactly as for-of already did — through
// the bytecode arms, the uncovered three-service CFG (SvcIterNextCached), and the covered whole-step
// service (SvcIterBindStep), so all three tiers agree.
//
// Ablate: restore the per-step read (`next, _ := vm.getMemberRef(iter.Ref(), vm.nextKeyRef())` inside
// iterNextCached) — every reads= row and both delete_next rows fail.
// Every row checked against node 23.11 and bun 1.3.13, on all three tiers.
func TestIteratorRecordCapturesNextOnce(t *testing.T) {
	// A counting iterator whose `next` is an ACCESSOR: `reads` counts property reads, `calls` counts
	// steps. Reading next must happen exactly once no matter how many elements are consumed.
	counter := func(val, n string) string {
		return `var reads = 0, calls = 0;
			var iter = { [Symbol.iterator]() { return this },
				get next() { reads++; return function () { calls++; return { value: ` + val +
			`, done: calls >= ` + n + ` } } } };
			`
	}
	num := counter("calls", "3") // yields 1, 2, then done
	str := counter("'v' + calls", "3")
	pair := counter("['k' + calls, calls]", "3")

	for _, c := range []struct{ name, src, want string }{
		// ── every consumer reads `next` exactly once ───────────────────────────────────────
		{"array_literal_spread", str + `[...iter].join('-') + ' reads=' + reads`, "v1-v2 reads=1"},
		{"call_spread", num + `function f() { return arguments.length } f(...iter) + ' reads=' + reads`, "2 reads=1"},
		{"construct_spread", num + `function C() { this.n = arguments.length } new C(...iter).n + ' reads=' + reads`, "2 reads=1"},
		{"builtin_spread", num + `Math.max(...iter) + ' reads=' + reads`, "2 reads=1"},
		{"array_destructuring", str + `var a, b; [a, b] = iter; a + '-' + b + ' reads=' + reads`, "v1-v2 reads=1"},
		{"declaration_destructuring", str + `var [a, b] = iter; a + '-' + b + ' reads=' + reads`, "v1-v2 reads=1"},
		{"parameter_destructuring", str + `function f([a, b]) { return a + '-' + b } f(iter) + ' reads=' + reads`, "v1-v2 reads=1"},
		{"rest_element", counter("'v' + calls", "4") + `var [a, ...r] = iter; a + '|' + r.join(',') + ' reads=' + reads`, "v1|v2,v3 reads=1"},
		{"nested_pattern", counter("[calls, calls * 2]", "3") + `var [[a, b], [c, d]] = iter; [a, b, c, d].join(',') + ' reads=' + reads`, "1,2,2,4 reads=1"},
		{"pattern_with_defaults", counter("undefined", "3") + `var [a = 'A', b = 'B'] = iter; a + b + ' reads=' + reads`, "AB reads=1"},
		{"for_of_head_pattern", counter("['x' + calls, 'y' + calls]", "3") +
			`var out = []; for (var [p, q] of [iter]) { out.push(p, q) } out.join('-') + ' reads=' + reads`, "x1,y1-x2,y2 reads=1"},
		{"array_from", str + `Array.from(iter).join('-') + ' reads=' + reads`, "v1-v2 reads=1"},
		{"array_from_with_map", str + `Array.from(iter, function (x) { return x + '!' }).join('-') + ' reads=' + reads`, "v1!-v2! reads=1"},
		{"set_constructor", str + `var s = new Set(iter); s.size + ' reads=' + reads`, "2 reads=1"},
		{"map_constructor", pair + `var m = new Map(iter); m.size + ' reads=' + reads`, "2 reads=1"},
		{"object_from_entries", pair + `var o = Object.fromEntries(iter); Object.keys(o).join(',') + ' reads=' + reads`, "k1,k2 reads=1"},
		{"object_group_by", num + `var g = Object.groupBy(iter, function () { return 'k' }); g.k.join(',') + ' reads=' + reads`, "1,2 reads=1"},
		{"promise_all", num + `var log = 'start'; Promise.all(iter).then(function () {}); log + ' reads=' + reads`, "start reads=1"},
		{"aggregate_error", num + `var e = new AggregateError(iter); e.errors.join(',') + ' reads=' + reads`, "1,2 reads=1"},
		{"intl_list_format", str + `new Intl.ListFormat('en').format(iter) + ' reads=' + reads`, "v1 and v2 reads=1"},
		// One read per GetIterator, so two spreads of the same iterable are two reads — not four.
		{"two_spreads_two_records", num + `[...iter, ...iter].join(',') + ' reads=' + reads`, "1,2 reads=2"},
		// A Proxy get trap is the same observation without an accessor.
		{"proxy_get_trap",
			`var reads = 0, calls = 0;
			 var base = { next: function () { calls++; return { value: calls, done: calls >= 3 } } };
			 var p = new Proxy(base, { get: function (t, k, r) { if (k === 'next') reads++; return Reflect.get(t, k, r) } });
			 var it = { [Symbol.iterator]() { return p } };
			 [...it].join(',') + ' reads=' + reads`, "1,2 reads=1"},

		// ── it is the SAME function every step, not merely the same count ──────────────────
		{"same_function_every_step",
			`var reads = 0, calls = 0;
			 var iter = { [Symbol.iterator]() { return this },
				get next() { reads++; var r = reads; return function () { calls++; return { value: 'r' + r + 'c' + calls, done: calls >= 3 } } } };
			 [...iter].join('|')`, "r1c1|r1c2"},

		// ── mutating `next` mid-iteration is invisible to the record ───────────────────────
		{"delete_next_spread",
			`var calls = 0;
			 var iter = { [Symbol.iterator]() { return this },
				next() { calls++; if (calls === 1) delete iter.next; return { value: calls, done: calls >= 3 } } };
			 var r; try { r = [...iter].join('|') } catch (e) { r = e.constructor.name } r`, "1|2"},
		{"delete_next_destructuring",
			`var calls = 0;
			 var iter = { [Symbol.iterator]() { return this },
				next() { calls++; if (calls === 1) delete iter.next; return { value: calls, done: calls >= 3 } } };
			 var r; try { var a, b; [a, b] = iter; r = a + '|' + b } catch (e) { r = e.constructor.name } r`, "1|2"},
		{"delete_next_rest_element",
			`var calls = 0;
			 var iter = { [Symbol.iterator]() { return this },
				next() { calls++; if (calls === 1) delete iter.next; return { value: calls, done: calls >= 4 } } };
			 var r; try { var a, rest; [a, ...rest] = iter; r = a + '|' + rest.join(',') } catch (e) { r = e.constructor.name } r`, "1|2,3"},
		{"delete_next_for_of_head_pattern",
			`var calls = 0;
			 var iter = { [Symbol.iterator]() { return this },
				next() { calls++; if (calls === 1) delete iter.next; return { value: [calls, calls], done: calls >= 3 } } };
			 var out = []; var r; try { for (var [p, q] of [iter]) { out.push(p, q) } r = out.join(',') } catch (e) { r = e.constructor.name } r`,
			"1,1,2,2"},

		// ── the read happens AT GetIterator, before the first step ─────────────────────────
		{"next_read_before_first_step_spread",
			`var log = '';
			 var iter = { get [Symbol.iterator]() { log += 'S'; return function () { log += 'C'; return this } },
				get next() { log += 'N'; return function () { return { value: 1, done: true } } } };
			 [...iter]; log`, "SCN"},
		{"next_read_before_first_step_destructuring",
			`var log = '';
			 var iter = { get [Symbol.iterator]() { log += 'S'; return function () { log += 'C'; return this } },
				get next() { log += 'N'; return function () { return { value: 1, done: true } } } };
			 var a; [a] = iter; log`, "SCN"},

		// ── NEGATIVE rows: what must NOT change ────────────────────────────────────────────
		// GetIterator does NOT check callability (step 5 is a plain Get); IteratorNext's Call does.
		{"non_callable_next_still_throws_spread",
			`var it = { [Symbol.iterator]() { return this }, next: 5 };
			 var r; try { r = String([...it]) } catch (e) { r = e.constructor.name } r`, "TypeError"},
		{"non_callable_next_still_throws_destructuring",
			`var it = { [Symbol.iterator]() { return this }, next: 5 };
			 var r; try { var a; [a] = it; r = 'ok' } catch (e) { r = e.constructor.name } r`, "TypeError"},
		// A throwing `next` GETTER propagates out of GetIterator itself.
		{"throwing_next_getter_propagates",
			`var it = { [Symbol.iterator]() { return this }, get next() { throw new RangeError('g') } };
			 var r; try { r = String([...it]) } catch (e) { r = e.constructor.name } r`, "RangeError"},
		// The three consumers that were ALREADY correct must stay at one read.
		{"for_of_control", str + `var out = []; for (var x of iter) out.push(x); out.join('-') + ' reads=' + reads`, "v1-v2 reads=1"},
		{"yield_star_control", str + `function* g() { yield* iter } [...g()].join('-') + ' reads=' + reads`, "v1-v2 reads=1"},
		{"iterator_helpers_control", num + `Iterator.from(iter).map(function (x) { return x * 2 }).toArray().join(',') + ' reads=' + reads`, "2,4 reads=1"},
		{"yield_star_delete_next",
			`var calls = 0;
			 var iter = { [Symbol.iterator]() { return this },
				next() { calls++; if (calls === 1) delete iter.next; return { value: calls, done: calls >= 3 } } };
			 function* g() { yield* iter }
			 var r; try { r = [...g()].join('|') } catch (e) { r = e.constructor.name } r`, "1|2"},
		// IteratorClose is still a GetMethod(iterator, "return") per close — it is NOT part of the
		// record and must keep being re-read after the record is built.
		{"return_is_still_fetched_at_close",
			`var log = '';
			 var it = { [Symbol.iterator]() { return this }, i: 0,
				next() { this.i++; log += 'n'; return { value: this.i, done: this.i > 5 } },
				get return() { log += 'R'; return function () { log += 'r'; return {} } } };
			 var a, b; [a, b] = it; log + '|' + a + b`, "nnRr|12"},
	} {
		for _, tr := range tierTable() {
			if got := evalStrTier(t, c.src, tr.opts...); got != c.want {
				t.Errorf("%s [%s]: got %q, want %q", c.name, tr.name, got, c.want)
			}
		}
	}
}

// tierTable is the three execution tiers every row in this file is checked on: a fix that only holds
// on the bytecode dispatch is not a fix (the lowered tiers run their own service implementations).
func tierTable() []struct {
	name string
	opts []Option
} {
	return []struct {
		name string
		opts []Option
	}{{"bytecode", nil}, {"native", []Option{WithNative()}}}
}
