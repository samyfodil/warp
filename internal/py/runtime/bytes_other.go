//go:build (!amd64 && !arm64) || coreoracle

package runtime

import (
	"strings"

	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/py/model"
)

// The Go bodies of the bytes and bytearray builtins jitcore implements (docs/80), for the
// architectures it has no machine code for and for the tests that check its machine code against
// them (coreoracle). Each method has one body for both types.

func bytesSearchGo(r *Runtime, args []Value, name string, last, raises bool) (Value, error) {
	if err := arity(name, args[1:], 1, 3); err != nil {
		return Value{}, err
	}
	s := r.bytesOf(args[0])
	lo, hi, err := r.window(args[2:], len(s))
	if err != nil {
		return Value{}, err
	}
	sub, err := r.subArg(args[1])
	if err != nil {
		return Value{}, err
	}
	i := -1
	if lo <= hi && hi-lo >= len(sub) {
		if last {
			i = strings.LastIndex(s[lo:hi], sub)
		} else {
			i = strings.Index(s[lo:hi], sub)
		}
		if i >= 0 {
			i += lo
		}
	}
	if i < 0 && raises {
		return Value{}, raise("ValueError", "subsection not found")
	}
	return Int(int64(i)), nil
}

func bytesCountGo(r *Runtime, args []Value) (Value, error) {
	if err := arity("count", args[1:], 1, 3); err != nil {
		return Value{}, err
	}
	s := r.bytesOf(args[0])
	lo, hi, err := r.window(args[2:], len(s))
	if err != nil {
		return Value{}, err
	}
	sub, err := r.subArg(args[1])
	if err != nil || lo > hi {
		return Int(0), err
	}
	if sub == "" {
		return Int(int64(hi - lo + 1)), nil
	}
	return Int(int64(strings.Count(s[lo:hi], sub))), nil
}

func bytesAffixGo(r *Runtime, args []Value, name string, suffix bool) (Value, error) {
	if err := arity(name, args[1:], 1, 3); err != nil {
		return Value{}, err
	}
	s := r.bytesOf(args[0])
	lo, hi, err := r.window(args[2:], len(s))
	if err != nil {
		return Value{}, err
	}
	cands := []Value{args[1]}
	tuple := r.unwrap(args[1]).Kind == model.KTuple
	if tuple {
		cands, _ = r.items(r.unwrap(args[1]))
	}
	for _, c := range cands {
		p, err := r.bytesArg(c)
		if err != nil {
			if !tuple && r.errIs(err, "TypeError") {
				return Value{}, raise("TypeError", "%s first arg must be bytes or a tuple of bytes, not %s", name, r.typeName(c))
			}
			return Value{}, err
		}
		if lo > hi || hi-lo < len(p) {
			continue
		}
		if !suffix && strings.HasPrefix(s[lo:hi], p) || suffix && strings.HasSuffix(s[lo:hi], p) {
			return Bool(true), nil
		}
	}
	return Bool(false), nil
}

func bytesPredGo(r *Runtime, args []Value, name string, f func(byte) bool) (Value, error) {
	if err := arity(name, args[1:], 0, 0); err != nil {
		return Value{}, err
	}
	return Bool(bytesAll(r.bytesOf(args[0]), f)), nil
}

func bytesCasedGo(r *Runtime, args []Value, name string, want, other func(byte) bool) (Value, error) {
	if err := arity(name, args[1:], 0, 0); err != nil {
		return Value{}, err
	}
	s, seen := r.bytesOf(args[0]), false
	for i := 0; i < len(s); i++ {
		if other(s[i]) {
			return Bool(false), nil
		}
		seen = seen || want(s[i])
	}
	return Bool(seen), nil
}

func isAlphaByte(c byte) bool { return isLowerByte(c) || isUpperByte(c) }

func bytesFindGo(r *Runtime, args []Value) (Value, error) {
	return bytesSearchGo(r, args, "find", false, false)
}

func bytearrayFindGo(r *Runtime, args []Value) (Value, error) { return bytesFindGo(r, args) }

func bytesRfindGo(r *Runtime, args []Value) (Value, error) {
	return bytesSearchGo(r, args, "rfind", true, false)
}

func bytearrayRfindGo(r *Runtime, args []Value) (Value, error) { return bytesRfindGo(r, args) }

