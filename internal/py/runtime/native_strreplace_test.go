package runtime

import (
	"fmt"
	"testing"
)

// TestNativeStrReplace: str.replace of ASCII strs replacing a byte, which makes a new str, stays in
// machine code (its kernel allocates the str): ten times the calls enter the code from Go no more often.
func TestNativeStrReplace(t *testing.T) {
	const src = `
def loop(n):
    t = 0
    i = 0
    s = "".join(["a&b", "<c>&&d"])
    while i < n:
        t += len(s.replace("&", "&amp;")) + len(s.replace("<", "")) + len(s.replace("d", "\\n"))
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
		t.Fatalf("%d entries into machine code for 3000 replaces, %d for 30000: they exit to Go", runs[0], runs[1])
	}
}

// TestNativeStrReplaceMatch: the strs the kernel makes are Go's: their text, hash, equality, use as
// dict keys and in further replaces, their reference counts and their freeing (a collection while
// many are alive and dead), next to replaces Go makes (non-ASCII, a count, an empty old).
func TestNativeStrReplaceMatch(t *testing.T) {
	const src = `
import gc, sys

def run(n):
    out = []
    keep = {}
    base = "".join(["x&y", "<z>&&", "aaaa"])
    for i in range(n):
        a = base.replace("&", "&amp;")
        b = a.replace("amp", "")
        c = base.replace("aa", "b").replace("<", "[").replace(">", "]")
        d = base.replace("&", "Ä")
        e = base.replace("a", "", 2)
        f = base.replace("", "-")
        keep[a] = i
        keep[c] = -i
        out.append((a, b, c, d, e, f, hash(a) == hash("x&amp;y<z>&amp;&amp;aaaa"), a == "x&amp;y<z>&amp;&amp;aaaa"))
        if i % 50 == 0:
            gc.collect()
    out.append(sorted(keep.items()))
    out.append(sys.getrefcount(base))
    return out

r = run(300)
print(len(r))
print(r[0])
print(r[-3:])
`
	want, _ := runNativeSrc(t, src, false)
	got, _ := runNativeSrc(t, src, true)
	if got != want {
		t.Fatalf("native:\n%s\nwant:\n%s", got, want)
	}
}
