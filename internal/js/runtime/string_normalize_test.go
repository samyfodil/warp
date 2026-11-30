package runtime

import (
	"math/rand"
	"strings"
	"testing"

	"golang.org/x/text/unicode/norm"

	"github.com/samyfodil/warp/internal/mem"
)

func newNormVM(t *testing.T) *VM {
	t.Helper()
	v := New(mem.New(1<<22, 1<<16))
	t.Cleanup(v.Close)
	return v
}

// normalizeCases pins String.prototype.normalize against UAX #15 §§3–5 for inputs that exceed
// x/text's Stream-Safe Text threshold. x/text inserts U+034F after 30 non-starters (§13); 22.1.3.15
// names only the four forms. jsNormalize (string_normalize.go) falls back to its own decompose /
// canonical-order / compose pass only when x/text injected a CGJ. The joiner has ccc 0, so it also
// blocks reordering and composition across itself.
//
// Wants are Node's. Dumps are run-length-encoded UTF-16 code units ("ac01,62,301*31"), which is
// bijective. The two tests below exercise jsNormalize / normalizeUnbounded directly, so they guard the
// fallback itself rather than its wiring.
var normalizeCases = []struct{ name, src, want string }{
	{"norm_run31_len", `""+("a"+"́".repeat(31)).normalize("NFC").length`, "31"},
	{"norm_run31_no_cgj", `""+("a"+"́".repeat(31)).normalize("NFC").indexOf("͏")`, "-1"},
	{"norm_all_forms_len", `["NFC","NFD","NFKC","NFKD"].map(function(f){return ("a"+"́".repeat(31)).normalize(f).length}).join(",")`, "31,32,31,32"},
	// A run with no starter at all still overflows the buffer.
	{"norm_bare_run_len", `""+"́".repeat(35).normalize("NFC").length`, "35"},
	// ccc 220 must sort ahead of 31×ccc 230 and compose into U+1EA1.
	{"norm_reorder_across", dumper + `var s="a"+"́".repeat(31)+"̣";d(s.normalize("NFC"))+"|"+d(s.normalize("NFD"))`,
		"1ea1,301*31|61,323,301*31"},
	{"norm_long_run_100", `""+("x"+"́".repeat(100)).normalize("NFD").length`, "101"},

	// Unicode features the hand-rolled path has to reproduce, each pushed past the threshold so it
	// actually runs there: algorithmic Hangul composition/decomposition…
	{"norm_hangul", dumper + `var s="각b"+"́".repeat(31);d(s.normalize("NFC"))+"|"+d(s.normalize("NFD"))`,
		"ac01,62,301*31|1100,1161,11a8,62,301*31"},
	// …a Composition Exclusion (U+0958 DEVANAGARI QA decomposes and must NOT come back)…
	{"norm_exclusion_0958", dumper + `var s="क़"+"́".repeat(31);d(s.normalize("NFC"))+"|"+d(s.normalize("NFD"))`,
		"915,93c,301*31|915,93c,301*31"},
	// …a singleton decomposition (U+212B ANGSTROM SIGN → U+00C5, which then composes with an acute)…
	{"norm_singleton_212b", dumper + `var s="Å"+"́".repeat(31);d(s.normalize("NFC"))+"|"+d(s.normalize("NFD"))`,
		"1fa,301*30|41,30a,301*31"},
	// …and the compatibility mappings the K forms add.
	{"norm_nfkc_compat", dumper + `var s="ﬁ①²"+"́".repeat(31);d(s.normalize("NFKC"))+"|"+d(s.normalize("NFKD"))`,
		"66,69,31,32,301*31|66,69,31,32,301*31"},
	// A lone surrogate has no Unicode properties: it must come back byte-identical, not as U+FFFD. The
	// slow path decodes WTF-8, which is why.
	{"norm_lone_surrogate", dumper + `var s="\uD800a"+"́".repeat(31)+"\uDC00";d(s.normalize("NFC"))`,
		"d800,e1,301*30,dc00"},
	// A CGJ already IN the input is an ordinary starter: it splits the run and survives in place.
	{"norm_input_cgj", dumper + `var s="a"+"́".repeat(20)+"͏"+"́".repeat(20);d(s.normalize("NFC"))`,
		"e1,301*19,34f,301*20"},
	// …and its count is preserved exactly, which is what makes the fast/slow gate exact.
	{"norm_cgj_count", `""+("a"+"́".repeat(40)+"͏"+"́".repeat(40)).normalize("NFC").split("͏").length`, "2"},
	{"norm_two_runs", dumper + `var s="a"+"́".repeat(31)+"b"+"̣".repeat(31);d(s.normalize("NFC"))`,
		"e1,301*30,1e05,323*30"},
	// The mark that has to move is the LAST one; e+dot-below composes, and the acutes stay put because
	// e-with-dot-below has no primary composite with an acute.
	{"norm_vietnamese", dumper + `var s="e"+"́".repeat(31)+"̣";d(s.normalize("NFC"))+"|"+d(s.normalize("NFD"))`,
		"1eb9,301*31|65,323,301*31"},
	// Interleaved classes, 40 marks: canonical ordering is a STABLE sort, so all 20 ccc-220 dot-belows
	// land ahead of all 20 ccc-230 diaereses in their original relative order.
	{"norm_stable_order", dumper + `var s="o";for(var i=0;i<20;i++){s+="̣̈"}d(s.normalize("NFD"))+"|"+d(s.normalize("NFC"))`,
		"6f,323*20,308*20|1ecd,323*19,308*20"},
	// Hebrew points: three distinct low classes (14/17/21), 36 marks.
	{"norm_hebrew_points", dumper + `var s="א";for(var i=0;i<12;i++){s+="ִַּ"}d(s.normalize("NFC"))+"|"+d(s.normalize("NFD"))`,
		"5d0,5b4*12,5b7*12,5bc*12|5d0,5b4*12,5b7*12,5bc*12"},
	// A non-BMP starter and a non-BMP ccc-216 mark: the run is counted in CHARACTERS, so 31 of them
	// overflow even though they are 62 code units.
	{"norm_nonbmp", dumper + `var s="𝅗"+"𝅥".repeat(31);var r=s.normalize("NFD");r.length+":"+d(r.slice(0,6))`,
		"64:d834,dd57,d834,dd65,d834,dd65"},

	// ── NEGATIVE: everything below stays on x/text, byte for byte ─────────────────────────────────
	{"norm_plain_fast_path", `["","abc","é","é","ﬁ"].map(function(x){return x.normalize("NFC").length+":"+x.normalize("NFD").length+":"+x.normalize("NFKC").length}).join(",")`,
		"0:0:0,3:3:3,1:2:1,1:2:1,1:1:2"},
	{"norm_bad_form", `(function(){try{"a".normalize("NFX")}catch(e){return e.constructor.name}return "none"})()`, "RangeError"},
	{"norm_default_form", `""+"é".normalize().length`, "1"},
	{"norm_short_cgj_kept", `""+"a͏b͏".normalize("NFC").split("͏").length`, "3"},
}

