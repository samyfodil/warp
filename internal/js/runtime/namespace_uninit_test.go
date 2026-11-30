package runtime

import (
	"testing"

	"github.com/samyfodil/warp/internal/bytecode"
	"github.com/samyfodil/warp/internal/value"
)

// A Module Namespace export whose binding is still in its TDZ is a ReferenceError, not undefined.
//
// A module that imports ITSELF observes its own namespace mid-evaluation, so an exported `let` above
// the import's use site is uninitialized: the namespace entry is a proper own key from link time
// (created by buildModuleNamespace, aliasing the module env's binding box), and only its VALUE is
// absent — the box holds the Missing sentinel. Reading it must throw.
//
// And it is not only [[Get]]: the spec defines a namespace's [[GetOwnProperty]] as
// `? O.[[Get]](P, O)`, so every operation that reports on an own export inherits the throw —
// getOwnPropertyDescriptor, hasOwnProperty, propertyIsEnumerable, Object.keys, for-in, and the
// `Receiver.[[GetOwnProperty]]` step of an ordinary [[Set]] whose receiver is the namespace.
//
// runSelfImportingModule runs each body as a module that imports itself, so `self.local` is observed
// while `local` is in its TDZ.
func TestNamespaceUninitializedExportThrows(t *testing.T) {
	cases := []struct {
		name, body string
		want       value.Value
	}{
		// The [[GetOwnProperty]]-derived operations, each defined via [[Get]]. (Plain [[Get]] itself is
		// a gap, see TestNamespaceUninitializedExportGetGap.)
		{"getOwnPropertyDescriptor throws", `
			try { Object.getOwnPropertyDescriptor(self, 'local'); $report(0) }
			catch (e) { $report(e instanceof ReferenceError ? 1 : -1) }`, value.Number(1)},
		{"hasOwnProperty throws", `
			try { Object.prototype.hasOwnProperty.call(self, 'local'); $report(0) }
			catch (e) { $report(e instanceof ReferenceError ? 1 : -1) }`, value.Number(1)},
		{"propertyIsEnumerable throws", `
			try { Object.prototype.propertyIsEnumerable.call(self, 'local'); $report(0) }
			catch (e) { $report(e instanceof ReferenceError ? 1 : -1) }`, value.Number(1)},
		{"Object.keys throws", `
			try { Object.keys(self); $report(0) } catch (e) { $report(e instanceof ReferenceError ? 1 : -1) }`, value.Number(1)},
		// The loop BODY must be observable: an empty for-in body can be elided, and then nothing
		// enumerates and nothing throws — the test would pass for the wrong reason.
		{"for-in throws", `
			var seen = 0;
			try { for (var k in self) { seen = seen + 1 } $report(0) }
			catch (e) { $report(e instanceof ReferenceError && seen === 0 ? 1 : -1) }`, value.Number(1)},

		// The binding is nonetheless a real own key — it is the VALUE that is absent. These would pass
		// if the export had simply been omitted from the namespace, so they pin that it was not.
		{"the export is still an own key", `
			$report(Object.getOwnPropertyNames(self).indexOf('local') >= 0 ? 1 : 0)`, value.Number(1)},
		{"delete of the export still fails", `
			$report(Reflect.deleteProperty(self, 'local') === false ? 1 : 0)`, value.Number(1)},
		{"the namespace [[Set]] still fails", `
			$report(Reflect.set(self, 'local', 1) === false ? 1 : 0)`, value.Number(1)},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := runSelfImportingModule(t, tc.body)
			if got != tc.want {
				t.Fatalf("got %v, want %v", got, tc.want)
			}
		})
	}

	// The control that matters most: reading the SAME export after its initializer has run must work,
	// so the fix cannot be "namespace reads always throw".
	t.Run("initialized export reads normally", func(t *testing.T) {
		art := compileModuleArt(t, `
			import * as self from 'self';
			export let local = 42;
			$report(self.local);
		`)
		got, _ := runImport(t, `import('mod').then(function(n){});`,
			func(_, spec string) (*bytecode.Artifact, string, error) { return art, "mod", nil })
		if got != value.Number(42) {
			t.Fatalf("got %v, want 42", got)
		}
	})
}

