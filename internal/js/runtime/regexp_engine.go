package runtime

// RegExp matching engine seam. The actual matcher is github.com/samyfodil/warp/internal/regexp2 in ECMAScript mode
// (already vendored — the parser uses it for /re/ early-error validation). It supports backreferences,
// lookaround, and named groups, which Go's RE2-based stdlib regexp cannot. Compiled programs are cached
// process-globally keyed by source + compile-relevant flags — derived, immutable data, mirroring the
// eval artifact cache (eval.go). The JS-observable RegExp state (source, flags, lastIndex) lives in mem.
//
// regexp2 indexes by rune; ECMAScript indexes by UTF-16 code unit. utf16ToRunes builds the runes plus a
// rune→unit offset map so match positions convert back to unit indices for .index / lastIndex / slicing.
// A subject is converted once per RegExp operation (reSubject.input), not once per exec: a global
// replace, split or matchAll is O(N) in conversion.

import (
	"fmt"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/samyfodil/warp/internal/regexp2"

	"github.com/samyfodil/warp/internal/value"
	"github.com/samyfodil/warp/internal/wtf8"
)

// The cache holds at most regexCacheMax programs and regexCacheBytes of their sources. A program's
// size follows its source's, and the cache outlives every VM: counted by entries alone, the programs
// of two long literals (64M and 8M characters) held 1.2 GB after their runtimes closed. A pattern
// over a sixteenth of the bytes is not cached; each VM compiles it once (reInitCache).
const (
	regexCacheMax   = 128
	regexCacheBytes = 1 << 20
)

type regexCacheKey struct {
	source string
	opts   regexp2.RegexOptions
}

type regexCacheEntry struct {
	prog   *regexp2.Regexp
	err    error
	hits   int
	lastTS time.Time
}

var (
	regexCacheMu   sync.Mutex
	regexCache     = make(map[regexCacheKey]*regexCacheEntry, regexCacheMax)
	regexCacheSize int // the bytes of the cached sources
)

// reCompileOpts maps the compile-relevant flag bits (i/m/s) to regexp2 options. g/y/d/u/v are runtime
// concerns handled in exec, not the compiled program.
func reCompileOpts(bits uint32) regexp2.RegexOptions {
	opts := regexp2.RegexOptions(regexp2.ECMAScript)
	if bits&value.ReIgnoreCase != 0 {
		opts |= regexp2.IgnoreCase
	}
	if bits&value.ReMultiline != 0 {
		opts |= regexp2.Multiline
	}
	if bits&value.ReDotAll != 0 {
		opts |= regexp2.Singleline
	}
	if bits&value.ReUnicode != 0 {
		opts |= regexp2.Unicode
	}
	if bits&value.ReUnicodeSets != 0 {
		opts |= regexp2.UnicodeSets
	}
	return opts
}

// compileRegex returns the cached (or freshly compiled) matcher for source+flag-bits. Compile errors are
// cached too (a known-bad pattern isn't recompiled). Eviction keeps most-used, like eval.go's evalCache.
func compileRegex(source string, bits uint32) (*regexp2.Regexp, error) {
	source = rePatternForMatcher(source, bits&(value.ReUnicode|value.ReUnicodeSets) != 0)
	key := regexCacheKey{source, reCompileOpts(bits)}
	regexCacheMu.Lock()
	defer regexCacheMu.Unlock()
	if e, ok := regexCache[key]; ok {
		e.hits++
		e.lastTS = time.Now()
		return e.prog, e.err
	}
	prog, err := regexp2.Compile(source, key.opts)
	if len(source) > regexCacheBytes/16 {
		return prog, err
	}
	for len(regexCache) >= regexCacheMax || regexCacheSize+len(source) > regexCacheBytes {
		var vk regexCacheKey
		var ve *regexCacheEntry
		for k, e := range regexCache {
			if ve == nil || e.hits < ve.hits || (e.hits == ve.hits && e.lastTS.Before(ve.lastTS)) {
				vk, ve = k, e
			}
		}
		delete(regexCache, vk)
		regexCacheSize -= len(vk.source)
	}
	regexCache[key] = &regexCacheEntry{prog: prog, err: err, hits: 1, lastTS: time.Now()}
	regexCacheSize += len(source)
	return prog, err
}

