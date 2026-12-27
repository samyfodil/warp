package runtime

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/samyfodil/warp/internal/bytecode"
	"github.com/samyfodil/warp/internal/compiler"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/parser"
	"github.com/samyfodil/warp/internal/value"
)

// Object literals, member read/write, reassignment, nesting, and object truthiness.
func TestRunObjectProperties(t *testing.T) {
	cases := []struct {
		src  string
		want float64
	}{
		{"var o = {a: 1, b: 2}; o.a + o.b", 3},
		{"var o = {}; o.x = 5; o.x", 5},
		{"var o = {a: 1}; o.a = o.a + 10; o.a", 11},
		{"var o = {inner: {v: 7}}; o.inner.v", 7},
		{"var o = {}; o ? 10 : 20", 10},                // every object is truthy
		{"var o = {a: 1}; var p = o; p.a = 9; o.a", 9}, // p and o are the same object (identity)
	}
	for _, tc := range cases {
		t.Run(tc.src, func(t *testing.T) {
			wantNumber(t, tc.src, runSrc(t, tc.src), tc.want)
		})
	}
}

// Object rest (CopyDataProperties) and order-preserving delete: keys are copied in [[OwnPropertyKeys]]
// order (integer indices ascending, then strings by insertion), excluding already-named keys; a string
// source contributes its indexed code units; and `delete` keeps the relative order of the survivors.
func TestObjectRestAndDeleteOrder(t *testing.T) {
	cases := []struct {
		name, src string
		want      float64
	}{
		{"rest excludes named, keeps order", `var o={x:1,y:2,z:3}; var x,r; ({x,...r}=o); Object.keys(r).join(",")==="y,z"?1:0`, 1},
		{"rest integer keys come first", `var o={}; o.z=1; o[2]=2; o.a=3; o[1]=4; var r; ({...r}=o); Object.keys(r).join(",")==="1,2,z,a"?1:0`, 1},
		{"rest getter order", `var calls=[]; var o={get b(){calls.push("b")},get a(){calls.push("a")}}; Object.defineProperty(o,1,{get(){calls.push("1")},enumerable:true}); var r; ({...r}=o); calls.join(",")==="1,b,a"?1:0`, 1},
		{"rest over string", `var r; ({...r}="ab"); (r["0"]==="a"&&r["1"]==="b"&&Object.keys(r).length===2)?1:0`, 1},
		{"delete preserves order", `var o={a:1,b:2,c:3,d:4}; delete o.b; Object.keys(o).join(",")==="a,c,d"?1:0`, 1},
		{"delete first preserves order", `var o={a:1,b:2,c:3}; delete o.a; Object.keys(o).join(",")==="b,c"?1:0`, 1},
		{"spread over string", `var o={...("xy")}; (o["0"]==="x"&&o["1"]==="y")?1:0`, 1},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			m := mem.New(1<<20, 1<<16)
			v := loadVM(t, m, tc.src)
			if err := v.InstallBuiltins(); err != nil { // Object.keys needs the stdlib
				t.Fatal(err)
			}
			got, err := v.Run()
			if err != nil {
				t.Fatalf("run %q: %v", tc.src, err)
			}
			wantNumber(t, tc.src, got, tc.want)
		})
	}
}

// A missing property reads as undefined (not a zeroed slot's Number(0)).
func TestRunObjectMissingProperty(t *testing.T) {
	if got := runSrc(t, "var o = {a: 1}; o.b"); got != value.Undefined {
		t.Fatalf("o.b = %v, want undefined", got)
	}
}

// More properties than DirectProps spill into the extension chain; reads span direct,
// first-extension, and deep-extension entries.
func TestRunObjectExtensionChain(t *testing.T) {
	n := value.DirectProps + value.ExtProps + 5 // direct (full) + ext1 (full) + into ext2
	var sb strings.Builder
	sb.WriteString("var o = {")
	for i := range n {
		if i > 0 {
			sb.WriteString(", ")
		}
		fmt.Fprintf(&sb, "p%d: %d", i, i)
	}
	last := n - 1
	firstExt := value.DirectProps // first entry past the direct block
	lastDirect := value.DirectProps - 1
	fmt.Fprintf(&sb, "}; o.p%d + o.p%d + o.p%d", lastDirect, firstExt, last)
	src := sb.String()
	wantNumber(t, src, runSrc(t, src), float64(lastDirect+firstExt+last))
}

