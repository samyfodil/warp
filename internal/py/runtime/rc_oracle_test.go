package runtime

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/samyfodil/warp/hostos"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/py/model"
	"github.com/samyfodil/warp/internal/value"
)

// rcOracle recomputes every counted object's references from scratch and returns what disagrees with
// the counts: each object reachable from a root, or with a count, is walked; a reference from an
// interpreter frame, the globals, a code unit's constants or a live object's slot is an edge it counts;
// the runtime's Go tables count what they hold; a builtin's roots, the exception being raised and a
// native frame hold their objects without counting, and a dead object holds nothing.
func (r *Runtime) rcOracle() []string {
	indeg := map[mem.Ref]int{}
	from := map[mem.Ref][]string{}
	seen := map[mem.Ref]bool{}
	var work []mem.Ref
	edge := func(src string, v Value) {
		if c, ok := counted(v); ok {
			indeg[c]++
			if len(from[c]) < 4 {
				from[c] = append(from[c], src)
			}
			work = append(work, c)
		}
	}
	reach := func(v Value) {
		if c, ok := counted(v); ok {
			work = append(work, c)
		}
	}
	frames := func(fs []activeFrame) {
		for _, f := range fs {
			edge("frame globals", globalsValue(f.globals))
			if f.builtins != 0 {
				edge("frame builtins", Value{Kind: model.KDict, Payload: uint64(f.builtins)})
			}
			edge("frame object", f.fobj)
			edge("frame locals", f.locals)
			if f.flocals != 0 {
				edge("frame f_locals", Value{Kind: model.KDict, Payload: uint64(f.flocals)})
			}
			if f.inGen {
				continue
			}
			for i, n := 0, r.frameRegs(&f); i < n; i++ {
				edge(fmt.Sprintf("frame fn%d r%d", f.fi, i), r.get(f.frame, i))
			}
		}
	}
	frames(r.frames)
	for _, t := range r.threads {
		if t != r.cur {
			frames(t.frames)
		}
	}
	for i := range r.art.Strings {
		edge(fmt.Sprintf("global %q", r.art.Strings[i]), r.globalAt(i))
	}
	for ui, u := range r.units {
		if u.art == nil {
			continue
		}
		for i := range u.art.Constants {
			edge(fmt.Sprintf("unit %d constant %d", ui, i), u.constAt(r, i))
		}
	}
	r.goRoots(func(v Value) { edge("go table", v) }, false)
	if pe := r.runErr; pe != nil {
		reach(pe.Exc)
		reach(pe.Context)
		reach(pe.attrObj)
		for _, v := range pe.Args {
			reach(v)
		}
	}
	for _, v := range r.roots {
		edge("root", v)
	}
	for _, v := range r.pendVals {
		edge("unwound frame", v)
	}
	for i := range r.lazyTBs {
		for _, v := range r.lazyTBs[i].vals {
			edge("lazy traceback", v)
		}
	}
	for _, t := range r.threads {
		if t != r.cur {
			for _, v := range t.roots {
				edge("thread root", v)
			}
			for _, v := range t.pendVals {
				edge("thread unwound frame", v)
			}
		}
	}
	r.m.Walk(func(ref mem.Ref, h *mem.CellHeader) bool {
		// An object holds what it references while it has a count, waits in the zero table, or waits
		// for the collector to run its finalizer or clear its weak references.
		if w := *r.m.CellPrefixWord(ref); h.Tag != mem.TagFree && (w>>16 != 0 || w&(rcZero|rcWeak|rcFinalizer) != 0) {
			work = append(work, ref)
		}
		return true
	})
	for len(work) > 0 {
		c := work[len(work)-1]
		work = work[:len(work)-1]
		if seen[c] {
			continue
		}
		seen[c] = true
		if *r.m.CellPrefixWord(c)&rcDead != 0 {
			continue // a dead object let go of what it held when it died
		}
		src := fmt.Sprintf("cell %d tag %d", c, r.m.Cell(c).Tag)
		r.forChildren(c, func(v Value) { edge(src, v) })
	}
	var bad []string
	for c := range seen {
		w := *r.m.CellPrefixWord(c)
		if w&rcImmortal != 0 {
			continue
		}
		n := int(w >> 16)
		switch {
		case w&rcDead != 0 && indeg[c] != 0:
			bad = append(bad, fmt.Sprintf("cell %d tag %d is dead but referenced %d times: %s", c, r.m.Cell(c).Tag, indeg[c], strings.Join(from[c], "; ")))
		case w&rcDead == 0 && n != indeg[c]:
			bad = append(bad, fmt.Sprintf("cell %d tag %d count %d, references %d: %s", c, r.m.Cell(c).Tag, n, indeg[c], strings.Join(from[c], "; ")))
		}
	}
	sort.Strings(bad)
	for i := range min(len(bad), 6) {
		var c mem.Ref
		fmt.Sscanf(bad[i], "cell %d", &c)
		bad[i] += " | holders: " + strings.Join(r.holdersOf(c), "; ")
		r.m.Walk(func(ref mem.Ref, h *mem.CellHeader) bool {
			if h.Tag == 2 && (r.heap.ReadU32(uint32(ref), value.ObjProtoOff) == uint32(c) || r.heap.ObjInternal(uint32(ref)) == uint32(c)) {
				bad[i] += fmt.Sprintf(" | cell %d proto %d internal %d", ref, r.heap.ReadU32(uint32(ref), value.ObjProtoOff), r.heap.ObjInternal(uint32(ref)))
			}
			return true
		})
	}
	return bad
}

