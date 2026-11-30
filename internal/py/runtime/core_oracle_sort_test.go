//go:build (amd64 || arm64) && coreoracle

package runtime

import (
	"fmt"
	"strings"
	"testing"
)

func init() {
	coreSelves["list"] = append(coreSelves["list"], "[3, 1, 2, 1, 3, 0, -5, 2**70, -2**70]", "[3.5, -0.0, 0.0, 2.5, float('inf'), -float('inf'), 1e300]",
		"[3, 1.5, 2, True, 0, False]", "['b', 'a', 'é', 'ab', '', 'a' * 40, 'z', 'a' * 40 + 'b']", "[(2, 'a'), (1, 'b'), (2, 'a'), (1, 'a')]",
		"[float('nan'), 1.0, 0.0, float('nan'), -1.0]", "[1, 'a', 2]", "[_S(3, 'x'), _S(1, 'y'), _S(2, 'z'), _S(1, 'w')]",
		"list(range(100, 0, -1))", "list(range(100))", "[5, 2, 8, 1, 9, 3, 7, 4, 6, 0] * 7")
	coreHolderCalls["list"] = append(coreHolderCalls["list"], "1")
	coreOraclePreludeExtra += `
class _S:
    def __init__(self, n, tag): self.n = n; self.tag = tag
    def __lt__(self, o): return self.n < o.n
    def __repr__(self): return '_S(%d, %r)' % (self.n, self.tag)
class _R:
    def __init__(self, n): self.n = n
    def __lt__(self, o): raise ValueError('lt %d' % self.n)
    def __repr__(self): return '_R(%d)' % self.n
`
}

// TestCoreSortOracle runs the sorts with keywords' machine code and Go bodies on the same fresh
// lists, keys and directions, wanting the same answer, exception and list after, by their reprs.
func TestCoreSortOracle(t *testing.T) {
	r, _ := kernelRuntime(t)
	main, err := r.Main()
	if err != nil {
		t.Fatal(err)
	}
	if err := r.Exec("<oracle>", coreOraclePrelude+coreOraclePreludeExtra); err != nil {
		t.Fatal(err)
	}
	fresh := func(src string) []Value {
		sv, err := r.newStr("(" + src + ")")
		if err != nil {
			t.Fatal(err)
		}
		if err := r.SetAttr(main, "__oracle_src", sv); err != nil {
			t.Fatal(err)
		}
		if err := r.Exec("<oracle>", "__oracle = eval(__oracle_src)"); err != nil {
			t.Fatalf("%s: %v", src, err)
		}
		v, err := r.GetAttr(main, "__oracle")
		if err != nil {
			t.Fatal(err)
		}
		xs, err := r.Items(v)
		if err != nil {
			t.Fatal(err)
		}
		return xs
	}
	outcome := func(f func(*Runtime, []Value) (Value, error), args []Value) string {
		v, err := f(r, args)
		var s strings.Builder
		if err != nil {
			fmt.Fprintf(&s, "raised %v", err)
		} else {
			fmt.Fprintf(&s, "answered %s", r.repr(v))
		}
		for _, a := range args {
			fmt.Fprintf(&s, " | %s", r.repr(a))
		}
		return oracleAddr.ReplaceAllString(s.String(), "")
	}
	lists := coreSelves["list"][3:]
	lists = append(lists, "[_R(2), _R(1)]", "[_R(1)]", "[_S(1, 'a'), 5]", "[3, 2, 1, 'x']", "[]", "[1]")
	keys := []string{"None", "len", "abs", "str", "(lambda x: -x)", "(lambda x: x if x != 1 else 1/0)", "(lambda x: _S(x, 'k'))",
		"(lambda x: (x, 0))", "(lambda x: 0)", "(lambda x: 1.5 * x)", "type('K', (), {'__call__': lambda s, x: x})()"}
	type kernel struct {
		name     string
		kw, body func(*Runtime, []Value) (Value, error)
	}
	for _, k := range []kernel{{"list.sort", listSortKwFn, listSortKwGo}, {"sorted", sortedKwFn, sortedKwGo}} {
		for _, l := range lists {
			for _, key := range keys {
				for _, rev := range []string{"False", "True"} {
					src := l + ", " + key + ", " + rev
					got, want := outcome(k.kw, fresh(src)), outcome(k.body, fresh(src))
					if got != want {
						t.Errorf("%s(%s):\n machine code %s\n Go           %s", k.name, src, got, want)
					}
				}
			}
		}
		if err := r.Exec("<oracle>", "__import__('gc').collect()"); err != nil {
			t.Fatal(err)
		}
	}
}
