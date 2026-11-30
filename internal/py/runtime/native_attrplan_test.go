package runtime

import (
	"bytes"
	goruntime "runtime"
	"strings"
	"testing"

	"github.com/samyfodil/warp/internal/heap"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/py/compiler"
	"github.com/samyfodil/warp/internal/py/model"
	"github.com/samyfodil/warp/internal/value"
)

// TestAttrPlanKernels: hasattr and getattr with a default of a name they have answered before are
// answered in machine code, for a plain kind's absent name, an instance's class's function and a
// class's attribute, and follow a class that gains or loses the attribute, an instance that shadows
// it, a custom __getattr__ and a custom __getattribute__, printing what the interpreter prints.
func TestAttrPlanKernels(t *testing.T) {
	if noNativeTier || goruntime.GOARCH != "amd64" && goruntime.GOARCH != "arm64" {
		return
	}
	defer SetMinIslandForTest(1)()
	defer SetNativeThresholdForTest(0)()
	const src = `
ga = getattr
ha = hasattr

class Safe(str):
    def __html__(self):
        return self

class Plain:
    pass

class Hook:
    def __getattr__(self, name):
        if name == "magic":
            return 1
        raise AttributeError(name)

class Strict:
    def __getattribute__(self, name):
        if name == "x":
            return 2
        raise AttributeError(name)

class Meta(type):
    def __getattr__(cls, name):
        if name == "meta":
            return 3
        raise AttributeError(name)

class WithMeta(metaclass=Meta):
    pass

class Prop:
    @property
    def p(self):
        raise AttributeError("p")

def probe(objs):
    out = []
    for o in objs:
        out.append(ha(o, "__html__"))
        out.append(ga(o, "_mask", "dflt"))
        out.append(ha(o, "magic"))
        out.append(ga(o, "meta", None))
        out.append(ha(o, "x"))
        out.append(ha(o, "p"))
        out.append(ha(o, "__getitem__"))
    return out

objs = ["s", 1, 2.5, None, True, (1,), [2], {3: 4}, {5}, b"b", 10**30, Safe("a"), Plain(), Hook(), Strict(), Prop(), list, dict, Plain, Safe, Hook, WithMeta]
for _ in range(4):
    print(probe(objs))

def hot(xs):
    n = 0
    for _ in range(200):
        for x in xs:
            if ha(x, "__html__"):
                n += 1
            if ga(x, "_mask", None) is None:
                n += 1000
    return n

print(hot(["s", 1, 2.5, None, True, (1,), [2], {3: 4}, 10**30, list, Safe("a"), Plain]))

p = Plain()
for i in range(3):
    print(ha(p, "late"), ga(p, "late", "none"))
Plain.late = lambda self: 1
for i in range(3):
    print(ha(p, "late"), ga(p, "late", "none") is not None)
del Plain.late
for i in range(3):
    print(ha(p, "late"), ga(p, "late", "none"))
p.__html__ = 5
print(ha(p, "__html__"))
Safe.__html__ = 7
for i in range(3):
    print(ha(Safe("b"), "__html__"), ga(Safe, "__html__", 0))
del Safe.__html__
for i in range(3):
    print(ha(Safe("b"), "__html__"), ha(Safe, "__html__"))
Plain.__html__ = lambda self: self
for i in range(3):
    print(ha(p, "__html__"), ha(Plain, "__html__"), ha(Plain(), "__html__"))
names = ["__html__", "late", "x"]
for i in range(3):
    print([ha(Plain, n) for n in names], [ga("s", n, i) for n in names])

`
	// Each pair is noted in its set's first way, then in its second, which the kernels look in too.
	defer func() { planFirstWay = 0 }()
	for _, way := range []mem.Ref{0, planEntrySize} {
		planFirstWay = way
		run := func(native bool) (string, *Runtime) {
			art, err := compiler.Compile(src, "attrplan.py")
			if err != nil {
				t.Fatal(err)
			}
			var out bytes.Buffer
			r, err := New(art, Options{Out: &out, NoNative: !native, NativeEager: native, CallStats: true})
			if err != nil {
				t.Fatal(err)
			}
			if err := r.Run(); err != nil {
				t.Fatalf("%v\n%s", err, out.String())
			}
			return out.String(), r
		}
		want, _ := run(false)
		got, r := run(true)
		if got != want {
			t.Fatalf("native output\n%s\nwant\n%s", got, want)
		}
		for _, h := range r.NativeBuiltinHits() {
			if (h.Name == "builtins.hasattr" || h.Name == "builtins.getattr") && h.Hits < 1000 {
				t.Errorf("way %d first: %s: %d calls answered by its kernel, %d declined", way/planEntrySize, h.Name, h.Hits, h.Declines)
			}
		}
		handed := 0
		for k, n := range r.Stats.BuiltinHandoffs {
			if strings.HasPrefix(k, "hasattr") || strings.HasPrefix(k, "getattr") {
				handed += n
			}
		}
		if handed > 800 {
			t.Errorf("way %d first: %d hasattr and getattr calls handed off", way/planEntrySize, handed)
		}
	}
}

