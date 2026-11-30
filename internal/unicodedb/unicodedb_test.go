package unicodedb

import (
	"bufio"
	"fmt"
	"os"
	"strconv"
	"strings"
	"testing"
)

// TestAgainstCPython compares every code point with CPython's own answers: ZZ_UNIDATA_DUMP names the
// output of gen/pyunidata/dump.py run by the CPython the tables came from.
func TestAgainstCPython(t *testing.T) {
	path := os.Getenv("ZZ_UNIDATA_DUMP")
	if path == "" {
		t.Skip("ZZ_UNIDATA_DUMP not set")
	}
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	hx := func(rs []rune, r rune) string {
		if len(rs) == 1 && rs[0] == r {
			return ""
		}
		var parts []string
		for _, c := range rs {
			parts = append(parts, fmt.Sprintf("%X", c))
		}
		return strings.Join(parts, " ")
	}
	sc := bufio.NewScanner(f)
	bad := 0
	for sc.Scan() {
		want := strings.Split(sc.Text(), "\t")
		v, _ := strconv.ParseUint(want[0], 16, 32)
		r := rune(v)
		dec, _ := Decimal(r)
		if _, ok := Decimal(r); !ok {
			dec = -1
		}
		dig, ok := Digit(r)
		if !ok {
			dig = -1
		}
		num := ""
		if n, ok := Numeric(r); ok {
			num = strconv.FormatFloat(n, 'g', -1, 64)
			if !strings.ContainsAny(num, ".e") {
				num += ".0"
			}
		}
		flags := 0
		strTitle := func(r rune) bool { return IsTitle(r) || IsUpper(r) }
		for i, p := range []func(rune) bool{IsAlpha, IsDecimal, IsDigit, IsNumeric, IsSpace, IsPrintable, IsLower, IsUpper, strTitle, IsXIDStart, IsXIDContinue, IsLinebreak} {
			if p(r) {
				flags |= 1 << i
			}
		}
		name, _ := Name(r)
		got := []string{want[0], Category(r), Bidirectional(r), strconv.Itoa(Combining(r)), EastAsianWidth(r),
			map[bool]string{false: "0", true: "1"}[Mirrored(r)], Decomposition(r), strconv.Itoa(dec), strconv.Itoa(dig),
			num, strconv.Itoa(flags), hx(Lower(r), r), hx(Upper(r), r), hx(Title(r), r), hx(Fold(r), r),
			fmt.Sprintf("%X", ToLower(r)), name}
		for i := range want {
			if i == 9 && want[9] != "" && got[9] != "" {
				a, _ := strconv.ParseFloat(want[9], 64)
				b, _ := strconv.ParseFloat(got[9], 64)
				if a == b {
					continue
				}
			}
			if got[i] != want[i] {
				if bad++; bad < 20 {
					t.Errorf("U+%s field %d: got %q, want %q", want[0], i, got[i], want[i])
				}
			}
		}
		if n, ok := Name(r); ok {
			if s, ok := Lookup(n, false, false); !ok || s != string(r) {
				if bad++; bad < 20 {
					t.Errorf("Lookup(%q) = %q", n, s)
				}
			}
		}
	}
	if bad > 0 {
		t.Fatalf("%d differences", bad)
	}
}

