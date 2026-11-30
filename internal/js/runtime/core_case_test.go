//go:build coreoracle

package runtime

import (
	"math/rand"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/samyfodil/warp/internal/value"
	"github.com/samyfodil/warp/internal/wtf8"
)

// caseCalls are toLowerCase and toUpperCase, machine code and Go.
var caseCalls = []struct {
	name    string
	machine HostFunc
	goFn    HostFunc
}{
	{"toLowerCase", stringPrototypeToLowerCaseFn, stringPrototypeToLowerCaseGo},
	{"toUpperCase", stringPrototypeToUpperCaseFn, stringPrototypeToUpperCaseGo},
}

// caseAgree fails when the machine code and Go map in differently; an unchanged ASCII string must
// come back as itself.
func caseAgree(t *testing.T, vm *VM, in value.Value) {
	t.Helper()
	src := kbuildStr(t, vm, in)
	if !validWTF8(src) {
		return
	}
	for _, c := range caseCalls {
		got, err := c.machine(vm, in, nil)
		if err != nil {
			t.Fatalf("%s(%.60q): %v", c.name, src, err)
		}
		want, err := c.goFn(vm, in, nil)
		if err != nil {
			t.Fatal(err)
		}
		g, w := kbuildStr(t, vm, got), kbuildStr(t, vm, want)
		if g != w {
			at := 0
			for at < len(g) && at < len(w) && g[at] == w[at] {
				at++
			}
			from := max(0, at-12)
			t.Errorf("%s(%.60q): from byte %d, %.40q, Go %.40q", c.name, src, from, g[from:], w[from:])
			continue
		}
		if g == src && got != in && !strings.ContainsFunc(src, func(r rune) bool { return r >= 0x80 }) {
			t.Errorf("%s(%.60q): an unchanged ASCII string is not answered as itself", c.name, src)
		}
	}
}

// TestStringCaseCore: toLowerCase and toUpperCase's machine code answers what Go does on ASCII,
// ropes, long strings and random strings of the characters the full mappings and Final_Sigma treat
// specially.
func TestStringCaseCore(t *testing.T) {
	vm := kbuildVM(t)
	for _, in := range kbuildStrings(t, vm) {
		caseAgree(t, vm, in)
	}
	for _, s := range []string{"ΣΑΣ", "ΑΣ.", "Σ", "aΣ", "aΣb", "aΣ'", "a'Σ", "aͅΣ", "Σͅa", "ß", "İ", "ŉ", "ǰ", "ΐ", "ﬃ", "ﬀ ﬁ ﬂ",
		"Ⓐⓐ", "𐐀𐐨", "\U0001e900\U0001e922", "ǅǆǄ", "ꭰ", "ᾈᾀ", "\xed\xa0\x80Σ\xed\xb0\x80", "ΑΣ\xed\xb0\x80"} {
		caseAgree(t, vm, vm.kbuildMustStr(t, s))
	}
	rng := rand.New(rand.NewSource(1))
	alphabet := []rune("aAzZ@ Σσςß'.ͅİıŉΐΰﬃ̇­é𐐀😀")
	for i := 0; i < 3000; i++ {
		var sb strings.Builder
		for n := rng.Intn(24); n > 0; n-- {
			sb.WriteRune(alphabet[rng.Intn(len(alphabet))])
		}
		if rng.Intn(8) == 0 {
			sb.WriteString("\xed\xb2\x80")
		}
		caseAgree(t, vm, vm.kbuildMustStr(t, sb.String()))
	}
}

// TestStringCaseWholePlane: every code point, each after a cased letter and before a space (Final
// Sigma's context both ways), maps in machine code as in Go: the Unicode table the machine code
// reads against x/text's.
func TestStringCaseWholePlane(t *testing.T) {
	var vm *VM
	const chunk = 2048
	for lo := rune(0); lo <= utf8.MaxRune; lo += chunk {
		if lo%(64*chunk) == 0 {
			vm = kbuildVM(t)
		}
		var sb strings.Builder
		for r := lo; r < lo+chunk && r <= utf8.MaxRune; r++ {
			sb.WriteByte('a')
			if r >= 0xd800 && r <= 0xdfff {
				sb.Write([]byte{0xed, byte(0xa0 | (r>>6)&0x1f), byte(0x80 | r&0x3f)})
			} else {
				sb.WriteRune(r)
			}
			sb.WriteByte(' ')
		}
		caseAgree(t, vm, vm.kbuildMustStr(t, sb.String()))
		if t.Failed() {
			return
		}
	}
}

// validWTF8 is whether s is a string JavaScript can hold: WTF-8, no stray byte.
func validWTF8(s string) bool {
	for i := 0; i < len(s); {
		r, n := wtf8.DecodeRuneInString(s[i:])
		if r == utf8.RuneError && n == 1 {
			return false
		}
		i += n
	}
	return true
}
