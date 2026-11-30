package runtime

import (
	"testing"

	"github.com/samyfodil/warp/internal/bytecode"
	"github.com/samyfodil/warp/internal/compiler"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/parser"
	"github.com/samyfodil/warp/internal/value"
)

// runModuleGraphOut runs `entry` as a Script against a virtual module filesystem (specifier → source,
// the specifier doubling as the resolved path) and returns globalThis.__out after Run's drain. Every
// case accumulates into __out rather than producing a completion value, so evaluation ORDER and the
// side effects of modules that run after the first `await` are both visible.
//
// opts pick the tier for the ENTRY program. Imported module bodies always run on the bytecode
// dispatch loop (registerLoadedModule builds them with 0 IC sites and no visa, and every
// module-linking opcode is bytecode-tier only), so the tiers are expected to agree by construction.
func runModuleGraphOut(t *testing.T, entry string, files map[string]string, opts ...Option) string {
	t.Helper()
	arts := map[string]*bytecode.Artifact{}
	for spec, src := range files {
		prog, err := parser.ParseModule(spec, src)
		if err != nil {
			t.Fatalf("parse module %s: %v", spec, err)
		}
		art, cerr := compiler.CompileModule(prog)
		if cerr != nil {
			t.Fatalf("compile module %s: %v", spec, cerr)
		}
		arts[spec] = art
	}
	prog, err := parser.Parse("entry.js", entry)
	if err != nil {
		t.Fatalf("parse entry: %v", err)
	}
	art, cerr := compiler.Compile(prog)
	if cerr != nil {
		t.Fatalf("compile entry: %v", cerr)
	}
	v := New(mem.New(16<<20, 1<<16), opts...)
	if lerr := v.LoadProgram(art); lerr != nil {
		t.Fatalf("load entry: %v", lerr)
	}
	if berr := v.InstallBuiltins(); berr != nil {
		t.Fatalf("InstallBuiltins: %v", berr)
	}
	v.SetImportResolver(func(_, spec string) (*bytecode.Artifact, string, error) {
		a, ok := arts[spec]
		if !ok {
			t.Fatalf("no module %q in the case", spec)
		}
		return a, spec, nil
	})
	if derr := v.DefineGlobal("__out", value.Undefined); derr != nil {
		t.Fatalf("DefineGlobal: %v", derr)
	}
	if _, rerr := v.Run(); rerr != nil {
		return "ENGINE:" + rerr.Error()
	}
	out, gerr := v.GetProperty(v.GlobalThis(), "__out")
	if gerr != nil {
		t.Fatalf("read __out: %v", gerr)
	}
	return v.ToString(out)
}

// moduleTiers is the entry-tier sweep every module test below runs each row through.
var moduleTiers = []struct {
	name string
	opts []Option
}{
	{"bytecode", nil},
	{"native", []Option{WithNative()}},
}

// graphEntry seeds __out and imports the graph's root, recording a rejection the same way node's and
// bun's reference runs do (the constructor name), so a cycle that throws is a row like any other.
const graphEntry = `globalThis.__out = "";
import("./a.js").catch(function (e) { globalThis.__out += "ERR:" + e.constructor.name + ";"; });`