// TestNormalization runs the UCD's NormalizationTest.txt, which ZZ_NORMTEST names.
func TestNormalization(t *testing.T) {
	path := os.Getenv("ZZ_NORMTEST")
	if path == "" {
		t.Skip("ZZ_NORMTEST not set")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	bad := 0
	for _, line := range strings.Split(string(data), "\n") {
		if line == "" || line[0] == '#' || line[0] == '@' {
			continue
		}
		cols := strings.Split(line, ";")
		c := make([][]rune, 5)
		for i := range c {
			c[i] = hexRunes(cols[i])
		}
		for _, k := range []struct {
			form string
			want int
		}{{"NFC", 1}, {"NFD", 2}, {"NFKC", 3}, {"NFKD", 4}} {
			got, _ := Normalize(k.form, c[0])
			if string(got) != string(c[k.want]) {
				if bad++; bad < 20 {
					t.Errorf("%s(%s) = %X, want %X", k.form, cols[0], got, c[k.want])
				}
			}
		}
	}
	if bad > 0 {
		t.Fatalf("%d differences", bad)
	}
}

// TestOldAndSingleNormalization compares ucd_3_2_0's records with CPython's (ZZ_UNIDATA_DUMP32,
// dump.py run with an argument) and each code point's four normal forms in both versions with
// CPython's (ZZ_UNIDATA_NORM1: "cur|old XXXX NFC;NFD;NFKC;NFKD" wherever one differs from it).
func TestOldAndSingleNormalization(t *testing.T) {
	dump32, norm1 := os.Getenv("ZZ_UNIDATA_DUMP32"), os.Getenv("ZZ_UNIDATA_NORM1")
	if dump32 == "" || norm1 == "" {
		t.Skip("ZZ_UNIDATA_DUMP32 or ZZ_UNIDATA_NORM1 not set")
	}
	bad := 0
	data, err := os.ReadFile(dump32)
	if err != nil {
		t.Fatal(err)
	}
	for _, line := range strings.Split(string(data), "\n") {
		if line == "" {
			continue
		}
		f := strings.Split(line, "\t")
		v, _ := strconv.ParseUint(f[0], 16, 32)
		r := rune(v)
		rec, _, ok := Old(r)
		if !ok {
			d, _ := Decimal(r)
			if _, ok := Decimal(r); !ok {
				d = -1
			}
			g, ok := Digit(r)
			if !ok {
				g = -1
			}
			n := ""
			if x, ok := Numeric(r); ok {
				n = strconv.FormatFloat(x, 'g', -1, 64)
			}
			rec = [9]string{Category(r), Bidirectional(r), strconv.Itoa(Combining(r)), EastAsianWidth(r),
				map[bool]string{false: "0", true: "1"}[Mirrored(r)], Decomposition(r), strconv.Itoa(d), strconv.Itoa(g), n}
		}
		for i := 0; i < 9; i++ {
			w := f[i+1]
			if i == 8 && w != "" && rec[8] != "" {
				a, _ := strconv.ParseFloat(w, 64)
				b, _ := strconv.ParseFloat(rec[8], 64)
				if a == b {
					continue
				}
			}
			if rec[i] != w {
				if bad++; bad < 20 {
					t.Errorf("3.2.0 U+%s field %d: got %q, want %q", f[0], i, rec[i], w)
				}
			}
		}
	}
	data, err = os.ReadFile(norm1)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{}
	for _, line := range strings.Split(string(data), "\n") {
		if f := strings.SplitN(line, " ", 3); len(f) == 3 {
			want[f[0]+" "+f[1]] = f[2]
		}
	}
	for _, tag := range []string{"cur", "old"} {
		for r := rune(0); r < 0x110000; r++ {
			var forms []string
			differs := false
			for _, form := range []string{"NFC", "NFD", "NFKC", "NFKD"} {
				var got []rune
				if tag == "old" {
					got, _ = NormalizeOld(form, []rune{r})
				} else {
					got, _ = Normalize(form, []rune{r})
				}
				if len(got) != 1 || got[0] != r {
					differs = true
				}
				var hs []string
				for _, c := range got {
					hs = append(hs, fmt.Sprintf("%X", c))
				}
				forms = append(forms, strings.Join(hs, " "))
			}
			key := fmt.Sprintf("%s %X", tag, r)
			w, ok := want[key]
			if g := strings.Join(forms, ";"); differs != ok || ok && g != w {
				if bad++; bad < 40 {
					t.Errorf("%s: got %q, want %q", key, g, w)
				}
			}
		}
	}
	if bad > 0 {
		t.Fatalf("%d differences", bad)
	}
}
