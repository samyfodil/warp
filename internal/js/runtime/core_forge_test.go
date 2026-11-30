package runtime

import "testing"

// TestCoreIteratorNamespaceForgery: a module namespace holds its bindings as boxes, under its export
// names in code-unit order, so exports named as an iterator's private slots give an object whose
// first entries look like that iterator's. They are no private entries, so each next() is a TypeError.
func TestCoreIteratorNamespaceForgery(t *testing.T) {
	entry := `globalThis.__out = "";
import("./m1.js").then(function (ns) {
  var nexts = [[].values().next, ''[Symbol.iterator]().next, new Map().values().next, new Set().values().next];
  globalThis.__out = nexts.map(function (next) {
    try { return JSON.stringify(next.call(ns)); } catch (e) { return e.constructor.name; }
  }).join();
}, function (e) { globalThis.__out += "ERR:" + e.constructor.name; });`
	files := map[string]string{
		"./m1.js": `var a = [7, 8], i = 0, k = 1, s = "xy", m = new Map([[1, 2]]);
export { a as "\0ArrayIterator.array", i as "\0ArrayIterator.index", k as "\0ArrayIterator.kind" };
export { s as "\0StringIterator.string", i as "\0StringIterator.index" };
export { m as "\0MapIterator.map", i as "\0MapIterator.nextIndex", k as "\0MapIterator.kind" };`,
	}
	const want = "TypeError,TypeError,TypeError,TypeError"
	for _, tier := range moduleTiers {
		t.Run(tier.name, func(t *testing.T) {
			if got := runModuleGraphOut(t, entry, files, tier.opts...); got != want {
				t.Fatalf("got %q, want %q", got, want)
			}
		})
	}
}