// TestAttrPlanRaisingDescriptor: a class attribute whose __get__ raises AttributeError only in some
// states is never recorded as absent or present, so hasattr and getattr follow it when it flips,
// as CPython does.
func TestAttrPlanRaisingDescriptor(t *testing.T) {
	if noNativeTier || goruntime.GOARCH != "amd64" && goruntime.GOARCH != "arm64" {
		return
	}
	defer SetMinIslandForTest(1)()
	defer SetNativeThresholdForTest(0)()
	const src = `
ha = hasattr
ga = getattr
class Gate:
    def __init__(self):
        self.on = False
    def __get__(self, o, t):
        if self.on:
            return 1
        raise AttributeError("x")

gate = Gate()

class Gated:
    x = gate

def gprobe(n):
    r = []
    for _ in range(n):
        r.append(ha(Gated, "x"))
        r.append(ga(Gated, "x", "dflt"))
    return r

for _ in range(300):
    a = gprobe(20)
print(a[:2])
gate.on = True
for _ in range(3):
    a = gprobe(20)
print(a[:2], a[-2:])

class GateExc(Exception):
    def __get__(self, o, t):
        if self.args[0][0]:
            return 1
        raise AttributeError("x")

st = [True]

class GatedExc:
    x = GateExc(st)

def eprobe(n):
    r = None
    for _ in range(n):
        r = ha(GatedExc, "x")
    return r

for _ in range(300):
    eprobe(20)
print(eprobe(1))
st[0] = False
print(eprobe(1))
`
	const want = "[False, 'dflt']\n[True, 1] [True, 1]\nTrue\nFalse\n"
	for _, native := range []bool{false, true} {
		art, err := compiler.Compile(src, "attrplan_descriptor.py")
		if err != nil {
			t.Fatal(err)
		}
		var out bytes.Buffer
		r, err := New(art, Options{Out: &out, NoNative: !native, NativeEager: native})
		if err != nil {
			t.Fatal(err)
		}
		if err := r.Run(); err != nil {
			t.Fatalf("%v\n%s", err, out.String())
		}
		if out.String() != want {
			t.Errorf("native %v: output\n%s\nwant\n%s", native, out.String(), want)
		}
	}
}