// TestModuleCycleAsyncEvaluationOrder pins InnerModuleEvaluation's [[PendingAsyncDependencies]]
// accounting for import cycles that contain a top-level await.
//
// A module whose <main> requests dependencies parks at OpGenStart and runs a check/await loop
// (OpModuleDepPending) until nothing it depends on is pending. The spec derives the dependency set
// ONCE (16.2.1.5.3.1 step 11.d.iii.5), and from then on a completion travels only outward through
// the [[AsyncParentModules]] edges. Re-deriving it on every wake-up deadlocks: in `a → b → c → a`
// with only c awaiting, by the time b re-derives, its cycle-mate a has parked ON b, so b waits on a
// and a waits on b. moduleDepPending therefore freezes the set at the loop's first check, so the
// wait relation follows parking order and is acyclic. Also: a request into ANOTHER cycle stands in
// for that cycle's [[CycleRoot]], but one inside the module's OWN cycle is the requested module
// alone (see two_cycles_share_member_first_async).
//
// Every want below was run on node 23.11.1 and bun 1.3.13. They agree on all of them except
// two_cycles_share_member_first_async, whose row carries its own note.
func TestModuleCycleAsyncEvaluationOrder(t *testing.T) {
	for _, tc := range []struct {
		name  string
		files map[string]string
		want  string
	}{
		// ── the shape variants ─────────────────────────────
		{
			// The headline repro: only the deepest (first-evaluated) member awaits.
			name: "cyc3_deepest_async",
			files: map[string]string{
				"./a.js": `import "./b.js"; globalThis.__out += "a;";`,
				"./b.js": `import "./c.js"; globalThis.__out += "b;";`,
				"./c.js": `import "./a.js"; await 0; globalThis.__out += "c;";`,
			},
			want: "c;b;a;",
		},
		{
			name: "cyc3_two_async",
			files: map[string]string{
				"./a.js": `import "./b.js"; globalThis.__out += "a;";`,
				"./b.js": `import "./c.js"; await 0; globalThis.__out += "b;";`,
				"./c.js": `import "./a.js"; await 0; globalThis.__out += "c;";`,
			},
			want: "c;b;a;",
		},
		{
			name: "cyc3_all_async",
			files: map[string]string{
				"./a.js": `import "./b.js"; await 0; globalThis.__out += "a;";`,
				"./b.js": `import "./c.js"; await 0; globalThis.__out += "b;";`,
				"./c.js": `import "./a.js"; await 0; globalThis.__out += "c;";`,
			},
			want: "c;b;a;",
		},
		{
			name: "cyc4_deepest_async",
			files: map[string]string{
				"./a.js": `import "./b.js"; globalThis.__out += "a;";`,
				"./b.js": `import "./c.js"; globalThis.__out += "b;";`,
				"./c.js": `import "./d.js"; globalThis.__out += "c;";`,
				"./d.js": `import "./a.js"; await 0; globalThis.__out += "d;";`,
			},
			want: "d;c;b;a;",
		},
		{
			// A cycle member awaiting a module OUTSIDE the cycle. While b waits on the leaf d, its
			// own cycle parent a parks on b — so a re-derivation at b's wake-up finds a pending and
			// deadlocks even though the cycle has only two members.
			name: "cyc2_async_leaf_outside",
			files: map[string]string{
				"./a.js": `import "./b.js"; globalThis.__out += "a;";`,
				"./b.js": `import "./a.js"; import "./d.js"; globalThis.__out += "b;";`,
				"./d.js": `await 0; globalThis.__out += "d;";`,
			},
			want: "d;b;a;",
		},
		{
			name: "cyc3_async_leaf_outside",
			files: map[string]string{
				"./a.js": `import "./b.js"; globalThis.__out += "a;";`,
				"./b.js": `import "./c.js"; globalThis.__out += "b;";`,
				"./c.js": `import "./a.js"; import "./d.js"; globalThis.__out += "c;";`,
				"./d.js": `await 0; globalThis.__out += "d;";`,
			},
			want: "d;c;b;a;",
		},
		// ── shapes beyond the headline one: a longer cycle, nested components, a cycle that imports
		//    another cycle rather than a bare leaf ─────────────────────────────────
		{
			// Five members, and the member that parks is in the MIDDLE of the ring rather than at
			// either end — the two cycle-mates evaluated after it are the ones a re-derivation would find
			// parked-on-b.
			name: "cyc5_middle_async",
			files: map[string]string{
				"./a.js": `import "./b.js"; globalThis.__out += "a;";`,
				"./b.js": `import "./c.js"; globalThis.__out += "b;";`,
				"./c.js": `import "./d.js"; await 0; globalThis.__out += "c;";`,
				"./d.js": `import "./e.js"; globalThis.__out += "d;";`,
				"./e.js": `import "./a.js"; globalThis.__out += "e;";`,
			},
			want: "e;d;c;b;a;",
		},
		{
			name: "cyc5_deepest_async",
			files: map[string]string{
				"./a.js": `import "./b.js"; globalThis.__out += "a;";`,
				"./b.js": `import "./c.js"; globalThis.__out += "b;";`,
				"./c.js": `import "./d.js"; globalThis.__out += "c;";`,
				"./d.js": `import "./e.js"; globalThis.__out += "d;";`,
				"./e.js": `import "./a.js"; await 0; globalThis.__out += "e;";`,
			},
			want: "e;d;c;b;a;",
		},
		{
			// Two components sharing the member c (a→b→c→a and c→d→c), the inner one async: the
			// shared member belongs to one SCC by cycleGroup, so this is the row that would catch
			// a component walk that merges the two.
			name: "nested_cycles_inner_async",
			files: map[string]string{
				"./a.js": `import "./b.js"; globalThis.__out += "a;";`,
				"./b.js": `import "./c.js"; globalThis.__out += "b;";`,
				"./c.js": `import "./d.js"; import "./a.js"; globalThis.__out += "c;";`,
				"./d.js": `import "./c.js"; await 0; globalThis.__out += "d;";`,
			},
			want: "d;c;b;a;",
		},
		{
			// A diamond onto one async leaf, with a back edge making {a,b} a cycle. b and c both
			// wait on d, and c — outside the cycle — must still run before a.
			name: "diamond_cycle_async_leaf",
			files: map[string]string{
				"./a.js": `import "./b.js"; import "./c.js"; globalThis.__out += "a;";`,
				"./b.js": `import "./d.js"; import "./a.js"; globalThis.__out += "b;";`,
				"./c.js": `import "./d.js"; globalThis.__out += "c;";`,
				"./d.js": `await 0; globalThis.__out += "d;";`,
			},
			want: "d;b;c;a;",
		},
		{
			// The FOREIGN-component arm of step 11.d.iii, exercised for real: the {a,b} cycle
			// imports the separate async cycle {c,d}, so b's wait has to stand in for that
			// component's [[CycleRoot]] rather than for the one member it named.
			name: "cycle_imports_foreign_async_cycle",
			files: map[string]string{
				"./a.js": `import "./b.js"; globalThis.__out += "a;";`,
				"./b.js": `import "./a.js"; import "./c.js"; globalThis.__out += "b;";`,
				"./c.js": `import "./d.js"; globalThis.__out += "c;";`,
				"./d.js": `import "./c.js"; await 0; globalThis.__out += "d;";`,
			},
			want: "d;c;b;a;",
		},
		{
			// Several awaits in the parked member: the dep-await loop must survive more than one wake-up.
			name: "cyc3_multi_await",
			files: map[string]string{
				"./a.js": `import "./b.js"; globalThis.__out += "a;";`,
				"./b.js": `import "./c.js"; globalThis.__out += "b;";`,
				"./c.js": `import "./a.js"; await 0; await 0; await 0; globalThis.__out += "c;";`,
			},
			want: "c;b;a;",
		},
		// ── NEGATIVE rows: shapes that must not move ─────
		{
			// A two-member cycle never re-ran the loop after its parent parked.
			name: "neg_cyc2_deepest_async",
			files: map[string]string{
				"./a.js": `import "./b.js"; globalThis.__out += "a;";`,
				"./b.js": `import "./a.js"; await 0; globalThis.__out += "b;";`,
			},
			want: "b;a;",
		},
		{
			// Only the OUTERMOST member awaits: nothing ever parks before its importer reaches the
			// dep-await loop, so the whole cycle runs synchronously in post-order first.
			name: "neg_cyc3_outermost_async",
			files: map[string]string{
				"./a.js": `import "./b.js"; await 0; globalThis.__out += "a;";`,
				"./b.js": `import "./c.js"; globalThis.__out += "b;";`,
				"./c.js": `import "./a.js"; globalThis.__out += "c;";`,
			},
			want: "c;b;a;",
		},
		{
			name: "neg_cyc3_middle_async",
			files: map[string]string{
				"./a.js": `import "./b.js"; globalThis.__out += "a;";`,
				"./b.js": `import "./c.js"; await 0; globalThis.__out += "b;";`,
				"./c.js": `import "./a.js"; globalThis.__out += "c;";`,
			},
			want: "c;b;a;",
		},
		{
			// Two 2-cycles sharing a member: `a` requires b (sync, completes) and then c (async), so
			// the ORDER here is b before c — not the post-order of a single component.
			name: "neg_two_cycles_share_member",
			files: map[string]string{
				"./a.js": `import "./b.js"; import "./c.js"; globalThis.__out += "a;";`,
				"./b.js": `import "./a.js"; globalThis.__out += "b;";`,
				"./c.js": `import "./a.js"; await 0; globalThis.__out += "c;";`,
			},
			want: "b;c;a;",
		},
		{
			// The same two 2-cycles with the FIRST branch async instead. This is the row that separates
			// the two arms of step 11.d.iii: c requests only `a`, which is still mid-walk at that moment
			// ([[AsyncEvaluation]] false), so c has NO pending dependency and runs immediately — even
			// though its cycle-mate b is parked. Expanding a same-component request to the whole
			// component would hold c behind b and give "b;c;a;".
			//
			// ORACLE SPLIT. node 23.11.1 gives "c;b;a;" and bun 1.3.13 gives "b;c;a;". The want here
			// is node's, because it is what InnerModuleEvaluation produces literally: c's only entry of
			// [[RequestedModules]] is a, whose [[AsyncEvaluation]] is not set until a finishes its own
			// walk, so c.[[PendingAsyncDependencies]] is 0 and step 13 executes it on the spot.
			name: "two_cycles_share_member_first_async",
			files: map[string]string{
				"./a.js": `import "./b.js"; import "./c.js"; globalThis.__out += "a;";`,
				"./b.js": `import "./a.js"; await 0; globalThis.__out += "b;";`,
				"./c.js": `import "./a.js"; globalThis.__out += "c;";`,
			},
			want: "c;b;a;",
		},
		{
			// A throw inside the cycle's async member must still reject outward: the dep-await loop
			// resumes with a throw, not with another round of the check.
			name: "neg_cyc3_async_member_throws",
			files: map[string]string{
				"./a.js": `import "./b.js"; globalThis.__out += "a;";`,
				"./b.js": `import "./c.js"; globalThis.__out += "b;";`,
				"./c.js": `import "./a.js"; await 0; globalThis.__out += "c;"; throw new RangeError("x");`,
			},
			want: "c;ERR:RangeError;",
		},
		{
			// A cycle member that throws BEFORE reaching any await: the rejection is synchronous, so
			// no dependency is ever pending and the freeze must not delay or swallow it.
			name: "neg_cyc3_throw_before_await",
			files: map[string]string{
				"./a.js": `import "./b.js"; globalThis.__out += "a;";`,
				"./b.js": `import "./c.js"; globalThis.__out += "b;";`,
				"./c.js": `import "./a.js"; globalThis.__out += "c;"; throw new TypeError("x");`,
			},
			want: "c;ERR:TypeError;",
		},
		{
			// A module that imports ITSELF and awaits. Its own id is skipped outright, so the frozen
			// set is empty and it must not wait on its own evaluation promise.
			name: "neg_self_cycle_async",
			files: map[string]string{
				"./a.js": `import "./a.js"; await 0; globalThis.__out += "a;";`,
			},
			want: "a;",
		},
		{
			// No cycle at all: a plain async dependency chain, the ordering baseline the cycle rows
			// are supposed to reproduce.
			name: "neg_chain_no_cycle",
			files: map[string]string{
				"./a.js": `import "./b.js"; globalThis.__out += "a;";`,
				"./b.js": `import "./c.js"; globalThis.__out += "b;";`,
				"./c.js": `await 0; globalThis.__out += "c;";`,
			},
			want: "c;b;a;",
		},
		{
			// A fully synchronous cycle: no await anywhere, so no dependency is ever pending and the
			// loop must fall straight through on its first check.
			name: "neg_cyc3_all_sync",
			files: map[string]string{
				"./a.js": `import "./b.js"; globalThis.__out += "a;";`,
				"./b.js": `import "./c.js"; globalThis.__out += "b;";`,
				"./c.js": `import "./a.js"; globalThis.__out += "c;";`,
			},
			want: "c;b;a;",
		},
	} {
		for _, tier := range moduleTiers {
			t.Run(tc.name+"/"+tier.name, func(t *testing.T) {
				if got := runModuleGraphOut(t, graphEntry, tc.files, tier.opts...); got != tc.want {
					t.Fatalf("__out = %q, want %q", got, tc.want)
				}
			})
		}
	}
}
