package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/samyfodil/warp/js"
)

// TestColdPartsStackLines: a property read's slow path, its template's cold part, is linked after the
// rest of its function's code (baseline.Linker.placeIsland), and the getter the kernel calls from
// there (handGetterCall) returns into it. A stack the getter takes must still name the line of the
// read, and a throw from it reach the try around the read: the caller's frame maps a return address
// in the cold part to its instruction (vm.nativePCAt). The reads run a few times, so the getter's
// call goes from machine code once their inline caches know the accessor.
//
// Ablate: drop nativePCAt's look at Fn.ColdOffs; the stacks name the script's last line.
func TestColdPartsStackLines(t *testing.T) {
	if !js.NativeSupported() {
		t.Skip("no machine code on this platform")
	}
	file := filepath.Join(t.TempDir(), "cold.js")
	src := `var o = {get x() { return new Error().stack.split("\n")[2] }};
function f(o) {
  return o.x
}
var s = [];
for (var i = 0; i < 6; i++) s.push(/:(\d+):/.exec(f(o))[1]);
console.log(s.join());
Object.defineProperty(globalThis, "h", {get() { return new Error().stack.split("\n")[2] }, configurable: true});
function g() {
  return h
}
s = [];
for (var i = 0; i < 6; i++) s.push(/:(\d+):/.exec(g())[1]);
console.log(s.join());
var n = 0; var p = {get x() { if (++n > 3) throw new Error("boom"); return n }};
function k(p) { try { return p.x } catch (e) { return "caught " + e.message } }
s = [];
for (var i = 0; i < 6; i++) s.push(k(p));
console.log(s.join());
`
	if err := os.WriteFile(file, []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	want := "3,3,3,3,3,3\n10,10,10,10,10,10\n1,2,3,caught boom,caught boom,caught boom"
	for _, tier := range []string{"aot", "jit"} {
		out, stderr, code := warpIn(t, ".", "", nil, "-node", "-tier", tier, file)
		if code != 0 || strings.TrimSpace(out) != want {
			t.Errorf("-tier %s: exit %d, printed %q, want %q; stderr %s", tier, code, out, want, stderr)
		}
	}
}