// dumper is prepended to the rows that compare content rather than length: d(s) renders s as
// run-length-encoded UTF-16 code units, so a 32-unit answer reads as "1ea1,301*31".
const dumper = `var d=function(s){var r="",n=1;for(var i=0;i<s.length&&i<400;i++){` +
	`if(i+1<s.length&&s.charCodeAt(i+1)===s.charCodeAt(i)){n++;continue}` +
	`r+=(r?",":"")+s.charCodeAt(i).toString(16)+(n>1?"*"+n:"");n=1}return r};`

func TestStringNormalizeNoStreamSafe(t *testing.T) {
	for _, c := range normalizeCases {
		if got := evalStrTier(t, c.src); got != c.want {
			t.Errorf("%s bytecode: got %q, want %q", c.name, got, c.want)
		}
		if got := evalStrTier(t, c.src, WithNative()); got != c.want {
			t.Errorf("%s native: got %q, want %q", c.name, got, c.want)
		}
	}
}

// TestNormalizeUnboundedMatchesXText guards the hand-rolled path: on every input short enough that
// x/text's Stream-Safe policy never fires, x/text is authoritative and normalizeUnbounded must agree in
// all four forms. The alphabet hits the awkward data: a singleton (U+212B), a Composition Exclusion
// (U+0958), Hangul jamo, a compatibility mapping, non-BMP characters and eight combining classes.
func TestNormalizeUnboundedMatchesXText(t *testing.T) {
	alphabet := []string{
		"a", "e", "o", "A", "Å", "Å", "क़", "क", "ᄀ", "ᅡ",
		"ᆨ", "가", "ﬁ", "①", "\U0001D157", "א", "͏", " ",
		"́", "̀", "̣", "̨", "̊", "̈", "ִ", "ַ",
		"ּ", "़", "\U0001D165", "̴",
	}
	forms := []struct {
		name string
		f    norm.Form
	}{{"NFC", norm.NFC}, {"NFD", norm.NFD}, {"NFKC", norm.NFKC}, {"NFKD", norm.NFKD}}
	v := newNormVM(t)
	rng := rand.New(rand.NewSource(20260810))
	for i := 0; i < 20000; i++ {
		var b strings.Builder
		for n := 1 + rng.Intn(8); n > 0; n-- {
			b.WriteString(alphabet[rng.Intn(len(alphabet))])
		}
		s := b.String()
		for _, fm := range forms {
			want := fm.f.String(s)
			// x/text is the oracle only where it did not inject a joiner; this skip should never fire.
			if strings.Count(want, norm.GraphemeJoiner) > strings.Count(s, norm.GraphemeJoiner) {
				continue
			}
			if got, err := v.normalizeUnbounded(fm.f, s); err != nil || got != want {
				t.Fatalf("%s(%q): slow path gave %q (%v), x/text gave %q", fm.name, s, got, err, want)
			}
		}
	}
}