func bytesIndexGo(r *Runtime, args []Value) (Value, error) {
	return bytesSearchGo(r, args, "index", false, true)
}

func bytearrayIndexGo(r *Runtime, args []Value) (Value, error) { return bytesIndexGo(r, args) }

func bytesRindexGo(r *Runtime, args []Value) (Value, error) {
	return bytesSearchGo(r, args, "rindex", true, true)
}

func bytearrayRindexGo(r *Runtime, args []Value) (Value, error) { return bytesRindexGo(r, args) }

func bytearrayCountGo(r *Runtime, args []Value) (Value, error) { return bytesCountGo(r, args) }

func bytesStartswithGo(r *Runtime, args []Value) (Value, error) {
	return bytesAffixGo(r, args, "startswith", false)
}

func bytearrayStartswithGo(r *Runtime, args []Value) (Value, error) {
	return bytesStartswithGo(r, args)
}

func bytesEndswithGo(r *Runtime, args []Value) (Value, error) {
	return bytesAffixGo(r, args, "endswith", true)
}

func bytearrayEndswithGo(r *Runtime, args []Value) (Value, error) { return bytesEndswithGo(r, args) }

func bytesIsdigitGo(r *Runtime, args []Value) (Value, error) {
	return bytesPredGo(r, args, "isdigit", isDigitByte)
}

func bytearrayIsdigitGo(r *Runtime, args []Value) (Value, error) { return bytesIsdigitGo(r, args) }

func bytesIsalphaGo(r *Runtime, args []Value) (Value, error) {
	return bytesPredGo(r, args, "isalpha", isAlphaByte)
}

func bytearrayIsalphaGo(r *Runtime, args []Value) (Value, error) { return bytesIsalphaGo(r, args) }

func bytesIsalnumGo(r *Runtime, args []Value) (Value, error) {
	return bytesPredGo(r, args, "isalnum", func(c byte) bool { return isAlphaByte(c) || isDigitByte(c) })
}

func bytearrayIsalnumGo(r *Runtime, args []Value) (Value, error) { return bytesIsalnumGo(r, args) }

func bytesIsspaceGo(r *Runtime, args []Value) (Value, error) {
	return bytesPredGo(r, args, "isspace", bytesSpace)
}

func bytearrayIsspaceGo(r *Runtime, args []Value) (Value, error) { return bytesIsspaceGo(r, args) }

func bytesIslowerGo(r *Runtime, args []Value) (Value, error) {
	return bytesCasedGo(r, args, "islower", isLowerByte, isUpperByte)
}

func bytearrayIslowerGo(r *Runtime, args []Value) (Value, error) { return bytesIslowerGo(r, args) }

func bytesIsupperGo(r *Runtime, args []Value) (Value, error) {
	return bytesCasedGo(r, args, "isupper", isUpperByte, isLowerByte)
}

func bytearrayIsupperGo(r *Runtime, args []Value) (Value, error) { return bytesIsupperGo(r, args) }

func bytesMapBy(r *Runtime, args []Value, name string, f func(byte) byte) (Value, error) {
	if err := arity(name, args[1:], 0, 0); err != nil {
		return Value{}, err
	}
	return r.newBytesKind(args[0].Kind, bytesMap(r.bytesOf(args[0]), f))
}

func bytesStripBy(r *Runtime, args []Value, name string, left, right bool) (Value, error) {
	if err := arity(name, args[1:], 0, 1); err != nil {
		return Value{}, err
	}
	s := r.bytesOf(args[0])
	in := bytesSpace
	if len(args) == 2 && args[1].Kind != model.KNone {
		chars, err := r.bytesArg(args[1])
		if err != nil {
			return Value{}, err
		}
		in = func(c byte) bool { return strings.IndexByte(chars, c) >= 0 }
	}
	lo, hi := 0, len(s)
	for left && lo < hi && in(s[lo]) {
		lo++
	}
	for right && hi > lo && in(s[hi-1]) {
		hi--
	}
	return r.newBytesKind(args[0].Kind, s[lo:hi])
}