// holdersOf finds every slot of every cell that holds a value naming c: what a count may have counted.
func (r *Runtime) holdersOf(c mem.Ref) []string {
	var out []string
	r.m.Walk(func(ref mem.Ref, h *mem.CellHeader) bool {
		if h.Tag == mem.TagFree {
			return true
		}
		body := r.m.Body(ref)
		for off := 0; off+16 <= len(body); off += 8 {
			k := uint64(body[off]) | uint64(body[off+1])<<8 | uint64(body[off+2])<<16 | uint64(body[off+3])<<24 |
				uint64(body[off+4])<<32 | uint64(body[off+5])<<40 | uint64(body[off+6])<<48 | uint64(body[off+7])<<56
			p := uint64(body[off+8]) | uint64(body[off+9])<<8 | uint64(body[off+10])<<16 | uint64(body[off+11])<<24
			if p == uint64(c) && body[off+12] == 0 && body[off+13] == 0 && body[off+14] == 0 && body[off+15] == 0 {
				if cc, ok := counted(Value{Kind: k, Payload: p}); ok && cc == c && len(out) < 8 {
					out = append(out, fmt.Sprintf("cell %d tag %d +%d kind %#x%s", ref, h.Tag, off, k, r.ownerOf(ref)))
				}
			}
		}
		return true
	})
	return out
}

func TestRCOracle(t *testing.T) {
	var first []string
	zzRCCheck = func(r *Runtime) {
		if bad := r.rcOracle(); len(bad) > 0 {
			panic(fmt.Sprintf("%d disagreements:\n%s", len(bad), strings.Join(bad[:min(len(bad), 16)], "\n")))
		}
	}
	defer func() { zzRCCheck = nil }()
	for _, src := range []string{
		"x = [1, 2]\ny = x\ndel x\n",
		"class C:\n    pass\nc = C()\nc.a = [1]\ndel c\n",
		"def f(a):\n    return [a, a]\nfor i in range(3):\n    f(object())\n",
		"x = bytes(bytearray(b'abc'))\nfor i in range(3):\n    t = (x.partition(b','), x.rpartition(b','), b'a,'.partition(b','), b',a'.rpartition(b','))\n    w = (b',a,,b'.split(b','), b'a\\n\\nb'.splitlines(), bytearray(b',a').split(b','))\ndel t, w\n",
	} {
		first = nil
		if _, err, _ := runThreaded(t, src, Options{}, time.Minute); err != nil {
			t.Fatalf("%q: %v", src, err)
		}
		if first != nil {
			n := min(len(first), 12)
			t.Fatalf("%q: %d disagreements, first %d:\n%s", src, len(first), n, strings.Join(first[:n], "\n"))
		}
	}
}

// ownerOf names the object whose internal cell, extension cell or self ref is, with its prefix word.
func (r *Runtime) ownerOf(ref mem.Ref) string {
	out := ""
	r.m.Walk(func(o mem.Ref, h *mem.CellHeader) bool {
		if h.Tag == value.TagObject && (r.heap.ObjInternal(uint32(o)) == uint32(ref) || r.heap.ReadU32(uint32(o), value.ObjNextOff) == uint32(ref)) {
			out = fmt.Sprintf(" (of object %d word %#x)", o, *r.m.CellPrefixWord(o))
			return false
		}
		return true
	})
	if out == "" && r.m.Cell(ref).Tag == value.TagObject {
		out = fmt.Sprintf(" (word %#x)", *r.m.CellPrefixWord(ref))
	}
	return out
}

