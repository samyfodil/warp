package runtime

import (
	"fmt"
	"testing"
)

// TestNativeIdentityEq: == and != of an int, a float, a bool, None or a str with a value of another of
// those kinds (not two numbers), which fall back to identity, and None == None, stay in machine code:
// ten times the comparisons enter the code from Go no more often.
func TestNativeIdentityEq(t *testing.T) {
	const src = `
def loop(n):
    vals = [1, "a", None, 2.5, "b", 0]
    t = 0
    i = 0
    while i < n:
        x = vals[i %% 6]
        if x == "a":
            t += 1
        if x != 0:
            t += 2
        if x == None:
            t += 4
        if None != x:
            t += 8
        if x == 2.5:
            t += 16
        i += 1
    return t

print(loop(%d))
`
	var runs [2]int
	for k, n := range []int{1200, 12000} {
		want, _ := runNativeSrc(t, fmt.Sprintf(src, n), false)
		got, r := runNativeSrc(t, fmt.Sprintf(src, n), true)
		if got != want {
			t.Fatalf("native output %q, want %q", got, want)
		}
		runs[k] = r
	}
	if runs[1] > runs[0]+20 {
		t.Fatalf("%d entries into machine code for 6000 comparisons, %d for 60000: they exit to Go", runs[0], runs[1])
	}
}

// TestNativeIdentityEqMatch: every pair of an int, a big int, a float (nan and -0.0 among them), a
// bool, None, a str, an empty str and an object compares in machine code as Go compares it, == and !=.
func TestNativeIdentityEqMatch(t *testing.T) {
	const src = `
class O:
    pass

def run(n):
    o = O()
    vals = [0, 1, -1, 2**70, 1.0, 0.0, -0.0, float("nan"), 2.5, True, False, None, "", "a", "1", o]
    out = []
    for _ in range(n):
        for a in vals:
            for b in vals:
                out.append((a == b, a != b))
    return out

r = run(80)
print(len(r), sum(1 for x in r if x[0]), sum(1 for x in r if x[1]))
print(r[:len(r) // 80])
`
	want, _ := runNativeSrc(t, src, false)
	got, _ := runNativeSrc(t, src, true)
	if got != want {
		t.Fatalf("native:\n%s\nwant:\n%s", got, want)
	}
}
