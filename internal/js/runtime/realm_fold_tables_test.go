package runtime

import (
	"strings"
	"testing"

	"github.com/samyfodil/warp/internal/bytecode"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
)

// The fold / guard identity tables (Math, predicates, push, for-of + array-method guard, the builtin
// fold table, the method-guard registry, %String%/%Number%) are PER REALM: a lowered module reads the
// copy in its own const pool, and the bytecode tier reads the running realm's Go-side copy. A new
// realm's install must not overwrite the Go-side tables or republish them into module 0's const pool.

// tableWords reads n u32 words of the table cell module m publishes at const index idx.
func tableWords(v *VM, m *module, idx int, n int) []uint32 {
	slot := mem.Ref(m.constsRef) + mem.Ref(mem.CellHeaderSize) + mem.Ref(idx)*mem.SlotSize
	cell := value.FromPair(v.mem.ReadSlot(slot)).Ref()
	out := make([]uint32, n)
	for i := range out {
		out[i] = v.mem.ReadU32(mem.Ref(cell), i*4)
	}
	return out
}

// moduleTables is every identity table a module's lowered code reads, keyed by name.
func moduleTables(v *VM, m *module) map[string][]uint32 {
	a := m.art
	slotOf := func(idx int) []uint32 {
		return []uint32{uint32(value.FromPair(v.mem.ReadSlot(mem.Ref(m.constsRef) + mem.Ref(mem.CellHeaderSize) + mem.Ref(idx)*mem.SlotSize)).Ref())}
	}
	return map[string][]uint32{
		"math":        tableWords(v, m, a.IntrinsicMathTableConst(), value.MathTableSlots),
		"pred":        tableWords(v, m, a.IntrinsicPredTableConst(), value.PredTableSlots),
		"push":        tableWords(v, m, a.IntrinsicPushTableConst(), value.PushTableSlots),
		"forOf":       tableWords(v, m, a.IntrinsicForOfTableConst(), value.ForOfTableSlots),
		"fold":        tableWords(v, m, a.IntrinsicFoldTableConst(), bytecode.FoldTableSlots()),
		"methodGuard": tableWords(v, m, a.MethodGuardTableConst(), bytecode.MethodGuardTableSlots()),
		"String":      slotOf(a.IntrinsicStringConst()),
		"Number":      slotOf(a.IntrinsicNumberConst()),
	}
}

// goTables is the same set, read from the running realm's Go-side copies (the bytecode oracle's).
func goTables(v *VM) map[string][]uint32 {
	mg := make([]uint32, bytecode.MethodGuardTableSlots())
	for i := range mg {
		mg[i] = v.methodGuardWord(i/bytecode.MGSlotsPerRow, i%bytecode.MGSlotsPerRow)
	}
	fold := make([]uint32, bytecode.FoldTableSlots())
	for i := range fold {
		fold[i] = v.foldRef(i)
	}
	cp := func(s []uint32) []uint32 { return append([]uint32(nil), s...) } // a copy, not a view of the live array
	return map[string][]uint32{
		"math":        cp(v.mathMethodRefs[:]),
		"pred":        cp(v.predMethodRefs[:]),
		"push":        cp(v.pushMethodRefs[:]),
		"forOf":       cp(v.forOfMethodRefs[:]),
		"fold":        fold,
		"methodGuard": mg,
		"String":      {v.stringCtorRef},
		"Number":      {v.numberCtorRef},
	}
}

