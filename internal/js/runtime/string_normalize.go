package runtime

import (
	"bytes"
	"sort"
	"strings"
	"unicode/utf8"
	"unsafe"

	"golang.org/x/text/unicode/norm"

	"github.com/samyfodil/warp/internal/wtf8"
)

// String.prototype.normalize's four forms, minus x/text's Stream-Safe Text Format.
//
// UAX #15 §§3–5 define NFC/NFD/NFKC/NFKD without ever inserting a character. Stream-Safe Text (§13) is
// a separate, optional process that injects U+034F COMBINING GRAPHEME JOINER once a starter is followed
// by more than 30 non-starters. x/text applies it unconditionally (composition.go's maxNonStarters),
// so ("a" + "́".repeat(31)).normalize("NFC").length is 32 there and 31 in node. The injected CGJ is a
// starter, so it also blocks canonical reordering and composition across itself.

// normalizeChunk is how many bytes of input String.prototype.normalize hands x/text between polls, and
// normalizeLong the length past which a chunk is one segment too long to hand it at all.
const (
	normalizeChunk = 4096
	normalizeLong  = 2 * normalizeChunk
)

// jsNormalize is String.prototype.normalize's normalization step. A string longer than normalizeChunk
// is cut into chunks that end where a segment starts (normalizeCut), so each normalizes apart from the
// rest and the interrupt word is read between them; normalizeSegments does one chunk. Where x/text
// would inject joiners into a chunk, or a chunk is too long for it not to, the whole string goes to
// normalizeUnbounded, as normalizeSegments sends it: the answer for a string does not depend on how it
// was cut.
func (vm *VM) jsNormalize(f norm.Form, s string) (string, error) {
	return vm.normalizeChunks(f, s, normalizeChunk)
}

func (vm *VM) normalizeChunks(f norm.Form, s string, chunk int) (string, error) {
	if len(s) <= chunk {
		return vm.normalizeSegments(f, s)
	}
	var out []byte // nil while every chunk so far was already normal
	for pos := 0; pos < len(s); {
		end, err := vm.normalizeCut(s, pos+chunk)
		if err != nil {
			return "", err
		}
		if err := vm.pollBy(end - pos); err != nil {
			return "", err
		}
		in := s[pos:end]
		if out == nil && f.QuickSpanString(in) == len(in) {
			pos = end
			continue
		}
		if out == nil {
			out = append(make([]byte, 0, len(s)), s[:pos]...)
		}
		if end-pos > normalizeLong {
			return vm.normalizeUnbounded(f, s)
		}
		var ok bool
		if out, ok = appendSegments(f, out, in); !ok {
			return vm.normalizeUnbounded(f, s)
		}
		pos = end
	}
	if out == nil {
		return s, nil
	}
	return unsafe.String(unsafe.SliceData(out), len(out)), nil
}

var graphemeJoiner = []byte(norm.GraphemeJoiner)

// appendSegments appends f(in) to out and reports false when x/text injected joiners: normalizeSegments'
// gate, on the appended bytes.
func appendSegments(f norm.Form, out []byte, in string) ([]byte, bool) {
	n := len(out)
	out = f.AppendString(out, in)
	c := bytes.Count(out[n:], graphemeJoiner)
	return out, c == 0 || c <= strings.Count(in, norm.GraphemeJoiner)
}

// normalizeCut returns the first position at or after from where a segment starts, or len(s): a rune
// that cannot combine with the one before it (normalizeBoundary), so s[:i] and s[i:] normalize apart.
// x/text's NextBoundary is not used because it also cuts inside a run of more than 30 non-starters
// (Stream-Safe Text), and the two halves of such a run do not normalize as the whole.
func (vm *VM) normalizeCut(s string, from int) (int, error) {
	for i := from; i < len(s); i++ {
		if utf8.RuneStart(s[i]) && normalizeBoundary(s[i:]) {
			return i, nil
		}
		if err := vm.poll(); err != nil {
			return 0, err
		}
	}
	return len(s), nil
}