func bytesJustBy(r *Runtime, args []Value, name string, place func(s string, n int, fill byte) string) (Value, error) {
	if err := arity(name, args[1:], 1, 2); err != nil {
		return Value{}, err
	}
	w, err := r.clinicSsize(args[1])
	if err != nil {
		return Value{}, err
	}
	fill := byte(' ')
	if len(args) == 3 {
		if fill, err = r.fillByte(args[2], name); err != nil {
			return Value{}, err
		}
	}
	s := r.bytesOf(args[0])
	n := w - len(s)
	if n <= 0 {
		return r.newBytesKind(args[0].Kind, s)
	}
	if err := r.sizeLimit(int64(w)); err != nil {
		return Value{}, err
	}
	return r.newBytesKind(args[0].Kind, place(s, n, fill))
}

func bytesRep(n int, c byte) string { return strings.Repeat(string([]byte{c}), n) }

func upperByte(c byte) byte {
	if isLowerByte(c) {
		return c - 32
	}
	return c
}

func lowerByte(c byte) byte {
	if isUpperByte(c) {
		return c + 32
	}
	return c
}

func swapcaseByte(c byte) byte {
	switch {
	case isLowerByte(c):
		return c - 32
	case isUpperByte(c):
		return c + 32
	}
	return c
}

// byteArrayGo runs a bytearray mutator: fn takes the receiver's reference and bytes, and the
// arguments after it.
func byteArrayGo(r *Runtime, args []Value, name string, lo, hi int, fn func(r *Runtime, ref mem.Ref, s string, args []Value) (Value, error)) (Value, error) {
	if err := arity(name, args[1:], lo, hi); err != nil {
		return Value{}, err
	}
	return fn(r, mem.Ref(args[0].Payload), r.bytesOf(args[0]), args[1:])
}

func bytearrayAppendGo(r *Runtime, args []Value) (Value, error) {
	return byteArrayGo(r, args, "append", 1, 1, func(r *Runtime, ref mem.Ref, s string, args []Value) (Value, error) {
		b, err := r.byteValue(args[0])
		if err != nil {
			return Value{}, err
		}
		return None, r.baStore(ref, s+string([]byte{b}))
	})
}

func bytearrayExtendGo(r *Runtime, args []Value) (Value, error) {
	return byteArrayGo(r, args, "extend", 1, 1, func(r *Runtime, ref mem.Ref, s string, args []Value) (Value, error) {
		more, err := r.extendFrom(args[0])
		if err != nil {
			return Value{}, err
		}
		return None, r.baStore(ref, s+more)
	})
}

func bytearrayPopGo(r *Runtime, args []Value) (Value, error) {
	return byteArrayGo(r, args, "pop", 0, 1, func(r *Runtime, ref mem.Ref, s string, args []Value) (Value, error) {
		i, err := r.popIndex(args, len(s), "pop from empty bytearray")
		if err != nil {
			return Value{}, err
		}
		return Int(int64(s[i])), r.baStore(ref, s[:i]+s[i+1:])
	})
}

func bytearrayInsertGo(r *Runtime, args []Value) (Value, error) {
	return byteArrayGo(r, args, "insert", 2, 2, func(r *Runtime, ref mem.Ref, s string, args []Value) (Value, error) {
		at, err := r.clinicSsize(args[0])
		if err != nil {
			return Value{}, err
		}
		b, err := r.byteValue(args[1])
		if err != nil {
			return Value{}, err
		}
		i := int64(at)
		if i < 0 {
			i = max(i+int64(len(s)), 0)
		}
		i = min(i, int64(len(s)))
		return None, r.baStore(ref, s[:i]+string([]byte{b})+s[i:])
	})
}

func bytearrayRemoveGo(r *Runtime, args []Value) (Value, error) {
	return byteArrayGo(r, args, "remove", 1, 1, func(r *Runtime, ref mem.Ref, s string, args []Value) (Value, error) {
		b, err := r.byteValue(args[0])
		if err != nil {
			return Value{}, err
		}
		i := strings.IndexByte(s, b)
		if i < 0 {
			return Value{}, raise("ValueError", "value not found in bytearray")
		}
		return None, r.baStore(ref, s[:i]+s[i+1:])
	})
}

func bytearrayClearGo(r *Runtime, args []Value) (Value, error) {
	return byteArrayGo(r, args, "clear", 0, 0, func(r *Runtime, ref mem.Ref, s string, args []Value) (Value, error) {
		return None, r.baStore(ref, "")
	})
}

