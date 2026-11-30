package runtime

import (
	"testing"
)

// TestModuleNamespaceDefineOwnPropertyTDZ pins the Module Namespace exotic [[DefineOwnProperty]]
// (10.4.6.7) step 2: `Let current be ? O.[[GetOwnProperty]](P)` is a real call with a real abrupt
// completion, and the namespace's [[GetOwnProperty]] (10.4.6.5) step 4 reads the binding through
// `? O.[[Get]](P, O)`, which is a ReferenceError while that export is still uninitialized (10.4.6.8
// step 10).
//
// namespaceStringDefine must run nsOwnPropertyGuard first (the same [[GetOwnProperty]] preamble every
// other namespace operation uses), so a TDZ export throws a ReferenceError from BOTH
// Reflect.defineProperty and Object.defineProperty, as node and bun do, instead of reporting false.
func TestModuleNamespaceDefineOwnPropertyTDZ(t *testing.T) {
	files := map[string]string{
		// m1 imports m2, so m2's body runs while m1's own `later`/`ready` are still uninitialized.
		"./a.js":  `import "./m1.js"; globalThis.__out += "|end";`,
		"./m1.js": `import * as ns from "./m2.js"; export let later = 1; export const ready = 2; globalThis.__out += "m1;";`,
		"./m3.js": `export const done = 3;`,
		"./m2.js": `import * as m3 from "./m3.js";
import * as ns from "./m1.js";
let r = "";
try { r += "reflect:" + Reflect.defineProperty(ns, "later", { value: 1 }) + ";"; } catch (e) { r += "reflect-" + e.constructor.name + ";"; }
try { Object.defineProperty(ns, "later", { value: 1 }); r += "obj-ok;"; } catch (e) { r += "obj-" + e.constructor.name + ";"; }
try { r += "absent:" + Reflect.defineProperty(ns, "nope", { value: 1 }) + ";"; } catch (e) { r += "absent-" + e.constructor.name + ";"; }
try { r += "sym:" + Reflect.defineProperty(ns, Symbol.iterator, { value: 1 }) + ";"; } catch (e) { r += "sym-" + e.constructor.name + ";"; }
try { r += "same:" + Reflect.defineProperty(m3, "done", { value: 3 }) + ";"; } catch (e) { r += "same-" + e.constructor.name + ";"; }
try { r += "diff:" + Reflect.defineProperty(m3, "done", { value: 4 }) + ";"; } catch (e) { r += "diff-" + e.constructor.name + ";"; }
try { r += "ro:" + Reflect.defineProperty(m3, "done", { writable: false }) + ";"; } catch (e) { r += "ro-" + e.constructor.name + ";"; }
globalThis.__out += r;`,
	}
	// The tail rows are the negative half, on m3's fully evaluated namespace: no binding to read, so
	// no throw.
	const want = "reflect-ReferenceError;obj-ReferenceError;absent:false;sym:false;same:true;diff:false;ro:false;m1;|end"
	for _, tier := range moduleTiers {
		t.Run(tier.name, func(t *testing.T) {
			if got := runModuleGraphOut(t, graphEntry, files, tier.opts...); got != want {
				t.Fatalf("__out =\n got %q\nwant %q", got, want)
			}
		})
	}
}
