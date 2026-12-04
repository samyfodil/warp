package runtime

import "testing"

// Iterating a non-iterable asynchronously throws V8's TypeErrors: a nullish source is read for
// @@asyncIterator, a for await names its source, an async generator's yield* calls the method it
// found (undefined when there is none), and an @@asyncIterator that returns a primitive says so. Each
// row is node 23.11's message.
func TestAsyncIterableMessage(t *testing.T) {
	cases := []struct{ src, want string }{
		{`for await (const x of null);`, "TypeError: Cannot read properties of null (reading 'Symbol(Symbol.asyncIterator)')"},
		{`for await (const x of undefined);`, "TypeError: Cannot read properties of undefined (reading 'Symbol(Symbol.asyncIterator)')"},
		{`var o = { [Symbol.asyncIterator]: 5 }; for await (const x of o);`, "TypeError: o is not async iterable"},
		{`var o = { [Symbol.iterator]: 5 }; for await (const x of o);`, "TypeError: o is not async iterable"},
		{`var v = 7; for await (const x of v);`, "TypeError: v is not async iterable"},
		{`var o = { [Symbol.asyncIterator]() { return 1 } }; for await (const x of o);`, "TypeError: Result of the Symbol.asyncIterator method is not an object"},
		{`var v = {}; async function* g() { yield* v } await g().next();`, "TypeError: undefined is not a function"},
		{`var v = { [Symbol.iterator]: 's' }; async function* g() { yield* v } await g().next();`, `TypeError: string "s" is not a function`},
		{`async function* g() { yield* { [Symbol.asyncIterator]: 5 } } await g().next();`, "TypeError: number 5 is not a function"},
		{`async function* g() { yield* 7 } await g().next();`, "TypeError: undefined is not a function"},
		{`async function* g() { yield* null } await g().next();`, "TypeError: Cannot read properties of null (reading 'Symbol(Symbol.asyncIterator)')"},
		{`async function* g() { yield* undefined } await g().next();`, "TypeError: Cannot read properties of undefined (reading 'Symbol(Symbol.asyncIterator)')"},
		{`var o = { [Symbol.asyncIterator]() { return 1 } }; async function* g() { yield* o } await g().next();`, "TypeError: Result of the Symbol.asyncIterator method is not an object"},
	}
	for _, c := range cases {
		src := `(async () => { try { ` + c.src + ` $report('no throw') } catch (e) { $report(e.constructor.name + ": " + e.message) } })()`
		for _, tr := range stackTiers {
			if got := reportOut(t, src, tr.opts...); got != c.want {
				t.Errorf("%s [%s]: got %q, want %q", c.src, tr.name, got, c.want)
			}
		}
	}
}
