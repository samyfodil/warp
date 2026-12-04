package runtime

import (
	"slices"
	"testing"

	"github.com/samyfodil/warp/internal/kbuild"
	"github.com/samyfodil/warp/internal/kbuild/defs"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/py/compiler"
	"github.com/samyfodil/warp/internal/py/model"
	"github.com/samyfodil/warp/internal/value"
)

// TestKernelLayout: the layouts and type ids the builtin kernels (internal/kbuild/defs) read are the
// runtime's.
func TestKernelLayout(t *testing.T) {
	if defs.PyRCOne != rcOne || defs.PyRCImmortal != rcImmortal {
		t.Fatalf("count bits: kernels one %#x immortal %#x, runtime %#x %#x", defs.PyRCOne, defs.PyRCImmortal, rcOne, rcImmortal)
	}
	if defs.PyClsMetaField != clsMeta || defs.PyClsMROField != clsMROF {
		t.Fatalf("class fields: kernels meta %d MRO %d, runtime %d %d", defs.PyClsMetaField, defs.PyClsMROField, clsMeta, clsMROF)
	}
	ids := map[string][2]int{
		"object": {defs.PyTyObject, tyObject}, "type": {defs.PyTyType, tyType}, "NoneType": {defs.PyTyNone, tyNone},
		"bool": {defs.PyTyBool, tyBool}, "int": {defs.PyTyInt, tyInt}, "float": {defs.PyTyFloat, tyFloat},
		"str": {defs.PyTyStr, tyStr}, "list": {defs.PyTyList, tyList}, "tuple": {defs.PyTyTuple, tyTuple},
		"dict": {defs.PyTyDict, tyDict}, "set": {defs.PyTySet, tySet}, "function": {defs.PyTyFunction, tyFunction},
		"frozenset": {defs.PyTyFrozenset, tyFrozenset}, "bytes": {defs.PyTyBytes, tyBytes},
		"BaseException": {defs.PyTyBaseException, tyBaseException},
	}
	for name, p := range ids {
		if p[0] != p[1] || types[p[1]].name != name {
			t.Errorf("type %s: kernels id %d, runtime %d (%s)", name, p[0], p[1], types[p[1]].name)
		}
	}
	for id := range defs.PyTyFixed {
		if id != tyObject && id != tyBool && types[id].base != tyObject {
			t.Errorf("type %s (%d) derives from %s, not object", types[id].name, id, types[types[id].base].name)
		}
	}
	plan := [][2]int{
		{defs.PyPlanEntrySize, planEntrySize}, {defs.PyPlanKeyOff, planKeyOff}, {defs.PyPlanNameOff, planNameOff},
		{defs.PyPlanVerOff, planVersionOff}, {defs.PyPlanResultOff, planResultOff}, {defs.PyPlanPropOff, planPropOff},
		{defs.PyPlanAbsent, planAbsent}, {defs.PyPlanPresent, planPresent}, {defs.PyPlanOwn, planOwn}, {defs.PyPlanDictOwn, planDictOwn}, {defs.PyPlanTruth, planTruth}, {defs.PyPlanIter, planIter}, {defs.PyPlanFlagName, planFlagName},
		{defs.PyPlanFuncAbsent, planFuncAbsent}, {defs.PyPlanMethod, planMethod},
		{defs.PyKernelEmptyBytesOff, kernelEmptyBytesOff}, {defs.PyKernelObjectPlanOff, kernelObjectPlanOff}, {defs.PyKernelIdentOff, kernelIdentOff}, {defs.PyKernelTypeBasesOff, kernelTypeBasesOff}, {defs.PyKernelHashK0Off, kernelHashK0Off}, {defs.PyKernelHashK1Off, kernelHashK1Off}, {defs.PyKernelIOKeyOff, kernelIOKeyOff}, {defs.PyKernelContextOff, kernelContextOff}, {defs.PyIODeque, ioDeque}, {defs.PyIOContextVar, ioContextVar}, {defs.PyPlanDequeLen, planDequeLen}, {defs.PyPlanLen, planLen}, {defs.PyTypeBaseNone, typeBaseNone}, {defs.PyTypeBaseAsk, typeBaseAsk},
	}
	for i, p := range plan {
		if p[0] != p[1] {
			t.Errorf("attribute plan word %d: kernels %d, runtime %d", i, p[0], p[1])
		}
	}
	if defs.PyPlanGeneric != planGeneric {
		t.Errorf("attribute plan generic key mark: kernels %#x, runtime %#x", uint64(defs.PyPlanGeneric), uint64(planGeneric))
	}
	hashes := [][2]uint64{
		{defs.PyHashNone, hashNone}, {defs.PyXXPrime1, xxPrime1}, {defs.PyXXPrime2, xxPrime2},
		{defs.PyXXPrime5, xxPrime5},
	}
	for i, h := range hashes {
		if h[0] != h[1] {
			t.Errorf("hash constant %d: kernels %#x, runtime %#x", i, h[0], h[1])
		}
	}
	if v, err := (&Runtime{}).hashOf(Value{Kind: model.KNone, Payload: 0}); err != nil || v != defs.PyHashNone {
		t.Errorf("hash(None) %#x, kernels %#x", v, uint64(defs.PyHashNone))
	}
	if types[tyBool].base != tyInt {
		t.Errorf("bool derives from %s", types[types[tyBool].base].name)
	}
	r := &Runtime{}
	for _, e := range defs.PyKindTypes {
		if got := r.typeOf(Value{Kind: e.Kind, Payload: 0}); got != e.Type {
			t.Errorf("kind %#x: kernels type %d, runtime %d", e.Kind, e.Type, got)
		}
	}
}

