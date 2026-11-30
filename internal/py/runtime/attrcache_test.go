package runtime

import (
	"bytes"
	"testing"

	"github.com/samyfodil/warp/hostos"
	"github.com/samyfodil/warp/internal/py/compiler"
	"github.com/samyfodil/warp/internal/value"
)

// TestAttrSitesFill checks that the sites of the common attribute and global reads fill with the
// kind that answers them, so the programs that check what a filled site answers (attrsites.py,
// attrcache.py) run their cached paths.
func TestAttrSitesFill(t *testing.T) {
	src := `import types
class P:
    k = 3
    def __init__(self):
        self.x = 1
    def m(self):
        return 2
    @property
    def p(self):
        return 4
mod = types.ModuleType("m")
def f(o, n):
    s = 0
    for i in range(n):
        o.x = i
        s += o.x + o.m() + o.k + o.p + P.k + len("ab") + G
    return s
G = 5
g = {"G": 6}
exec("def h(o):\n    return o.x + G + len('a')\n", g)
o = P()
print(f(o, 10), g["h"](o), g["h"](o))
`
	art, err := compiler.Compile(src, "t.py")
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	r, err := New(art, Options{MemCap: 64 << 20, Out: &out, Host: hostos.Real()})
	if err != nil {
		t.Fatal(err)
	}
	if err := r.Run(); err != nil {
		t.Fatal(err)
	}
	if got := out.String(); got != "235 16 16\n" {
		t.Fatalf("printed %q", got)
	}
	kinds := map[uint32]int{}
	for _, u := range r.units {
		for _, s := range u.ics {
			if s == nil || s.cell == 0 {
				continue
			}
			for e := 0; e < len(r.m.Body(s.cell)); e += value.PyICSize {
				kinds[r.icWord(s, e, value.PyICKindOff)&value.PyICKindMask]++
			}
		}
	}
	for _, k := range []uint32{value.PyICInstValue, value.PyICInstStore, value.PyICClassValue, value.PyICDataDesc,
		value.PyICClassAttr, value.PyICGlobal, value.PyICBuiltin} {
		if kinds[k] == 0 {
			t.Errorf("no site filled with kind %d (filled: %v)", k, kinds)
		}
	}
	if kinds[value.PyICMega] != 0 {
		t.Errorf("%d megamorphic sites", kinds[value.PyICMega])
	}
}