// TestModuleTablesBelongToTheirRealm: after CreateRealm, module 0 (the main realm's program) still
// reads the MAIN realm's identities, a unit evaluated in the new realm reads THAT realm's, and each
// equals its realm's Go-side copy — so both tiers agree on which builtins a fold may stand in for.
//
// Ablate: drop the "module 0 belongs to the installing realm" test from the install-time publishes
// — module 0's tables come back holding the new realm's refs.
func TestModuleTablesBelongToTheirRealm(t *testing.T) {
	p := compileProgram(t, `function f(a) { return Math.floor(a); } f(1.5)`)
	v := New(mem.New(16<<20, 1<<17))
	if err := v.LoadProgram(p); err != nil {
		t.Fatal(err)
	}
	if err := v.InstallBuiltins(); err != nil {
		t.Fatal(err)
	}
	mainWant := goTables(v)
	for name, w := range mainWant {
		nonzero := false
		for _, x := range w {
			nonzero = nonzero || x != 0
		}
		if !nonzero {
			t.Fatalf("the main realm's %s table is empty: the test cannot discriminate", name)
		}
	}
	g, err := v.CreateRealm()
	if err != nil {
		t.Fatal(err)
	}
	check := func(who string, got, want map[string][]uint32) {
		t.Helper()
		for name, w := range want {
			for i, x := range got[name] {
				if x != w[i] {
					t.Errorf("%s: %s table word %d = %d, want %d", who, name, i, x, w[i])
					break
				}
			}
		}
	}
	check("module 0 after CreateRealm", moduleTables(v, v.modules[0]), mainWant)
	check("the main realm's Go-side tables after CreateRealm", goTables(v), mainWant)

	// A unit evaluated in the new realm: its own tables, which are that realm's.
	var otherWant map[string][]uint32
	var otherMod *module
	if _, err := v.EvalInRealm(g.Ref(), `Math.floor(1.5)`); err != nil {
		t.Fatal(err)
	}
	saved := v.saveRealm()
	v.loadRealm(v.realmsByGlobal[g.Ref()])
	otherWant = goTables(v)
	v.loadRealm(&saved)
	for _, m := range v.modules {
		if m.scopeObj == g.Ref() {
			otherMod = m
		}
	}
	if otherMod == nil {
		t.Fatal("no module was registered for the new realm's script")
	}
	if otherWant["math"][value.MathFloorID] == mainWant["math"][value.MathFloorID] {
		t.Fatal("the two realms share Math.floor: the test cannot discriminate")
	}
	check("the new realm's unit", moduleTables(v, otherMod), otherWant)
}

// TestForOfLatchSeesTheCallerRealmAfterCreateRealm: CreateRealm must not repoint the for-of latch's
// watched entry addresses at the new realm's prototypes, or patching the main realm's
// %Array.prototype%[@@iterator] afterwards never latches and for-of keeps the indexed fast path
// ("1,2" on every tier where the spec says the patched iterator's "42").
func TestForOfLatchSeesTheCallerRealmAfterCreateRealm(t *testing.T) {
	for _, c := range []struct{ name, src, want string }{
		{"Array.prototype[@@iterator]", `(function () {
			Array.prototype[Symbol.iterator] = function* () { yield 42; };
			var r = []; for (var x of [1, 2]) r.push(x); return String(r); })()`, "42"},
		{"%ArrayIteratorPrototype%.next", `(function () {
			Object.getPrototypeOf([][Symbol.iterator]()).next = function () { return { done: true }; };
			var r = []; for (var x of [1, 2]) r.push(x); return String(r) + "|"; })()`, "|"},
		{"Map.prototype[@@iterator]", `(function () {
			Map.prototype[Symbol.iterator] = function* () { yield [7, 8]; };
			var r = []; for (var e of new Map([[1, 2]])) r.push(e[0]); return String(r); })()`, "7"},
		{"a return on Iterator.prototype", `(function () {
			var closed = 0;
			Iterator.prototype.return = function () { closed++; return {}; };
			for (var x of [1, 2]) break;
			return String(closed); })()`, "1"},
	} {
		t.Run(c.name, func(t *testing.T) {
			p := compileProgram(t, c.src)
			for _, tier := range realmTiers {
				v := New(mem.New(16<<20, 1<<17), tier.opts...)
				if err := v.LoadProgram(p); err != nil {
					t.Fatal(err)
				}
				if err := v.InstallBuiltins(); err != nil {
					t.Fatal(err)
				}
				if _, err := v.CreateRealm(); err != nil {
					t.Fatal(err)
				}
				got, err := v.Run()
				if err != nil {
					t.Fatalf("%s: %v", tier.name, err)
				}
				if s := v.ToString(got); s != c.want {
					t.Errorf("%s: got %q, want %q", tier.name, s, c.want)
				}
			}
		})
	}
}

