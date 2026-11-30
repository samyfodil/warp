//go:build amd64 || arm64

package runtime

// Tests for the free-global box cache (TagGlobalCache): the lowered tiers' gen-guarded fast path
// for free-global reads and sloppy bare-identifier writes. In-program cases warm the cache on the
// native tier and mutate global state with constructs that keep the entry lowerable; structural
// mutations that do NOT lower (delete, Object.defineProperty) are driven from Go between Runs of
// a warm VM — the exact shape of the invalidation hazard (a warm cache observing a later
// mutation). Every native run asserts the entry actually ran native, and in-program cases
// tri-diff native against the bytecode oracle.

import (
	"testing"

	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
)

func TestRunNativeGlobalCache(t *testing.T) {
	cases := []struct {
		name string
		src  string
		want float64
	}{
		// Warm read: the write creates g (service), reads probe the cache.
		{"warm reads", `g = 7; g + g + g`, 21},
		// Warm write: the second g= must go through the box (and the read see it).
		{"write then read", `g = 1; var a = g; g = 2; a * 10 + g`, 12},
		// Object.freeze(globalThis) writes flags RAW — the write fast path must die (sloppy: the
		// assignment is silently ignored) while reads keep working.
		{"freeze kills writes", `g = 1; g = 2; Object.freeze(globalThis); g = 3; g`, 2},
		// A non-writable builtin global: the write fast path must never hit (no writable bit).
		{"nonwritable NaN write ignored", `NaN = 5; typeof NaN === "number" ? 1 : 0`, 1},
		// An eval's let/const is scoped to the EVAL (a fresh declarative env, even indirect), so it
		// does NOT shadow: g stays 1 — the oracle and the cache must agree on that.
		{"eval let does not shadow", `g = 1; var a = g; (0, eval)("let g = 9;"); a * 10 + g`, 11},
		// Builtin reference steady state (the real-world shape the cache serves).
		{"builtin read", `Math.floor(1.5) + Math.floor(2.5)`, 3},
		// --- global lexical (SvcGetGlobalLex / SvcPutGlobalLex fast paths) ---
		// let: warm reads + the C=1 assignment box store.
		{"let warm reads", `let lx = 7; lx + lx + lx`, 21},
		{"let write then read", `let ly = 1; var a = ly; ly = 2; a * 10 + ly`, 12},
		// const: reads hit the cache; the writable bit is never set for it (checked below by the
		// throwing case, which must agree across tiers as an ERROR — see the error cases).
		{"const reads", `const lc = 3; lc * lc`, 9},
		// A function reads the lexical before/after mutation within one run.
		{"let closure read", `let lz = 5; function rd() { return lz; } var a = rd(); lz = 6; a * 10 + rd()`, 56},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			p := compileProgram(t, tc.src)
			run := func(native bool) value.Value {
				var opts []Option
				if native {
					opts = append(opts, WithNative())
				}
				v := New(mem.New(1<<24, 1<<18), opts...)
				if err := v.LoadProgram(p); err != nil {
					t.Fatalf("LoadProgram: %v", err)
				}
				if err := v.InstallBuiltins(); err != nil {
					t.Fatalf("InstallBuiltins: %v", err)
				}
				got, err := v.Run()
				if err != nil {
					t.Fatalf("run (native=%v): %v", native, err)
				}
				if native && !v.lastRanNative {
					t.Fatalf("entry fell back to bytecode — the native cache path is not being tested")
				}
				// A second Run on the SAME vm re-executes with the cache warm from run 1 — the
				// steady state the cache exists for. It must agree with the first result.
				got2, err := v.Run()
				if err != nil {
					t.Fatalf("re-run (native=%v): %v", native, err)
				}
				if got2 != got {
					t.Fatalf("re-run diverged (native=%v): first %v, second %v", native, got, got2)
				}
				return got
			}
			bc, nat := run(false), run(true)
			if bc != nat {
				t.Fatalf("tier divergence: bytecode %v, native %v", bc, nat)
			}
			if !nat.IsNumber() || nat.Number() != tc.want {
				t.Fatalf("got %v, want %v", nat, tc.want)
			}
		})
	}
}

