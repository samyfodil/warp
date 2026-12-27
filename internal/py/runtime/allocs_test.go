package runtime

import (
	"testing"

	"github.com/samyfodil/warp/hostos"
	"github.com/samyfodil/warp/internal/bytecode"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/py/compiler"
	"github.com/samyfodil/warp/internal/py/model"
)

const allocsSrc = `
class A:
    def m(self):
        return 1
class B(A):
    pass
class C(B):
    def __len__(self):
        return 3
c = C()
objs = [C() for _ in range(200)]

def f(a, b=1, c=2):
    return a

def kw(a, b=1, c=2):
    return a

def defaults(n):
    for i in range(n):
        f(i)

def keywords(n):
    for i in range(n):
        kw(i, c=i)

def kwlong(a, longkeywordname=1):
    return a

def longkeywords(n):
    for i in range(n):
        kwlong(i, longkeywordname=i)

class Node:
    pass

def cycles(n):
    for i in range(n):
        a = Node()
        b = Node()
        a.o = b
        b.o = a

def special(n):
    for i in range(n):
        len(c)

def kwbuiltin(n):
    for i in range(n):
        max(i, 3, key=None)

def manykw():
    return "{k0}{k19}".format(**{"k%d" % i: i for i in range(20)})

import sys

def kwonly(a, *, k=1, j=2):
    return a

def kwonlydefaults(n):
    for i in range(n):
        kwonly(i, j=i)

def tryloop(n):
    for i in range(n):
        try:
            len(c)
        except KeyError:
            pass

def absentattrs(n):
    for i in range(n):
        getattr(sys, "absent", None)
        hasattr(sys, "absent")
        getattr(C, "absent", None)
        hasattr(C, "absent")
        getattr(int, "absent", None)
        hasattr(int, "absent")
        getattr(f, "absent", None)
        getattr(i, "absent", None)
        getattr("s", "absent", None)
        getattr([], "absent", None)
        getattr({}, "absent", None)
        getattr(None, "absent", None)

def attrnames(n):
    for i in range(n):
        hasattr(c, "absent")
        getattr(c, "absent", None)
        hasattr(c, "m")

import io
import re
word = re.compile(r"(?P<w>[a-z]+)(\d*)")

def regex(n):
    for i in range(n):
        m = word.search("--xyz12")
        m.group(1)
        m.start("w")
        m.end(2)
        m.lastindex
        word.match("abc")
        word.fullmatch("9")

class Raw(io.RawIOBase):
    def readinto(self, b):
        return 0

def genloop(n):
    for x in (i for i in range(n)):
        pass

def ioclosed(n):
    raw = Raw()  # open: one made at module level is closed when the module's run ends
    for i in range(n):
        if raw.closed:
            raise RuntimeError("closed")

def g3(a, b, c, d=1):
    return a

def defaults3(n):
    for i in range(n):
        g3(i, i, i)

class Specials:
    def __setattr__(self, k, v):
        object.__setattr__(self, k, v)
    def __getattr__(self, k):
        return 1
    def __setitem__(self, k, v):
        pass
    def __getitem__(self, k):
        return k
    def __eq__(self, o):
        return True

sp = Specials()

def specials(n):
    for i in range(n):
        sp.x = i
        sp.absent
        sp[i] = i
        sp[i]
        sp == i

HAY = "a haystack longer than the short strings, with a needle inside"

def contains(n):
    for i in range(n):
        "needle" in HAY

def checked(n):
    for i in range(n):
        "a b".split()
        "ab".startswith("a")
`

func allocsRuntime(t *testing.T) *Runtime {
	t.Helper()
	art, err := compiler.Compile(allocsSrc, "allocs.py")
	if err != nil {
		t.Fatal(err)
	}
	var out progOut
	r, err := New(art, Options{MemCap: 64 << 20, Out: &out, Host: hostos.Real(), NoNative: true})
	if err != nil {
		t.Fatal(err)
	}
	if err := r.Run(); err != nil {
		t.Fatal(err)
	}
	return r
}

// A walk of a class's MRO reads the stored tuple into a stack array: it makes no slice.
//
// Ablate: linearizationBuf allocates its result again (nil buf); each walk allocates one.
func TestMROWalkAllocatesNothing(t *testing.T) {
	r := allocsRuntime(t)
	cls, err := r.globalGet("C")
	if err != nil {
		t.Fatal(err)
	}
	inst, err := r.globalGet("c")
	if err != nil {
		t.Fatal(err)
	}
	for name, walk := range map[string]func(){
		"classOverrides": func() { r.classOverrides(cls, "absent") },
		"slotCount":      func() { r.slotCount(cls) },
		"instanceOfType": func() { r.instanceOfType(inst, tyInt) },
		"lookup":         func() { r.lookup(cls, "absent") },
	} {
		if got := testing.AllocsPerRun(50, walk); got != 0 {
			t.Errorf("%s allocates %v times", name, got)
		}
	}
}