func bytearrayReverseGo(r *Runtime, args []Value) (Value, error) {
	return byteArrayGo(r, args, "reverse", 0, 0, func(r *Runtime, ref mem.Ref, s string, args []Value) (Value, error) {
		b := []byte(s)
		for i, j := 0, len(b)-1; i < j; i, j = i+1, j-1 {
			b[i], b[j] = b[j], b[i]
		}
		return None, r.baStore(ref, string(b))
	})
}

func bytearrayCopyGo(r *Runtime, args []Value) (Value, error) {
	return byteArrayGo(r, args, "copy", 0, 0, func(r *Runtime, ref mem.Ref, s string, args []Value) (Value, error) {
		return r.newByteArray(s)
	})
}

func bytesUpperGo(r *Runtime, args []Value) (Value, error) {
	return bytesMapBy(r, args, "upper", upperByte)
}

func bytearrayUpperGo(r *Runtime, args []Value) (Value, error) { return bytesUpperGo(r, args) }

func bytesLowerGo(r *Runtime, args []Value) (Value, error) {
	return bytesMapBy(r, args, "lower", lowerByte)
}

func bytearrayLowerGo(r *Runtime, args []Value) (Value, error) { return bytesLowerGo(r, args) }

func bytesSwapcaseGo(r *Runtime, args []Value) (Value, error) {
	return bytesMapBy(r, args, "swapcase", swapcaseByte)
}

func bytearraySwapcaseGo(r *Runtime, args []Value) (Value, error) { return bytesSwapcaseGo(r, args) }

func bytesStripGo(r *Runtime, args []Value) (Value, error) {
	return bytesStripBy(r, args, "strip", true, true)
}

func bytearrayStripGo(r *Runtime, args []Value) (Value, error) { return bytesStripGo(r, args) }

func bytesLstripGo(r *Runtime, args []Value) (Value, error) {
	return bytesStripBy(r, args, "lstrip", true, false)
}

func bytearrayLstripGo(r *Runtime, args []Value) (Value, error) { return bytesLstripGo(r, args) }

func bytesRstripGo(r *Runtime, args []Value) (Value, error) {
	return bytesStripBy(r, args, "rstrip", false, true)
}

func bytearrayRstripGo(r *Runtime, args []Value) (Value, error) { return bytesRstripGo(r, args) }

func bytesLjustGo(r *Runtime, args []Value) (Value, error) {
	return bytesJustBy(r, args, "ljust", func(s string, n int, c byte) string { return s + bytesRep(n, c) })
}

func bytearrayLjustGo(r *Runtime, args []Value) (Value, error) { return bytesLjustGo(r, args) }

func bytesRjustGo(r *Runtime, args []Value) (Value, error) {
	return bytesJustBy(r, args, "rjust", func(s string, n int, c byte) string { return bytesRep(n, c) + s })
}

func bytearrayRjustGo(r *Runtime, args []Value) (Value, error) { return bytesRjustGo(r, args) }

func bytesCenterGo(r *Runtime, args []Value) (Value, error) {
	return bytesJustBy(r, args, "center", func(s string, n int, c byte) string {
		left := n/2 + n&(len(s)+n)&1
		return bytesRep(left, c) + s + bytesRep(n-left, c)
	})
}

func bytearrayCenterGo(r *Runtime, args []Value) (Value, error) { return bytesCenterGo(r, args) }

func bytesJoinGo(r *Runtime, args []Value) (Value, error) {
	if err := arity("join", args[1:], 1, 1); err != nil {
		return Value{}, err
	}
	xs, err := r.joinItems(args[1])
	if err != nil {
		return Value{}, err
	}
	parts := make([]string, len(xs))
	for i, x := range xs {
		if !isBytesLike(x) && x.Kind != model.KMemView && !r.isBuffer(x) {
			return Value{}, raise("TypeError", "sequence item %d: expected a bytes-like object, %s found", i, r.typeName(x))
		}
		if parts[i], err = r.bytesArg(x); err != nil {
			return Value{}, err
		}
	}
	return r.newBytesKind(args[0].Kind, strings.Join(parts, r.bytesOf(args[0])))
}

