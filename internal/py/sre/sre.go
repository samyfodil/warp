// Package sre is CPython's regular expression engine (Modules/_sre/sre.c and sre_lib.h, SRE 2.2.2,
// Copyright (c) 1997-2001 by Secret Labs AB), ported to Go: it runs the code re's compiler makes over
// a byte or code point string. The matcher keeps its backtracking state in explicit stacks, as
// sre_lib.h does, so a pattern cannot exhaust the goroutine stack; its memory is bounded by the
// caller's limit.
package sre

import (
	"errors"

	"github.com/samyfodil/warp/internal/unicodedb"
)

// Magic is SRE_MAGIC, which re's compiler checks against _sre.MAGIC.
const Magic = 20221023

// MaxRepeat and MaxGroups are SRE_MAXREPEAT and SRE_MAXGROUPS on a 64-bit build.
const (
	MaxRepeat = 0xFFFFFFFF
	MaxGroups = 0x7FFFFFFF / 2
)

const (
	opFailure = iota
	opSuccess
	opAny
	opAnyAll
	opAssert
	opAssertNot
	opAt
	opBranch
	opCategory
	opCharset
	opBigCharset
	opGroupref
	opGrouprefExists
	opIn
	opInfo
	opJump
	opLiteral
	opMark
	opMaxUntil
	opMinUntil
	opNotLiteral
	opNegate
	opRange
	opRepeat
	opRepeatOne
	opSubpattern
	opMinRepeatOne
	opAtomicGroup
	opPossessiveRepeat
	opPossessiveRepeatOne
	opGrouprefIgnore
	opInIgnore
	opLiteralIgnore
	opNotLiteralIgnore
	opGrouprefLocIgnore
	opInLocIgnore
	opLiteralLocIgnore
	opNotLiteralLocIgnore
	opGrouprefUniIgnore
	opInUniIgnore
	opLiteralUniIgnore
	opNotLiteralUniIgnore
	opRangeUniIgnore
)

const (
	atBeginning = iota
	atBeginningLine
	atBeginningString
	atBoundary
	atNonBoundary
	atEnd
	atEndLine
	atEndString
	atLocBoundary
	atLocNonBoundary
	atUniBoundary
	atUniNonBoundary
)

const (
	catDigit = iota
	catNotDigit
	catSpace
	catNotSpace
	catWord
	catNotWord
	catLinebreak
	catNotLinebreak
	catLocWord
	catLocNotWord
	catUniDigit
	catUniNotDigit
	catUniSpace
	catUniNotSpace
	catUniWord
	catUniNotWord
	catUniLinebreak
	catUniNotLinebreak
)

const (
	infoPrefix  = 1
	infoLiteral = 2
	infoCharset = 4
)

// The errors a match can stop with, as sre.c's negative statuses.
var (
	ErrIllegal     = errors.New("internal error in regular expression engine")
	ErrMemory      = errors.New("out of memory")
	ErrInterrupted = errors.New("interrupted")
)

// Character predicates (sre.c's SRE_IS_* and the case helpers).

func asciiDigit(c uint32) bool { return c >= '0' && c <= '9' }
func asciiSpace(c uint32) bool { return c == ' ' || c >= '\t' && c <= '\r' }
func asciiAlnum(c uint32) bool {
	return c >= '0' && c <= '9' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z'
}
func isWord(c uint32) bool      { return c <= 'z' && (asciiAlnum(c) || c == '_') }
func isLinebreak(c uint32) bool { return c == '\n' }

// The C locale's: the engine runs under it, as warp sets no other LC_CTYPE.
func locWord(c uint32) bool { return c < 256 && (asciiAlnum(c) || c == '_') }
func lowerLocale(c uint32) uint32 {
	if c >= 'A' && c <= 'Z' {
		return c + 32
	}
	return c
}
func upperLocale(c uint32) uint32 {
	if c >= 'a' && c <= 'z' {
		return c - 32
	}
	return c
}

