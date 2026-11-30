package regexp2

import (
	"fmt"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"
)

// This is the CASE-FOLDING half of the differential campaign described in repeat_v8diff_test.go: same
// method (every expected value is V8's, never hand-written), different axis. The repeat oracle compiles
// every case with the bare ECMAScript option, so it cannot see `i`/`u`/`v` at all — and case-insensitive
// matching is where a .NET-derived engine diverges from ECMAScript most: .NET case-folds by lowercasing
// both sides, ECMAScript by the Canonicalize operation (toUppercase without ASCII promotion when not
// unicode, simple/common CaseFolding.txt otherwise). Those two disagree on hundreds of code points.
//
// The file is FOUR columns — `flags<TAB>pattern<TAB>input<TAB>expected` — because a case is only
// meaningful together with the flags it was compiled under.
//
//	node internal/regexp2/testdata/gen_case_fuzz.mjs           > /tmp/ccases.txt
//	node internal/regexp2/testdata/gen_case_oracle.mjs /tmp/ccases.txt > /tmp/cv8.txt
//	ZZ_CASES=/tmp/ccases.txt ZZ_OUT=/tmp/cgo.txt scripts/cap -- \
//	  go test ./internal/regexp2/ -run TestCaseFoldReplay -count 1
//	diff /tmp/cv8.txt /tmp/cgo.txt
//
// To EXTEND the committed suite, append `flags<TAB>pattern<TAB>input` lines and regenerate the fourth
// column with gen_case_oracle.mjs.
func TestCaseFoldV8Oracle(t *testing.T) {
	data, err := os.ReadFile("testdata/v8_case_oracle.txt")
	if err != nil {
		t.Fatal(err)
	}
	cases := 0
	for i, line := range strings.Split(strings.TrimRight(string(data), "\n"), "\n") {
		if strings.HasPrefix(line, "#") || line == "" {
			continue
		}
		f := strings.Split(line, "\t")
		if len(f) != 4 {
			t.Fatalf("line %d: %d tab-separated fields, want 4 (a pattern or input containing a tab "+
				"cannot be represented in this file)", i+1, len(f))
		}
		cases++
		if got := dumpMatchFlags(f[1], unescapeInput(f[2]), f[0]); got != f[3] {
			t.Errorf("/%s/%s on %q\n  V8:  %s\n  got: %s", f[1], f[0], f[2], f[3], got)
		}
	}
	if cases == 0 {
		t.Fatal("oracle file held no cases — a silently empty differential is worse than none")
	}
	t.Logf("%d cases checked against the V8 oracle", cases)
}

// TestCaseFoldReplay is the Go side of the fuzz campaign: `flags<TAB>pattern<TAB>input` lines in
// ZZ_CASES, one rendered result per line into ZZ_OUT, in gen_case_oracle.mjs's format.
func TestCaseFoldReplay(t *testing.T) {
	in := os.Getenv("ZZ_CASES")
	if in == "" {
		t.Skip("set ZZ_CASES (and ZZ_OUT)")
	}
	data, err := os.ReadFile(in)
	if err != nil {
		t.Fatal(err)
	}
	var out strings.Builder
	for _, line := range strings.Split(strings.TrimRight(string(data), "\n"), "\n") {
		f := strings.SplitN(line, "\t", 3)
		for len(f) < 3 {
			f = append(f, "")
		}
		done := make(chan string, 1)
		go func() { done <- dumpMatchFlags(f[1], unescapeInput(f[2]), f[0]) }()
		select {
		case s := <-done:
			fmt.Fprintln(&out, s)
		case <-time.After(5 * time.Second):
			fmt.Fprintln(&out, "TIMEOUT")
		}
	}
	if err := os.WriteFile(os.Getenv("ZZ_OUT"), []byte(out.String()), 0o644); err != nil {
		t.Fatal(err)
	}
}

// unescapeInput expands \uXXXX in the SUBJECT column (the pattern column keeps its escapes — those
// are regex syntax). gen_case_oracle.mjs does the same, so the committed oracle stays plain ASCII:
// a file of raw U+017F / U+212A / U+1FD3 subjects is unreviewable in a diff and one stray editor
// normalization would silently rewrite the test.
func unescapeInput(s string) string {
	if !strings.Contains(s, `\u`) {
		return s
	}
	var b strings.Builder
	for i := 0; i < len(s); {
		if i+6 <= len(s) && s[i] == '\\' && s[i+1] == 'u' {
			if v, err := strconv.ParseUint(s[i+2:i+6], 16, 32); err == nil {
				b.WriteRune(rune(v))
				i += 6
				continue
			}
		}
		b.WriteByte(s[i])
		i++
	}
	return b.String()
}

// dumpMatchFlags is dumpMatch with a JS flag string. The flag→option mapping mirrors vm.reCompileOpts,
// so a case here compiles exactly the way the same literal would in a running program. Non-unicode mode
// runs over UTF-16 code UNITS in the VM; these cases stay inside the BMP so a rune is a unit either way.
func dumpMatchFlags(pat, in, flags string) string {
	opts := RegexOptions(ECMAScript)
	for _, f := range flags {
		switch f {
		case 'i':
			opts |= IgnoreCase
		case 'm':
			opts |= Multiline
		case 's':
			opts |= Singleline
		case 'u':
			opts |= Unicode
		case 'v':
			opts |= UnicodeSets
		}
	}
	re, err := Compile(pat, opts)
	if err != nil {
		return "ERR"
	}
	m, err := re.FindStringMatch(in)
	if err != nil {
		return "ERR"
	}
	if m == nil {
		return "null"
	}
	var sb strings.Builder
	for i, g := range m.Groups() {
		if i > 0 {
			sb.WriteString(", ")
		}
		if len(g.Captures) == 0 {
			sb.WriteString("undefined")
		} else {
			fmt.Fprintf(&sb, "%s@%d", quoteASCII(g.String()), g.Index)
		}
	}
	return "[" + sb.String() + "]"
}

// quoteASCII renders a matched substring exactly the way gen_case_oracle.mjs does. Go's %q and
// JavaScript's JSON.stringify agree on ASCII and disagree on everything else — JSON.stringify emits
// U+0081 and U+017F raw, %q escapes both — and this campaign is entirely about non-ASCII characters,
// so a shared quoting is what keeps a rendering difference from being reported as a match difference.
func quoteASCII(s string) string {
	var b strings.Builder
	b.WriteByte('"')
	for _, r := range s {
		switch {
		case r == '"' || r == '\\':
			b.WriteByte('\\')
			b.WriteRune(r)
		case r >= 0x20 && r < 0x7f:
			b.WriteRune(r)
		case r > 0xFFFF:
			fmt.Fprintf(&b, "\\u%04x\\u%04x", 0xD800+((r-0x10000)>>10), 0xDC00+((r-0x10000)&0x3FF))
		default:
			fmt.Fprintf(&b, "\\u%04x", r)
		}
	}
	b.WriteByte('"')
	return b.String()
}
