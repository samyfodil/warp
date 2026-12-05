package runtime

import (
	"os"
	"path/filepath"
	"runtime/debug"
	"slices"
	"strings"
	"testing"

	"github.com/samyfodil/warp/hostos"
	"github.com/samyfodil/warp/internal/heap"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/py/compiler"
)

// runMarkProgram runs src, with set applied to the runtime before it runs, and returns its output.
func runMarkProgram(t *testing.T, name, src string, gcStress bool, set func(*Runtime)) (string, *Runtime) {
	t.Helper()
	return runOptsProgram(t, name, src, Options{GCStress: gcStress}, set)
}

// runOptsProgram is runMarkProgram with the runtime's options, besides its output and host.
func runOptsProgram(t *testing.T, name, src string, opts Options, set func(*Runtime)) (string, *Runtime) {
	t.Helper()
	art, err := compiler.CompileWith(src, name, testLoader)
	if err != nil {
		t.Fatal(err)
	}
	var out progOut
	opts.Out, opts.Host = &out, hostos.Real()
	if opts.GCStress {
		opts.Config.Flags.NoSite = 1
	}
	r, err := New(art, opts)
	if err != nil {
		t.Fatal(err)
	}
	if set != nil {
		set(r)
	}
	if err := r.Run(); err != nil {
		if code, _, ok := r.ExitCode(err); !ok || code != 0 || !strings.Contains(err.Error(), "SystemExit") {
			t.Fatalf("run: %v\n%s", err, out.String())
		}
	}
	return out.String(), r
}

func noKindRules(r *Runtime) {
	var none [len(kindRules)]heap.KindRule
	r.tracer.SetKindRules(none)
}

// markCheckPrograms are the testdata programs TestMarkRulesMatchOther runs, true for gcstress: those
// collect at every call, so they are the small ones (weak references, finalizers, cycles, units).
var markCheckPrograms = map[string]bool{
	"weakrefs.py": true, "finalizers.py": true, "delchain.py": true, "wf16_gccallee.py": true, "wf16_refdel.py": true,
	"weakproxy.py": true, "genframe.py": true, "closures.py": true, "reimportgc.py": true, "nativeweak.py": true,
	"classes.py": true, "generators.py": true, "metaclass.py": true, "instdict.py": true, "genchain.py": true,
	"dataclassmod.py": true, "asyncgens.py": true,
	"dictfast.py": false, "v17dicts.py": false, "v17dicts2.py": false, "v17threadsgc.py": false, "classdict.py": false,
}

// TestMarkRulesMatchOther runs programs with every marking step done twice, with the tracer's kind
// rules and with every Python value handed to Other as before them, and fails on the first
// collection whose marks differ. The output must still be CPython's.
func TestMarkRulesMatchOther(t *testing.T) {
	for base, gcStress := range markCheckPrograms {
		t.Run(base, func(t *testing.T) {
			t.Parallel()
			file := filepath.Join("testdata", base)
			src, err := os.ReadFile(file)
			if err != nil {
				t.Fatal(err)
			}
			want, err := os.ReadFile(strings.TrimSuffix(file, ".py") + ".accel.want")
			if err != nil {
				if want, err = os.ReadFile(strings.TrimSuffix(file, ".py") + ".want"); err != nil {
					t.Fatal(err)
				}
			}
			got, r := runMarkProgram(t, file, string(src), gcStress, func(r *Runtime) { r.zzMarkCheck = true })
			if got != string(want) {
				t.Fatalf("output differs\n--- got\n%s--- want\n%s", got, want)
			}
			if r.zzMarkChecks == 0 {
				t.Fatal("no marking was compared")
			}
			t.Logf("%d markings compared", r.zzMarkChecks)
		})
	}
}

// TestMarkRulesCarryTheTracing checks that under gcstress the kind rules dispatch the Python values
// the tracer meets, none is left to Other, and each rule marks what Other did: the program keeps a
// value of every rule's kinds inside containers only.
func TestMarkRulesCarryTheTracing(t *testing.T) {
	src := `
import types, weakref
class C:
    def __init__(self, n):
        self.items = [(str(n), n, None, 1.5, bytes([n]), frozenset({n}), bytearray(2), complex(n, 1))]
        self.map = {n: [n, (n,), slice(n, 9)], 'k': {'a': range(n)}, 'p': weakref.proxy(self), 'm': self.f,
                    'v': types.MappingProxyType({'a': [n]})}
    def f(self):
        return 1
def f(n):
    return [C(i) for i in range(n)]
keep = f(20)
total = 0
for c in keep:
    total += len(c.items) + len(c.map)
print(total)
`
	got, r := runMarkProgram(t, "carry.py", src, true, func(r *Runtime) { r.zzMarkCheck = true })
	if got != "120\n" {
		t.Fatalf("output %q", got)
	}
	tab, other := r.tracer.TableEdges, r.tracer.OtherEdges
	t.Logf("table %d, other %d, %d markings compared", tab, other, r.zzMarkChecks)
	if tab < 100000 || other != 0 {
		t.Fatalf("the kind rules dispatched %d values and Other %d", tab, other)
	}
	if _, off := runMarkProgram(t, "carry.py", src, true, noKindRules); off.tracer.OtherEdges < tab/2 || off.tracer.TableEdges != 0 {
		t.Fatalf("without rules, Other had %d values and the rules %d", off.tracer.OtherEdges, off.tracer.TableEdges)
	}
}