// TestAttrPlanOwnAndFunc: getattr of an instance's own attribute its class has nothing under (two
// arguments or three) and hasattr of it, and getattr with a default and hasattr of a name a function
// or a bound method lacks, as Django's templates ask, are answered in machine code; and follow an
// instance that loses the attribute, a class that gains it (a plain value, a property), a __getattr__,
// a function that gains an attribute dict, many attributes, a bound builtin method and a lambda.
func TestAttrPlanOwnAndFunc(t *testing.T) {
	if noNativeTier || goruntime.GOARCH != "amd64" && goruntime.GOARCH != "arm64" {
		return
	}
	defer SetMinIslandForTest(1)()
	defer SetNativeThresholdForTest(0)()
	const src = `
ga = getattr
ha = hasattr

class Item:
    def __init__(self, q, label):
        self.quantity = q
        self.label = label
    def total(self):
        return self.quantity

class Wide:
    def __init__(self):
        for i in range(100):
            setattr(self, "a%d" % i, i)
        self.label = "wide"

class Cached:
    def __init__(self):
        for i in range(40):
            self.__dict__["c%d" % i] = i
        self.__dict__["label"] = "cached"

class Hook:
    def __init__(self):
        self.label = "hook"
    def __getattr__(self, name):
        return "hooked " + name

def view(request):
    return request

def run(objs, fns, n):
    out = 0
    for _ in range(n):
        for o in objs:
            out += len(str(ga(o, "label"))) + len(str(ga(o, "label", "x")))
            if ha(o, "label"):
                out += 1
        for f in fns:
            if ga(f, "do_not_call_in_templates", False):
                out += 100
            if not ga(f, "alters_data", False):
                out += 1
            if ha(f, "view_class"):
                out += 1000
    return out

items = [Item(i, "item %d" % i) for i in range(5)]
objs = items + [Wide(), Cached(), Hook()]
fns = [view, items[0].total, items[1].total, lambda: 0, [].append, len]
print(run(objs, fns, 300))
view.alters_data = True
print(run(objs, fns, 3), ga(view, "alters_data", None))
del view.alters_data
print(run(objs, fns, 3), ga(view, "alters_data", None), ha(view, "__dict__"))
Item.total.do_not_call_in_templates = True
print(run(objs, fns, 3))
del items[2].label
try:
    ga(items[2], "label")
except AttributeError as e:
    print("AttributeError", e)
print(ga(items[2], "label", "gone"), ha(items[2], "label"))
items[2].label = "back"
Item.label = "class"
print(run(objs, fns, 3), ga(items[2], "label"))
del Item.label
Item.label = property(lambda self: "prop")
print(run(objs, fns, 3), ga(items[3], "label"), ha(items[3], "label"))
del Item.label
print(run(objs, fns, 3), ga(items[3], "label"))
`
	defer func() { planFirstWay = 0 }()
	for _, way := range []mem.Ref{0, planEntrySize} {
		planFirstWay = way
		run := func(native bool) (string, *Runtime) {
			art, err := compiler.Compile(src, "attrown.py")
			if err != nil {
				t.Fatal(err)
			}
			var out bytes.Buffer
			r, err := New(art, Options{Out: &out, NoNative: !native, NativeEager: native, CallStats: true})
			if err != nil {
				t.Fatal(err)
			}
			if err := r.Run(); err != nil {
				t.Fatalf("%v\n%s", err, out.String())
			}
			return out.String(), r
		}
		want, _ := run(false)
		got, r := run(true)
		if got != want {
			t.Fatalf("native output\n%s\nwant\n%s", got, want)
		}
		hits := map[string]int{}
		for _, h := range r.NativeBuiltinHits() {
			hits[h.Name] = h.Hits
		}
		// 300 rounds of 2 getattrs and a hasattr of each receiver and of each callable but the
		// builtins: Wide's label, past the blocks an entry walk visits, through its hash index.
		if hits["builtins.getattr"] < 300*(8*2+4*2) || hits["builtins.hasattr"] < 300*(8+4) {
			t.Errorf("way %d first: getattr answered %d times by its kernel, hasattr %d", way/planEntrySize, hits["builtins.getattr"], hits["builtins.hasattr"])
		}
	}
}

