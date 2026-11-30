//go:build arm64 || amd64

package runtime

import "testing"

// TestBoxWritesInMachineCode: a boxed local written inline holds what the bytecode tier's holds, for
// values of each kind: those holding no ref stored in place, a string, an object and a function
// through the kernel's barrier.
func TestBoxWritesInMachineCode(t *testing.T) {
	p := compileProgram(t, `function run() {
			let v = 0; const read = () => v; const out = [];
			for (const x of [1.5, -0, true, false, undefined, null, "s", {k: 1}, [2], read, 7n, NaN]) {
				v = x; out.push(typeof read() + ":" + String(read() && read().k !== undefined ? read().k : read()));
			}
			let n = 0; const inc = () => n; for (let i = 0; i < 100; i++) { n = n + i; } out.push(inc());
			return out.join("|");
		}
		run()`)
	if got, want := runGetPropProgram(t, p, true), runGetPropProgram(t, p, false); got != want {
		t.Fatalf("native %q\nbytecode %q", got, want)
	}
}

// TestUpvalueWritesInMachineCode: a closure's write to its upvalue run inline leaves what the bytecode
// tier's leaves, for values of each kind, through two closures sharing the box, and a write in the
// binding's dead zone throws.
func TestUpvalueWritesInMachineCode(t *testing.T) {
	p := compileProgram(t, `function mk() {
			let a = 0, b = 1; const set = v => { a = v; b = b + 1; }; const get = () => [typeof a, String(a), b].join();
			return [set, get];
		}
		function run() {
			const [set, get] = mk(); const out = [];
			for (const x of [2.5, -0, true, null, undefined, "s", {}, 9n]) { set(x); out.push(get()); }
			for (let i = 0; i < 100; i++) set(i); out.push(get());
			function tdz() { const w = () => { late = 1; }; try { w(); } catch (e) { out.push(e.constructor.name); } let late = 0; w(); return late; }
			out.push(tdz());
			return out.join("|");
		}
		run()`)
	if got, want := runGetPropProgram(t, p, true), runGetPropProgram(t, p, false); got != want {
		t.Fatalf("native %q\nbytecode %q", got, want)
	}
}
