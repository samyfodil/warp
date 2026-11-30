package runtime

// Tests for the Environment Record cell: the allocation/access primitives and the GC tracer, exercised
// directly.

import (
	"testing"

	"github.com/samyfodil/warp/internal/bytecode"
	"github.com/samyfodil/warp/internal/compiler"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/parser"
	"github.com/samyfodil/warp/internal/value"
)

func envTestVM() *VM { return New(mem.New(8<<20, 1<<16)) }

// buildModule resolves art.EnvShapes into per-VM resolvedEnvShapes, interning each name index to the
// SAME canonical ref internPropKey returns (so a later by-name env walk compares refs, not strings). A
// program with no shapes resolves to nil. This exercises the loader path directly.
func TestResolveEnvShapes(t *testing.T) {
	v := envTestVM()
	if _, err := v.ensureGlobals(); err != nil {
		t.Fatalf("ensureGlobals: %v", err)
	}
	art := &bytecode.Artifact{
		Strings: []string{"v", "x", "g"},
		EnvShapes: []bytecode.EnvShape{
			{}, // index 0: the empty no-shape sentinel
			{Names: []uint32{0, 2}, Attrs: []uint8{bytecode.EnvAttrMutable, 0}, Regs: []uint16{0, 1}, Kind: uint8(value.EnvFunction)},
		},
	}
	shapes, err := v.resolveEnvShapes(art)
	if err != nil {
		t.Fatalf("resolveEnvShapes: %v", err)
	}
	if len(shapes) != 2 {
		t.Fatalf("got %d shapes, want 2", len(shapes))
	}
	if len(shapes[0].names) != 0 {
		t.Fatalf("sentinel shape should have no names, got %d", len(shapes[0].names))
	}
	s := shapes[1]
	if s.kind != uint8(value.EnvFunction) || len(s.names) != 2 || s.regs[1] != 1 || s.attrs[0] != bytecode.EnvAttrMutable {
		t.Fatalf("shape[1] not carried through: %+v", s)
	}
	// Each resolved name ref must equal the canonical interned ref for that string.
	for j, str := range []string{"v", "g"} {
		want, _ := v.internPropKey(str)
		if s.names[j] != want {
			t.Fatalf("name %q: resolved ref %d, want canonical %d", str, s.names[j], want)
		}
	}
	// An out-of-range name index is a load error, not a panic.
	bad := &bytecode.Artifact{Strings: []string{"v"}, EnvShapes: []bytecode.EnvShape{{Names: []uint32{5}}}}
	if _, err := v.resolveEnvShapes(bad); err == nil {
		t.Fatalf("out-of-range name index should error")
	}
	// No shapes → nil, inert.
	if s, err := v.resolveEnvShapes(&bytecode.Artifact{}); err != nil || s != nil {
		t.Fatalf("no shapes: got %v, %v; want nil, nil", s, err)
	}
}

func TestEnvRecordPrimitives(t *testing.T) {
	v := envTestVM()
	parent, err := v.allocEnv(0, 0, value.EnvFunction, 0, 0)
	if err != nil {
		t.Fatalf("allocEnv parent: %v", err)
	}
	env, err := v.allocEnv(parent, 0, value.EnvDeclarative, 0, 3)
	if err != nil {
		t.Fatalf("allocEnv: %v", err)
	}
	if got := v.envParent(env); got != parent {
		t.Fatalf("envParent = %d, want %d", got, parent)
	}
	if got := v.envKind(env); got != value.EnvDeclarative {
		t.Fatalf("envKind = %d, want %d", got, value.EnvDeclarative)
	}
	if got := v.envNSlots(env); got != 3 {
		t.Fatalf("envNSlots = %d, want 3", got)
	}
	// An unfilled slot is in its temporal dead zone — reads as the Missing sentinel.
	if !v.envGet(env, 2).IsMissing() {
		t.Fatalf("unfilled slot should read Missing (TDZ)")
	}
	// set then get roundtrips (and allocates the slot's box lazily).
	if err := v.envSet(env, 1, value.Number(42)); err != nil {
		t.Fatalf("envSet: %v", err)
	}
	if g := v.envGet(env, 1); !g.IsNumber() || g.Number() != 42 {
		t.Fatalf("envGet = %v, want 42", g)
	}
	// overwrite reuses the same box (so a captured box would observe the new value).
	box := v.envSlotBox(env, 1)
	if err := v.envSet(env, 1, value.Number(7)); err != nil {
		t.Fatalf("envSet overwrite: %v", err)
	}
	if v.envSlotBox(env, 1) != box {
		t.Fatalf("overwrite reallocated the slot box (should reuse)")
	}
	if g := v.envGet(env, 1); g.Number() != 7 {
		t.Fatalf("envGet after overwrite = %v, want 7", g)
	}
}