var realmTiers = []struct {
	name string
	opts []Option
}{
	{"bytecode", nil},
	{"native", []Option{WithNative()}},
}

// TestForOfLatchSeesAnotherRealmsWrite: the latch watches every realm's prototypes, not just the running
// one's — code running in the new realm that patches the MAIN realm's %Array.prototype%[@@iterator]
// (reached through an object handed across) must stop the main realm's for-of fast path.
func TestForOfLatchSeesAnotherRealmsWrite(t *testing.T) {
	src := `(function () {
		var r = [];
		for (var x of [1, 2]) r.push(x);       // warm the fast path
		patchFromOther(Array.prototype);         // the other realm writes our @@iterator
		r = [];
		for (var x of [1, 2]) r.push(x);
		return String(r); })()`
	p := compileProgram(t, src)
	for _, tier := range realmTiers {
		v := New(mem.New(16<<20, 1<<17), tier.opts...)
		if err := v.LoadProgram(p); err != nil {
			t.Fatal(err)
		}
		if err := v.InstallBuiltins(); err != nil {
			t.Fatal(err)
		}
		g, err := v.CreateRealm()
		if err != nil {
			t.Fatal(err)
		}
		patch, err := v.EvalInRealm(g.Ref(), `(function (ap) { ap[Symbol.iterator] = function* () { yield 42; }; })`)
		if err != nil {
			t.Fatal(err)
		}
		if err := v.DefineGlobal("patchFromOther", patch); err != nil {
			t.Fatal(err)
		}
		got, err := v.Run()
		if err != nil {
			t.Fatalf("%s: %v", tier.name, err)
		}
		if s := v.ToString(got); s != "42" {
			t.Errorf("%s: got %q, want %q", tier.name, s, "42")
		}
	}
}