const kernelValues = `
import sys, types as _types

class Meta(type):
    def __instancecheck__(cls, x):
        return x == 7
    def __subclasscheck__(cls, c):
        return c is int
class Checked(metaclass=Meta): pass
class Plain: pass
class Sub(Plain): pass
class Deep(Sub, Exception): pass
class Liar:
    @property
    def __class__(self):
        return Plain
class MyStr(str): pass
class MyInt(int): pass
class MyList(list): pass
class MyDict(dict): pass
class Calls:
    def __call__(self): return 1
class Sized:
    def __len__(self): return 5
d = {1: 2, "a": 3}
del d[1]
values = [None, True, False, 0, 1, -5, 2**70, 1.5, "", "abc", "ÄÖ", "a" * 300, "x" * 5000, "abc" + "d" * 9,
          b"x", bytearray(b"y"), [], [1], list(range(40)), (), (1, 2), {}, {1: 2}, d, dict.fromkeys(range(30)),
          set(), {1, 2}, frozenset([1]), range(3), len, print, Plain, Sub, Deep, Checked, Meta, type, object,
          int, str, Plain(), Sub(), Deep("e"), Checked(), Liar(), MyStr("s"), MyInt(3), MyList([1]),
          MyDict(a=1), Calls(), Sized(), ValueError("v"), KeyError, sys, _types.SimpleNamespace(),
          Plain().__init__, str.lower, "x".lower, 7, Ellipsis, NotImplemented, 1j, lambda: 1]
classes = [object, int, bool, str, bytes, list, tuple, dict, set, frozenset, float, type, Plain, Sub, Deep,
           Exception, BaseException, ValueError, Checked, MyStr, MyInt, (int, str), (list, tuple),
           (Plain, int), (), ((int, (str, Sub)), float), (Checked, int), (int, Checked), (Sub, Plain, Deep),
           MyList, MyDict, Meta, _types.ModuleType, type(None), type(len), 1, "x", int | str]
dicts = [{}, {"a": 1, "b": None, 1: "one", 2.0: "two", -1: "m"}, dict.fromkeys("abcdefghijklmnop"),
         dict.fromkeys(range(40)), MyDict(a=1), {True: 1}, {"x" * 20: 1}, d]
keys = ["a", "b", "zz", 1, 2, 2.0, True, -1, "p", 39, 2**62, (1, 2), None, "x" * 20, "a" + "", [1],
        "".join(["x"] * 20), "".join(["a", "b"]), "".join(["p"])]
hashes = [hash(k) for k in keys if not isinstance(k, list)]
strs = ["", "a", "abc", "hello world", "a&b<c>", "ÄÖü", "x" * 5000, "&", "abc" + "d" * 9, MyStr("s&"), 1]
reps = ["aaaa", "aa", "a", "abab", "ab", "b", "&", "&amp;", "a&b<c>&&", "<", "", "ÄÖü", "xÄ", "Ä", "zz" * 1500,
        "z" * 2000, "q", "".join(["a", "b"]), MyStr("a")]
`

