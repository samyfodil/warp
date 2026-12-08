package runtime

import (
	"fmt"
	"strconv"
	"strings"
	"testing"

	"github.com/samyfodil/warp/hostos"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/py/compiler"
	"github.com/samyfodil/warp/internal/py/model"
	"github.com/samyfodil/warp/internal/value"
)

// youngRuntime is a stress-mode runtime with generations, started up and collected, and sys.argv, an
// old list with an item.
func youngRuntime(t *testing.T) (*Runtime, mem.Ref) {
	t.Helper()
	art, err := compiler.Compile("pass\n", "t.py")
	if err != nil {
		t.Fatal(err)
	}
	var out progOut
	opts := Options{Out: &out, Host: hostos.Real(), GCStress: true, GCStressVerify: true}
	opts.Config.Flags.NoSite = 1
	r, err := New(art, opts)
	if err != nil {
		t.Fatal(err)
	}
	if err := r.startUp(); err != nil {
		t.Fatal(err)
	}
	if !r.m.Generational() || r.m.Tenured() {
		t.Fatal("the stress option did not keep generations")
	}
	sys, err := r.importModule("sys")
	if err != nil {
		t.Fatal(err)
	}
	argv, err := r.getAttr(sys, "argv")
	if err != nil || argv.Kind != model.KList {
		t.Fatalf("sys.argv: %v %v", argv, err)
	}
	l := mem.Ref(argv.Payload)
	if r.listLen(l) == 0 {
		if err := r.listAppend(l, None); err != nil {
			t.Fatal(err)
		}
	}
	r.dropRoots(0)
	r.collect(true)
	if !r.m.IsOld(l) || !r.m.IsOld(r.listItems(l)) {
		t.Fatal("sys.argv is not old after a full collection")
	}
	return r, l
}

// minor runs a minor collection.
func (r *Runtime) minor() {
	r.minorNext = true
	r.collect(true)
}

// callProgram runs src as an embedded runtime's program, then calls the function run it defines and
// closes the runtime. It returns what the program printed and the runtime's statistics of the call.
func callProgram(t *testing.T, src string, opts Options) (string, *Runtime, Stats) {
	t.Helper()
	art, err := compiler.CompileWith(src, "t.py", testLoader)
	if err != nil {
		t.Fatal(err)
	}
	var out progOut
	opts.Out, opts.Host = &out, hostos.Real()
	r, err := New(art, opts)
	if err != nil {
		t.Fatal(err)
	}
	if err := r.StartEmbedded(); err != nil {
		t.Fatal(err)
	}
	main, err := r.Main()
	if err != nil {
		t.Fatal(err)
	}
	run, err := r.GetAttr(main, "run")
	if err != nil {
		t.Fatal(err)
	}
	before := r.Stats
	if _, err := r.Call(run, nil, nil, nil); err != nil {
		t.Fatal(err)
	}
	st := r.Stats
	st.MinorCollections -= before.MinorCollections
	st.Verified -= before.Verified
	st.Remembered -= before.Remembered
	if err := r.Close(nil); err != nil {
		t.Fatal(err)
	}
	return out.String(), r, st
}

// A young string only an old list holds survives minor collections when it was stored through the
// barrier, and the check of a minor collection reports it when it was not.
func TestYoungStoreBarrier(t *testing.T) {
	const text = "a young string only an old list holds"
	store := func(r *Runtime, l mem.Ref, barrier bool) Value {
		s, err := r.newStr(text)
		if err != nil {
			t.Fatal(err)
		}
		if barrier {
			r.listSet(l, 0, s)
		} else {
			r.m.WriteSlot(r.listItems(l)+mem.CellHeaderSize+value.ElemSlotsOff, s.Pair())
		}
		r.dropRoots(0)
		return s
	}
	t.Run("barrier", func(t *testing.T) {
		r, l := youngRuntime(t)
		s := store(r, l, true)
		for range 3 {
			r.minor()
		}
		if got := r.m.ReadString(mem.Ref(s.Payload)); got != text || !r.m.IsOld(mem.Ref(s.Payload)) {
			t.Fatalf("the string became %q (old %v)", got, r.m.IsOld(mem.Ref(s.Payload)))
		}
	})
	t.Run("skipped", func(t *testing.T) {
		r, l := youngRuntime(t)
		store(r, l, false)
		defer func() {
			if v := recover(); v == nil || !strings.Contains(v.(string), "skipped the write barrier") {
				t.Fatalf("a store without the barrier was not reported: %v", v)
			}
		}()
		r.minor()
	})
}