// TestAttrPlanMethods: getattr of a name an instance's class gives a function answers a bound
// method, and object.__getattribute__ (LazySettings's super().__getattribute__, which caches what it
// proxies in the instance's dict) an instance's own entry and a bound method, in machine code; and
// both follow an own entry that shadows the function, a class whose function is replaced or deleted
// or becomes a property, and a class value an own entry outranks.
func TestAttrPlanMethods(t *testing.T) {
	if noNativeTier || goruntime.GOARCH != "amd64" && goruntime.GOARCH != "arm64" {
		return
	}
	defer SetMinIslandForTest(1)()
	defer SetNativeThresholdForTest(0)()
	const src = `
ga = getattr

class Item:
    def __init__(self, n):
        self.name = "item %d" % n
    def label(self):
        return self.name.upper()

class Target:
    DEBUG = False
    USE_TZ = True
    def tz(self):
        return "UTC"

class Lazy:
    _wrapped = None
    def __init__(self, target):
        self._wrapped = target
    def __getattribute__(self, name):
        if name == "_wrapped":
            return super().__getattribute__(name)
        value = super().__getattribute__(name)
        if not ga(value, "_mask_wrapped", True):
            raise AttributeError
        return value
    def __getattr__(self, name):
        val = ga(self._wrapped, name)
        self.__dict__[name] = val
        return val
    def setup(self):
        return "setup"

def run(items, s, n):
    out = []
    for _ in range(n):
        for it in items:
            out.append(ga(it, "label")())
        out.append((s.DEBUG, s.USE_TZ, s.setup(), s._wrapped.tz()))
    return out[-4:]

items = [Item(i) for i in range(4)]
s = Lazy(Target())
print(run(items, s, 200))
items[1].label = lambda: "own"
print(run(items, s, 3))
Item.label = lambda self: "new " + self.name
print(run(items, s, 3))
del Item.label
try:
    run(items, s, 1)
except AttributeError as e:
    print("AttributeError", e)
del items[1].label
Item.label = property(lambda self: lambda: "prop")
print(run(items, s, 3))
del Item.label
Item.label = lambda self: "back"
Lazy.DEBUG = "class"
print(run(items, s, 3), s.DEBUG)
del s.__dict__["DEBUG"]
print(run(items, s, 3), s.DEBUG)
`
	run := func(native bool) (string, *Runtime) {
		art, err := compiler.Compile(src, "attrmeth.py")
		if err != nil {
			t.Fatal(err)
		}
		var out bytes.Buffer
		r, err := New(art, Options{Out: &out, NoNative: !native, NativeEager: native, CallStats: true})
		if err != nil {
			t.Fatal(err)
		}
		if err := r.Run(); err != nil {
			t.Fatalf("%v\n%s", err, out.String())
		}
		return out.String(), r
	}
	want, _ := run(false)
	got, r := run(true)
	if got != want {
		t.Fatalf("native output\n%s\nwant\n%s", got, want)
	}
	hits := map[string]int{}
	for _, h := range r.NativeBuiltinHits() {
		hits[h.Name] = h.Hits
	}
	// 200 rounds of 4 getattrs of the method, and of 3 lookups through object.__getattribute__ (DEBUG
	// and USE_TZ cached in the instance's dict, the method setup).
	if hits["builtins.getattr"] < 200*4-50 || hits["object.__getattribute__"] < 200*3-50 {
		t.Errorf("getattr answered %d times by its kernel, object.__getattribute__ %d", hits["builtins.getattr"], hits["object.__getattribute__"])
	}
}

// TestAttrPlanNamesBounded: a program that makes up more names than the plan table holds keeps its
// newest plans answering in machine code, and the names the table pins are no more than the
// entries that hold them, each pinned while one does.
func TestAttrPlanNamesBounded(t *testing.T) {
	if noNativeTier || goruntime.GOARCH != "amd64" && goruntime.GOARCH != "arm64" {
		return
	}
	defer SetMinIslandForTest(1)()
	defer SetNativeThresholdForTest(0)()
	const src = `
class O:
    pass

def probe(o, name):
    return hasattr(o, name)

for i in range(3 * 4096):
    name = "n%d" % i
    x = O()
    setattr(x, name, i)
    probe(x, name)
o = O()
late = "late_" + "name"
setattr(o, late, 1)
print(sum(probe(o, late) for _ in range(100)))
`
	art, err := compiler.Compile(src, "attrnames.py")
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	r, err := New(art, Options{Out: &out, NativeEager: true, CallStats: true})
	if err != nil {
		t.Fatal(err)
	}
	if err := r.Run(); err != nil {
		t.Fatalf("%v\n%s", err, out.String())
	}
	if got := strings.TrimSpace(out.String()); got != "100" {
		t.Fatalf("printed %q", got)
	}
	hits := 0
	for _, h := range r.NativeBuiltinHits() {
		if h.Name == "builtins.hasattr" {
			hits = h.Hits
		}
	}
	if hits < 99 {
		t.Errorf("hasattr of a name noted after %d others answered %d of 100 times by its kernel", 3*4096, hits)
	}
	base, err := r.planBase()
	if err != nil {
		t.Fatal(err)
	}
	held := map[mem.Ref]int{}
	for e := mem.Ref(0); e < planEntries*planEntrySize; e += planEntrySize {
		if n := r.m.ReadUint32(base + e + planNameOff); n != 0 {
			held[mem.Ref(n)]++
		}
	}
	if len(r.planNames) != len(held) {
		t.Fatalf("%d names counted pinned, %d held by entries", len(r.planNames), len(held))
	}
	for ref, n := range held {
		if r.planNames[ref] != n || !r.m.IsPinned(ref) {
			t.Fatalf("name cell %d: held by %d entries, counted %d, pinned %t", ref, n, r.planNames[ref], r.m.IsPinned(ref))
		}
	}
}