// TestZZRCProgram runs testdata/$ZZ_RCPROG on the interpreter with the counts oracle at every death
// point, and reports the first disagreement.
func TestZZRCProgram(t *testing.T) {
	name := os.Getenv("ZZ_RCPROG")
	if name == "" {
		t.Skip("ZZ_RCPROG unset")
	}
	if !filepath.IsAbs(name) {
		name = filepath.Join("testdata", name)
	}
	src, err := os.ReadFile(name)
	if err != nil {
		t.Fatal(err)
	}
	pyStack := func(r *Runtime) string {
		var stack []string
		for _, f := range r.frames {
			stack = append(stack, fmt.Sprintf("%s %s pc %d", r.fileOf(f.fi), r.fn(f.fi).Name, f.pc))
		}
		return fmt.Sprintf("thread %d stack:\n%s", r.cur.ident, strings.Join(stack, "\n"))
	}
	every, _ := strconv.Atoi(os.Getenv("ZZ_RCEVERY"))
	from, _ := strconv.Atoi(os.Getenv("ZZ_RCFROM"))
	n := 0
	zzRCCheck = func(r *Runtime) {
		n++
		if n < from || every > 1 && n%every != 0 {
			return
		}
		if bad := r.rcOracle(); len(bad) > 0 {
			panic(fmt.Sprintf("check %d: %d disagreements:\n%s\n%s", n, len(bad), strings.Join(bad[:min(len(bad), 16)], "\n"), pyStack(r)))
		}
	}
	zzRCUnder = func(r *Runtime, v Value) {
		c, _ := counted(v)
		fmt.Printf("UNDERFLOW after check %d: kind %#x cell %d word %#x type %s\n%s\n", n, v.Kind, c, *r.m.CellPrefixWord(c), r.typeName(v), pyStack(r))
	}
	if os.Getenv("ZZ_RCNOCHECK") != "" {
		zzRCCheck = func(*Runtime) { n++ }
	}
	defer func() { zzRCCheck, zzRCUnder = nil, nil }()
	out, err, _ := runThreaded(t, string(src), Options{Host: hostos.Real()}, 10*time.Minute)
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
}

// TestZZNativeHolds prints, at each death point, the zero-table entries a native frame keeps and the
// frame slots naming them.
func TestZZNativeHolds(t *testing.T) {
	src := os.Getenv("ZZ_SRC")
	if src == "" {
		t.Skip("ZZ_SRC unset")
	}
	b, err := os.ReadFile(src)
	if err != nil {
		t.Fatal(err)
	}
	zzRCCheck = func(r *Runtime) {
		held := r.uncountedHolds()
		for _, v := range r.zero {
			c, _ := counted(v)
			if !held[c] {
				continue
			}
			fmt.Printf("kept %s %d at pc %d\n", r.typeName(v), c, r.frames[len(r.frames)-1].pc)
		}
	}
	defer func() { zzRCCheck = nil }()
	out, err, _ := runThreaded(t, string(b), Options{}, time.Minute)
	fmt.Print(out)
	if err != nil {
		t.Fatal(err)
	}
}

// TestZZCycleTrace runs $ZZ_SRC printing the cycle collector's steps.
func TestZZCycleTrace(t *testing.T) {
	src := os.Getenv("ZZ_SRC")
	if src == "" {
		t.Skip("ZZ_SRC unset")
	}
	b, err := os.ReadFile(src)
	if err != nil {
		t.Fatal(err)
	}
	zzCycleTrace = func(r *Runtime, step string, cells []mem.Ref) {
		var s []string
		for _, c := range cells {
			s = append(s, fmt.Sprintf("%d tag %d word %#x func %v holders %v", c, r.m.Cell(c).Tag, *r.m.CellPrefixWord(c), r.isFuncObject(c), r.holdersOf(c)))
		}
		fmt.Printf("CYCLE %s: %v\n", step, s)
	}
	defer func() { zzCycleTrace = nil }()
	out, err, _ := runThreaded(t, string(b), Options{Host: hostos.Real()}, time.Minute)
	fmt.Print(out)
	if err != nil {
		t.Fatal(err)
	}
}

// TestZZDeathTrace prints, at each death point running $ZZ_SRC, the zero table's entries and how
// many the last one kept.
func TestZZDeathTrace(t *testing.T) {
	src := os.Getenv("ZZ_SRC")
	if src == "" {
		t.Skip("ZZ_SRC unset")
	}
	b, err := os.ReadFile(src)
	if err != nil {
		t.Fatal(err)
	}
	zzRCCheck = func(r *Runtime) {
		var s []string
		for _, v := range r.zero {
			c, _ := counted(v)
			s = append(s, fmt.Sprintf("%s(%d %#x)", r.typeName(v), c, *r.m.CellPrefixWord(c)))
		}
		top := r.frames[len(r.frames)-1]
		fmt.Printf("DEATHPOINT %s pc %d kept %d due %v: %v\n", r.fn(top.fi).Name, top.pc, r.zeroKept, r.zeroDue, s)
	}
	defer func() { zzRCCheck = nil }()
	out, err, _ := runThreaded(t, string(b), Options{Host: hostos.Real()}, time.Minute)
	fmt.Print(out)
	if err != nil {
		t.Fatal(err)
	}
}