// TestNormalizeGateIsExact pins the fast/slow split: the gate fires on precisely the inputs where
// x/text adds a joiner, and jsNormalize never emits more joiners than it was given.
func TestNormalizeGateIsExact(t *testing.T) {
	long := "a" + strings.Repeat("́", 31)
	if got := strings.Count(norm.NFC.String(long), norm.GraphemeJoiner); got != 1 {
		t.Fatalf("x/text NFC of a 31-mark run: %d joiners, want 1 (the whole reason for the fallback)", got)
	}
	v := newNormVM(t)
	for _, s := range []string{long, "a", "a͏b", "a͏" + strings.Repeat("̣", 40)} {
		in := strings.Count(s, norm.GraphemeJoiner)
		for _, f := range []norm.Form{norm.NFC, norm.NFD, norm.NFKC, norm.NFKD} {
			out, err := v.jsNormalize(f, s)
			if err != nil {
				t.Fatal(err)
			}
			if got := strings.Count(out, norm.GraphemeJoiner); got != in {
				t.Errorf("jsNormalize(%q): %d joiners out, %d in", s, got, in)
			}
		}
	}
}

// normalizeChunkAlphabet holds the awkward inputs for chunking: ASCII, composing and decomposing
// characters, Hangul jamo (starters that combine backward) and their compatibility forms, marks of
// several classes, a lone surrogate in WTF-8 and a CGJ.
var normalizeChunkAlphabet = []string{
	"a", "b", " ", "\u00e9", "e\u0301", "\u212b", "\u00c5", "A\u030a", "\u0958", "\u0915", "\u1100", "\u1161",
	"\u11a8", "\uac00", "\ufb01", "\u2460", "\U0001D157", "\U0001D165", "\U0001F600", "\u034f", "\u0301",
	"\u0300", "\u0323", "\u0308", "\u05b4", "\u05b7", "\xed\xa0\x80", "\xed\xb0\x80",
	"\u314f", "\u3133", "\uffc2", "\uff9e",
}

// Cutting the input into chunks must not change the answer: for every chunk size, from one byte up,
// chunked normalization is whole-string normalization. A run of 40 marks on one starter in the
// alphabet's reach makes some chunks hold a stream-safe overflow.
func TestNormalizeChunkedMatchesWhole(t *testing.T) {
	v := newNormVM(t)
	rng := rand.New(rand.NewSource(20261024))
	forms := []norm.Form{norm.NFC, norm.NFD, norm.NFKC, norm.NFKD}
	for i := 0; i < 4000; i++ {
		var b strings.Builder
		for n := 1 + rng.Intn(40); n > 0; n-- {
			a := normalizeChunkAlphabet[rng.Intn(len(normalizeChunkAlphabet))]
			if rng.Intn(12) == 0 {
				a = strings.Repeat(a, 1+rng.Intn(45))
			}
			b.WriteString(a)
		}
		s := b.String()
		for _, f := range forms {
			want, err := v.normalizeSegments(f, s)
			if err != nil {
				t.Fatal(err)
			}
			for _, chunk := range []int{1, 2, 3, 5, 8, 16, 64} {
				got, err := v.normalizeChunks(f, s, chunk)
				if err != nil || got != want {
					t.Fatalf("form %d chunk %d: %q\n got %q (%v)\nwant %q", f, chunk, s, got, err, want)
				}
			}
		}
	}
}