// TestAttrPlanDictOwn: object.__getattribute__ and getattr of an instance that reads through its dict
// (Django's LazySettings, whose __setattr__ clears self.__dict__ and whose __getattr__ caches into it)
// are answered in machine code from the dict, and follow a key deleted from the dict, a property the
// class gains under the name and an instance whose dict lacks it, printing what the interpreter prints.
func TestAttrPlanDictOwn(t *testing.T) {
	if noNativeTier || goruntime.GOARCH != "amd64" && goruntime.GOARCH != "arm64" {
		return
	}
	defer SetMinIslandForTest(1)()
	defer SetNativeThresholdForTest(0)()
	const src = `
empty = object()

class Holder:
    LANGUAGE_CODE = "en"
    USE_TZ = True

class Lazy:
    _wrapped = None
    def __init__(self):
        self._wrapped = empty
    def __getattribute__(self, name):
        if name == "_wrapped":
            return super().__getattribute__(name)
        value = super().__getattribute__(name)
        if not getattr(value, "_mask_wrapped", True):
            raise AttributeError
        return value
    def __getattr__(self, name):
        if self._wrapped is empty:
            self._wrapped = Holder()
        val = getattr(self._wrapped, name)
        self.__dict__[name] = val
        return val
    def __setattr__(self, name, value):
        if name == "_wrapped":
            self.__dict__.clear()
        else:
            self.__dict__.pop(name, None)
        super().__setattr__(name, value)

ls = Lazy()

def hot(n):
    acc = 0
    for _ in range(n):
        acc += len(ls.LANGUAGE_CODE) + ls.USE_TZ + (getattr(ls, "USE_TZ", 5) is True)
    return acc

print(hot(500))
del ls.__dict__["USE_TZ"]
print(hot(3))
ls.USE_TZ = 7
print(hot(3))
Lazy.LANGUAGE_CODE = property(lambda self: "fr")
print(hot(3))
del Lazy.LANGUAGE_CODE
other = Lazy()
print(hot(3), other.LANGUAGE_CODE, sorted(other.__dict__))
`
	run := func(native bool) (string, *Runtime) {
		art, err := compiler.Compile(src, "attrplan_dictown.py")
		if err != nil {
			t.Fatal(err)
		}
		var out bytes.Buffer
		r, err := New(art, Options{Out: &out, NoNative: !native, NativeEager: native, CallStats: true})
		if err != nil {
			t.Fatal(err)
		}
		if err := r.Run(); err != nil {
			t.Fatalf("%v\n%s", err, out.String())
		}
		return out.String(), r
	}
	want, _ := run(false)
	got, r := run(true)
	if got != want {
		t.Fatalf("native output\n%s\nwant\n%s", got, want)
	}
	for _, h := range r.NativeBuiltinHits() {
		if h.Name == "object.__getattribute__" && h.Hits < 900 {
			t.Errorf("%s: %d calls answered by its kernel, %d declined", h.Name, h.Hits, h.Declines)
		}
	}
}