// A young object an old list counts needs no barrier: the store remembers nothing, and the cycle
// collector keeps the object through minor collections, with what it holds.
func TestYoungCountedNeedsNoBarrier(t *testing.T) {
	r, l := youngRuntime(t)
	s, err := r.newStr("held by a young list")
	if err != nil {
		t.Fatal(err)
	}
	young, err := r.newList([]Value{s})
	if err != nil {
		t.Fatal(err)
	}
	r.listSet(l, 0, young)
	r.dropRoots(0)
	if n := len(r.m.Remembered()); n != 0 {
		t.Fatalf("storing a counted object into an old list remembered %d cells", n)
	}
	for range 3 {
		r.minor()
	}
	in := r.listItems(mem.Ref(young.Payload))
	if !r.m.IsOld(mem.Ref(young.Payload)) || r.m.ReadString(mem.Ref(r.elemAt(in, 0).Payload)) != "held by a young list" {
		t.Fatal("the young list an old one counts did not survive with its string")
	}
}

// An insert into an old dict remembers its table only for a key or value that needs the barrier: the
// table's links and counts take none, which would have each minor collection trace all its entries.
func TestYoungDictInsert(t *testing.T) {
	r, _ := youngRuntime(t)
	d, err := r.newDict()
	if err != nil {
		t.Fatal(err)
	}
	ref := mem.Ref(d.Payload)
	for i := range 12 {
		if err := r.dictSet(ref, Int(int64(i)), Int(int64(i))); err != nil {
			t.Fatal(err)
		}
	}
	r.hold(d)
	r.collect(true)
	st := r.dictEntries(ref)
	if !r.m.IsOld(st) || len(r.m.Remembered()) != 0 {
		t.Fatalf("the dict's table: old %v, %d cells remembered", r.m.IsOld(st), len(r.m.Remembered()))
	}
	if err := r.dictSet(ref, Int(12), Int(12)); err != nil {
		t.Fatal(err)
	}
	if !r.quickDictSet(ref, Int(13), Int(13)) {
		t.Fatal("quickDictSet declined an int key")
	}
	if r.dictEntries(ref) != st {
		t.Fatal("the inserts grew the table")
	}
	if n := len(r.m.Remembered()); n != 0 {
		t.Fatalf("inserting ints into an old dict remembered %d cells", n)
	}
	s, err := r.newStr("a young string")
	if err != nil {
		t.Fatal(err)
	}
	if err := r.dictSet(ref, Int(14), s); err != nil {
		t.Fatal(err)
	}
	if r.m.Cell(st).GCFlags&mem.FlagRemembered == 0 {
		t.Fatal("inserting a young string into an old dict did not remember its table")
	}
}

// Minor collections trace an old cell again for a store into it only when the value needs the
// barrier: a global of the program's and of a dict's, an attribute, a dict entry and its deletion
// take none for an int, and every one for a str, interpreted or in machine code.
func TestYoungStoresRemembered(t *testing.T) {
	defer mem.SetYoungBudgetForTest(64 << 10)()
	src := func(val string) string {
		return `import gc
class O:
    pass
ns = {'n': None}
exec("def bump(v):\n    global n\n    n = v\n", ns)
bump = ns['bump']
o, d, g = O(), {}, None
o.x = None
for i in range(6000):
    d[i] = None
def run():
    global g
    live = []
    for i in range(len(vals)):
        v = vals[i]
        g = v
        o.x = v
        bump(v)
        d[i] = v
        del d[i]
        live.append([i] * 8)
    print(g, o.x, ns['n'], len(d), len(live))
vals = [` + val + ` for i in range(6000)]
gc.collect()
`
	}
	for _, native := range []bool{false, true} {
		for _, val := range []string{"i", "str(i)"} {
			t.Run(fmt.Sprintf("native=%v/%s", native, val), func(t *testing.T) {
				got, _, st := callProgram(t, src(val), Options{GCStressVerify: true, NativeEager: native})
				if got != "5999 5999 5999 0 6000\n" {
					t.Fatalf("got %q", got)
				}
				minors, rem := st.MinorCollections, st.Remembered
				if minors < 5 || st.Verified < minors {
					t.Fatalf("%d minor collections, %d checked", minors, st.Verified)
				}
				if ints := val == "i"; ints && rem > minors/2 || !ints && rem < 2*minors {
					t.Fatalf("%d cells remembered over %d minor collections", rem, minors)
				}
			})
		}
	}
}

