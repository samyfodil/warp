package runtime

import (
	"fmt"
	"regexp"
	"strings"
	"testing"

	"github.com/samyfodil/warp/internal/coreout"
	"github.com/samyfodil/warp/internal/kbuild"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/py/model"
	"github.com/samyfodil/warp/internal/value"
)

const genericValues = `
import copy as _copy
from collections import deque as _deque
from contextvars import ContextVar as _CV

class GStr(str): pass
class GList(list): pass
class GDict(dict): pass
class GDeque(_deque): pass
class GO:
    kind = "go"
    def __init__(self):
        self.n = 1
        self.real = [2]
    def keys(self):
        return 3

class GL:
    _wrapped = None
    def __init__(self):
        self._wrapped = [1]
        self.own = "o"
    def __getattribute__(self, name):
        return super().__getattribute__(name)
    def label(self):
        return 1
    @property
    def prop(self):
        return 2

class GS:
    __slots__ = ("a",)
    def __init__(self):
        self.a = 1

class GA:
    def __init__(self):
        self.n = 4
    def __getattr__(self, name):
        if name.startswith("__"):
            raise AttributeError(name)
        return name

_cv_set = _CV("cv_set")
_cv_set.set([1])
_cv_default = _CV("cv_default", default="d")
_cv_shadowed = _CV("cv_shadowed", default=0)
_cv_shadowed.set(9)

def gen_shadow():
    o = GO()
    o.keys = 5
    o.label = 6
    return o

gen_selfs = {
    "str": ["", "a", "abc", "Hello World", " pad me  ", "a,b,,c", "x" * 300, "ÄÖü", "line1\nline2\r\nend",
            "123", "AbC", "  ", "a-b_c.d", "%s and %d", "UPPER", "title Case", GStr("s,t")],
    "bytes": [b"", b"a", b"abc", b" pad ", b"a,b,,c", b"x" * 300, b"\xc3\x84\xff"],
    "bytearray": [bytearray(), bytearray(b"abc"), bytearray(b"a,b")],
    "list": [[], [1], [1, "a", None], list(range(20)), [[1], (2,)], ["b", "a", "c"], GList([3]), [1, 2, 3, 4],
             [GO(), "s", 2**70], [[7]] * 2],
    "tuple": [(), (1,), (1, "a", None), tuple(range(20)), ("a", "a", "b")],
    "dict": [{}, {"a": 1}, {"a": 1, 2: "b", (1, 2): None}, dict.fromkeys(range(20)), {"x": [1]}, GDict(a=1),
             (lambda v: {"p": v, "q": v, v[0]: v})([8]), {(1, "a"): 1, None: 2, True: 3, 1.5: 4}],
    "set": [set(), {1, 2}, {"a", "b"}, set(range(20))],
    "frozenset": [frozenset(), frozenset({1, 2}), frozenset("ab")],
    "int": [0, 1, -5, 255, 2**62, 2**70, True],
    "float": [0.0, 1.5, -2.25, float("inf"), float("nan")],
    "object": [GO(), GL(), GS(), GA(), gen_shadow()],
    "collections.deque": [_deque(), _deque([1]), _deque([1, "a", None]), _deque(range(20)), _deque(range(8)),
                          _deque([[2], (3,)], maxlen=4), GDeque([5, 6])],
    "_contextvars.ContextVar": [_cv_set, _cv_default, _cv_shadowed, _CV("cv_unset")],
}
gen_args = [None, 0, 1, -1, 97, b"a", b"b", "", "a", ",", " ", "abc", "big", "little", int, str, (int, str), object, "__class__", "keys", GO, "kind",
            100, "Ä", "\n", "x" * 20, "utf-8", "ascii", "strict", b"a", b",", (1,), ("a", "b"), [1], {},
            {"a": 2}, 2**70, 1.5, True, list, dict, tuple, type, GStr, (list, tuple), "real", "append", "n",
            ["a", "bc", ""], ("x", "y", "z"), ["Ä", "b"], ["a", 1], [GStr("g"), "h"], ["solo"], ("q",), [],
            ("ab", "c"), ("x" * 300,), "a,", ", ", "latin-1", "UTF8", "bogus", "x" * 300, "_wrapped", "label", "prop", "own", "a", "missing",
            {1}, {1, 2}, frozenset({2}), {"a", 1.5}]
gen_builtin_selfs = [None, True, 0, 7, -3, 2**70, 1.5, "", "abc", "ÄÖ", b"x", [], [1, 2], (), (1, 2), {}, {"a": 1},
                     {1, 2}, frozenset([1]), range(3), len, int, str, object(), GStr("g"), GList([1]), GDict(b=2), GO(), GO,
                     GO().keys, _copy.copy]

def gen_fresh(x):
    # A ContextVar does not copy (it does not pickle); get leaves it as it is.
    if type(x) is _CV:
        return x
    return _copy.deepcopy(x)
`

