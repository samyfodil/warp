package uax29

import (
	"bufio"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"unicode/utf16"
)

// The UCD ships a machine-readable conformance suite for every rule set in UAX #29
// (auxiliary/GraphemeBreakTest.txt, WordBreakTest.txt, SentenceBreakTest.txt). Those files are inputs,
// not repo data, so this test runs against an unpacked UCD tree named by $UAX29_UCD and skips
// otherwise:
//
//	UAX29_UCD=/tmp/ucd17 go test ./internal/uax29 -run Conformance -v
//
// The same tree the generator was pointed at must be used — the tables and the expectations have to
// come from one Unicode version.

// parseBreakTest reads one conformance line: "÷ 0020 ÷ 0308 × 0020 ÷ # comment" — ÷ is a boundary,
// × is not. It returns the code points and the expected break positions in UTF-16 code units.
func parseBreakTest(line string) (units []uint16, want []int, ok bool) {
	if i := strings.IndexByte(line, '#'); i >= 0 {
		line = line[:i]
	}
	line = strings.TrimSpace(line)
	if line == "" {
		return nil, nil, false
	}
	for _, f := range strings.Fields(line) {
		switch f {
		case "÷": // ÷ break
			want = append(want, len(units))
		case "×": // × no break
		default:
			v, err := strconv.ParseUint(f, 16, 32)
			if err != nil {
				return nil, nil, false
			}
			units = append(units, utf16.Encode([]rune{rune(v)})...)
		}
	}
	return units, want, true
}

func runConformance(t *testing.T, file string, g Granularity) {
	dir := os.Getenv("UAX29_UCD")
	if dir == "" {
		t.Skip("set UAX29_UCD to an unpacked Unicode 17.0.0 UCD tree")
	}
	f, err := os.Open(filepath.Join(dir, "auxiliary", file))
	if err != nil {
		t.Skipf("no %s: %v", file, err)
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 1<<20), 1<<20)
	ln, fails, total := 0, 0, 0
	for sc.Scan() {
		ln++
		units, want, ok := parseBreakTest(sc.Text())
		if !ok {
			continue
		}
		total++
		got := Boundaries(units, g)
		if len(got) != len(want) || !equalInts(got, want) {
			fails++
			if fails <= 20 {
				t.Errorf("%s:%d %q\n  got  %v\n  want %v", file, ln, sc.Text(), got, want)
			}
		}
	}
	if fails > 0 {
		t.Errorf("%s: %d/%d lines mismatched", file, fails, total)
	}
	t.Logf("%s: %d lines, %d mismatches", file, total, fails)
}

func equalInts(a, b []int) bool {
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func TestGraphemeConformance(t *testing.T) { runConformance(t, "GraphemeBreakTest.txt", Grapheme) }
func TestWordConformance(t *testing.T)     { runConformance(t, "WordBreakTest.txt", Word) }
func TestSentenceConformance(t *testing.T) { runConformance(t, "SentenceBreakTest.txt", Sentence) }
