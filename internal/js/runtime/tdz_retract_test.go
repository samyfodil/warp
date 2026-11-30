package runtime

import (
	"strings"
	"testing"

	"github.com/samyfodil/warp/internal/bytecode"
	"github.com/samyfodil/warp/internal/compiler"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/parser"
)

// TestTDZRetractedLoads runs let/const bindings whose scope-entry dead-zone load the compiler retracts
// (every read follows the initializer) next to ones that must keep it (a read, typeof or write before
// the initializer, a switch case, a closure, a later iteration), on both tiers.
func TestTDZRetractedLoads(t *testing.T) {
	cases := []struct{ name, src, want string }{
		{"straight line", `(function(){ let s = 0; for (let i = 0; i < 5; i++) { const v = i * 2; s += v } const r = s + 1; return String(r) })()`, "21"},
		{"bare let each iteration", `(function(){ var r = []; for (var i = 0; i < 2; i++) { let a; r.push(String(a)); a = i + 5 } return r.join() })()`, "undefined,undefined"},
		{"read before", `(function(){ try { x; let x = 1; return "no" } catch (e) { return e.name } })()`, "ReferenceError"},
		{"later iteration", `(function(){ var out = []; for (var k = 0; k < 3; k++) { try { if (k > 0) out.push(y); let y = k } catch (e) { out.push(e.name) } } return out.join() })()`, "ReferenceError,ReferenceError"},
		{"switch case", `(function(c){ try { switch (c) { case 1: let x = 1; case 2: return String(x) } } catch (e) { return e.name } })(2)`, "ReferenceError"},
		{"typeof before", `(function(){ try { typeof z; let z; return "no" } catch (e) { return e.name } })()`, "ReferenceError"},
		{"write before", `(function(){ try { w = 2; let w; return "no" } catch (e) { return e.name } })()`, "ReferenceError"},
		{"closure before", `(function(){ function g(){ return q } var r; try { g() } catch (e) { r = e.name } let q = 1; return r + g() })()`, "ReferenceError1"},
		{"const in loop body", `(function(){ var s = ""; for (const c of ["a", "b"]) { const u = c + c; s += u } return s })()`, "aabb"},
		{"generator", `(function(){ function* g(){ let a = 1; yield a; const b = a + 1; yield b } return [...g()].join() })()`, "1,2"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := evalStrTier(t, tc.src); got != tc.want {
				t.Errorf("bytecode: %q, want %q", got, tc.want)
			}
			if got := evalStrTier(t, tc.src, WithNative()); got != tc.want {
				t.Errorf("native: %q, want %q", got, tc.want)
			}
		})
	}
}

// TestGeneratorPureEntryRetractedTDZ: a generator whose entry segment holds a retracted dead-zone
// load (a NOP) still has a pure entry, run at its first resume.
func TestGeneratorPureEntryRetractedTDZ(t *testing.T) {
	prog, err := parser.Parse("test.js", `function* g() { let x = 1; const y = x + 1; yield y } [...g()].join()`)
	if err != nil {
		t.Fatal(err)
	}
	art, err := compiler.Compile(prog)
	if err != nil {
		t.Fatal(err)
	}
	v := New(mem.New(1<<22, 1<<16))
	if err := v.LoadProgram(art); err != nil {
		t.Fatal(err)
	}
	if err := v.InstallBuiltins(); err != nil {
		t.Fatal(err)
	}
	if got, err := v.Run(); err != nil || v.ToString(got) != "2" {
		t.Fatalf("run: %v %v", v.ToString(got), err)
	}
	m := v.modules[0]
	for i, fn := range m.art.Funcs {
		if fn.Name != "g" {
			continue
		}
		entry := bytecode.Disassemble(art)
		if !strings.Contains(entry[strings.Index(entry, "func g/"):], "NOP") {
			t.Fatalf("g's entry keeps its dead-zone loads:\n%s", entry)
		}
		if !v.pureEntry(m.fnBase + uint32(i)) {
			t.Errorf("g's entry is not pure")
		}
	}
}
