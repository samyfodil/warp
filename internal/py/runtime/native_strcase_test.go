package runtime

import (
	"fmt"
	"testing"
)

// TestNativeStrCase: str.lower() and str.upper() of ASCII strs whose letters change stay in machine
// code (the kernels make the new str inline): ten times the calls enter the code from Go no more
// often.
func TestNativeStrCase(t *testing.T) {
	const src = `
def loop(n):
    words = ["Content-Type", "GET", "Accept-Encoding", "x-forwarded-for", "Hello World"]
    t = 0
    i = 0
    while i < n:
        w = words[i %% 5]
        t = t + len(w.lower()) + len(w.upper())
        i += 1
    return t

print(loop(%d))
`
	var runs [2]int
	for k, n := range []int{1000, 10000} {
		want, _ := runNativeSrc(t, fmt.Sprintf(src, n), false)
		got, r := runNativeSrc(t, fmt.Sprintf(src, n), true)
		if got != want {
			t.Fatalf("native output %q, want %q", got, want)
		}
		runs[k] = r
	}
	if runs[1] > runs[0]+20 {
		t.Fatalf("%d entries into machine code for 2000 case mappings, %d for 20000: they exit to Go", runs[0], runs[1])
	}
}

// TestNativeStrCaseMatch: the strs the kernels make are the interpreter's: their text, length, hash
// (as dict keys and set members), equality, identity when nothing changes, reference counts, a
// non-ASCII str, the empty str, strs too long for the free lists, and enough of them dying for their
// blocks to be taken again.
func TestNativeStrCaseMatch(t *testing.T) {
	const src = `
import sys

def run(n):
    out = []
    d = {}
    seen = set()
    base = ["Content-Type", "GET", "abc", "ABC", "", "MiXeD 123 _-!", "Ünïcode Ä", "Q" * 300, "z" * 5000 + "A"]
    for i in range(n):
        for s in base:
            lo = s.lower()
            up = s.upper()
            d[lo] = d.get(lo, 0) + 1
            seen.add(up)
            out.append((len(lo), len(up), lo == s.lower(), up == s.upper(), lo is s, up is s,
                        hash(lo) == hash(lo[:] + ""), sys.getrefcount(lo)))
        tmp = [x.upper() for x in base for _ in range(3)]
        out.append(sum(len(x) for x in tmp))
    out.append(sorted((k[:20], v) for k, v in d.items()))
    out.append(sorted(x[:20] for x in seen))
    out.append("content-type" in d and "CONTENT-TYPE" in seen)
    return out

r = run(200)
print(len(r))
print(r[:12])
print(r[-3:])
`
	want, _ := runNativeSrc(t, src, false)
	got, _ := runNativeSrc(t, src, true)
	if got != want {
		t.Fatalf("native:\n%s\nwant:\n%s", got, want)
	}
}
