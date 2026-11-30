package runtime

import "testing"

// TestReflectionKernelsNamespace: Object.isFrozen/isSealed/isExtensible, Reflect.isExtensible,
// getOwnPropertyDescriptor, propertyIsEnumerable and Reflect.getPrototypeOf of a module namespace
// (no internal cell, its exports shared boxes), warmed so machine code calls the kernels, answer as
// the namespace's own methods do: its exports writable and not configurable, and a ReferenceError for
// an export still uninitialized when it is read (isFrozen answers false at an initialized export
// before it reaches one). The want is what node v26.0.0 prints for the same graph.
func TestReflectionKernelsNamespace(t *testing.T) {
	files := map[string]string{
		"./a.js":  `import "./m1.js"; globalThis.__out += "|end";`,
		"./m1.js": `import * as ns from "./m2.js"; export var early = 0; export let later = 1; export const ready = 2; globalThis.__out += "m1;";`,
		"./m3.js": `export const done = 3; export let v = 1;`,
		"./m2.js": `import * as m3 from "./m3.js";
import * as ns from "./m1.js";
const r = [];
const t = f => { try { return String(f()); } catch (e) { return e.constructor.name; } };
for (let i = 0; i < 300; i++) {
  const row = [t(() => Object.isFrozen(m3)), t(() => Object.isSealed(m3)), t(() => Object.isExtensible(m3)), t(() => Reflect.isExtensible(m3)),
    t(() => JSON.stringify(Object.getOwnPropertyDescriptor(m3, "done"))), t(() => JSON.stringify(Reflect.getOwnPropertyDescriptor(m3, "v"))),
    t(() => Object.prototype.propertyIsEnumerable.call(m3, "done")), t(() => Reflect.getPrototypeOf(m3)),
    t(() => Object.isFrozen(ns)), t(() => Object.isSealed(ns)), t(() => Object.prototype.propertyIsEnumerable.call(ns, "later")),
    t(() => Object.getOwnPropertyDescriptor(ns, "later"))].join(",");
  if (i === 0 || i === 299) r.push(row);
}
globalThis.__out += r.join("/") + ";";`,
	}
	const want = `false,true,false,false,{"value":3,"writable":true,"enumerable":true,"configurable":false},{"value":1,"writable":true,"enumerable":true,"configurable":false},true,null,false,ReferenceError,ReferenceError,ReferenceError/false,true,false,false,{"value":3,"writable":true,"enumerable":true,"configurable":false},{"value":1,"writable":true,"enumerable":true,"configurable":false},true,null,false,ReferenceError,ReferenceError,ReferenceError;m1;|end`
	for _, tier := range moduleTiers {
		t.Run(tier.name, func(t *testing.T) {
			if got := runModuleGraphOut(t, graphEntry, files, tier.opts...); got != want {
				t.Fatalf("__out =\n got %q\nwant %q", got, want)
			}
		})
	}
}