// TestCrossRealmFoldsUnderGCStress runs the folds' hot loops in BOTH realms — the same source,
// evaluated once per realm — with cross-realm calls in between, then deletes the other realm's
// globals and runs the main realm's loops again, all under GC stress, on every tier. Each loop's
// answer must equal a single-realm run of the same code, and the identities only a correct realm
// choice gets right (a builtin of the other realm allocates under ITS realm's prototypes) must hold.
func TestCrossRealmFoldsUnderGCStress(t *testing.T) {
	const folds = `function folds(n) {
		var s = 0, a = [], m = new Map(), o = { k: 1 };
		function id(x) { return x; }
		for (var i = 0; i < n; i++) {
			s += Math.floor(i / 3) + Math.max(i, 2) + Math.round(i / 7) + Math.abs(-i);
			if (Array.isArray(a) && Number.isInteger(i)) s += 1;
			a.push(i);
			if (a.length > 4) s += a.pop();
			if (o.hasOwnProperty("k")) s += 1;
			s += "abcdef".charCodeAt(i % 6) + "abcdef".indexOf("c") + "abcdef".slice(1, 3).length;
			m.set(i, i); if (m.has(i)) s += m.get(i);
			s += a.slice(0, 2).length + a.indexOf(1);
			s += id.call(null, 1) + id.apply(null, [2]);
			for (var x of [1, 2]) s += x;
			s += String(i).length + Number("3");
		}
		for (var e of m) s += e[0];
		s += a.map(function (x) { return x + 1; }).reduce(function (p, q) { return p + q; }, 0);
		a.forEach(function (x) { s += x; });
		return s;
	}`
	// The cross-realm half: B's builtins (and B arrays) used from the main realm's hot loops.
	const cross = `function cross(n) {
		var ba = other.eval("[1, 2, 3, 4]"), r1, r2, r3, s = 0;
		for (var i = 0; i < n; i++) {
			r1 = ba.slice(0, 1);
			r2 = ba.map(function (x) { return x; });
			r3 = [1, 2].slice(0, 1);
			s += other.Math.floor(i / 2) + ba.indexOf(3);
			ba.push(i); s += ba.pop();
		}
		return [s,
			Object.getPrototypeOf(r1) === other.Array.prototype,
			Object.getPrototypeOf(r2) === other.Array.prototype,
			Object.getPrototypeOf(r3) === Array.prototype].join(",");
	}`
	main := folds + cross + `
	(function () {
		var out = [folds(40)];
		var bFolds = other.eval("(" + folds.toString() + ")");
		out.push(bFolds(40));
		out.push(cross(40));
		out.push(bFolds(40));
		// The other realm loses every global path to its builtins.
		["Math", "Array", "Map", "Object", "String", "Number", "Function", "Iterator"].forEach(function (k) { delete other[k]; });
		out.push(folds(40));
		out.push(folds(40));
		return out.join("|");
	})()`

	ctl := compileProgram(t, folds+`folds(40)`)
	cv := New(mem.New(16<<20, 1<<17))
	if err := cv.LoadProgram(ctl); err != nil {
		t.Fatal(err)
	}
	if err := cv.InstallBuiltins(); err != nil {
		t.Fatal(err)
	}
	cres, err := cv.Run()
	if err != nil {
		t.Fatal(err)
	}
	f := cv.ToString(cres)
	want := strings.Join([]string{f, f, "", f, f, f}, "|")

	p := compileProgram(t, main)
	for _, tier := range realmTiers {
		t.Run(tier.name, func(t *testing.T) {
			v := New(mem.New(64<<20, 1<<18), tier.opts...)
			if err := v.LoadProgram(p); err != nil {
				t.Fatal(err)
			}
			if err := v.InstallBuiltins(); err != nil {
				t.Fatal(err)
			}
			g, err := v.CreateRealm()
			if err != nil {
				t.Fatal(err)
			}
			if err := v.DefineGlobal("other", g); err != nil {
				t.Fatal(err)
			}
			v.mem.SetGCStress(true)
			got, err := v.Run()
			v.mem.SetGCStress(false)
			if err != nil {
				t.Fatal(err)
			}
			s := v.ToString(got)
			parts := strings.Split(s, "|")
			wantParts := strings.Split(want, "|")
			if len(parts) != len(wantParts) {
				t.Fatalf("got %q", s)
			}
			for i := range parts {
				if i == 2 {
					// cross(): the sum is realm-independent; the three identities must all be true.
					if c := strings.Split(parts[i], ","); len(c) != 4 || c[1] != "true" || c[2] != "true" || c[3] != "true" {
						t.Errorf("cross-realm identities = %q, want s,true,true,true", parts[i])
					}
					continue
				}
				if parts[i] != wantParts[i] {
					t.Errorf("leg %d = %q, want %q (single-realm answer)", i, parts[i], wantParts[i])
				}
			}
		})
	}
}