// normalizeBoundary reports whether the rune s begins can start a chunk in every form: it does not
// combine backward (norm.Properties.BoundaryBefore) and neither does the first rune of its NFKC
// decomposition. BoundaryBefore alone is wrong for 62 compatibility characters (the jamo at U+314F and
// U+3133, their halfwidth forms at U+FFA0-FFDC, U+FF9E and U+FF9F).
func normalizeBoundary(s string) bool {
	p := norm.NFKC.PropertiesString(s)
	if !p.BoundaryBefore() {
		return false
	}
	d := p.Decomposition()
	return d == nil || norm.NFKC.Properties(d).BoundaryBefore()
}

// normalizeSegments is x/text when it agrees with UAX #15, our own §§3–5 otherwise.
//
// The gate is exact: U+034F has no decomposition, is not a composition component and has ccc 0, so
// every form preserves each CGJ in the input. More CGJs out than in can only mean x/text injected
// some, which is the input on which its answer is not the JS answer.
func (vm *VM) normalizeSegments(f norm.Form, s string) (string, error) {
	out := f.String(s)
	// Count the OUTPUT first and short-circuit on zero: a string with no joiner at all is every string
	// in practice, and that way the common path never pays a second scan over the input.
	if n := strings.Count(out, norm.GraphemeJoiner); n == 0 || n <= strings.Count(s, norm.GraphemeJoiner) {
		return out, nil
	}
	return vm.normalizeUnbounded(f, s)
}

// normalizeUnbounded runs UAX #15 §§3–5 with no bound on the non-starter run: decompose (§3 D68/D65),
// canonical order (§3 D109), and for the composing forms Canonical Composition (§4 D117 / §5).
// x/text supplies the Unicode data (decompositions, combining classes, primaryComposite) but none of
// the buffering, which is where the CGJ comes from.
func (vm *VM) normalizeUnbounded(f norm.Form, s string) (string, error) {
	decomp, compose := norm.NFD, false
	switch f {
	case norm.NFC:
		compose = true
	case norm.NFKC:
		decomp, compose = norm.NFKD, true
	case norm.NFKD:
		decomp = norm.NFKD
	}
	buf, err := vm.decomposeAll(decomp, s)
	if err != nil {
		return "", err
	}
	if err := vm.canonicalOrder(buf); err != nil {
		return "", err
	}
	if compose {
		if buf, err = vm.canonicalCompose(buf); err != nil {
			return "", err
		}
	}
	return vm.encodeRunes(buf)
}

// decomposeAll is the decomposition step, one character at a time. Decomposition is context-free, so
// calling x/text per rune gives the same bytes as on the whole string without filling its reorder
// buffer.
//
// Iteration is WTF-8, not UTF-8: a lone surrogate has no decomposition or combining class and must
// come out unchanged rather than as U+FFFD.
func (vm *VM) decomposeAll(decomp norm.Form, s string) ([]rune, error) {
	buf := make([]rune, 0, len(s))
	for i := 0; i < len(s); {
		if err := vm.poll(); err != nil {
			return nil, err
		}
		r, n := wtf8.DecodeRuneInString(s[i:])
		i += n
		if isSurrogateRune(r) || r == utf8.RuneError {
			buf = append(buf, r) // opaque: ccc 0, no decomposition, no composite
			continue
		}
		for _, d := range decomp.String(string(r)) {
			buf = append(buf, d)
		}
	}
	return buf, nil
}

// canonicalOrder is D109, in place: within each maximal run of non-starters, sort by canonical
// combining class. The sort MUST be stable — canonical ordering is defined as repeated exchange of
// ADJACENT pairs whose classes are out of order, so characters sharing a class keep their relative
// order, and that is what makes the whole thing a canonical form.
func (vm *VM) canonicalOrder(buf []rune) error {
	for i := 0; i < len(buf); {
		if err := vm.poll(); err != nil {
			return err
		}
		if combiningClass(buf[i]) == 0 {
			i++
			continue
		}
		j := i
		for j < len(buf) && combiningClass(buf[j]) != 0 {
			j++
		}
		run := buf[i:j]
		if len(run) > 1 {
			err := vm.sortPolled(func() {
				sort.SliceStable(run, func(a, b int) bool {
					vm.sortPoll()
					return combiningClass(run[a]) < combiningClass(run[b])
				})
			})
			if err != nil {
				return err
			}
		}
		i = j
	}
	return nil
}