var genericAddr = regexp.MustCompile(` at 0x[0-9a-fA-F]+`)

// genericHolders are the types whose methods' kernels run on gen_selfs's values of the type.
var genericHolders = map[string]bool{
	"str": true, "bytes": true, "bytearray": true, "list": true, "tuple": true, "dict": true, "set": true,
	"frozenset": true, "int": true, "float": true, "object": true, "collections.deque": true,
	"_contextvars.ContextVar": true,
}

// TestGenericKernels runs every kernel with a Python binding on receivers of its holder (globals and
// module functions on values of every kind) and none to two arguments, each run on fresh copies (copy.deepcopy) after the builtin
// ran on other fresh copies (caches such as attribute plans see the call first), and checks that
// what it answers is what the builtin returned: the same object when the
// builtin returns one of its arguments, else a value of the same type and repr, the receiver and the
// arguments left as the builtin leaves them, the counts of the arguments and of their items (those
// the copies do not share) and of the answer's fresh items as the builtin leaves them past a death
// point; a call the builtin raises on
// the kernel must decline.
// Each kernel answers some calls and declines some.
func TestGenericKernels(t *testing.T) {
	r, list := kernelRuntime(t)
	if err := r.Exec("<kernels>", genericValues); err != nil {
		t.Fatal(err)
	}
	main, err := r.Main()
	if err != nil {
		t.Fatal(err)
	}
	get := func(name string) Value {
		v, err := r.GetAttr(main, name)
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	fresh := get("gen_fresh")
	selfs := get("gen_selfs")
	args := list("gen_args")
	globals := list("gen_builtin_selfs")
	copies := func(vs []Value) []Value {
		out := make([]Value, len(vs))
		for i, v := range vs {
			c, err := r.Call(fresh, []Value{v}, nil, nil)
			if err != nil {
				t.Fatal(err)
			}
			r.hold(c)
			out[i] = c
		}
		return out
	}
	reprFn := Value{Kind: model.KBuiltin, Payload: uint64(globalBuiltins["repr"])}
	repr := func(v Value) string {
		rv, err := r.Call(reprFn, []Value{v}, nil, nil)
		if err != nil {
			return "<repr raised " + err.Error() + ">"
		}
		s, err := r.Str(rv)
		if err != nil {
			return "<repr raised " + err.Error() + ">"
		}
		return r.typeName(v) + " " + genericAddr.ReplaceAllString(s, "")
	}
	items := func(v Value) []Value {
		if v.Kind != model.KList && v.Kind != model.KTuple {
			return nil
		}
		xs, err := r.Items(v)
		if err != nil {
			t.Fatal(err)
		}
		return xs
	}
	// counts is the reference count of each argument and of each item of the list and tuple arguments
	// but those in shared, which the copies have in common and whose counts other holders move.
	counts := func(vs []Value, shared map[Value]bool) map[[2]int]uint64 {
		m := map[[2]int]uint64{}
		for i, v := range vs {
			if n, ok := r.refCount(v); ok && !shared[v] {
				m[[2]int{i, -1}] = n
			}
			for k, x := range items(v) {
				if n, ok := r.refCount(x); ok && !shared[x] {
					m[[2]int{i, k}] = n
				}
			}
		}
		return m
	}
	// common is what copies a and b both hold: the arguments and items a deepcopy keeps.
	common := func(a, b []Value) map[Value]bool {
		in := map[Value]bool{}
		for _, v := range a {
			in[v] = true
			for _, x := range items(v) {
				in[x] = true
			}
		}
		out := map[Value]bool{}
		for _, v := range b {
			for _, x := range append([]Value{v}, items(v)...) {
				if in[x] {
					out[x] = true
				}
			}
		}
		return out
	}
	delta := func(before, after map[[2]int]uint64) map[[2]int]int64 {
		d := map[[2]int]int64{}
		for k, n := range before {
			if after[k] != n {
				d[k] = int64(after[k] - n)
			}
		}
		return d
	}
	// freshCounts is the reference count of each item of res that is none of in nor an item of them,
	// -1 for one that is.
	freshCounts := func(res []Value, in []Value) []int64 {
		seen := map[Value]bool{}
		for _, v := range in {
			seen[v] = true
			for _, x := range items(v) {
				seen[x] = true
			}
		}
		var out []int64
		for _, x := range res {
			n, ok := r.refCount(x)
			switch {
			case seen[x]:
				out = append(out, -1)
			case ok:
				out = append(out, int64(n))
			default:
				out = append(out, 0)
			}
		}
		return out
	}
	last := ""
	defer func() {
		if p := recover(); p != nil {
			t.Fatalf("after %s: %v", last, p)
		}
	}()
	for _, d := range kbuild.Defs() {
		for _, bind := range d.Py {
			var callee Value
			var pool []Value
			if bind.Holder == "builtins" {
				id, ok := globalBuiltins[bind.Name]
				callee, pool = Value{Kind: model.KBuiltin, Payload: uint64(id)}, globals
				if ty, isType := typeIDs[bind.Name]; !ok && isType {
					callee, ok = typeValue(ty), true
				}
				if !ok {
					t.Fatalf("%s: no builtin %s", d.Name, bind.Name)
				}
			} else if moduleSpecs[bind.Holder] != nil {
				id, ok := pyKernelIndex(bind.Holder, bind.Name)
				if !ok {
					t.Fatalf("%s: no function %s.%s", d.Name, bind.Holder, bind.Name)
				}
				callee, pool = Value{Kind: model.KBuiltin, Payload: uint64(id)}, globals
			} else {
				ok := genericHolders[bind.Holder]
				id, found := pyKernelIndex(bind.Holder, bind.Name)
				if !ok || !found {
					t.Fatalf("%s: no method %s.%s", d.Name, bind.Holder, bind.Name)
				}
				key, err := r.newStr(bind.Holder)
				if err != nil {
					t.Fatal(err)
				}
				l, err := r.getItem(selfs, key)
				if err != nil {
					t.Fatal(err)
				}
				callee = Value{Kind: model.KBuiltin, Payload: uint64(id)}
				if pool, err = r.Items(l); err != nil {
					t.Fatal(err)
				}
			}
			answered, declined := 0, 0
			try := func(in []Value) {
				// A collection where the interpreter's loop takes one: past the trigger the inline
				// allocators' limit stops them (publishLimit) until one runs.
				if r.gcDue() {
					r.autoGC()
				}
				// What the call holds is let go of after it, so the heap stays the size of one call's
				// and the inline allocators keep finding blocks to reuse.
				base := len(r.roots)
				defer func() {
					for _, v := range r.roots[base:] {
						r.decRef(v)
					}
					r.roots = r.roots[:base]
					r.deathPoint()
				}()
				last = fmt.Sprintf("%s on %s.%s%s", d.Name, bind.Holder, bind.Name, r.kernelArgs(in))
				b := copies(in)
				a := copies(in)
				shared := common(a, b)
				r.deathPoint()
				bBefore := counts(b, shared)
				want, raised := r.Call(callee, b, nil, nil)
				r.hold(want)
				r.deathPoint()
				bDelta := delta(bBefore, counts(b, shared))
				aBefore := counts(a, shared)
				region := []value.Value{{}, callee}
				for _, x := range a {
					region = append(region, x)
				}
				// Each run has an allocation buffer readied, as an exit to Go readies one, and a core
				// kernel that asks for more room runs again once it has it, as the runner runs it.
				var ans value.Value
				var no bool
				need := uintptr(256)
				for range 4 {
					err := r.m.Room(need)
					if err != nil {
						t.Fatal(err)
					}
					r.m.WriteUint64(mem.HdrCoreOut, 0)
					ans, no, err = kbuild.Run(d.Name, r.m.Bytes(), region, len(a))
					if err != nil {
						t.Fatalf("%s: %v", d.Name, err)
					}
					w := r.m.ReadUint64(mem.HdrCoreOut)
					r.m.WriteUint64(mem.HdrCoreOut, 0)
					r.m.CloseRoom()
					// The cells the kernel logged move to the births list, as an exit to Go moves them;
					// a full log would leave every later kernel that allocates declining.
					r.m.Births()
					if !no || !d.Core || coreout.Out(uint32(w)) != coreout.OutRoom {
						break
					}
					need = uintptr(r.m.ReadUint64(mem.HdrCoreArgs))
				}
				if no {
					declined++
					return
				}
				answered++
				r.hold(ans)
				r.deathPoint()
				aDelta := delta(aBefore, counts(a, shared))
				shown := make([]string, len(in))
				for i, x := range in {
					shown[i] = repr(x)
				}
				call := fmt.Sprintf("%s.%s(%s)", bind.Holder, bind.Name, strings.Join(shown, ", "))
				if raised != nil {
					t.Errorf("%s: %s answered %s, the builtin raised %v", d.Name, call, repr(ans), raised)
					return
				}
				got := ans
				if bind.Holder == "builtins" && bind.Name == "id" {
					// An object's id is its identity: the builtin's on the kernel's own arguments.
					if want, raised = r.Call(callee, a, nil, nil); raised != nil {
						t.Errorf("%s: %s answered %s, the builtin raised %v", d.Name, call, repr(got), raised)
						return
					}
				}
				same := -1
				for i, x := range b {
					if x == want {
						same = i
					}
				}
				switch {
				case same >= 0 && got != a[same]:
					t.Errorf("%s: %s answered %s, the builtin its argument %d", d.Name, call, repr(got), same)
				case same < 0 && repr(got) != repr(want):
					t.Errorf("%s: %s answered %s, the builtin %s", d.Name, call, repr(got), repr(want))
				}
				if fmt.Sprint(aDelta) != fmt.Sprint(bDelta) {
					t.Errorf("%s: %s changed the counts of its arguments and their items by %v, the builtin by %v", d.Name, call, aDelta, bDelta)
				}
				if same < 0 {
					// Listed before either is counted: listing holds the items, which an item both share would count twice.
					gi, wi := items(got), items(want)
					if fa, fb := freshCounts(gi, a), freshCounts(wi, b); fmt.Sprint(fa) != fmt.Sprint(fb) {
						t.Errorf("%s: %s answered items counted %v, the builtin's %v", d.Name, call, fa, fb)
					}
				}
				for i := range a {
					if ra, rb := repr(a[i]), repr(b[i]); ra != rb {
						t.Errorf("%s: %s left argument %d %s, the builtin %s", d.Name, call, i, ra, rb)
					}
				}
			}
			try(nil)
			for _, s := range pool {
				try([]Value{s})
				for _, x := range args {
					try([]Value{s, x})
				}
				for _, x := range args[:14] {
					for _, y := range args[:14] {
						try([]Value{s, x, y})
					}
				}
			}
			if answered == 0 || declined == 0 {
				t.Errorf("%s (%s.%s): %d calls answered, %d declined: want some of each", d.Name, bind.Holder, bind.Name, answered, declined)
			}
			t.Logf("%s %s.%s: %d answered, %d declined", d.Name, bind.Holder, bind.Name, answered, declined)
		}
	}
}