func bytesReplaceGo(r *Runtime, args []Value) (Value, error) {
	if err := arity("replace", args[1:], 2, 3); err != nil {
		return Value{}, err
	}
	old, err := r.bytesArg(args[1])
	if err != nil {
		return Value{}, err
	}
	with, err := r.bytesArg(args[2])
	if err != nil {
		return Value{}, err
	}
	n := -1
	if len(args) == 4 {
		if n, err = r.clinicSsize(args[3]); err != nil {
			return Value{}, err
		}
	}
	s := r.bytesOf(args[0])
	if k := strings.Count(s, old); len(with) > len(old) && k > 0 {
		if n >= 0 {
			k = min(k, n)
		}
		if err := r.sizeLimit(int64(len(s)) + int64(k)*int64(len(with)-len(old))); err != nil {
			return Value{}, err
		}
	}
	if old == "" {
		return r.newBytesKind(args[0].Kind, replaceEmpty(s, with, n))
	}
	return r.newBytesKind(args[0].Kind, strings.Replace(s, old, with, n))
}

// replaceEmpty is s with with inserted before each of its first n bytes, and after the last when n
// allows (all when negative): strings.Replace of an empty old inserts between code points.
func replaceEmpty(s, with string, n int) string {
	var b strings.Builder
	for i := 0; i <= len(s); i++ {
		if n < 0 || i < n {
			b.WriteString(with)
		}
		if i < len(s) {
			b.WriteByte(s[i])
		}
	}
	return b.String()
}

func bytesZfillGo(r *Runtime, args []Value) (Value, error) {
	if err := arity("zfill", args[1:], 1, 1); err != nil {
		return Value{}, err
	}
	w, err := r.clinicSsize(args[1])
	if err != nil {
		return Value{}, err
	}
	s := r.bytesOf(args[0])
	if w <= len(s) {
		return r.newBytesKind(args[0].Kind, s)
	}
	if err := r.sizeLimit(int64(w)); err != nil {
		return Value{}, err
	}
	fill := strings.Repeat("0", w-len(s))
	if s != "" && (s[0] == '+' || s[0] == '-') {
		return r.newBytesKind(args[0].Kind, s[:1]+fill+s[1:])
	}
	return r.newBytesKind(args[0].Kind, fill+s)
}

func bytesRemoveAffixGo(r *Runtime, args []Value, name string, suffix bool) (Value, error) {
	if err := arity(name, args[1:], 1, 1); err != nil {
		return Value{}, err
	}
	p, err := r.bytesArg(args[1])
	if err != nil {
		return Value{}, err
	}
	s := r.bytesOf(args[0])
	if suffix && p != "" {
		s = strings.TrimSuffix(s, p)
	} else if !suffix {
		s = strings.TrimPrefix(s, p)
	}
	return r.newBytesKind(args[0].Kind, s)
}

func bytesIsasciiGo(r *Runtime, args []Value) (Value, error) {
	if err := arity("isascii", args[1:], 0, 0); err != nil {
		return Value{}, err
	}
	s := r.bytesOf(args[0])
	for i := 0; i < len(s); i++ {
		if s[i] >= 0x80 {
			return Bool(false), nil
		}
	}
	return Bool(true), nil
}

func bytesIstitleGo(r *Runtime, args []Value) (Value, error) {
	if err := arity("istitle", args[1:], 0, 0); err != nil {
		return Value{}, err
	}
	s := r.bytesOf(args[0])
	cased, prevCased := false, false
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case isUpperByte(c):
			if prevCased {
				return Bool(false), nil
			}
			prevCased, cased = true, true
		case isLowerByte(c):
			if !prevCased {
				return Bool(false), nil
			}
			prevCased, cased = true, true
		default:
			prevCased = false
		}
	}
	return Bool(cased), nil
}

func bytesCapitalizeGo(r *Runtime, args []Value) (Value, error) {
	if err := arity("capitalize", args[1:], 0, 0); err != nil {
		return Value{}, err
	}
	b := []byte(r.bytesOf(args[0]))
	for i, c := range b {
		if i == 0 && isLowerByte(c) {
			b[i] = c - 32
		} else if i > 0 && isUpperByte(c) {
			b[i] = c + 32
		}
	}
	return r.newBytesKind(args[0].Kind, string(b))
}