// What an old list's storage held before it grew is not traced again: the items it named may have
// died, and their cells been freed, since. Only what it holds without a count is.
func TestYoungStorageReplaced(t *testing.T) {
	defer func(q bool) { zzFreeQuarantine = q }(zzFreeQuarantine)
	zzFreeQuarantine = true
	r, l := youngRuntime(t)
	young, err := r.newList([]Value{None})
	if err != nil {
		t.Fatal(err)
	}
	s, err := r.newStr("a string the storage is remembered for")
	if err != nil {
		t.Fatal(err)
	}
	if err := r.listAppend(l, s); err != nil {
		t.Fatal(err)
	}
	r.listSet(l, 0, young)
	r.dropRoots(0)
	old := r.listItems(l)
	if r.m.Cell(old).GCFlags&mem.FlagRemembered == 0 {
		t.Fatal("the old storage was not remembered: the test does not reach the case")
	}
	for r.listItems(l) == old {
		if err := r.listAppend(l, None); err != nil {
			t.Fatal(err)
		}
	}
	r.listSet(l, 0, None)
	r.deaths()
	if !r.zzFreed[mem.Ref(young.Payload)] {
		t.Fatal("the young list did not die by count")
	}
	r.minor()
}

// Storage a list or dict leaves behind for a larger one leaves the remembered set, in Go and in the
// kernels: its slots are stale copies, and a counted value that dies has its cell reused, by an object
// a minor collection would mark under the stale kind without tracing what it holds.
func TestYoungStorageLeftBehind(t *testing.T) {
	remembered := func(r *Runtime, c mem.Ref) bool { return r.m.Cell(c).GCFlags&mem.FlagRemembered != 0 }
	str := func(t *testing.T, r *Runtime, s string) Value {
		v, err := r.newStr(s)
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	for _, native := range []bool{false, true} {
		via := map[bool]string{false: "go", true: "kernel"}[native]
		t.Run("list/"+via, func(t *testing.T) {
			r, l := youngRuntime(t)
			if err := r.listAppend(l, str(t, r, "a young string")); err != nil {
				t.Fatal(err)
			}
			old := r.listItems(l)
			if !remembered(r, old) {
				t.Fatal("the old storage was not remembered: the test does not reach the case")
			}
			for r.listItems(l) == old {
				var err error
				if native {
					_, err = listAppendFn(r, []Value{{Kind: model.KList, Payload: uint64(l)}, None})
				} else {
					err = r.listAppend(l, None)
				}
				if err != nil {
					t.Fatal(err)
				}
			}
			if remembered(r, old) {
				t.Fatal("the storage the list left behind is still remembered")
			}
			r.dropRoots(0)
			r.minor()
		})
		t.Run("dict/"+via, func(t *testing.T) {
			r, l := youngRuntime(t)
			dv, err := r.newDict()
			if err != nil {
				t.Fatal(err)
			}
			d := mem.Ref(dv.Payload)
			r.listSet(l, 0, dv)
			if err := r.dictSet(d, str(t, r, "k0"), None); err != nil {
				t.Fatal(err)
			}
			r.dropRoots(0)
			r.collect(true)
			old := r.dictEntries(d)
			if err := r.dictSet(d, str(t, r, "k0"), str(t, r, "a young string")); err != nil {
				t.Fatal(err)
			}
			if !r.m.IsOld(old) || !remembered(r, old) {
				t.Fatal("the old table was not remembered: the test does not reach the case")
			}
			for i := 1; r.dictEntries(d) == old; i++ {
				k := str(t, r, "k"+strconv.Itoa(i))
				if native {
					_, err = dictSetdefaultFn(r, []Value{dv, k, None})
				} else {
					err = r.dictSet(d, k, None)
				}
				if err != nil {
					t.Fatal(err)
				}
			}
			if remembered(r, old) {
				t.Fatal("the table the dict left behind is still remembered")
			}
			r.dropRoots(0)
			r.minor()
		})
	}
}

// Programs whose stores reach old cells through the kernels' Go entry and the generators' parking
// keep what they stored, every minor collection checked. A sort's full collections keep its old list
// storage by a pin, and the storage is still old when the list takes it back. The collections are
// one pause each: an incremental mark holds minor collections off, and what it reached before it
// died is collected a mark later, after finalizers.py prints.
func TestYoungProgramStores(t *testing.T) {
	defer SetIncrementalForTest(false, false, 0)()
	for _, p := range []struct{ name, src, want string }{
		{"strings.py", "import sys\ndef grow(p):\n    for i in range(200):\n        p.append(str(i) * 9)\n" +
			"grow(sys.argv)\nprint(''.join(sys.argv[-200:]) == ''.join(str(i) * 9 for i in range(200)))\n", "True\n"},
		{"storage.py", "import sys\ndef grow(p):\n    for i in range(200):\n        p.append((i,))\n" +
			"grow(sys.argv)\nprint(sum(t[0] for t in sys.argv[-200:]))\n", "19900\n"},
		{"sets.py", "import sys\ns = set()\ndef grow():\n    for i in range(300):\n        s.add(str(i) * 3)\n" +
			"grow()\nprint(len(s), all(str(i) * 3 in s for i in range(300)))\n", "300 True\n"},
		{"generator.py", "def g():\n    for i in range(60):\n        s = str(i) * 5\n        yield len(s)\n" +
			"        if s != str(i) * 5:\n            print('lost', i)\nn = 0\nfor x in g():\n    n += len(str(x))\nprint(n)\n", "110\n"},
		{"finalizers.py", "class Node:\n    count = 0\n    def __init__(self):\n        self.me = self\n        Node.count += 1\n" +
			"    def __del__(self):\n        Node.count -= 1\nfor _ in range(10):\n    Node()\nx = 0\nfor i in range(50):\n    x += i\nprint(Node.count, x)\n", "0 1225\n"},
		{"sort.py", "import gc\nxs = [str(i) for i in range(8, 0, -1)]\nfor i in range(30):\n    pass\n" +
			"def key(s):\n    gc.collect()\n    return int(s)\nxs.sort(key=key)\nfor i in range(30):\n    pass\nprint(xs)\n",
			"['1', '2', '3', '4', '5', '6', '7', '8']\n"},
	} {
		t.Run(p.name, func(t *testing.T) {
			got, r := runOptsProgram(t, p.name, p.src, Options{GCStress: true, GCStressVerify: true}, nil)
			if got != p.want {
				t.Fatalf("got %q, want %q", got, p.want)
			}
			if r.Stats.MinorCollections == 0 || r.Stats.MinorCollections == r.Stats.Collections {
				t.Fatalf("%d minor collections of %d: the program does not run both kinds", r.Stats.MinorCollections, r.Stats.Collections)
			}
		})
	}
}

// Each minor collection of a program is checked against the header walk the bitmap minor sweep
// replaced (mem.SetSweepOracleForTest): objects freed by count onto the arena's lists, by machine code
// and by Go, strings that die uncounted, list storage large enough for Go's lists to take its blocks,
// and cycles the collector frees.
func TestMinorSweepOracleUnderVM(t *testing.T) {
	defer mem.SetSweepOracleForTest(true)()
	defer mem.SetYoungBudgetForTest(1 << 20)()
	src := `class Node:
    def __init__(self, n):
        self.n = n
        self.me = self
keep = []
total = 0
for i in range(20000):
    s = str(i) * (i % 40)
    xs = [i] * (i % 300)
    d = {"k": s, "n": Node(i)}
    total += len(s) + len(xs) + d["n"].n
    if i % 500 == 0:
        keep.append((s, xs))
print(total, len(keep), sum(len(x) for _, x in keep))
`
	for _, native := range []bool{false, true} {
		got, r := runOptsProgram(t, "minor.py", src, Options{NativeEager: native}, nil)
		if want := "204703705 40 3900\n"; got != want {
			t.Fatalf("native %v: got %q, want %q (CPython's)", native, got, want)
		}
		if r.Stats.MinorCollections == 0 {
			t.Fatalf("native %v: no minor collection: the oracle checked nothing", native)
		}
	}
}

// An object that dies by count leaves the remembered set with its cells: an old instance's
// extension cell is remembered for a list stored into it, and the instance dies, freeing the list
// only it held before the next minor collection, which must not trace the extension cell.
func TestYoungDeadOwnerForgotten(t *testing.T) {
	defer func(q bool) { zzFreeQuarantine = q }(zzFreeQuarantine)
	zzFreeQuarantine = true
	src := "class O:\n    pass\n" +
		"def run():\n    o = O()\n    for i in range(20):\n        setattr(o, 'a%d' % i, i)\n" +
		"    for i in range(3):\n        pass\n    o.a19 = [1]\n    del o\n    for i in range(3):\n        pass\n" +
		"run()\nprint('ok')\n"
	if got, _ := runOptsProgram(t, "dead.py", src, Options{GCStress: true, GCStressVerify: true}, nil); got != "ok\n" {
		t.Fatalf("got %q", got)
	}
}

// A weak reference that dies by count while old leaves the weak list at the next collection, as it
// would at a full one, and calls nothing: its referent dies after it and is freed, and the minor
// collections that follow must not take the dead reference for a live one whose referent died.
func TestYoungDeadWeakRefCallsNothing(t *testing.T) {
	src := "import weakref\nclass T:\n    pass\nlog = []\ndef cb(r):\n    log.append(1)\n" +
		"for i in range(40):\n    t = T()\n    w = weakref.ref(t, cb)\n    for j in range(3):\n        pass\n" +
		"    del w\n    del t\n    for j in range(3):\n        pass\nprint(len(log))\n"
	if got, _ := runOptsProgram(t, "deadweak.py", src, Options{GCStress: true}, nil); got != "0\n" {
		t.Fatalf("got %q", got)
	}
}

// A dead object is not old, and one that comes back is old and remembered again: a minor collection
// traces it whole, what it holds without a count included. A module's cell is kept for the sweep
// when it dies, and its dict, which the list holds as well, outlives it.
func TestYoungRevivedIsOld(t *testing.T) {
	r, l := youngRuntime(t)
	name, err := r.newStr("m")
	if err != nil {
		t.Fatal(err)
	}
	mod, err := r.newModule(name, None)
	if err != nil {
		t.Fatal(err)
	}
	d, err := r.getAttr(mod, "__dict__")
	if err != nil {
		t.Fatal(err)
	}
	r.listSet(l, 0, mod)
	if err := r.listAppend(l, d); err != nil {
		t.Fatal(err)
	}
	r.dropRoots(0)
	r.collect(true)
	c := mem.Ref(mod.Payload)
	r.listSet(l, 0, None)
	r.deaths()
	if !r.isDead(mod) || r.m.IsMarked(c) {
		t.Fatalf("the module died %v, old %v", r.isDead(mod), r.m.IsMarked(c))
	}
	r.listSet(l, 0, mod)
	if r.isDead(mod) || !r.m.IsMarked(c) || r.m.Cell(c).GCFlags&mem.FlagRemembered == 0 {
		t.Fatalf("the module came back %v, old %v", !r.isDead(mod), r.m.IsMarked(c))
	}
	r.minor()
}

// A mutating kernel run from Go remembers an old receiver it stored a young string into, and one it
// gave young storage, with no safe point between the value's birth and the run: under the stress
// option the call itself collects first, which makes an argument old.
func TestYoungKernelRun(t *testing.T) {
	const text = "a young string a kernel stored"
	t.Run("value", func(t *testing.T) {
		r, l := youngRuntime(t)
		s, err := r.newStr(text)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := listAppendFn(r, []Value{{Kind: model.KList, Payload: uint64(l)}, s}); err != nil {
			t.Fatal(err)
		}
		r.dropRoots(0)
		r.minor()
		if got := r.m.ReadString(mem.Ref(s.Payload)); got != text {
			t.Fatalf("the string became %q", got)
		}
	})
	t.Run("storage", func(t *testing.T) {
		r, l := youngRuntime(t)
		old := r.listItems(l)
		for r.listItems(l) == old {
			if _, err := listAppendFn(r, []Value{{Kind: model.KList, Payload: uint64(l)}, None}); err != nil {
				t.Fatal(err)
			}
		}
		r.dropRoots(0)
		r.minor()
		if !r.m.IsOld(r.listItems(l)) {
			t.Fatal("the list's new storage did not survive")
		}
	})
}

// A young string stored by a Go path that counts it over a slot that no longer counts its value (an
// assigned slice, an insert) remembers the old list: it survives minor collections, every one checked.
func TestYoungFreshStores(t *testing.T) {
	const text = "a young string stored over a moved slot"
	for _, c := range []struct {
		name  string
		store func(r *Runtime, l mem.Ref, s Value) error
	}{
		{"insert", func(r *Runtime, l mem.Ref, s Value) error { return r.listInsert(l, 0, s) }},
		{"slice", func(r *Runtime, l mem.Ref, s Value) error {
			xs, err := r.newList([]Value{s})
			if err != nil {
				return err
			}
			return r.setSlice(Value{Kind: model.KList, Payload: uint64(l)}, Int(0), Int(1), None, xs)
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			r, l := youngRuntime(t)
			if err := r.listReserve(l, 2); err != nil {
				t.Fatal(err)
			}
			r.dropRoots(0)
			r.collect(true)
			items := r.listItems(l)
			if !r.m.IsOld(items) {
				t.Fatal("the list's storage is not old")
			}
			s, err := r.newStr(text)
			if err != nil {
				t.Fatal(err)
			}
			if err := c.store(r, l, s); err != nil {
				t.Fatal(err)
			}
			if r.listItems(l) != items {
				t.Fatal("the store gave the list new storage")
			}
			r.dropRoots(0)
			r.deathPoint() // the list the slice came from dies: only l's storage holds the string
			for range 3 {
				r.minor()
			}
			if got := r.m.ReadString(mem.Ref(s.Payload)); got != text {
				t.Fatalf("the string became %q", got)
			}
		})
	}
}

// A young immortal object only an old list's storage holds survives a minor collection: no count
// keeps it, so the store remembers the storage, whose marking traces it.
func TestYoungImmortalInStorage(t *testing.T) {
	r, l := youngRuntime(t)
	s, err := r.newStr("held by an immortal list")
	if err != nil {
		t.Fatal(err)
	}
	young, err := r.newList([]Value{s})
	if err != nil {
		t.Fatal(err)
	}
	r.forever(young)
	r.listSet(l, 0, young)
	r.dropRoots(0)
	r.minor()
	in := r.listItems(mem.Ref(young.Payload))
	if !r.m.IsOld(mem.Ref(young.Payload)) || r.m.ReadString(mem.Ref(r.elemAt(in, 0).Payload)) != "held by an immortal list" {
		t.Fatal("the immortal list did not survive with its string")
	}
}

// Programs whose stores take the Go paths that count over a slot or a value of their own keep what
// they stored, every minor collection checked.
func TestYoungStorePaths(t *testing.T) {
	s := func(c string) string { return "'" + c + "' * 20 + str(len(sys.argv))" }
	want := func(c string) string { return strings.Repeat(c, 20) + "1\n" }
	const pre = "import sys\nclass C:\n    pass\ndef f():\n    pass\n"
	const post = "f()\nf()\nf()\n"
	for _, p := range []struct{ name, src, want string }{
		{"slice.py", pre + "l = [None, None]\nl.pop()\nf()\nl[0:1] = [" + s("a") + "]\n" + post + "print(l[0])\n", want("a")},
		{"slice_ext.py", pre + "l = [None, None, None, None]\nf()\nl[::2] = [" + s("b") + ", " + s("c") + "]\n" + post + "print(l[0])\nprint(l[2])\n", want("b") + want("c")},
		{"insert.py", pre + "l = [None, None]\nl.pop()\nf()\nl.insert(0, " + s("d") + ")\n" + post + "print(l[0])\n", want("d")},
		{"unbound_insert.py", pre + "l = [None, None]\nl.pop()\nf()\nlist.insert(l, 0, " + s("e") + ")\n" + post + "print(l[0])\n", want("e")},
		{"insort.py", pre + "import _bisect\ndef put(l):\n    _bisect.insort_right(l, " + s("g") + ")\nl = ['a', 'z', 'x']\nl.pop()\nf()\nput(l)\n" + post + "print(l[1])\n", want("g")},
		{"sublist.py", pre + "class L(list):\n    pass\nl = L([None, None])\nl.pop()\nf()\nl.insert(0, " + s("h") + ")\nl.append(" + s("i") + ")\n" + post + "print(l[0])\nprint(l[2])\n", want("h") + want("i")},
		{"subdict.py", pre + "class D(dict):\n    pass\nd = D(k=None)\nf()\nd.setdefault('j', " + s("j") + ")\n" + post + "print(d['j'])\n", want("j")},
		{"subset.py", pre + "class S(set):\n    pass\nx = S()\nf()\nx.add(" + s("k") + ")\n" + post + "print(x.pop())\n", want("k")},
		{"deque.py", pre + "import collections\nq = collections.deque([None, None])\nf()\nq.append(" + s("l") + ")\nq.appendleft(" + s("m") + ")\nq[1] = " + s("n") + "\n" + post + "print(q[0])\nprint(q[1])\nprint(q[3])\n", want("m") + want("n") + want("l")},
		{"heapq.py", pre + "import heapq\nh = ['z' * 30]\nh.pop()\nf()\nheapq.heappush(h, " + s("o") + ")\n" + post + "print(h[0])\n", want("o")},
		{"iadd.py", pre + "l = [None, None]\nl.pop()\nl.pop()\nf()\nl += [" + s("p") + "]\n" + post + "print(l[0])\n", want("p")},
		{"dict_set.py", pre + "d = {'k': None}\nf()\nd['k'] = " + s("s") + "\n" + post + "print(d['k'])\n", want("s")},
		{"dict_ior.py", pre + "d = {'k': None}\nf()\nd |= {'k': " + s("q") + "}\n" + post + "print(d['k'])\n", want("q")},
		{"set_ior.py", pre + "x = set()\nf()\nx |= {" + s("r") + "}\n" + post + "print(x.pop())\n", want("r")},
		{"odict.py", pre + "import collections\nd = collections.OrderedDict(k=None, j=None)\nf()\nd['k'] = " + s("t") + "\nd.move_to_end('k', last=False)\n" + post + "print(d['k'])\n", want("t")},
		{"gensend.py", pre + "def g():\n    x = yield\n    yield\n    print(x)\n    yield\nit = g()\nnext(it)\nf()\nit.send(" + s("u") + ")\n" + post + "next(it)\n", want("u")},
		{"attrs.py", pre + "o = C()\no.x = None\nf()\nC.y = " + s("v") + "\nsetattr(o, 'x', " + s("w") + ")\nvars(o)['z'] = " + s("x") + "\n" + post + "print(C.y)\nprint(o.x)\nprint(o.z)\n", want("v") + want("w") + want("x")},
		{"sort.py", pre + "l = ['zz', 'yy']\nf()\nl[0] = " + s("f") + "\nl.sort()\n" + post + "print(l[0])\n", want("f")},
		{"bigint.py", pre + "l = [None]\nf()\nl[0] = 10 ** 40 + len(sys.argv)\n" + post + "print(l[0])\n", "10000000000000000000000000000000000000001\n"},
	} {
		t.Run(p.name, func(t *testing.T) {
			if got, _ := runOptsProgram(t, p.name, p.src, Options{GCStress: true, GCStressVerify: true}, nil); got != p.want {
				t.Fatalf("got %q, want %q", got, p.want)
			}
		})
	}
}

// Under generations a hot loop runs in baseline code, whose stores into an old list take the write
// barrier: the young strings only the list holds survive minor collections, each one checked.
func TestYoungBaselineStores(t *testing.T) {
	defer mem.SetYoungBudgetForTest(64 << 10)()
	src := "import gc\ndef run(l):\n    for i in range(3000):\n        l[0] = str(i) * 3\n        t = [str(i)] * 8\n" +
		"l = [None]\ngc.collect()\nrun(l)\nprint(l[0])\n"
	got, r := runOptsProgram(t, "hot.py", src, Options{GCStressVerify: true, NativeEager: true}, nil)
	if got != "299929992999\n" {
		t.Fatalf("got %q", got)
	}
	if r.Stats.NativeRuns == 0 || r.Stats.MinorCollections < 10 || r.Stats.Verified < r.Stats.MinorCollections {
		t.Fatalf("%d native runs, %d minor collections, %d checked", r.Stats.NativeRuns, r.Stats.MinorCollections, r.Stats.Verified)
	}
}

// Under generations machine code stores into an old instance, list, dict and box itself: a counted
// value needs no barrier, and a str hands off once, Go's store remembering the cell, until the next
// minor collection forgets it. Every minor collection is checked.
func TestYoungNativeStores(t *testing.T) {
	defer mem.SetYoungBudgetForTest(64 << 10)()
	const n = 3000
	src := `import gc
class O:
    pass
def stores(o, l, d, keep, strs):
    box = None
    def get():
        return box
    live = []
    for i in range(len(keep)):
        o.x = keep[i]
        o.y = strs[i]
        l[0] = keep[i]
        l[1] = strs[i]
        d['k'] = keep[i]
        d['s'] = strs[i]
        box = keep[i]
        live.append([i, i])
    return get()
def run():
    print(stores(o, l, d, keep, strs), o.x, o.y, l, d)
o, l, d = O(), [None, None], {'k': None, 's': None}
o.x = o.y = None
keep, strs = [[i] for i in range(` + strconv.Itoa(n) + `)], [str(i) for i in range(` + strconv.Itoa(n) + `)]
gc.collect()
`
	got, r, st := callProgram(t, src, Options{GCStressVerify: true, NativeEager: true, CallStats: true})
	if want := "[2999] [2999] 2999 [[2999], '2999'] {'k': [2999], 's': '2999'}\n"; got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
	if st.MinorCollections < 5 || st.Verified < st.MinorCollections {
		t.Fatalf("%d minor collections, %d checked", st.MinorCollections, st.Verified)
	}
	stores := 0
	for key, c := range r.Stats.OpHandoffs {
		if strings.HasPrefix(key, "set ") || strings.Contains(key, "SETITEM") || strings.Contains(key, "SETBOX") {
			stores += c
		}
	}
	if r.Stats.NativeRuns == 0 || stores > n/4 {
		t.Fatalf("%d native runs, %d handoffs of %d stores: %v", r.Stats.NativeRuns, stores, 7*n, r.Stats.OpHandoffs)
	}
}

// The kind table's model.KindBarrier, which machine code tests before a store into an old cell, names
// the uncounted kinds needsBarrier remembers a store of.
func TestBarrierKindBits(t *testing.T) {
	var r Runtime
	for k := range uint64(256) {
		bits := model.KindBits(k)
		if bits&model.KindCounted != 0 {
			continue
		}
		v := Value{Kind: k, Payload: 8}
		if got, want := bits&model.KindBarrier != 0, r.needsBarrier(v); got != want {
			t.Errorf("kind %#x: KindBarrier %v, needsBarrier %v", k, got, want)
		}
		if v.Payload = 0; r.needsBarrier(v) {
			t.Errorf("kind %#x: needsBarrier of a payload of 0", k)
		}
	}
}