// Objects compare by identity: distinct literals differ, an aliased binding is ===.
func TestRunObjectIdentity(t *testing.T) {
	if got := runSrc(t, "var a = {}; var b = a; a === b"); got != value.True {
		t.Fatalf("a === b (aliased) = %v, want true", got)
	}
	if got := runSrc(t, "({}) === ({})"); got != value.False {
		t.Fatalf("({}) === ({}) = %v, want false", got)
	}
}

// typeof an object is "object".
func TestRunTypeofObject(t *testing.T) {
	got, _ := runSrcStr(t, "typeof {}")
	if got != "object" {
		t.Fatalf(`typeof {} = %q, want "object"`, got)
	}
}

// Property access on a nullish base is a TypeError (read or write).
func TestRunObjectTypeError(t *testing.T) {
	for _, src := range []string{"var o = null; o.x", "undefined.x", "var o = null; o.x = 1"} {
		m := mem.New(1<<20, 1<<16)
		v := loadVM(t, m, src)
		_, err := v.Run()
		var te *ThrownError
		if !errors.As(err, &te) {
			t.Fatalf("%q: err = %v, want *ThrownError", src, err)
		}
		if msg := m.ReadString(te.Value.Ref()); !strings.HasPrefix(msg, "TypeError") {
			t.Fatalf("%q: thrown %q, want a TypeError", src, msg)
		}
	}
}

// The GC tracer enumerates an object's whole graph: the root, a string-valued property, a
// nested object, and (the backstop) every live heap cell is reachable and marked.
func TestObjectGCTraceReachesGraph(t *testing.T) {
	m := mem.New(1<<20, 1<<16)
	v := loadVM(t, m, `var o = {a: "x", b: {c: 1}}; o`)
	root, err := v.Run()
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	if !root.IsObject() {
		t.Fatalf("completion = %v, want an object", root)
	}

	v.markReachable(root)
	// The global object is a GC root (it holds the global bindings, eagerly allocated at
	// load), so a faithful mark phase traces it too — otherwise its cell and its seed
	// boxes (undefined/NaN/Infinity) would read as live-but-unmarked in the backstop below.
	// The global lexical environment record (script-level let/const) is a sibling root.
	v.markReachable(value.NewObject(v.globalObj))
	v.markReachable(value.NewObject(v.globalLexicalObj))
	// The mark phase's ephemeron step (collect) also marks the shape trees the root table keeps
	// while their prototypes live.
	v.tracer.MarkEphemerons()

	if !m.IsMarked(root.Ref()) {
		t.Fatal("root object not marked")
	}
	keyA, _ := v.internPropKey("a")
	if aVal, _ := v.getProp(root.Ref(), keyA); !aVal.IsString() || !m.IsMarked(aVal.Ref()) {
		t.Fatalf(`property "a" string value not marked (got %v)`, aVal)
	}
	keyB, _ := v.internPropKey("b")
	if bVal, _ := v.getProp(root.Ref(), keyB); !bVal.IsObject() || !m.IsMarked(bVal.Ref()) {
		t.Fatalf(`nested object property "b" not marked (got %v)`, bVal)
	}

	// Every reachable, collectable cell must be marked. Pinned cells (interned string
	// constants — including the property-name constants, which the object stores its own
	// internPropKey copies of) survive GC regardless of reachability, so they are exempt. So is a
	// SUPERSEDED intern table: appendIntern unpins the old cell when it doubles, leaving it garbage
	// (unreachable, correctly unmarked) until the next sweep — loading 128 char-table keys grows it.
	m.Walk(func(ref uint32, h *mem.CellHeader) bool {
		if h.Tag == value.TagInternTable && ref != v.heap.InternRef {
			return true
		}
		if h.Tag != mem.TagFree && !m.IsMarked(ref) && !m.IsPinned(ref) {
			t.Errorf("live collectable cell at %d (tag %d) left unmarked by the tracer", ref, h.Tag)
		}
		return true
	})
}