func TestEnvRecordGCTrace(t *testing.T) {
	v := envTestVM()
	obj, err := v.newObject() // a heap object reachable only through a slot box's value
	if err != nil {
		t.Fatalf("newObject: %v", err)
	}
	parent, err := v.allocEnv(0, 0, value.EnvFunction, 0, 0)
	if err != nil {
		t.Fatalf("allocEnv parent: %v", err)
	}
	env, err := v.allocEnv(parent, 0, value.EnvDeclarative, 0, 1)
	if err != nil {
		t.Fatalf("allocEnv: %v", err)
	}
	if err := v.envSet(env, 0, obj); err != nil {
		t.Fatalf("envSet: %v", err)
	}
	box := v.envSlotBox(env, 0)

	// markReachable on a KindEnv value must reach: the env cell, its parent, the slot box, and the
	// box's contained value (the object) — the full outgoing graph the collector must retain.
	v.markReachable(value.NewEnv(env))
	for _, c := range []struct {
		name string
		ref  uint32
	}{{"env", env}, {"parent", parent}, {"slot box", box}, {"slot value (object)", obj.Ref()}} {
		if !v.mem.IsMarked(mem.Ref(c.ref)) {
			t.Fatalf("markReachable(env) did not mark %s (ref %d)", c.name, c.ref)
		}
	}
}

// A function containing a direct eval is marked env-mode, so at runtime it forces box-all, allocates +
// publishes an activation env, and captures EnvRef in nested closures. Free names still resolve to
// globals, so behaviour must be unchanged. The eval call is in a dead `if (false)` branch so env mode is
// triggered (detection is syntactic) and the env prologue runs, but the eval itself never executes (the
// bare VM doesn't install the eval global).
func TestEnvModePlumbingInert(t *testing.T) {
	cases := []struct {
		src  string
		want float64
	}{
		// f is an env-mode owner; its prologue allocates+publishes an env. `v` is a static param read.
		{`function f(v){ if (false) eval(""); return v; } f(5);`, 5},
		// outer (expose) + inner (resolved): inner reads outer's `v` as a static upvalue (reroute is off).
		// Exercises OpEnvPublish + installFrameEnv + EnvRef capture for a real escaping closure.
		{`function outer(){ var v = 1; function inner(){ if (false) eval(""); return v; } return inner; } outer()();`, 1},
		// A sibling read of a NON-eval-introduced name stays a static upvalue under env mode.
		{`function f(v){ var e = ()=>{ if (false) eval(""); }; function g(){ return v; } e(); return g; } var a = f(7); a();`, 7},
	}
	for _, c := range cases {
		if got := runSrc(t, c.src); !got.IsNumber() || got.Number() != c.want {
			t.Errorf("run(%q) = %v, want %v", c.src, got, c.want)
		}
	}
}

// An env-mode closure that escapes its defining frame keeps working across a forced GC: the activation
// env it captured (FuncCell.EnvRef) and the env's published boxes must survive collection.
func TestEnvModeSurvivesGC(t *testing.T) {
	prog, err := parser.Parse("t.js", `
		function make(){ var v = 42; function inner(){ if (false) eval(""); return v; } return inner; }
		var fn = make();
		fn();`)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	art, err := compiler.Compile(prog)
	if err != nil {
		t.Fatalf("compile: %v", err)
	}
	v := New(mem.New(1<<20, 1<<16))
	if err := v.LoadByteCode(art); err != nil {
		t.Fatalf("load: %v", err)
	}
	if _, err := v.Run(); err != nil {
		t.Fatalf("run: %v", err)
	}
	v.collect() // force GC: the escaped closure + its captured env + published box must be retained
	// Re-run a fresh call of the retained closure via Run is not exposed; instead assert no corruption by
	// collecting again (a dangling env ref would have been swept and a later trace would fault).
	v.collect()
}

