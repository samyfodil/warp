package runtime

import "testing"

// TestIteratorNextCalledWithNoArgument covers iterNext/iterNextCached. IteratorNext(iteratorRecord)
// with no `value` is `? Call(nextMethod, iterator)` — no argument at all. Passing an explicit undefined
// is observable: arguments.length reads 1 and a `next(v = …)` default never fires. `yield*` is the one
// place that DOES forward a value (« received.[[Value]] »), and it has its own opcode.
func TestIteratorNextCalledWithNoArgument(t *testing.T) {
	got := runWithBuiltins(t, `var log = [];
		function mk(tag) {
			return { [Symbol.iterator]() { return this; },
			         next(v = "DEFAULT") { log.push(tag + ":" + arguments.length + ":" + v); return { done: true }; } };
		}
		for (var x of mk("for-of"));
		[...mk("spread")];
		Array.from(mk("Array.from"));
		var [d] = mk("destructuring");
		new Set(mk("Set"));
		Object.groupBy(mk("groupBy"), () => 0);
		function* g() { yield* mk("yield*"); }
		for (var y of g());`, `log.join(",")`)
	want := "for-of:0:DEFAULT,spread:0:DEFAULT,Array.from:0:DEFAULT,destructuring:0:DEFAULT," +
		"Set:0:DEFAULT,groupBy:0:DEFAULT,yield*:1:DEFAULT" // yield* forwards received.[[Value]] (undefined here), so arguments.length is 1
	if got != want {
		t.Errorf("got  %q\nwant %q", got, want)
	}
}

// TestIteratorCloseThrowCompletionKeepsOriginal covers iterCloseThrowCompletion, used by the
// Async-from-Sync adapter's close-on-rejection. IteratorClose(record, ThrowCompletion(v)) hits step 4
// — "If completion is a throw completion, return ? completion" — BEFORE step 5 (innerResult is a
// throw) and step 6 (innerResult is not an Object). So a `return()` that throws, or that returns
// undefined (the common shape in the wild), cannot replace the reason the promise rejects with. The
// adapter must reject with the original value, not the close's TypeError.
func TestIteratorCloseThrowCompletionKeepsOriginal(t *testing.T) {
	for _, c := range []struct{ name, ret string }{
		{"return() yields a non-object", `return() { returnCount += 1; }`},
		{"return() throws", `return() { returnCount += 1; throw new Error("from return"); }`},
		{"return() yields an object", `return() { returnCount += 1; return {}; }`},
	} {
		t.Run(c.name, func(t *testing.T) {
			got := runWithBuiltins(t, `var log = []; var returnCount = 0;
				const syncIterator = { [Symbol.iterator]() { return {
					next() { return { value: Promise.reject("ORIGINAL"), done: false }; },
					`+c.ret+`
				}; } };
				async function* wrap() { yield* syncIterator; }
				wrap().next().then(v => log.push("fulfilled"), e => log.push("rejected:" + e));`,
				`log.join(",") + "|closes=" + returnCount`)
			if want := "rejected:ORIGINAL|closes=1"; got != want {
				t.Errorf("got %q, want %q", got, want)
			}
		})
	}
}