// TestRunNativeGlobalLexErrors pins the lexical error semantics through the fast paths: a const
// assignment is a TypeError and a TDZ read/write is a ReferenceError, on BOTH tiers — the cache
// hit path must never swallow either (const carries no writable bit; a Missing-valued box routes
// to the service).
func TestRunNativeGlobalLexErrors(t *testing.T) {
	cases := []struct{ name, src string }{
		{"const assignment throws", `const c = 1; c = 2`},
		{"tdz read throws", `rd(); let z = 1; function rd() { return z; }`},
		{"tdz write throws", `wr(); let w = 1; function wr() { w = 9; }`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			p := compileProgram(t, tc.src)
			run := func(native bool) error {
				var opts []Option
				if native {
					opts = append(opts, WithNative())
				}
				v := New(mem.New(1<<24, 1<<18), opts...)
				if err := v.LoadProgram(p); err != nil {
					t.Fatalf("LoadProgram: %v", err)
				}
				if err := v.InstallBuiltins(); err != nil {
					t.Fatalf("InstallBuiltins: %v", err)
				}
				_, err := v.Run()
				return err
			}
			bcErr, natErr := run(false), run(true)
			if bcErr == nil || natErr == nil {
				t.Fatalf("expected both tiers to throw: bytecode=%v native=%v", bcErr, natErr)
			}
			if bcErr.Error() != natErr.Error() {
				t.Fatalf("tier error divergence: bytecode %q, native %q", bcErr, natErr)
			}
		})
	}
}

// TestRunNativeGlobalCacheInvalidation drives the structural mutations that do not lower —
// delete, accessor conversion, recreation — from Go BETWEEN native Runs of one warm VM, and
// checks the warm cache observes each (via the liveGen bump), never a stale box.
func TestRunNativeGlobalCacheInvalidation(t *testing.T) {
	// The program only READS g (typeof-soft, so an absent g is -1, not a throw; the `- 0`
	// coercion keeps both ternary arms numeric so the entry lowers).
	p := compileProgram(t, `typeof g === "undefined" ? -1 : (g - 0)`)
	v := New(mem.New(1<<24, 1<<18), WithNative())
	if err := v.LoadProgram(p); err != nil {
		t.Fatalf("LoadProgram: %v", err)
	}
	if err := v.InstallBuiltins(); err != nil {
		t.Fatalf("InstallBuiltins: %v", err)
	}
	keyRef, err := v.internPropKey("g")
	if err != nil {
		t.Fatalf("intern: %v", err)
	}
	mustRun := func(step string, want float64) {
		t.Helper()
		got, err := v.Run()
		if err != nil {
			t.Fatalf("%s: run: %v", step, err)
		}
		if !v.lastRanNative {
			t.Fatalf("%s: entry fell back to bytecode", step)
		}
		if !got.IsNumber() || got.Number() != want {
			t.Fatalf("%s: got %v, want %v", step, got, want)
		}
	}

	mustRun("absent", -1)
	if err := v.DefineGlobal("g", value.Number(7)); err != nil {
		t.Fatalf("DefineGlobal: %v", err)
	}
	mustRun("created (warms the cache)", 7)
	mustRun("warm hit", 7)

	// delete: the entry (and its box) dies; the warm cache must miss, not read the stale box.
	if !v.deleteProp(v.globalObj, keyRef) {
		t.Fatalf("deleteProp failed")
	}
	mustRun("after delete", -1)

	// recreate: a FRESH box; the re-warmed cache must read it, not the old one.
	if err := v.DefineGlobal("g", value.Number(9)); err != nil {
		t.Fatalf("DefineGlobal: %v", err)
	}
	mustRun("recreated", 9)
	mustRun("recreated warm", 9)

	// data → accessor conversion (a getter-less accessor reads as undefined): the warm cache must
	// stop returning the old data box.
	if err := v.defineAccessor(v.globalObj, keyRef, value.Undefined, value.Undefined, value.PropConfigurable); err != nil {
		t.Fatalf("defineAccessor: %v", err)
	}
	mustRun("after accessor conversion", -1)
}
