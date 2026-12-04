package runtime

import (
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
	opts := Options{Out: &out, Host: hostos.Real(), GCStress: true}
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
	r.stressMinor = true
	r.collect(true)
}

func verifyMinors(t *testing.T) {
	old := zzVerifyMinors
	zzVerifyMinors = true
	t.Cleanup(func() { zzVerifyMinors = old })
}

// A young string only an old list holds survives minor collections when it was stored through the
// barrier, and the check of a minor collection reports it when it was not.
func TestYoungStoreBarrier(t *testing.T) {
	verifyMinors(t)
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
	verifyMinors(t)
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

// What an old list's storage held before it grew is not traced again: the items it named may have
// died, and their cells been freed, since. Only what it holds without a count is.
func TestYoungStorageReplaced(t *testing.T) {
	defer func(q bool) { zzFreeQuarantine = q }(zzFreeQuarantine)
	zzFreeQuarantine = true
	verifyMinors(t)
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

// Programs whose stores reach old cells through the kernels' Go entry and the generators' parking
// keep what they stored, every minor collection checked.
func TestYoungProgramStores(t *testing.T) {
	verifyMinors(t)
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
	} {
		t.Run(p.name, func(t *testing.T) {
			got, r := runOptsProgram(t, p.name, p.src, Options{GCStress: true}, nil)
			if got != p.want {
				t.Fatalf("got %q, want %q", got, p.want)
			}
			if r.Stats.MinorCollections == 0 || r.Stats.MinorCollections == r.Stats.Collections {
				t.Fatalf("%d minor collections of %d: the program does not run both kinds", r.Stats.MinorCollections, r.Stats.Collections)
			}
		})
	}
}

// An object that dies by count leaves the remembered set with its cells: an old instance's
// extension cell is remembered for a list stored into it, and the instance dies, freeing the list
// only it held before the next minor collection, which must not trace the extension cell.
func TestYoungDeadOwnerForgotten(t *testing.T) {
	defer func(q bool) { zzFreeQuarantine = q }(zzFreeQuarantine)
	zzFreeQuarantine = true
	verifyMinors(t)
	src := "class O:\n    pass\n" +
		"def run():\n    o = O()\n    for i in range(20):\n        setattr(o, 'a%d' % i, i)\n" +
		"    for i in range(3):\n        pass\n    o.a19 = [1]\n    del o\n    for i in range(3):\n        pass\n" +
		"run()\nprint('ok')\n"
	if got, _ := runOptsProgram(t, "dead.py", src, Options{GCStress: true}, nil); got != "ok\n" {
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
	verifyMinors(t)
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
	verifyMinors(t)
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