func bytesTitleGo(r *Runtime, args []Value) (Value, error) {
	if err := arity("title", args[1:], 0, 0); err != nil {
		return Value{}, err
	}
	b := []byte(r.bytesOf(args[0]))
	prevCased := false
	for i, c := range b {
		switch {
		case isLowerByte(c):
			if !prevCased {
				b[i] = c - 32
			}
			prevCased = true
		case isUpperByte(c):
			if prevCased {
				b[i] = c + 32
			}
			prevCased = true
		default:
			prevCased = false
		}
	}
	return r.newBytesKind(args[0].Kind, string(b))
}

func bytesRemoveprefixGo(r *Runtime, args []Value) (Value, error) {
	return bytesRemoveAffixGo(r, args, "removeprefix", false)
}

func bytesRemovesuffixGo(r *Runtime, args []Value) (Value, error) {
	return bytesRemoveAffixGo(r, args, "removesuffix", true)
}

func bytearrayJoinGo(r *Runtime, args []Value) (Value, error) { return bytesJoinGo(r, args) }

func bytearrayReplaceGo(r *Runtime, args []Value) (Value, error) { return bytesReplaceGo(r, args) }

func bytearrayZfillGo(r *Runtime, args []Value) (Value, error) { return bytesZfillGo(r, args) }

func bytearrayRemoveprefixGo(r *Runtime, args []Value) (Value, error) {
	return bytesRemoveprefixGo(r, args)
}

func bytearrayRemovesuffixGo(r *Runtime, args []Value) (Value, error) {
	return bytesRemovesuffixGo(r, args)
}

func bytearrayIsasciiGo(r *Runtime, args []Value) (Value, error) { return bytesIsasciiGo(r, args) }

func bytearrayIstitleGo(r *Runtime, args []Value) (Value, error) { return bytesIstitleGo(r, args) }

func bytearrayCapitalizeGo(r *Runtime, args []Value) (Value, error) {
	return bytesCapitalizeGo(r, args)
}

func bytearrayTitleGo(r *Runtime, args []Value) (Value, error) { return bytesTitleGo(r, args) }

func bytesTranslateGo(r *Runtime, args []Value) (Value, error) {
	if err := arity("translate", args[1:], 1, 2); err != nil {
		return Value{}, err
	}
	table := ""
	if args[1].Kind != model.KNone {
		t, err := r.bytesArg(args[1])
		if err != nil {
			return Value{}, err
		}
		if len(t) != 256 {
			return Value{}, raise("ValueError", "translation table must be 256 characters long")
		}
		table = t
	}
	del := ""
	if len(args) == 3 {
		d, err := r.bytesArg(args[2])
		if err != nil {
			return Value{}, err
		}
		del = d
	}
	src := r.bytesOf(args[0])
	out := make([]byte, 0, len(src))
	for i := 0; i < len(src); i++ {
		c := src[i]
		if strings.IndexByte(del, c) >= 0 {
			continue
		}
		if table != "" {
			c = table[c]
		}
		out = append(out, c)
	}
	return r.newBytesKind(args[0].Kind, string(out))
}

func bytearrayTranslateGo(r *Runtime, args []Value) (Value, error) { return bytesTranslateGo(r, args) }

func bytesSplitGo(r *Runtime, args []Value) (Value, error) {
	return bytesSplitAt(r, args, "split", false)
}
func bytearraySplitGo(r *Runtime, args []Value) (Value, error) {
	return bytesSplitAt(r, args, "split", false)
}
func bytesRsplitGo(r *Runtime, args []Value) (Value, error) {
	return bytesSplitAt(r, args, "rsplit", true)
}
func bytearrayRsplitGo(r *Runtime, args []Value) (Value, error) {
	return bytesSplitAt(r, args, "rsplit", true)
}

// bytesSplitAt is split or rsplit, whose keywords not given arrive as unbound arguments.
func bytesSplitAt(r *Runtime, args []Value, name string, last bool) (Value, error) {
	if err := arity(name, args[1:], 0, 2); err != nil {
		return Value{}, err
	}
	sep, maxsplit := None, Int(-1)
	if len(args) > 1 && args[1].Kind != model.KUnbound {
		sep = args[1]
	}
	if len(args) > 2 && args[2].Kind != model.KUnbound {
		maxsplit = args[2]
	}
	n, err := r.clinicSsize(maxsplit)
	if err != nil {
		return Value{}, err
	}
	s := r.bytesOf(args[0])
	var parts []string
	switch {
	case sep.Kind == model.KNone && last:
		parts = rsplit(s, "", bytesSpaceRune, n)
	case sep.Kind == model.KNone:
		parts = bytesSplit(s, n)
	default:
		sp, err := r.bytesArg(sep)
		if err != nil {
			return Value{}, err
		}
		if sp == "" {
			return Value{}, raise("ValueError", "empty separator")
		}
		switch {
		case last:
			parts = rsplit(s, sp, nil, n)
		case n < 0:
			parts = strings.Split(s, sp)
		default:
			parts = strings.SplitN(s, sp, n+1)
		}
	}
	out := make([]Value, len(parts))
	for i, p := range parts {
		if out[i], err = r.newBytesKind(args[0].Kind, p); err != nil {
			return Value{}, err
		}
	}
	return r.newList(out)
}