// runSelfImportingModule evaluates body inside a module that imports itself and declares
// `export let local` AFTER it, so `self.local` is observed in its TDZ. Returns whatever $report saw.
func runSelfImportingModule(t *testing.T, body string) value.Value {
	t.Helper()
	art := compileModuleArt(t, `
		import * as self from 'self';
		`+body+`
		export let local = 42;
	`)
	got, _ := runImport(t, `import('mod').then(function(n){});`,
		func(_, spec string) (*bytecode.Artifact, string, error) { return art, "mod", nil })
	return got
}

// Enumeration can throw for reasons unrelated to namespaces (a proxy ownKeys/getOwnPropertyDescriptor
// trap) and that throw must be catchable by JS in the same dispatch invocation: a JS→JS call stays in
// one dispatch loop, so the error must route through the loop's catch, however many frames up the
// handler sits.
func TestForInThrowIsCatchableInTheSameFrame(t *testing.T) {
	cases := []struct {
		name, src string
		want      value.Value
	}{
		{"a throwing ownKeys trap is catchable here", `(function(){
			var p = new Proxy({}, { ownKeys: function(){ throw new RangeError("keys") } });
			try { for (var k in p) {} } catch (e) { return e instanceof RangeError ? 1 : -1 }
			return 0 })()`, value.Number(1)},
		{"...and still catchable one frame up", `(function(){
			var p = new Proxy({}, { ownKeys: function(){ throw new RangeError("keys") } });
			function loop(){ for (var k in p) {} }
			try { loop() } catch (e) { return e instanceof RangeError ? 1 : -1 }
			return 0 })()`, value.Number(1)},
		{"a throwing getOwnPropertyDescriptor trap is catchable here", `(function(){
			var p = new Proxy({a:1}, { getOwnPropertyDescriptor: function(){ throw new RangeError("d") } });
			try { for (var k in p) {} } catch (e) { return e instanceof RangeError ? 1 : -1 }
			return 0 })()`, value.Number(1)},
		// The control: ordinary enumeration is unaffected.
		{"ordinary for-in still enumerates", `(function(){
			var o = {a:1,b:2,c:3}, n = 0; for (var k in o) { n = n + 1 } return n })()`, value.Number(3)},
	}
	runTierCases(t, cases)
}

// The [[Get]] half of the same bug, NOT fixed — recorded so the next attempt starts from the reason.
//
// Adding the throw at readMember's data-property return (the generic own/proto read) does fix
// namespace/internals/get-str-found-uninit.js and delete-exported-uninit.js, but it REGRESSES
// module-code/instn-iee-bndng-{cls,const,let}.js: this engine models an INDIRECT export's identifier
// read (`export { A as B } from './m'` and then a bare `A`/`B`) as a property get on the source
// module's namespace. A blanket namespace-[[Get]] throw therefore also fires for `typeof A`, which the
// spec requires to be "undefined" — typeof exempts an unresolvable IDENTIFIER reference, though not a
// property reference like `typeof ns.local`, which must throw.
//
// So the fix needs the [[Get]] to distinguish a real JS property access on a namespace from an internal
// binding resolution that merely reuses the same helper. Six of the nine corpus files are fixed without
// it (via [[GetOwnProperty]]); trading three passing files for the last two is not worth it.
func TestNamespaceUninitializedExportGetGap(t *testing.T) {
	t.Skip("known gap: a namespace [[Get]] of a TDZ export should throw ReferenceError, but the throw " +
		"cannot go in readMember without breaking `typeof <indirect-export-identifier>` — see the comment")
}