// A segment longer than normalizeLong is normalized by normalizeUnbounded alone; the string around it
// must come out as it does whole, and an already-normal string comes back as itself.
func TestNormalizeLongSegment(t *testing.T) {
	v := newNormVM(t)
	s := "xyz" + "a" + strings.Repeat("\u0301\u0323", normalizeLong) + "\u00e9" + strings.Repeat("b", 3*normalizeChunk)
	for _, f := range []norm.Form{norm.NFC, norm.NFD, norm.NFKC, norm.NFKD} {
		want, err := v.normalizeSegments(f, s)
		if err != nil {
			t.Fatal(err)
		}
		got, err := v.jsNormalize(f, s)
		if err != nil || got != want {
			t.Errorf("form %d: chunked gave %d bytes (%v), whole %d", f, len(got), err, len(want))
		}
	}
	plain := strings.Repeat("abc \u00e9", 5000)
	if got, err := v.jsNormalize(norm.NFC, plain); err != nil || got != plain {
		t.Errorf("a normal string changed: %v", err)
	}
}

// A place normalizeBoundary accepts for a cut must not interact with the text before it: normalizing the
// two apart is normalizing them together, whatever marks follow it, and the chunks of a normal string
// that were each normal stay normal side by side (normalizeChunks skips them).
func TestNormalizeBoundaryIsSafe(t *testing.T) {
	contexts := []string{"a", "a\u05b4", "e\u0334", "\u1100", "\u1100\u1161", "\uac00", "\uac01"}
	marks := []string{"", "\u0323", "\u0301", "\u05b4\u0323", "\u0301\u0323"}
	for _, fm := range []struct {
		name string
		f    norm.Form
	}{{"NFC", norm.NFC}, {"NFD", norm.NFD}, {"NFKC", norm.NFKC}, {"NFKD", norm.NFKD}} {
		bad := 0
		for r := rune(0); r <= 0x10FFFF && bad < 10; r++ {
			if r >= 0xD800 && r < 0xE000 {
				continue
			}
			b := string(r)
			if norm.NFKC.PropertiesString(b).BoundaryAfter() || !normalizeBoundary(b) { // inert runes touch nothing
				continue
			}
			for _, a := range contexts {
				fa := fm.f.String(a)
				for _, m := range marks {
					if got, apart := fm.f.String(a+b+m), fa+fm.f.String(b+m); got != apart {
						t.Errorf("%s: cut before U+%04X after %q with %q: whole %+q, apart %+q", fm.name, r, a, m, got, apart)
						bad++
					}
				}
			}
		}
	}
}

// A leading jamo, then U+314F (which NFKC turns into a vowel that composes with it) at a chunk end,
// before a long run of marks.
func TestNormalizeCompatJamoSeam(t *testing.T) {
	v := newNormVM(t)
	for _, tail := range []int{0, 31, 5000} {
		for _, jamo := range []string{"\u1100\u314f", "\u1100\u1161\u3133", "\uac00\u3133", "\u1100\uffc2"} {
			for pad := normalizeChunk - 4; pad <= normalizeChunk+1; pad++ {
				s := strings.Repeat("a", pad) + jamo + strings.Repeat("\u0301", tail)
				for _, f := range []norm.Form{norm.NFC, norm.NFD, norm.NFKC, norm.NFKD} {
					want, err := v.normalizeSegments(f, s)
					if err != nil {
						t.Fatal(err)
					}
					near := func(x string) string { return x[min(pad, len(x)):min(pad+24, len(x))] }
					if got, err := v.jsNormalize(f, s); err != nil || got != want {
						t.Fatalf("form %d, %d a, %+q, %d marks: got %+q (%v)\nwant %+q", f, pad, jamo, tail, near(got), err, near(want))
					}
				}
			}
		}
	}
}