// The env-name resolution walk. A free name resolves by walking the lexEnv chain — an ancestor env's
// static EnvShape slot, then an eval-introduced dict binding — before falling back to the ordinary
// global resolution. This drives the walk directly.
func TestEnvResolveNameWalk(t *testing.T) {
	v := envTestVM()
	if _, err := v.ensureGlobals(); err != nil {
		t.Fatalf("ensureGlobals: %v", err)
	}
	vRef, _ := v.internPropKey("v")
	// module 0 shape #1: one static slot named "v".
	v.modules = []*module{{envShapes: []resolvedEnvShape{
		{}, // index 0 sentinel
		{names: []uint32{vRef}, regs: []uint16{0}, kind: uint8(value.EnvFunction)},
	}}}
	v.curMid = 0

	parent, _ := v.allocEnv(0, packShapeRef(0, 1), value.EnvFunction, 0, 1) // ordinary fn env, shape #1
	if err := v.envSet(parent, 0, value.Number(7)); err != nil {            // v = 7
		t.Fatalf("envSet: %v", err)
	}
	child, _ := v.allocEnv(parent, 0, value.EnvDeclarative, 0, 0) // empty arrow/block env, parent = parent

	// An eval-introduced binding x = 42 in the parent's dict (a plain object, name→value).
	dict, _ := v.newObject()
	xRef, _ := v.internPropKey("x")
	if err := v.defineOwnProp(dict.Ref(), xRef, value.Number(42), value.PropWritable|value.PropEnumerable); err != nil {
		t.Fatalf("dict define: %v", err)
	}
	v.writeU32(parent, value.EnvDictOff, dict.Ref())

	proto := &bytecode.FuncProto{NumRegs: 1, EnvRole: bytecode.EnvResolved}
	frame, _ := v.mem.PushFrame(frameSlots(proto))
	defer v.mem.PopFrame(frame)
	v.writeLexEnv(frame, proto.NumRegs, value.NewEnv(child))

	resolve := func(name string) value.Value {
		ref, _ := v.internPropKey(name)
		got, err := v.envResolveName(frame, proto.NumRegs, ref, false, false)
		if err != nil {
			t.Fatalf("resolve %q: %v", name, err)
		}
		return got
	}
	if g := resolve("v"); !g.IsNumber() || g.Number() != 7 { // ancestor static slot
		t.Errorf("resolve v = %v, want 7", g)
	}
	if g := resolve("x"); !g.IsNumber() || g.Number() != 42 { // ancestor eval-introduced dict binding
		t.Errorf("resolve x = %v, want 42", g)
	}
	// An unresolved name falls back to the global; typeof-mode of an undeclared name is undefined.
	if g, err := v.envResolveName(frame, proto.NumRegs, mustRef(v, "nope"), true, false); err != nil || g != value.Undefined {
		t.Errorf("typeof unresolved = %v, %v; want undefined, nil", g, err)
	}

	// A static slot still in its TDZ (no box / Missing) throws a ReferenceError, not the global fallback.
	tdz, _ := v.allocEnv(0, packShapeRef(0, 1), value.EnvFunction, 0, 1) // slot 0 unset → Missing
	v.writeLexEnv(frame, proto.NumRegs, value.NewEnv(tdz))
	if _, err := v.envResolveName(frame, proto.NumRegs, vRef, false, false); err == nil {
		t.Errorf("TDZ slot should throw, got nil")
	}
}

func mustRef(v *VM, name string) uint32 { r, _ := v.internPropKey(name); return r }

// installFrameEnv writes a callee's activation env into its frame's lexEnv/varEnv slots, and a forced
// collect retains it THROUGH the stack walk (env refs in frame slots are GC roots) — while an env
// reachable from no root is swept. EnvNone stays inert (its frame is unchanged size; install is a no-op).
func TestInstallFrameEnvAndGC(t *testing.T) {
	v := envTestVM()
	proto := &bytecode.FuncProto{NumRegs: 2, EnvRole: bytecode.EnvResolved}
	if got, want := frameSlots(proto), uint32(2+6); got != want {
		t.Fatalf("frameSlots(env-participating) = %d, want %d", got, want)
	}
	// A STRICT EnvNone function keeps the original +2 sizing (inert). A non-strict function reserves +4
	// (the running-function slot for legacy Function.prototype.caller).
	if got := frameSlots(&bytecode.FuncProto{NumRegs: 2, Strict: true}); got != 2+2 {
		t.Fatalf("frameSlots(strict EnvNone) = %d, want 4 (must be unchanged/inert)", got)
	}
	if got := frameSlots(&bytecode.FuncProto{NumRegs: 2}); got != 2+4 {
		t.Fatalf("frameSlots(non-strict EnvNone) = %d, want 6 (running-fn slot for .caller)", got)
	}

	frame, err := v.mem.PushFrame(frameSlots(proto))
	if err != nil {
		t.Fatalf("PushFrame: %v", err)
	}
	defer v.mem.PopFrame(frame)
	if err := v.installFrameEnv(frame, proto, proto.NumRegs, value.Undefined); err != nil {
		t.Fatalf("installFrameEnv: %v", err)
	}
	lex, varEnv := v.readLexEnv(frame, proto.NumRegs), v.readVarEnv(frame, proto.NumRegs)
	if !lex.IsEnv() || !varEnv.IsEnv() {
		t.Fatalf("env not installed into frame slots: lex=%v var=%v", lex, varEnv)
	}
	envRef := lex.Ref()
	if v.envKind(envRef) != value.EnvFunction {
		t.Fatalf("installed env kind = %d, want EnvFunction", v.envKind(envRef))
	}

	orphan, err := v.allocEnv(0, 0, value.EnvDeclarative, 0, 0) // reachable from no root → control
	if err != nil {
		t.Fatalf("allocEnv orphan: %v", err)
	}
	// Mark-only (no sweep, to avoid the bump-shrink path that leaves a reclaimed header's tag stale):
	// the frame-installed env must be reached via the stack walk; the orphan must not be reached.
	v.markRoots()
	if !v.mem.IsMarked(mem.Ref(envRef)) {
		t.Fatalf("frame-installed env not marked — env refs in frame slots are not GC roots")
	}
	if v.mem.IsMarked(mem.Ref(orphan)) {
		t.Fatalf("orphan env marked — markRoots over-retained")
	}
}