// canonicalCompose is the §5 reference implementation of Canonical Composition over an already
// decomposed and canonically ordered buffer: walk forward carrying the index of the last starter and
// the class of the last character actually emitted, and fold each character into that starter when the
// pair has a primary composite and nothing blocks it (D115: C is blocked from L when some character
// between them has class 0 or class >= C's).
//
// lastClass deliberately does NOT move when a composition happens: the composed character leaves the
// sequence, so it can no longer block anything after it (so `"ạ́"` composes twice, `"á́"` once).
func (vm *VM) canonicalCompose(buf []rune) ([]rune, error) {
	if len(buf) == 0 {
		return buf, nil
	}
	out := make([]rune, 0, len(buf))
	out = append(out, buf[0])
	starter := 0
	if combiningClass(buf[0]) != 0 {
		starter = -1 // the text opens with a mark: there is no starter to compose onto yet
	}
	lastClass := int(combiningClass(buf[0]))
	for _, ch := range buf[1:] {
		if err := vm.poll(); err != nil {
			return nil, err
		}
		cls := int(combiningClass(ch))
		if starter >= 0 && (lastClass == 0 || lastClass < cls) {
			if comp := primaryComposite(out[starter], ch); comp != 0 {
				out[starter] = comp
				continue
			}
		}
		if cls == 0 {
			starter = len(out)
		}
		lastClass = cls
		out = append(out, ch)
	}
	return out, nil
}

// primaryComposite returns the primary composite of starter `a` and the following character `b`, or 0
// when the pair has none (a Composition Exclusion, a non-starter decomposable or a singleton, all of
// which D117 excludes).
//
// The table comes from x/text: NFC of a two-character sequence collapses to one character iff that pair
// composes. That needs `a` to be a well-formed running composite whose decomposition ends in classes
// <= b's, which canonicalCompose guarantees. Two characters never reach x/text's stream-safe
// threshold. Hangul composition falls out of the same call.
func primaryComposite(a, b rune) rune {
	if isSurrogateRune(a) || isSurrogateRune(b) || a == utf8.RuneError || b == utf8.RuneError {
		return 0
	}
	var pair [8]byte
	n := utf8.EncodeRune(pair[:], a)
	n += utf8.EncodeRune(pair[n:], b)
	c := norm.NFC.String(string(pair[:n]))
	if r, sz := utf8.DecodeRuneInString(c); sz == len(c) && r != utf8.RuneError {
		return r
	}
	return 0
}

// combiningClass is the Canonical_Combining_Class of r; 0 for a lone surrogate, which JS carries but
// Unicode assigns no properties to.
func combiningClass(r rune) uint8 {
	if isSurrogateRune(r) || r == utf8.RuneError {
		return 0
	}
	var b [4]byte
	return norm.NFC.Properties(b[:utf8.EncodeRune(b[:], r)]).CCC()
}

func isSurrogateRune(r rune) bool { return r >= 0xD800 && r <= 0xDFFF }

// encodeRunes writes the buffer back as WTF-8: a lone surrogate keeps its three-byte encoding instead
// of becoming U+FFFD, so `"\uD800" + "a" + …` survives a normalize round trip the way node's does.
func (vm *VM) encodeRunes(rs []rune) (string, error) {
	var b strings.Builder
	b.Grow(len(rs) + len(rs)/2)
	var tmp [4]byte
	for _, r := range rs {
		if err := vm.poll(); err != nil {
			return "", err
		}
		if isSurrogateRune(r) {
			b.WriteString(wtf8.Encode([]uint16{uint16(r)}))
			continue
		}
		b.Write(tmp[:utf8.EncodeRune(tmp[:], r)])
	}
	return b.String(), nil
}