func bytesPartitionGo(r *Runtime, args []Value) (Value, error) {
	return partitionAt(r, args, "partition", false)
}
func bytearrayPartitionGo(r *Runtime, args []Value) (Value, error) {
	return partitionAt(r, args, "partition", false)
}
func bytesRpartitionGo(r *Runtime, args []Value) (Value, error) {
	return partitionAt(r, args, "rpartition", true)
}
func bytearrayRpartitionGo(r *Runtime, args []Value) (Value, error) {
	return partitionAt(r, args, "rpartition", true)
}

func partitionAt(r *Runtime, args []Value, name string, last bool) (Value, error) {
	if err := arity(name, args[1:], 1, 1); err != nil {
		return Value{}, err
	}
	return r.bytesPartition(args[0], args[1], last)
}

func bytesExpandtabsGo(r *Runtime, args []Value) (Value, error)     { return expandtabsAt(r, args) }
func bytearrayExpandtabsGo(r *Runtime, args []Value) (Value, error) { return expandtabsAt(r, args) }

func expandtabsAt(r *Runtime, args []Value) (Value, error) {
	if err := arity("expandtabs", args[1:], 0, 1); err != nil {
		return Value{}, err
	}
	tab := 8
	if len(args) > 1 && args[1].Kind != model.KUnbound {
		var err error
		if tab, err = r.clinicInt(args[1]); err != nil {
			return Value{}, err
		}
	}
	s := r.bytesOf(args[0])
	var b strings.Builder
	col := 0
	for i := 0; i < len(s); i++ {
		switch c := s[i]; c {
		case '\t':
			if tab > 0 {
				n := tab - col%tab
				if err := r.sizeLimit(int64(b.Len()) + int64(n)); err != nil {
					return Value{}, err
				}
				b.WriteString(strings.Repeat(" ", n))
				col += n
			}
		case '\n', '\r':
			b.WriteByte(c)
			col = 0
		default:
			b.WriteByte(c)
			col++
		}
	}
	return r.newBytesKind(args[0].Kind, b.String())
}

func bytesSplitlinesGo(r *Runtime, args []Value) (Value, error)     { return splitlinesAt(r, args) }
func bytearraySplitlinesGo(r *Runtime, args []Value) (Value, error) { return splitlinesAt(r, args) }

func splitlinesAt(r *Runtime, args []Value) (Value, error) {
	if err := arity("splitlines", args[1:], 0, 1); err != nil {
		return Value{}, err
	}
	keep := false
	if len(args) > 1 && args[1].Kind != model.KUnbound {
		t, err := r.truth(args[1])
		if err != nil {
			return Value{}, err
		}
		keep = t
	}
	s := r.bytesOf(args[0])
	var out []Value
	for i := 0; i < len(s); {
		j := i
		for j < len(s) && s[j] != '\n' && s[j] != '\r' {
			j++
		}
		eol := j
		if j < len(s) {
			if s[j] == '\r' && j+1 < len(s) && s[j+1] == '\n' {
				j += 2
			} else {
				j++
			}
		}
		end := eol
		if keep {
			end = j
		}
		v, err := r.newBytesKind(args[0].Kind, s[i:end])
		if err != nil {
			return Value{}, err
		}
		out = append(out, v)
		r.hold(v)
		i = j
	}
	return r.newList(out)
}

func bytesDecodeGo(r *Runtime, args []Value) (Value, error)     { return r.decodeBytes(args) }
func bytearrayDecodeGo(r *Runtime, args []Value) (Value, error) { return r.decodeBytes(args) }
