package runtime

import (
	"regexp"
	goruntime "runtime"
	"strings"
	"testing"

	"github.com/samyfodil/warp/internal/py/compiler"
)

// TestMegamorphicMethodPlans: a method call at a site that sees many classes is answered from the
// method plan table in machine code for a shaped receiver, and follows a class that replaces the
// method, an instance that shadows it and an instance that gains or loses attributes, printing what
// the interpreter prints.
func TestMegamorphicMethodPlans(t *testing.T) {
	if noNativeTier || goruntime.GOARCH != "amd64" && goruntime.GOARCH != "arm64" {
		return
	}
	defer SetMinIslandForTest(1)()
	defer SetNativeThresholdForTest(0)()
	const src = `
class Base:
    def __init__(self, n):
        self.n = n

class A(Base):
    def render(self, x):
        return self.n + x

class B(Base):
    def render(self, x):
        return self.n * x

class C(Base):
    def __init__(self, n):
        self.n = n
        self.extra = 1
    def render(self, x):
        return self.n - x + self.extra

class D(Base):
    def render(self, x):
        return -self.n

class E(A):
    pass

class F(B):
    def render(self, x):
        return super().render(x) + 1

class G(Base):
    render = 5

def run(objs, rounds):
    total = 0
    for _ in range(rounds):
        for o in objs:
            total += o.render(2)
    return total

def sites(objs, rounds):
    return run(objs, rounds)

objs = [A(1), B(2), C(3), D(4), E(5), F(6), A(7), B(8), C(9)]
print(sites(objs, 100))
print(sites(objs, 100))
B.render = lambda self, x: 1000
print(sites(objs, 50))
o = objs[0]
o.render = lambda x: 7
print(sites(objs, 50))
del o.render
print(sites(objs, 50))
objs[2].extra = 5
objs[4].more = 1
print(sites(objs, 50))
del objs[4].more
print(sites(objs, 50))
A.render = lambda self, x: 11
print(sites(objs, 50))
objs.append(G(1))
try:
    print(sites(objs, 3))
except TypeError as e:
    print("TypeError")
`
	run := func(native bool) (string, *Runtime) {
		art, err := compiler.Compile(src, "megamethod.py")
		if err != nil {
			t.Fatal(err)
		}
		var out progOut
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
	handed := 0
	for k, n := range r.Stats.OpHandoffs {
		if strings.HasPrefix(k, "method") && strings.Contains(k, "mega .render") {
			handed += n
		}
	}
	if handed > 100 {
		t.Errorf("%d megamorphic render calls handed off", handed)
	}
}

// TestAttrHandoffKeys: the handoff statistics name an attribute store's attribute, its B operand, as
// they name a load's, its C.
func TestAttrHandoffKeys(t *testing.T) {
	if noNativeTier || goruntime.GOARCH != "amd64" && goruntime.GOARCH != "arm64" {
		return
	}
	const src = `classes = [type("C%d" % i, (), {}) for i in range(12)]
def put(o, v):
    o.zebra = v
    return o.zebra
n = 0
for i in range(600):
    n += put(classes[i % 12](), i)
print(n)
`
	got, r := runOptsProgram(t, "keys.py", src, Options{NativeEager: true, CallStats: true}, nil)
	if got != "179700\n" {
		t.Fatalf("got %q", got)
	}
	named := regexp.MustCompile(` \.(\S+) C[0-9]+\b`)
	stores := 0
	for key, n := range r.Stats.OpHandoffs {
		m := named.FindStringSubmatch(key)
		if !strings.HasPrefix(key, "set ") || m == nil {
			continue
		}
		if m[1] != "zebra" {
			t.Fatalf("a store's handoff named another attribute: %q", key)
		}
		stores += n
	}
	if stores == 0 {
		t.Fatalf("no megamorphic store handed off: %v", r.Stats.OpHandoffs)
	}
}
