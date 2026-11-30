package regexp2

import (
	"fmt"
	"os"
	"strings"
	"testing"
	"time"
)

// TestRepeatMatcherV8Oracle is a DIFFERENTIAL regression test: every case's expected value is what
// V8 produces, captured in testdata/v8_repeat_oracle.txt, not what this engine happens to produce.
//
// It exists because the test262 corpus is a WEAK instrument for this backend. The ECMAScript
// RepeatMatcher fix (per-iteration capture reset + the empty-iteration failure rule) moved 8 corpus
// files — and 121 of 13,123 differential cases. A backtracking engine has far more observable
// behaviour than the corpus samples, and this backend is a .NET-flavoured fork whose loop semantics
// differ from ECMAScript's by construction, so drift here is silent and cheap to reintroduce.
//
// The cases are the curated half of that campaign: the four test262 targets plus their neighbours —
// greedy/lazy/counted quantifiers over capture groups, nested loops, backrefs against a reset slot,
// lookaround captures. The random half (thousands of generated patterns) is NOT committed; it is a
// campaign to re-run, not a regression suite. Re-run it with:
//
//	node internal/regexp2/testdata/gen_fuzz_cases.mjs        > /tmp/cases.txt
//	node internal/regexp2/testdata/gen_v8_oracle.mjs /tmp/cases.txt > /tmp/v8.txt
//	ZZ_CASES=/tmp/cases.txt ZZ_OUT=/tmp/go.txt scripts/cap -- \
//	  go test ./internal/regexp2/ -run TestRepeatMatcherReplay -count 1
//	diff /tmp/v8.txt /tmp/go.txt
//
// To EXTEND the committed suite, append `pattern<TAB>input` lines and regenerate the third column
// with gen_v8_oracle.mjs. Never hand-write an expected value: the point is that V8 wrote it.
func TestRepeatMatcherV8Oracle(t *testing.T) {
	data, err := os.ReadFile("testdata/v8_repeat_oracle.txt")
	if err != nil {
		t.Fatal(err)
	}
	cases := 0
	for i, line := range strings.Split(strings.TrimRight(string(data), "\n"), "\n") {
		if strings.HasPrefix(line, "#") || line == "" {
			continue
		}
		f := strings.Split(line, "\t")
		if len(f) != 3 {
			t.Fatalf("line %d: %d tab-separated fields, want 3 (a pattern or input containing a tab "+
				"cannot be represented in this file)", i+1, len(f))
		}
		cases++
		if got := dumpMatch(f[0], f[1]); got != f[2] {
			t.Errorf("/%s/ on %q\n  V8:  %s\n  got: %s", f[0], f[1], f[2], got)
		}
	}
	if cases == 0 {
		t.Fatal("oracle file held no cases — a silently empty differential is worse than none")
	}
	t.Logf("%d cases checked against the V8 oracle", cases)
}

// TestRepeatMatcherReplay dumps the group results of `pattern<TAB>input` lines from ZZ_CASES into
// ZZ_OUT, one line per case, in gen_v8_oracle.mjs's format — the Go side of the fuzz campaign above.
// A case that does not finish is reported as TIMEOUT rather than hanging the run.
func TestRepeatMatcherReplay(t *testing.T) {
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
		pat, input, _ := strings.Cut(line, "\t")
		done := make(chan string, 1)
		go func() { done <- dumpMatch(pat, input) }()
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

// dumpMatch renders one match the way gen_v8_oracle.mjs renders `exec` with the `d` flag, so the two
// sides are string-comparable.
func dumpMatch(pat, in string) string {
	re, err := Compile(pat, ECMAScript)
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
			fmt.Fprintf(&sb, "%q@%d", g.String(), g.Index)
		}
	}
	return "[" + sb.String() + "]"
}