// TestAttrPlanLongProbe: getattr of an instance's own attribute whose bucket in the object's property
// hash index sits 16 and more buckets past its home answers in machine code: the kernel probes to an
// empty bucket however long the run, as heap.ObjHashLookup does, instead of handing the call to Go.
// The names are spaced by strings of random lengths so their refs cluster in the index as keys do, and
// the object fills its index to just under the 3/4 load that grows it.
func TestAttrPlanLongProbe(t *testing.T) {
	if noNativeTier || goruntime.GOARCH != "amd64" && goruntime.GOARCH != "arm64" {
		return
	}
	defer SetMinIslandForTest(1)()
	defer SetNativeThresholdForTest(0)()
	const src = `
ga = getattr
class Huge:
    pass
o = Huge()
import random
rnd = random.Random(7)
names, pad = [], []
for i in range(6141):
    names.append("n%d" % i)
    pad.append("x" * rnd.randrange(1, 300))
for i, n in enumerate(names):
    setattr(o, n, i)
def run(o, names, picks):
    s = 0
    for i in picks:
        s += ga(o, names[i])
    return s
`
	art, err := compiler.Compile(src, "probe.py")
	if err != nil {
		t.Fatal(err)
	}
	r, err := New(art, Options{NativeEager: true, CallStats: true})
	if err != nil {
		t.Fatal(err)
	}
	if err := r.Run(); err != nil {
		t.Fatal(err)
	}
	main, err := r.Main()
	if err != nil {
		t.Fatal(err)
	}
	var o, names, run Value
	for _, a := range []struct {
		v    *Value
		name string
	}{{&o, "o"}, {&names, "names"}, {&run, "run"}} {
		if *a.v, err = r.GetAttr(main, a.name); err != nil {
			t.Fatal(err)
		}
	}
	cell := uint32(o[1])
	hash := r.heap.HashRef(cell)
	if hash == 0 {
		t.Fatal("no property hash index")
	}
	capn := r.heap.ReadU32(hash, value.PHCapOff)
	long := map[uint32]bool{}
	for i := range capn {
		name := r.heap.ReadU32(hash, heap.PHBucketOff(i)+value.PHNameOff)
		if home := name * 2654435761 & (capn - 1); name != 0 && (i-home)&(capn-1) >= 16 {
			long[name] = true
		}
	}
	var picks []Value
	want := int64(0)
	r.heap.ForEachEntry(cell, func(c uint32, off int, name uint32) bool {
		if long[name] && r.heap.ReadU32(c, off+value.PropValueOff) == uint32(model.KInt) {
			n := int64(r.heap.ReadU32(c, off+value.PropValueOff+8))
			picks = append(picks, Int(n))
			want += n
		}
		return true
	})
	if len(picks) < 5 {
		t.Fatalf("only %d attributes sit 16 buckets past their home", len(picks))
	}
	l, err := r.newList(picks)
	if err != nil {
		t.Fatal(err)
	}
	hits := func() int {
		for _, h := range r.NativeBuiltinHits() {
			if h.Name == "builtins.getattr" {
				return h.Hits
			}
		}
		return 0
	}
	for round := range 2 {
		before := hits()
		v, err := r.Call(run, []Value{o, names, l}, nil, nil)
		if err != nil || v != Int(want) {
			t.Fatalf("run: %v, %v, want %d", v, err, want)
		}
		// A name whose plan a third name of its set in the 2-way plan table evicts goes to Go.
		if got := hits() - before; round == 1 && got < len(picks)*9/10 {
			t.Errorf("getattr answered %d of %d calls by its kernel", got, len(picks))
		}
	}
}

// TestAttrPlanFuncExtBlock: getattr with a default of a name a function lacks answers in machine
// code. The function's own entries (its defaults, names, doc, module, annotations) fill its three
// direct slots and run into an extension block, where the __dict__ its first attribute makes lands:
// the kernel's walk finds it there and hands the call to Go, which gets the attribute, not the default.
func TestAttrPlanFuncExtBlock(t *testing.T) {
	if noNativeTier || goruntime.GOARCH != "amd64" && goruntime.GOARCH != "arm64" {
		return
	}
	defer SetMinIslandForTest(1)()
	defer SetNativeThresholdForTest(0)()
	const src = `
ga = getattr
def f(a=1, *, b=2): pass
f.__name__ = "g"
f.__qualname__ = "g"
f.__doc__ = "doc"
f.__module__ = "m"
f.__annotations__ = {}
def run(n):
    out = []
    for _ in range(n):
        out.append(ga(f, "zz", "dflt"))
    return out
print(run(100)[-1])
f.zz = 1
print(run(3))
del f.zz
print(run(3))
`
	art, err := compiler.Compile(src, "funcext.py")
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	r, err := New(art, Options{Out: &out, NativeEager: true, CallStats: true})
	if err != nil {
		t.Fatal(err)
	}
	if err := r.Run(); err != nil {
		t.Fatalf("%v\n%s", err, out.String())
	}
	if got, want := out.String(), "dflt\n[1, 1, 1]\n['dflt', 'dflt', 'dflt']\n"; got != want {
		t.Fatalf("output %q, want %q", got, want)
	}
	for _, h := range r.NativeBuiltinHits() {
		if h.Name == "builtins.getattr" && h.Hits < 90 {
			t.Errorf("getattr answered %d times by its kernel", h.Hits)
		}
	}
}