func lowerASCII(c uint32) uint32 {
	if c >= 'A' && c <= 'Z' {
		return c + 32
	}
	return c
}

func uniWord(c uint32) bool        { return unicodedb.IsAlnum(rune(c)) || c == '_' }
func lowerUnicode(c uint32) uint32 { return uint32(unicodedb.ToLower(rune(c))) }
func upperUnicode(c uint32) uint32 { return uint32(unicodedb.ToUpper(rune(c))) }

// LowerASCII, LowerUnicode, IsCasedASCII and IsCasedUnicode are _sre's module functions.
func LowerASCII(c uint32) uint32   { return lowerASCII(c) }
func LowerUnicode(c uint32) uint32 { return lowerUnicode(c) }
func IsCasedASCII(c uint32) bool {
	return c < 128 && (c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z')
}
func IsCasedUnicode(c uint32) bool { return c != lowerUnicode(c) || c != upperUnicode(c) }

func category(cat, c uint32) bool {
	switch cat {
	case catDigit:
		return asciiDigit(c)
	case catNotDigit:
		return !asciiDigit(c)
	case catSpace:
		return asciiSpace(c)
	case catNotSpace:
		return !asciiSpace(c)
	case catWord:
		return isWord(c)
	case catNotWord:
		return !isWord(c)
	case catLinebreak:
		return isLinebreak(c)
	case catNotLinebreak:
		return !isLinebreak(c)
	case catLocWord:
		return locWord(c)
	case catLocNotWord:
		return !locWord(c)
	case catUniDigit:
		return unicodedb.IsDecimal(rune(c))
	case catUniNotDigit:
		return !unicodedb.IsDecimal(rune(c))
	case catUniSpace:
		return unicodedb.IsSpace(rune(c))
	case catUniNotSpace:
		return !unicodedb.IsSpace(rune(c))
	case catUniWord:
		return uniWord(c)
	case catUniNotWord:
		return !uniWord(c)
	case catUniLinebreak:
		return unicodedb.IsLinebreak(rune(c))
	case catUniNotLinebreak:
		return !unicodedb.IsLinebreak(rune(c))
	}
	return false
}

func charLocIgnore(pattern, c uint32) bool {
	return c == pattern || lowerLocale(c) == pattern || upperLocale(c) == pattern
}

// charset reports whether c is in the set at code[i:].
func charset(code []uint32, i int, c uint32) bool {
	ok := true
	for {
		op := code[i]
		i++
		switch op {
		case opFailure:
			return !ok
		case opLiteral:
			if c == code[i] {
				return ok
			}
			i++
		case opCategory:
			if category(code[i], c) {
				return ok
			}
			i++
		case opCharset:
			if c < 256 && code[i+int(c/32)]&(1<<(c&31)) != 0 {
				return ok
			}
			i += 256 / 32
		case opRange:
			if code[i] <= c && c <= code[i+1] {
				return ok
			}
			i += 2
		case opRangeUniIgnore:
			if code[i] <= c && c <= code[i+1] {
				return ok
			}
			if u := upperUnicode(c); code[i] <= u && u <= code[i+1] {
				return ok
			}
			i += 2
		case opNegate:
			ok = !ok
		case opBigCharset:
			// <BIGCHARSET> <blockcount> <256 block indices, as bytes> <blocks>
			count := int(code[i])
			i++
			block := -1
			if c < 0x10000 {
				k := int(c >> 8)
				block = int(code[i+k/4]>>(8*(k%4))) & 0xff
			}
			i += 256 / 4
			if block >= 0 && code[i+(block*256+int(c&255))/32]&(1<<(c&31)) != 0 {
				return ok
			}
			i += count * (256 / 32)
		default:
			return false
		}
	}
}

func charsetLocIgnore(code []uint32, i int, c uint32) bool {
	lo := lowerLocale(c)
	if charset(code, i, lo) {
		return true
	}
	up := upperLocale(c)
	return up != lo && charset(code, i, up)
}