// A loop's calls bind the defaults they use, pass keywords (to a builtin too), run a special method
// (__setattr__, __getattr__, __setitem__, __getitem__, __eq__ too), name an attribute to hasattr or
// getattr, test a str for a substring and pass a builtin's argument check without a Go allocation
// each: the loops allocate no more than their own fixed few.
//
// Ablate: plainLookup makes the AttributeError of a module, class or type miss again (drop the quiet
// returns), bindArgs builds the keyword-only defaults map again (kwDefaults), run takes no handler
// stack from the free list (takeHandlers makes one), bindArgs builds the defaults slice again (posDefaults with a nil buffer), callKwRegs makes
// its slices again, callSpecialKw allocates the argument slice again, callKwRegs skips
// callBuiltinKwRegs, takeKwMap makes a map per call, nameString reads a name's text again,
// callFuncFrom makes the argument slice of a call it does not bind simply again, callSpecialKw passes
// its variadic arguments to callKw again, contains copies the strs it tests again, argSig.valid
// unpacks the arguments it discards again; each loop allocates per iteration.
func TestCallsAllocateNothingPerIteration(t *testing.T) {
	r := allocsRuntime(t)
	const n = 200
	for _, name := range []string{"defaults", "keywords", "special", "kwbuiltin", "attrnames", "absentattrs", "kwonlydefaults", "tryloop", "defaults3", "specials", "contains", "checked"} {
		t.Run(name, func(t *testing.T) {
			fn, err := r.globalGet(name)
			if err != nil {
				t.Fatal(err)
			}
			args := []Value{{Kind: model.KInt, Payload: n}}
			run := func() {
				if _, err := r.Call(fn, args, nil, nil); err != nil {
					t.Fatal(err)
				}
			}
			if got := testing.AllocsPerRun(10, run); got > n/10 {
				t.Errorf("%v allocations for %d iterations", got, n)
			}
		})
	}
}

// A keyword call of a Python function reads the keyword names through the name cache: its loop
// makes no Go string for each one.
//
// Ablate: kwArgs reads the name with ReadString again; the loop allocates once per iteration.
func TestKeywordNamesAllocateNothing(t *testing.T) {
	r := allocsRuntime(t)
	const n = 200
	fn, err := r.globalGet("longkeywords")
	if err != nil {
		t.Fatal(err)
	}
	args := []Value{{Kind: model.KInt, Payload: n}}
	run := func() {
		if _, err := r.Call(fn, args, nil, nil); err != nil {
			t.Fatal(err)
		}
	}
	if got := testing.AllocsPerRun(10, run); got > n/10 {
		t.Errorf("%v allocations for %d iterations", got, n)
	}
}

// A string that is not interned but has an interned string's text is read through the name cache.
//
// Ablate: nameString reads a string that is not interned with ReadString; each call allocates.
func TestNameStringOfEqualTextAllocatesNothing(t *testing.T) {
	r := allocsRuntime(t)
	const name = "an_attribute_name_probed"
	if _, err := r.heap.InternPropKey(name); err != nil {
		t.Fatal(err)
	}
	s, err := r.newStr(name)
	if err != nil {
		t.Fatal(err)
	}
	ref := mem.Ref(s.Payload)
	if got := r.nameString(ref); got != name {
		t.Fatalf("nameString = %q", got)
	}
	if got := testing.AllocsPerRun(50, func() { r.nameString(ref) }); got != 0 {
		t.Errorf("nameString allocates %v times", got)
	}
}

// The collector finds the garbage of cycles with one visitor for the whole set, not a closure for
// each cell.
//
// Ablate: garbageOf, kindsWithin and killGroup call forChildren with a closure per cell again.
func TestCycleCollectionAllocationsDoNotGrowWithCells(t *testing.T) {
	r := allocsRuntime(t)
	fn, err := r.globalGet("cycles")
	if err != nil {
		t.Fatal(err)
	}
	collect := func(n int) float64 {
		args := []Value{{Kind: model.KInt, Payload: uint64(n)}}
		return testing.AllocsPerRun(5, func() {
			if _, err := r.Call(fn, args, nil, nil); err != nil {
				t.Fatal(err)
			}
			r.collectCycles()
		})
	}
	small, large := collect(50), collect(400)
	t.Logf("allocations: %v for 50 cycles, %v for 400", small, large)
	if large-small > 100 {
		t.Errorf("%v more allocations for 350 more cycles", large-small)
	}
}