// TestStaleGuardRefCannotMatchAReusedCell plants a function in the cell a fold's identity table names.
// The tables are ref-compared (`callee === the intrinsic`), so an entry whose function the collector
// swept, and whose cell a later function reused, would match that unrelated function and run the
// builtin's inline body in its place. Every table names its own realm's builtins and every realm's
// tables are roots, so the named cells cannot be freed.
func TestStaleGuardRefCannotMatchAReusedCell(t *testing.T) {
	for _, c := range []struct {
		name          string
		ref           func(tb map[string][]uint32) uint32
		get, del, use string
	}{
		{"Math.floor", func(tb map[string][]uint32) uint32 { return tb["math"][value.MathFloorID] },
			`Math.floor`, `delete Math.floor`, `Math.floor = planted; s += Math.floor(1.5)`},
		{"Array.prototype.pop", func(tb map[string][]uint32) uint32 { return tb["fold"][bytecode.FoldRefSlot(bytecode.FoldArrayPop, 0)] },
			`Array.prototype.pop`, `delete Array.prototype.pop`, `Array.prototype.pop = planted; s += [1, 2].pop()`},
	} {
		t.Run(c.name, func(t *testing.T) {
			src := `(function () { var s = 0; for (var i = 0; i < 50; i++) { ` + c.use + `; } return s; })()`
			p := compileProgram(t, src)
			// Two legs, each on a fresh VM: the main realm's program (module 0), and a script unit of
			// the new realm. Each runs its OWN realm's fold against a planted function.
			for _, leg := range []string{"main", "new"} {
				for _, tier := range realmTiers {
					name := leg + "/" + tier.name
					v := New(mem.New(16<<20, 1<<17), tier.opts...)
					if err := v.LoadProgram(p); err != nil {
						t.Fatal(err)
					}
					if err := v.InstallBuiltins(); err != nil {
						t.Fatal(err)
					}
					g, err := v.CreateRealm()
					if err != nil {
						t.Fatal(err)
					}
					v.SetHostRoot(0, g) // a realm lives while its global is held
					tables := v.modules[0]
					if leg == "new" {
						if _, err := v.EvalInRealm(g.Ref(), `0`); err != nil {
							t.Fatal(err)
						}
						for _, m := range v.modules {
							if m.scopeObj == g.Ref() {
								tables = m
							}
						}
					}
					stale := c.ref(moduleTables(v, tables))
					// Delete the builtin the table names from whichever realm owns it.
					owner := uint32(0)
					for _, r := range []uint32{v.globalObj, g.Ref()} {
						if fn, err := v.EvalInRealm(r, c.get); err == nil && fn.IsFunction() && fn.Ref() == stale {
							owner = r
						}
					}
					if owner == 0 {
						t.Fatalf("%s: the table names %d, which is neither realm's %s", name, stale, c.get)
					}
					t.Logf("%s: the table names the %s realm's %s", name, map[bool]string{true: "main", false: "new"}[owner == v.globalObj], c.get)
					if _, err := v.EvalInRealm(owner, c.del); err != nil {
						t.Fatal(err)
					}
					v.collect()
					planted := value.Undefined
					if v.mem.Cell(mem.Ref(stale)).Tag == mem.TagFree {
						t.Logf("%s: the named cell was freed — trying to reuse it", name)
						// A host function's object cell is the first thing allocated, so it can take the
						// freed cell directly; fresh function objects keep coming until one does.
						ret42 := func(*VM, value.Value, []value.Value) (value.Value, error) { return value.Number(42), nil }
						for i := 0; i < 4000 && planted == value.Undefined; i++ {
							f, err := v.DefineHostFunc(ret42)
							if err != nil {
								t.Fatal(err)
							}
							if f.Ref() == stale {
								planted = f
							}
						}
						if planted == value.Undefined {
							t.Logf("%s: no function landed on the freed cell", name)
						}
					}
					if planted == value.Undefined {
						if planted, err = v.EvalScript(`(function planted() { return 42; })`); err != nil {
							t.Fatal(err)
						}
					}
					var got value.Value
					if leg == "main" {
						if err := v.DefineGlobal("planted", planted); err != nil {
							t.Fatal(err)
						}
						got, err = v.Run()
					} else {
						if err := v.SetProperty(g, "planted", planted); err != nil {
							t.Fatal(err)
						}
						got, err = v.EvalInRealm(g.Ref(), src)
					}
					if err != nil {
						if te, ok := err.(*ThrownError); ok {
							msg, _ := v.GetProperty(te.Value, "message")
							t.Fatalf("%s: threw %s (planted ref %d, table ref %d)", name, v.ToString(msg), planted.Ref(), stale)
						}
						t.Fatalf("%s: %v", name, err)
					}
					if got != value.Number(50*42) {
						t.Errorf("%s: got %v, want %v (planted ref %d, table ref %d)", name, got, 50*42, planted.Ref(), stale)
					}
				}
			}
		})
	}
}