// rePatternForMatcher rewrites the pattern into the spelling regexp2 must see. The pattern arrives as
// the WTF-8 bytes held in mem, and regexp2 decodes what it is given with Go's []rune, so two classes of
// character have to be spelled as \uXXXX escapes first — everything else is copied byte-for-byte.
//
//  1. A LONE SURROGATE, in every mode. A JS pattern is a sequence of UTF-16 code units (22.2.1
//     PatternCharacter), so `new RegExp(String.fromCharCode(0xD800))` holds one unpaired D800 — legal,
//     and it must match the same unit in the subject, which utf16ToRunes hands over as rune(0xD800).
//     Go's []rune decodes WTF-8's 3-byte lone-surrogate form as THREE U+FFFD, so the pattern side and
//     the subject side could never be equal.
//  2. An ASTRAL LITERAL, in NON-/u mode only. Non-unicode matching runs on code UNITS (utf16ToRunes is
//     1:1 there), so `/𠮷/` — one code-point rune to Go — has to become the surrogate PAIR the subject
//     is made of; a class `[𠮷]` becomes {high, low} and an atom a two-unit sequence, both
//     spec-correct. /u and /v keep code-point semantics, so an astral literal is left alone.
//
// A backslash is consumed together with the character it escapes, so an already-escaped character is
// never rewritten twice. When that escaped character is one we rewrite, the backslash is DROPPED: it was
// an IdentityEscape (Annex B B.1.2), and `\` + \uD800 would read as an escaped backslash followed by the
// four letters "uD800". Returns source unchanged when nothing needs rewriting (the common case).
func rePatternForMatcher(source string, unicode bool) string {
	needs := func(r rune) bool { return (r >= 0xD800 && r <= 0xDFFF) || (!unicode && r > 0xFFFF) }
	rewrite := false
	for i := 0; i < len(source); {
		r, size := wtf8.DecodeRuneInString(source[i:])
		if needs(r) {
			rewrite = true
			break
		}
		i += size
	}
	if !rewrite {
		return source
	}
	writeUnits := func(b *strings.Builder, r rune) {
		if r > 0xFFFF {
			fmt.Fprintf(b, `\u%04X\u%04X`, 0xD800+((r-0x10000)>>10), 0xDC00+((r-0x10000)&0x3FF))
			return
		}
		fmt.Fprintf(b, `\u%04X`, r)
	}
	var b strings.Builder
	b.Grow(len(source) + 8)
	for i := 0; i < len(source); {
		r, size := wtf8.DecodeRuneInString(source[i:])
		if r == '\\' && i+size < len(source) {
			esc, n2 := wtf8.DecodeRuneInString(source[i+size:])
			if needs(esc) {
				writeUnits(&b, esc) // IdentityEscape of X is X; the escape form already is the literal
			} else {
				b.WriteString(source[i : i+size+n2])
			}
			i += size + n2
			continue
		}
		if needs(r) {
			writeUnits(&b, r)
		} else {
			b.WriteString(source[i : i+size])
		}
		i += size
	}
	return b.String()
}

// utf16ToRunes converts UTF-16 units to the rune sequence the matcher runs over, plus unitAt, where
// unitAt[i] is the UTF-16-unit index at which matcher-rune i begins and unitAt[len(runes)] == len(units).
// In UNICODE mode (/u or /v) a surrogate pair is combined into one code-point rune, so `.` matches a whole
// astral character. In NON-unicode mode each UTF-16 code UNIT is its own rune (a surrogate half included),
// so `.` matches one code unit and `^.$` does NOT match a supplementary-plane character (spec-correct).
//
// unitAt is nil when the map is the identity -- always in non-unicode mode, and in unicode mode when the
// subject holds no surrogate pair -- so the common case allocates one slice, not two. Read it through
// reInput.unit / reInput.runeAt, never by indexing.
//
// runes and unitAt are the buffers to build in, passed empty (nil allocates). The conversion polls
// after each pollBlock units: a subject of hundreds of MB takes seconds.
func (vm *VM) utf16ToRunes(runes []rune, unitAt []int, units []uint16, unicode bool) ([]rune, []int, error) {
	runes = slices.Grow(runes, len(units))[:len(units)]
	pair := false
	for lo := 0; lo < len(units) && !pair; lo += pollBlock {
		if lo > 0 {
			if err := vm.pollBy(pollBlock); err != nil {
				return nil, nil, err
			}
		}
		for i, hi := lo, min(lo+pollBlock, len(units)); i < hi; i++ {
			c := units[i]
			runes[i] = rune(c)
			if unicode && c >= 0xD800 && c <= 0xDBFF && i+1 < len(units) && units[i+1] >= 0xDC00 && units[i+1] <= 0xDFFF {
				pair = true
				break
			}
		}
	}
	if !pair {
		return runes, nil, nil
	}
	runes = runes[:0]
	unitAt = slices.Grow(unitAt, len(units)+1)
	for i, next := 0, pollBlock; i < len(units); {
		if i >= next {
			if err := vm.pollBy(pollBlock); err != nil {
				return nil, nil, err
			}
			next = i + pollBlock
		}
		unitAt = append(unitAt, i)
		c := units[i]
		if unicode && c >= 0xD800 && c <= 0xDBFF && i+1 < len(units) {
			if d := units[i+1]; d >= 0xDC00 && d <= 0xDFFF {
				runes = append(runes, rune((int(c)-0xD800)*0x400+(int(d)-0xDC00)+0x10000))
				i += 2
				continue
			}
		}
		runes = append(runes, rune(c))
		i++
	}
	unitAt = append(unitAt, len(units))
	return runes, unitAt, nil
}

// reInput is a subject in the form the matcher walks: its runes, and the rune→unit offset map
// (nil for the identity, see utf16ToRunes).
type reInput struct {
	runes  []rune
	unitAt []int
	subj   regexp2.Subject // runes again, plus the byte form of an all-ASCII subject (the prefilter's)
}

// unit is the UTF-16-unit index at which matcher-rune i begins (i == len(runes) gives len(units)).
func (in *reInput) unit(i int) int {
	if in.unitAt == nil {
		return i
	}
	return in.unitAt[i]
}

// runeAt maps a UTF-16-unit index to the rune index at or after it (used for lastIndex → match start).
func (in *reInput) runeAt(unit int) int {
	if in.unitAt == nil {
		return unit
	}
	return sort.SearchInts(in.unitAt, unit)
}

// advanceStringIndex is AdvanceStringIndex: +1, or +2 when unicode and a surrogate pair starts at index
// (so an empty global match steps over a whole astral code point rather than splitting it).
func advanceStringIndex(units []uint16, index int, unicode bool) int {
	if unicode && index+1 < len(units) &&
		units[index] >= 0xD800 && units[index] <= 0xDBFF &&
		units[index+1] >= 0xDC00 && units[index+1] <= 0xDFFF {
		return index + 2
	}
	return index + 1
}

func isAllDigits(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}