// A collection of garbage visits each cell's children with visitors made once, not one per cell.
//
// Ablate: garbageOf's visitors are made inside its loops (forChildren with a literal each time);
// the allocations grow with the number of cells.
func TestGarbageOfAllocatesPerCollectionNotPerCell(t *testing.T) {
	r := allocsRuntime(t)
	list, err := r.globalGet("objs")
	if err != nil {
		t.Fatal(err)
	}
	objs, err := r.items(list)
	if err != nil {
		t.Fatal(err)
	}
	cells := func(n int) []mem.Ref {
		set := make([]mem.Ref, n)
		for i := range set {
			set[i] = mem.Ref(objs[i].Payload)
		}
		return set
	}
	small, large := cells(2), cells(200)
	a := testing.AllocsPerRun(20, func() { r.garbageOf(small, false) })
	b := testing.AllocsPerRun(20, func() { r.garbageOf(large, false) })
	if b > a {
		t.Errorf("%v allocations for 200 cells, %v for 2", b, a)
	}
}

// A keyword builtin's map goes back to the pool only while it is small: a call with many keywords
// leaves no map behind, since a Go map never gives its buckets back.
//
// Ablate: putKwMap keeps every map; the pool holds the 20-keyword map.
func TestKwMapPoolKeepsSmallMaps(t *testing.T) {
	r := allocsRuntime(t)
	fn, err := r.globalGet("manykw")
	if err != nil {
		t.Fatal(err)
	}
	r.kwMaps = nil
	v, err := r.call(fn, nil)
	if err != nil {
		t.Fatal(err)
	}
	if s, _ := r.strValue(v); s != "019" {
		t.Fatalf("format = %q", s)
	}
	if len(r.kwMaps) != 0 {
		t.Fatalf("the pool kept %d maps after a 20-keyword call", len(r.kwMaps))
	}
}

// A native function's handler stack at an instruction fills a stack taken from the free list, which
// holds no allocation once it has been used.
//
// Ablate: takeHandlers makes a slice each time.
func TestHandlersAtAllocatesNothing(t *testing.T) {
	r := allocsRuntime(t)
	prog := [][4]uint16{
		{uint16(bytecode.OpPushHandler), 7, 3},
		{uint16(bytecode.OpPushHandler), 6, 4},
		{uint16(bytecode.OpMov), 1, 2},
		{uint16(bytecode.OpPopHandler)},
		{uint16(bytecode.OpPopHandler)},
		{uint16(bytecode.OpReturn)},
		{uint16(bytecode.OpPopHandler)},
		{uint16(bytecode.OpReturn)},
	}
	code := make([]byte, len(prog)*bytecode.InstrSize)
	for i, in := range prog {
		bytecode.EncodeInto(code[i*bytecode.InstrSize:], bytecode.Op(in[0]), in[1], in[2], in[3])
	}
	n := &nativeFn{hmap: bytecode.HandlerStacks(bytecode.Words(code))}
	if n.hmap == nil {
		t.Fatal("no handler map")
	}
	run := func() {
		hs := n.handlersAt(r.takeHandlers(), 2)
		if len(hs) != 2 {
			t.Fatalf("%d handlers at pc 2", len(hs))
		}
		r.putHandlers(hs)
	}
	run()
	if got := testing.AllocsPerRun(50, run); got != 0 {
		t.Errorf("%v allocations", got)
	}
}

// A pattern is decoded once, its engine runs are kept and a match is read in place, so matching
// makes no Go garbage; an I/O object's closed reads the flag quietly, as _PyObject_LookupAttr does,
// with no AttributeError made when it is not set; and a generator's yield signals with the
// thread's one signal.
//
// Ablate: srePattern decodes the pattern on every call (no srePats), sreDone keeps no run, sreMDone
// keeps no match, sreArgs fills a slice made per call, iobaseIsClosed reads the flag with getAttr,
// or yielded takes the address of its argument (&y); each loop allocates per iteration.
func TestRegexIOAndYieldAllocateNothingPerIteration(t *testing.T) {
	r := allocsRuntime(t)
	const n = 200
	for _, name := range []string{"regex", "ioclosed", "genloop"} {
		t.Run(name, func(t *testing.T) {
			fn, err := r.globalGet(name)
			if err != nil {
				t.Fatal(err)
			}
			args := []Value{{Kind: model.KInt, Payload: n}}
			run := func() {
				if _, err := r.Call(fn, args, nil, nil); err != nil {
					t.Fatal(err)
				}
			}
			if got := testing.AllocsPerRun(10, run); got > n/10 {
				t.Errorf("%v allocations for %d iterations", got, n)
			}
		})
	}
}