// TestMarkRulesKeepEnumeration checks that what gc.get_referents and a count drop see of a value's
// children does not depend on the kind rules: an enumeration lists every child, leaves included,
// and never what the children reach.
func TestMarkRulesKeepEnumeration(t *testing.T) {
	src := `
import gc, sys
inner = [7]
t = (1, None, 'a', inner, (inner,), 2.5, b'b')
l = [None, 3, t, {'k': inner}]
d = {'x': 1, 'y': (inner, None), 'z': l}
def kinds(o):
    return sorted(type(c).__name__ + ':' + repr(c)[:20] for c in gc.get_referents(o))
print(kinds(t))
print(kinds(l))
print(kinds(d))
print(sys.getrefcount(inner))
held = ((inner,), [(inner, [inner])], {1: (inner,)})
print(sys.getrefcount(inner))
del held
print(sys.getrefcount(inner))
nest = [((inner,),)]
for i in range(50):
    nest = [(nest, inner)]
del nest
print(sys.getrefcount(inner))
`
	with, _ := runMarkProgram(t, "enum.py", src, false, nil)
	without, _ := runMarkProgram(t, "enum.py", src, false, noKindRules)
	if with != without {
		t.Fatalf("with the kind rules\n%s\nwithout\n%s", with, without)
	}
	if !strings.Contains(with, "int:1") || !strings.Contains(with, "NoneType:None") {
		t.Fatalf("get_referents lost the leaves:\n%s", with)
	}
	t.Log(with)
}

// TestMarkDeepTuple marks a tuple nested deeper than the Go stack could recurse: the kind rules
// schedule a tuple's cell for the drain instead of tracing it where it is found.
func TestMarkDeepTuple(t *testing.T) {
	src := `
import gc
t = ()
for i in range(400000):
    t = (t,)
l = [t]
gc.collect()
n = 0
while t:
    t = t[0]
    n += 1
print(n)
`
	defer debug.SetMaxStack(debug.SetMaxStack(32 << 20))
	got, _ := runMarkProgram(t, "deep.py", src, false, nil)
	if got != "400000\n" {
		t.Fatalf("output %q", got)
	}
}

// TestUnreachableMatchesWalk compares unreachable's census with the walk it replaced, on a heap
// with free blocks, marked and pinned cells, and counted cells of every liveness.
func TestUnreachableMatchesWalk(t *testing.T) {
	src := `
import weakref
class N:
    pass
keep = []
for i in range(3000):
    n = N()
    n.self = n
    n.data = [i, (i, str(i))]
    if i % 3 == 0:
        keep.append(n)
    if i % 7 == 0:
        keep.append(weakref.ref(n))
del n
print(len(keep))
`
	got, r := runMarkProgram(t, "census.py", src, false, nil)
	if got != "1429\n" {
		t.Fatalf("output %q", got)
	}
	i := 0
	r.m.Walk(func(ref mem.Ref, h *mem.CellHeader) bool {
		if h.Tag != mem.TagFree {
			switch i++; i % 5 {
			case 0, 1:
				r.m.Mark(ref)
			case 2:
				r.m.Pin(ref)
			}
		}
		return true
	})
	var u, pinned []mem.Ref
	total, frees := 0, 0
	r.m.Walk(func(ref mem.Ref, h *mem.CellHeader) bool {
		if h.Tag == mem.TagFree {
			frees++
			return true
		}
		if w := *r.m.CellPrefixWord(ref); liveCounted(w) {
			total++
			if !r.m.IsMarked(ref) {
				if r.m.IsPinned(ref) {
					pinned = append(pinned, ref)
				} else {
					u = append(u, ref)
				}
			}
		}
		return true
	})
	gu, gp, gt := r.unreachable()
	if !slices.Equal(gu, u) || !slices.Equal(gp, pinned) || gt != total {
		t.Fatalf("census: %d unmarked, %d pinned of %d; walk: %d, %d of %d", len(gu), len(gp), gt, len(u), len(pinned), total)
	}
	if frees == 0 || len(u) == 0 || len(pinned) == 0 || total == len(u)+len(pinned) {
		t.Fatalf("the heap misses a case: %d free blocks, %d unmarked, %d pinned of %d", frees, len(u), len(pinned), total)
	}
	t.Logf("%d free blocks, %d unmarked, %d pinned of %d counted", frees, len(u), len(pinned), total)
}