// A property-name operand past the Strings pool is malformed bytecode (a crafted .warp),
// refused on both read and write rather than mis-resolved.
func TestRunPropNameIndexOutOfRange(t *testing.T) {
	g := New(mem.New(1<<20, 1<<16))
	_ = g.LoadByteCode(oneInstrArtifact(bytecode.OpGetProp, 0, 0, 5)) // g5: no Strings
	if _, err := g.Run(); !errors.Is(err, ErrUnknownOpcode) {
		t.Fatalf("GETPROP bad name: err = %v, want ErrUnknownOpcode", err)
	}
	s := New(mem.New(1<<20, 1<<16))
	_ = s.LoadByteCode(oneInstrArtifact(bytecode.OpSetProp, 0, 5, 0)) // g5: no Strings
	if _, err := s.Run(); !errors.Is(err, ErrUnknownOpcode) {
		t.Fatalf("SETPROP bad name: err = %v, want ErrUnknownOpcode", err)
	}
}

// Allocating an object under an exhausted heap returns the memory-cap error (the charge is
// never bypassed), not a panic — whether the allocation that crosses the cap is the eager
// global object at load or the object literal at run.
func TestRunObjectOutOfMemory(t *testing.T) {
	prog, err := parser.Parse("test.js", "({})")
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	art, err := compiler.Compile(prog)
	if err != nil {
		t.Fatalf("compile: %v", err)
	}
	// The smallest cap that holds a 4096-byte stack past the reserved zone, plus 16 bytes of heap:
	// too small even for the globals.
	capBytes := 4096
	for mem.CheckSizes(capBytes, 4096) != nil {
		capBytes += 8
	}
	v := New(mem.New(capBytes+16, 4096))
	if err = v.LoadByteCode(art); err == nil {
		_, err = v.Run()
	}
	if !errors.Is(err, mem.ErrOutOfMemory) {
		t.Fatalf("err = %v, want ErrOutOfMemory", err)
	}
}

// A reference cycle (o.self === o) does not make the tracer loop forever.
func TestObjectGCTraceCycleTerminates(t *testing.T) {
	m := mem.New(1<<20, 1<<16)
	v := loadVM(t, m, `var o = {}; o.self = o; o`)
	root, err := v.Run()
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	v.markReachable(root) // must terminate despite the self-reference
	if !m.IsMarked(root.Ref()) {
		t.Fatal("root object not marked")
	}
}

// TestInternTableGrow interns far more distinct names than the initial table capacity, forcing the
// doubling-grow path (64→128→256→512), then verifies the interning contract survives every grow:
// the same text always yields the same ref, distinct names distinct refs, and a re-intern after all
// the grows still returns the original ref reading the original bytes (the pinned strings are not
// lost when the old table cell is dropped, and the copy preserves order/content).
func TestInternTableGrow(t *testing.T) {
	v := New(mem.New(1<<20, 1<<16))
	const n = 300 // > internInitCap(64) ×4, so the table doubles three times
	refs := make([]uint32, n)
	for i := range n {
		ref, err := v.internPropKey(fmt.Sprintf("name_%d", i))
		if err != nil {
			t.Fatalf("intern #%d: %v", i, err)
		}
		refs[i] = ref
	}
	seen := map[uint32]int{}
	for i, r := range refs {
		if j, ok := seen[r]; ok {
			t.Fatalf("name_%d and name_%d collide on ref %d", j, i, r)
		}
		seen[r] = i
	}
	// After all the grows, every name re-interns to its original ref and still reads its own bytes.
	for i := range n {
		name := fmt.Sprintf("name_%d", i)
		ref, err := v.internPropKey(name)
		if err != nil {
			t.Fatalf("re-intern #%d: %v", i, err)
		}
		if ref != refs[i] {
			t.Fatalf("name_%d re-interned to %d, want %d (ref not stable across grow)", i, ref, refs[i])
		}
		if got := v.mem.ReadString(ref); got != name {
			t.Fatalf("ref %d reads %q, want %q", ref, got, name)
		}
	}
}