// kernelRuntime is an embedded runtime that has run kernelValues in __main__.
func kernelRuntime(t *testing.T) (*Runtime, func(string) []Value) {
	t.Helper()
	art, err := compiler.CompileWith("", "<kernels>", testLoader)
	if err != nil {
		t.Fatal(err)
	}
	r, err := New(art, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if err := r.StartEmbedded(); err != nil {
		t.Fatal(err)
	}
	if err := r.Exec("<kernels>", kernelValues); err != nil {
		t.Fatal(err)
	}
	main, err := r.Main()
	if err != nil {
		t.Fatal(err)
	}
	list := func(name string) []Value {
		l, err := r.GetAttr(main, name)
		if err != nil {
			t.Fatal(err)
		}
		xs, err := r.Items(l)
		if err != nil {
			t.Fatal(err)
		}
		return xs
	}
	return r, list
}

// kernelCase runs kernel name on the call of callee with args (a method's self first) and, when it
// answers, checks the answer against the Go builtin's. It reports whether the kernel answered.
func kernelCase(t *testing.T, r *Runtime, name string, callee Value, args ...Value) bool {
	t.Helper()
	region := []value.Value{{}, callee}
	for _, a := range args {
		region = append(region, a)
	}
	ans, declined, err := kbuild.Run(name, r.m.Bytes(), region, len(args))
	if err != nil {
		t.Fatalf("%s: %v", name, err)
	}
	if declined {
		return false
	}
	var want Value
	if callee.Kind == model.KBuiltin && builtins[callee.Payload].owner != 0 {
		m, err := r.GetAttr(args[0], builtins[callee.Payload].name)
		if err != nil {
			t.Fatal(err)
		}
		want, err = r.Call(m, args[1:], nil, nil)
		if err != nil {
			t.Errorf("%s%s: kernel answered %v, the builtin raised %v", name, r.kernelArgs(args), ans, err)
			return true
		}
	} else {
		want, err = r.Call(callee, args, nil, nil)
		if err != nil {
			t.Errorf("%s%s: kernel answered %v, the builtin raised %v", name, r.kernelArgs(args), ans, err)
			return true
		}
	}
	if got := ans; got != want && !r.sameNewStr(got, want, args) {
		t.Errorf("%s%s: kernel %v, builtin %v", name, r.kernelArgs(args), ans, want)
	}
	return true
}

// sameNewStr is whether a kernel's str got and the builtin's want are new strs of the same text,
// neither an argument: a kernel's new str is another cell than Go's.
func (r *Runtime) sameNewStr(got, want Value, args []Value) bool {
	if got.Kind != value.KindString || want.Kind != value.KindString || slices.Contains(args, got) || slices.Contains(args, want) {
		return false
	}
	g, ok1 := r.strValue(got)
	w, ok2 := r.strValue(want)
	return ok1 && ok2 && g == w
}

func (r *Runtime) kernelArgs(args []Value) string {
	s := "("
	for i, a := range args {
		if i > 0 {
			s += ", "
		}
		s += r.typeName(a)
		if a.Kind == model.KClass {
			s += " " + r.clsName(mem.Ref(a.Payload))
		}
	}
	return s + ")"
}

// TestBuiltinKernels runs the Python builtins' kernels on the tier2 kernel interpreter over values,
// classes and strings, and checks every answer against the Go builtin's.
func TestBuiltinKernels(t *testing.T) {
	r, list := kernelRuntime(t)
	values, classes, strs := list("values"), list("classes"), list("strs")
	builtin := func(name string) Value { return Value{Kind: model.KBuiltin, Payload: uint64(globalBuiltins[name])} }
	method := func(owner uint64, name string) Value {
		return Value{Kind: model.KBuiltin, Payload: uint64(methods[methodKey{owner, name}])}
	}
	answered := map[string]int{}
	run := func(name string, callee Value, args ...Value) {
		if kernelCase(t, r, name, callee, args...) {
			answered[name]++
		}
	}
	for _, v := range values {
		for _, c := range classes {
			run("PyIsInstance", builtin("isinstance"), v, c)
		}
		for _, c := range values {
			if isClass(v) {
				run("PyIsSubclass", builtin("issubclass"), v, c)
			}
		}
		run("PyCallable", builtin("callable"), v)
		run("PyLen", builtin("len"), v)
		run("PyType", typeValue(tyType), v)
		run("PyStr", typeValue(tyStr), v)
	}
	dicts, keys := list("dicts"), list("keys")
	for _, d := range dicts {
		for _, k := range keys {
			run("PyDictGet", method(model.KDict, "get"), d, k)
			run("PyDictGet", method(model.KDict, "get"), d, k, strs[2])
		}
	}
	// The kernel interpreter takes a step per byte the kernel writes: a call whose answer is long is
	// left to the oracle test.
	small := func(s, n Value) bool {
		sv, _ := r.strValue(s)
		nv, _ := r.strValue(n)
		return len(sv)*(len(nv)+1) <= 1<<14
	}
	for _, s := range strs {
		for _, o := range strs {
			if small(s, strs[1]) {
				run("PyStrReplace", method(value.KindString, "replace"), s, o, strs[1])
			}
			if small(s, o) {
				run("PyStrReplace", method(value.KindString, "replace"), s, o, o)
			}
		}
	}
	reps := list("reps")
	for _, s := range reps {
		for _, o := range reps {
			for _, n := range reps {
				if small(s, n) {
					run("PyStrReplace", method(value.KindString, "replace"), s, o, n)
				}
			}
		}
	}
	for name, min := range map[string]int{"PyIsInstance": 800, "PyIsSubclass": 80, "PyCallable": 40, "PyLen": 15,
		"PyType": 50, "PyStr": 5, "PyStrReplace": 1500, "PyDictGet": 100} {
		if answered[name] < min {
			t.Errorf("%s answered %d calls, want at least %d", name, answered[name], min)
		}
	}
	t.Logf("answered: %v", answered)
}
