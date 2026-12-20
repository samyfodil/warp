package regexp2

import (
	"unicode"
	"unicode/utf16"

	"github.com/samyfodil/warp/internal/regexp2/syntax"
	"github.com/samyfodil/warp/internal/wtf8"
)

// SyntaxError is an ECMAScript pattern's early error, with the text V8's RegExpError gives it.
type SyntaxError struct{ Msg string }

func (e *SyntaxError) Error() string { return e.Msg }

// V8's RegExpError texts.
const (
	errUnterminatedGroup             = "Unterminated group"
	errUnmatchedParen                = "Unmatched ')'"
	errEscapeAtEndOfPattern          = "\\ at end of pattern"
	errInvalidPropertyName           = "Invalid property name"
	errInvalidEscape                 = "Invalid escape"
	errInvalidDecimalEscape          = "Invalid decimal escape"
	errInvalidUnicodeEscape          = "Invalid Unicode escape"
	errNothingToRepeat               = "Nothing to repeat"
	errLoneQuantifierBrackets        = "Lone quantifier brackets"
	errRangeOutOfOrder               = "numbers out of order in {} quantifier"
	errIncompleteQuantifier          = "Incomplete quantifier"
	errInvalidQuantifier             = "Invalid quantifier"
	errInvalidGroup                  = "Invalid group"
	errMultipleFlagDashes            = "Multiple dashes in flag group"
	errRepeatedFlag                  = "Repeated flag in flag group"
	errInvalidFlagGroup              = "Invalid flag group"
	errTooManyCaptures               = "Too many captures"
	errInvalidCaptureGroupName       = "Invalid capture group name"
	errDuplicateCaptureGroupName     = "Duplicate capture group name"
	errInvalidNamedReference         = "Invalid named reference"
	errInvalidNamedCaptureReferenced = "Invalid named capture referenced"
	errInvalidClassPropertyName      = "Invalid property name in character class"
	errInvalidCharacterClass         = "Invalid character class"
	errUnterminatedCharacterClass    = "Unterminated character class"
	errOutOfOrderCharacterClass      = "Range out of order in character class"
	errInvalidClassSetOperation      = "Invalid set operation in character class"
	errInvalidCharacterInClass       = "Invalid character in character class"
	errNegatedClassWithStrings       = "Negated character class may contain strings"
)

// Without is a set of the pattern syntax of language features an engine can be without, as V8 is
// without the feature its flag turns off.
type Without uint8

const (
	// WithoutModifiers is V8 without --js-regexp-modifiers: (?ims-ims:...) is an invalid group.
	WithoutModifiers Without = 1 << iota
	// WithoutDuplicateNamedGroups is V8 without --js-regexp-duplicate-named-groups: no two captures
	// share a name, in different alternatives either.
	WithoutDuplicateNamedGroups
)

// ValidateECMAScript reports the first early error of an ECMAScript pattern as V8's RegExpParser
// finds it — reading left to right, in the grammar unicode (u) or unicodeSets (v) selects, without
// the syntax without names — with V8's text. Both the RegExp constructor and the parser's check of a
// literal run it, so the two cannot disagree.
func ValidateECMAScript(source string, unicode, unicodeSets bool, without Without) (err error) {
	c := &checker{s: patternUnits(source, unicode || unicodeSets), unicode: unicode || unicodeSets, sets: unicodeSets,
		without: without}
	defer func() {
		if r := recover(); r != nil {
			e, ok := r.(*SyntaxError)
			if !ok {
				panic(r)
			}
			err = e
		}
	}()
	c.disjunction()
	c.resolveNamedReferences()
	return nil
}

// patternUnits is source as V8's parser reads it: code points under u or v, UTF-16 code units
// otherwise, a lone surrogate being one unit either way.
func patternUnits(source string, unicodeMode bool) []rune {
	out := make([]rune, 0, len(source))
	for i := 0; i < len(source); {
		r, w := wtf8.DecodeRuneInString(source[i:])
		i += w
		switch {
		case !unicodeMode && r > 0xFFFF:
			a, b := utf16.EncodeRune(r)
			out = append(out, a, b)
		case unicodeMode && isTrail(r) && len(out) > 0 && isLead(out[len(out)-1]):
			out[len(out)-1] = utf16.DecodeRune(out[len(out)-1], r)
		default:
			out = append(out, r)
		}
	}
	return out
}

const (
	endMarker   rune = -1
	maxCaptures      = 1 << 16
	infinity         = 1<<31 - 1
)

type groupKind uint8

const (
	capturing groupKind = iota
	grouping
	lookahead
	lookbehind
)

// alternative is one level of a group's place: the disjunction (the pattern's, 0, or a group's) and
// which of its alternatives.
type alternative struct{ disjunction, index int }

type openGroup struct {
	kind groupKind
	name string        // a named capture's
	path []alternative // where a named capture is
}

type namedCapture struct {
	name string
	path []alternative
}

// checker is V8's RegExpParser reduced to its errors.
type checker struct {
	s             []rune
	pos           int
	unicode, sets bool
	without       Without

	capturesStarted int
	captureCount    int // every capture in the pattern, once scanned
	scanned         bool
	hasNamed        bool
	disjunctions    int
	named           []namedCapture
	refs            []string
}

func (c *checker) at(i int) rune {
	if i < len(c.s) {
		return c.s[i]
	}
	return endMarker
}

func (c *checker) cur() rune       { return c.at(c.pos) }
func (c *checker) next() rune      { return c.at(c.pos + 1) }
func (c *checker) advance(n int)   { c.pos += n }
func (c *checker) fail(msg string) { panic(&SyntaxError{Msg: msg}) }

func (c *checker) disjunction() {
	var groups []openGroup
	path := []alternative{{}}
	for {
		quantifiable := true
		switch c.cur() {
		case endMarker:
			if len(groups) > 0 {
				c.fail(errUnterminatedGroup)
			}
			return
		case ')':
			if len(groups) == 0 {
				c.fail(errUnmatchedParen)
			}
			c.advance(1)
			g := groups[len(groups)-1]
			groups, path = groups[:len(groups)-1], path[:len(path)-1]
			if g.name != "" {
				c.createNamedCapture(g)
			}
			quantifiable = g.kind != lookbehind && !(g.kind == lookahead && c.unicode)
		case '|':
			c.advance(1)
			path[len(path)-1].index++
			continue
		case '*', '+', '?':
			c.fail(errNothingToRepeat)
		case '^', '$':
			c.advance(1)
			continue
		case '(':
			groups = append(groups, c.openParenthesis(path))
			c.disjunctions++
			path = append(path, alternative{disjunction: c.disjunctions})
			continue
		case '[':
			c.characterClass()
		case '\\':
			if !c.atomEscape() {
				continue
			}
		case '{':
			if _, _, ok := c.intervalQuantifier(); ok {
				c.fail(errNothingToRepeat)
			}
			fallthrough
		case '}', ']':
			if c.unicode {
				c.fail(errLoneQuantifierBrackets)
			}
			c.advance(1)
		default:
			c.advance(1)
		}
		c.quantifier(quantifiable)
	}
}

// quantifier reads the quantifier, if any, after an atom.
func (c *checker) quantifier(quantifiable bool) {
	switch c.cur() {
	case '*', '+', '?':
		c.advance(1)
	case '{':
		min, max, ok := c.intervalQuantifier()
		if !ok {
			if c.unicode {
				c.fail(errIncompleteQuantifier)
			}
			return
		}
		if max < min {
			c.fail(errRangeOutOfOrder)
		}
	default:
		return
	}
	if c.cur() == '?' {
		c.advance(1)
	}
	if !quantifiable {
		c.fail(errInvalidQuantifier)
	}
}

// intervalQuantifier reads {n}, {n,} or {n,m}, a count past the largest int clamped to it; when
// there is none it leaves the position alone.
func (c *checker) intervalQuantifier() (min, max int, ok bool) {
	start := c.pos
	c.advance(1)
	if !isDecimalDigit(c.cur()) {
		c.pos = start
		return 0, 0, false
	}
	min = c.decimal()
	switch c.cur() {
	case '}':
		max = min
		c.advance(1)
	case ',':
		c.advance(1)
		if c.cur() == '}' {
			max = infinity
			c.advance(1)
			break
		}
		max = c.decimal()
		if c.cur() != '}' {
			c.pos = start
			return 0, 0, false
		}
		c.advance(1)
	default:
		c.pos = start
		return 0, 0, false
	}
	return min, max, true
}

func (c *checker) decimal() int {
	n := 0
	for isDecimalDigit(c.cur()) {
		d := int(c.cur() - '0')
		if n > (infinity-d)/10 {
			for isDecimalDigit(c.cur()) {
				c.advance(1)
			}
			return infinity
		}
		n = n*10 + d
		c.advance(1)
	}
	return n
}

// openParenthesis reads a group's opening, through its name for a named capture.
func (c *checker) openParenthesis(path []alternative) openGroup {
	g := openGroup{kind: capturing}
	named := false
	c.advance(1)
	if c.cur() == '?' {
		var modifiers uint8
		removing, parsing := false, false
		for {
			if n := c.next(); c.without&WithoutModifiers != 0 && (n == '-' || n == 'i' || n == 'm' || n == 's') {
				c.fail(errInvalidGroup)
			}
			switch c.next() {
			case '-':
				c.advance(1)
				parsing = true
				if removing {
					c.fail(errMultipleFlagDashes)
				}
				removing = true
			case 'i', 'm', 's':
				c.advance(1)
				parsing = true
				bit := uint8(1) << (c.cur() % 8)
				if modifiers&bit != 0 {
					c.fail(errRepeatedFlag)
				}
				modifiers |= bit
			case ':':
				c.advance(2)
				parsing = false
				g.kind = grouping
			case '=', '!':
				c.advance(2)
				g.kind = lookahead
			case '<':
				c.advance(1)
				if n := c.next(); n == '=' || n == '!' {
					c.advance(2)
					g.kind = lookbehind
					break
				}
				named, c.hasNamed = true, true
				c.advance(1)
			default:
				c.fail(errInvalidGroup)
			}
			if !parsing {
				break
			}
		}
		if removing && modifiers == 0 {
			c.fail(errInvalidFlagGroup)
		}
	}
	if g.kind == capturing {
		if c.capturesStarted >= maxCaptures {
			c.fail(errTooManyCaptures)
		}
		c.capturesStarted++
		if named {
			g.name = c.captureGroupName()
			g.path = append([]alternative(nil), path...)
		}
	}
	return g
}

// captureGroupName reads a group name through its >, as V8 does with Unicode escapes and surrogate
// pairs read as code points in any mode.
func (c *checker) captureGroupName() string {
	var name []rune
	for start := true; ; start = false {
		ch := c.cur()
		c.advance(1)
		if isLead(ch) && isTrail(c.cur()) {
			ch = utf16.DecodeRune(ch, c.cur())
			c.advance(1)
		}
		if ch == '\\' && c.cur() == 'u' {
			c.advance(1)
			v, ok := c.unicodeEscape(true)
			if !ok {
				c.fail(errInvalidUnicodeEscape)
			}
			ch = v
		}
		switch {
		case ch == '\\':
			c.fail(errInvalidCaptureGroupName)
		case start:
			if ch != '$' && ch != '_' && !unicode.Is(syntax.IDStart, ch) {
				c.fail(errInvalidCaptureGroupName)
			}
		case ch == '>':
			return string(name)
		case ch != '$' && ch != '‌' && ch != '‍' && !unicode.Is(syntax.IDContinue, ch):
			c.fail(errInvalidCaptureGroupName)
		}
		name = append(name, ch)
	}
}

// createNamedCapture records a named capture as its group closes. Two captures may share a name only
// when they are in different alternatives of one disjunction, so no match can take part in both, and
// the engine has duplicate named groups.
func (c *checker) createNamedCapture(g openGroup) {
	for _, n := range c.named {
		if n.name == g.name && (c.without&WithoutDuplicateNamedGroups != 0 || mayBothParticipate(n.path, g.path)) {
			c.fail(errDuplicateCaptureGroupName)
		}
	}
	c.named = append(c.named, namedCapture{name: g.name, path: g.path})
}

func mayBothParticipate(a, b []alternative) bool {
	for i := 0; i < len(a) && i < len(b); i++ {
		if a[i].disjunction != b[i].disjunction {
			return true
		}
		if a[i].index != b[i].index {
			return false
		}
	}
	return true
}

func (c *checker) resolveNamedReferences() {
	for _, r := range c.refs {
		found := false
		for _, n := range c.named {
			if n.name == r {
				found = true
				break
			}
		}
		if !found {
			c.fail(errInvalidNamedCaptureReferenced)
		}
	}
}

// atomEscape reads an escape outside a class, and reports whether it was an atom rather than an
// assertion (\b, \B).
func (c *checker) atomEscape() bool {
	switch n := c.next(); {
	case n == endMarker:
		c.fail(errEscapeAtEndOfPattern)
	case n == 'b' || n == 'B':
		c.advance(2)
		return false
	case n >= '1' && n <= '9':
		if c.backReference() {
			return true
		}
		if c.unicode {
			c.fail(errInvalidEscape)
		}
		if n == '8' || n == '9' {
			c.advance(2)
			return true
		}
		c.advance(1)
		c.octal()
		return true
	case n == '0':
		c.advance(1)
		if c.unicode && isDecimalDigit(c.next()) {
			c.fail(errInvalidDecimalEscape)
		}
		c.octal()
		return true
	case n == 'k' && (c.unicode || c.namedCaptures(false)):
		c.advance(2)
		if c.cur() != '<' {
			c.fail(errInvalidNamedReference)
		}
		c.advance(1)
		c.refs = append(c.refs, c.captureGroupName())
		return true
	}
	if ok, _ := c.classEscape(false, c.sets); ok {
		return true
	}
	c.characterEscape(false)
	return true
}

// backReference reads a decimal escape that numbers a capture of the pattern, and reports whether
// it did; otherwise it leaves the position alone.
func (c *checker) backReference() bool {
	start := c.pos
	v := int(c.next() - '0')
	c.advance(2)
	for isDecimalDigit(c.cur()) {
		v = v*10 + int(c.cur()-'0')
		if v > maxCaptures {
			c.pos = start
			return false
		}
		c.advance(1)
	}
	if v > c.capturesStarted {
		c.scanForCaptures(false)
		if v > c.captureCount {
			c.pos = start
			return false
		}
	}
	return true
}

func (c *checker) namedCaptures(inClass bool) bool {
	if !c.hasNamed && !c.scanned {
		c.scanForCaptures(inClass)
	}
	return c.hasNamed
}

// scanForCaptures counts the captures from here on, and notes whether any is named. Started in a
// class, it skips to the class's end first.
func (c *checker) scanForCaptures(inClass bool) {
	if c.scanned {
		return
	}
	c.scanned = true
	count := c.capturesStarted
	for i := c.pos; i < len(c.s); {
		ch := c.s[i]
		i++
		switch ch {
		case '\\':
			i++
		case '[':
			inClass = true
		case ']':
			inClass = false
		case '(':
			if inClass {
				break
			}
			if c.at(i) == '?' {
				i++
				if c.at(i) != '<' {
					break
				}
				i++
				if x := c.at(i); x == '=' || x == '!' {
					break
				}
				c.hasNamed = true
			}
			count++
		}
	}
	c.captureCount = count
}

// octal reads Annex B's LegacyOctalEscapeSequence from its first digit: up to three octal digits
// worth less than 256.
func (c *checker) octal() rune {
	v := c.cur() - '0'
	c.advance(1)
	if isOctalDigit(c.cur()) {
		v = v*8 + c.cur() - '0'
		c.advance(1)
		if v < 32 && isOctalDigit(c.cur()) {
			v = v*8 + c.cur() - '0'
			c.advance(1)
		}
	}
	return v
}

// classEscape reads a CharacterClassEscape (\d \D \s \S \w \W, and under u or v \p{} and \P{}),
// reporting whether there was one and whether it may match strings (a property of strings, which
// only strings allows).
func (c *checker) classEscape(inClass, strings bool) (ok, mayStrings bool) {
	switch n := c.next(); n {
	case 'd', 'D', 's', 'S', 'w', 'W':
		c.advance(2)
		return true, false
	case 'p', 'P':
		if !c.unicode {
			return false, false
		}
		c.advance(2)
		name, named := c.propertyName()
		ofStrings := named && strings && n == 'p' && syntax.IsStringProperty(name)
		if !named || !ofStrings && !syntax.IsECMAProperty(name) {
			if inClass {
				c.fail(errInvalidClassPropertyName)
			}
			c.fail(errInvalidPropertyName)
		}
		return true, ofStrings
	}
	return false, false
}

// propertyName reads {Name} or {Name=Value}, each spelled in letters, digits and _.
func (c *checker) propertyName() (string, bool) {
	if c.cur() != '{' {
		return "", false
	}
	var b []rune
	c.advance(1)
	for c.cur() != '}' && c.cur() != '=' {
		if !isPropertyChar(c.cur()) || c.next() == endMarker {
			return "", false
		}
		b = append(b, c.cur())
		c.advance(1)
	}
	if c.cur() == '=' {
		b = append(b, '=')
		c.advance(1)
		for c.cur() != '}' {
			if !isPropertyChar(c.cur()) || c.next() == endMarker {
				return "", false
			}
			b = append(b, c.cur())
			c.advance(1)
		}
	}
	c.advance(1)
	return string(b), true
}

// characterEscape reads a CharacterEscape from its backslash and returns the character.
func (c *checker) characterEscape(inClass bool) rune {
	e := c.next()
	c.advance(2)
	switch e {
	case 'f':
		return '\f'
	case 'n':
		return '\n'
	case 'r':
		return '\r'
	case 't':
		return '\t'
	case 'v':
		return '\v'
	case 'c':
		l := c.cur()
		if u := l &^ ('A' ^ 'a'); u >= 'A' && u <= 'Z' {
			c.advance(1)
			return l & 0x1F
		}
		if c.unicode {
			c.fail(errInvalidUnicodeEscape)
		}
		if inClass && (isDecimalDigit(l) || l == '_') { // Annex B's ClassControlLetter
			c.advance(1)
			return l & 0x1F
		}
		c.pos-- // a lone backslash, the c read next
		return '\\'
	case '0':
		if !isDecimalDigit(c.cur()) {
			return 0
		}
		fallthrough
	case '1', '2', '3', '4', '5', '6', '7':
		if c.unicode {
			c.fail(errInvalidDecimalEscape)
		}
		c.pos--
		return c.octal()
	case 'x':
		if v, ok := c.hexEscape(2); ok {
			return v
		}
		if c.unicode {
			c.fail(errInvalidEscape)
		}
		return 'x'
	case 'u':
		if v, ok := c.unicodeEscape(c.unicode); ok {
			return v
		}
		if c.unicode {
			c.fail(errInvalidUnicodeEscape)
		}
		return 'u'
	case 'k':
		if !c.unicode && c.namedCaptures(inClass) {
			c.fail(errInvalidEscape)
		}
	}
	if !c.unicode || isSyntaxCharOrSlash(e) || inClass && (e == '-' || c.sets && isClassSetReservedPunctuator(e)) {
		return e
	}
	c.fail(errInvalidEscape)
	return 0
}

// unicodeEscape reads the body of a \u escape: four hex digits, under unicodeMode joined with a
// following \u trail surrogate, or {hex digits} there.
func (c *checker) unicodeEscape(unicodeMode bool) (rune, bool) {
	if c.cur() == '{' && unicodeMode {
		start := c.pos
		c.advance(1)
		if v, ok := c.unlimitedHex(unicode.MaxRune); ok && c.cur() == '}' {
			c.advance(1)
			return v, true
		}
		c.pos = start
		return 0, false
	}
	v, ok := c.hexEscape(4)
	if ok && unicodeMode && isLead(v) && c.cur() == '\\' {
		start := c.pos
		if c.next() == 'u' {
			c.advance(2)
			if t, ok := c.hexEscape(4); ok && isTrail(t) {
				return utf16.DecodeRune(v, t), true
			}
		}
		c.pos = start
	}
	return v, ok
}

func (c *checker) hexEscape(n int) (rune, bool) {
	start := c.pos
	var v rune
	for range n {
		d := hexValue(c.cur())
		if d < 0 {
			c.pos = start
			return 0, false
		}
		v = v*16 + d
		c.advance(1)
	}
	return v, true
}

func (c *checker) unlimitedHex(max rune) (rune, bool) {
	d := hexValue(c.cur())
	if d < 0 {
		return 0, false
	}
	var v rune
	for d >= 0 {
		if v = v*16 + d; v > max {
			return 0, false
		}
		c.advance(1)
		d = hexValue(c.cur())
	}
	return v, true
}

// characterClass reads a class from its [ through its ], and reports whether it may contain strings
// (only a v-mode class can).
func (c *checker) characterClass() bool {
	c.advance(1)
	negated := c.cur() == '^'
	if negated {
		c.advance(1)
	}
	if c.cur() == ']' {
		c.advance(1)
		return false
	}
	if c.sets {
		return c.classSetExpression(negated)
	}
	for c.cur() != endMarker && c.cur() != ']' {
		from, fromClass := c.classAtom()
		if c.cur() != '-' {
			continue
		}
		c.advance(1)
		if c.cur() == endMarker || c.cur() == ']' {
			break
		}
		to, toClass := c.classAtom()
		if fromClass || toClass {
			if c.unicode {
				c.fail(errInvalidCharacterClass)
			}
			continue
		}
		if from > to {
			c.fail(errOutOfOrderCharacterClass)
		}
	}
	if c.cur() == endMarker {
		c.fail(errUnterminatedCharacterClass)
	}
	c.advance(1)
	return false
}

// classAtom reads one ClassAtom of a class outside v mode: its character, or that it is a class
// escape.
func (c *checker) classAtom() (rune, bool) {
	if c.cur() != '\\' {
		ch := c.cur()
		c.advance(1)
		return ch, false
	}
	switch c.next() {
	case 'b':
		c.advance(2)
		return '\b', false
	case '-':
		if c.unicode {
			c.advance(2)
			return '-', false
		}
	case endMarker:
		c.fail(errEscapeAtEndOfPattern)
	}
	if ok, _ := c.classEscape(true, false); ok {
		return 0, true
	}
	return c.characterEscape(true), false
}

type operandKind uint8

const (
	setCharacter operandKind = iota
	setRange
	setClassEscape
	setStringDisjunction
	setNestedClass
)

// classSetExpression reads a v-mode class past its [ and ^ through its ]: a union, an intersection
// or a subtraction, as its first operator says.
func (c *checker) classSetExpression(negated bool) bool {
	kind, strings, ch := c.classSetOperand()
	switch {
	case c.cur() == '-' && c.next() == '-':
		return c.classSetOperation('-', negated, strings)
	case c.cur() == '&' && c.next() == '&':
		return c.classSetOperation('&', negated, strings)
	}
	return c.classUnion(negated, kind, strings, ch)
}

func (c *checker) classSetOperand() (operandKind, bool, rune) {
	if c.cur() == '\\' {
		if c.next() == 'q' {
			return setStringDisjunction, c.classStringDisjunction(), 0
		}
		if ok, strings := c.classEscape(true, true); ok {
			return setClassEscape, strings, 0
		}
	}
	if c.cur() == '[' {
		return setNestedClass, c.characterClass(), 0
	}
	return setCharacter, false, c.classSetCharacter()
}

func (c *checker) classSetCharacter() rune {
	ch := c.cur()
	if ch == '\\' {
		switch c.next() {
		case 'b':
			c.advance(2)
			return '\b'
		case endMarker:
			c.fail(errEscapeAtEndOfPattern)
		}
		return c.characterEscape(true)
	}
	if isClassSetSyntaxChar(ch) {
		c.fail(errInvalidCharacterInClass)
	}
	if isClassSetReservedDoublePunctuator(ch) && c.next() == ch {
		c.fail(errInvalidClassSetOperation)
	}
	c.advance(1)
	return ch
}

// classStringDisjunction reads \q{...} and reports whether any of its strings is not one character
// long.
func (c *checker) classStringDisjunction() bool {
	c.advance(2)
	if c.cur() != '{' {
		c.fail(errInvalidEscape)
	}
	c.advance(1)
	strings, n := false, 0
	for c.cur() != endMarker && c.cur() != '}' {
		if c.cur() == '|' {
			strings = strings || n != 1
			n = 0
			c.advance(1)
			continue
		}
		c.classSetCharacter()
		n++
	}
	c.advance(1) // a missing } leaves the class unterminated
	return strings || n != 1
}

func (c *checker) classUnion(negated bool, last operandKind, strings bool, from rune) bool {
	for c.cur() != endMarker && c.cur() != ']' {
		if c.cur() == '-' {
			if last != setCharacter {
				c.fail(errInvalidCharacterClass)
			}
			c.advance(1)
			kind, _, to := c.classSetOperand()
			if kind != setCharacter {
				c.fail(errInvalidCharacterClass)
			}
			if from > to {
				c.fail(errOutOfOrderCharacterClass)
			}
			last = setRange
			continue
		}
		if c.cur() == '&' && c.next() == '&' {
			c.fail(errInvalidClassSetOperation)
		}
		var s bool
		last, s, from = c.classSetOperand()
		strings = strings || s
	}
	return c.closeClassSet(negated, strings)
}

// classSetOperation reads the rest of an intersection (op &) or a subtraction (op -) after its first
// operand. An intersection may contain strings only when all its operands may, a subtraction only
// when its first may.
func (c *checker) classSetOperation(op rune, negated, strings bool) bool {
	for c.cur() != endMarker && c.cur() != ']' {
		if c.cur() != op || c.next() != op {
			c.fail(errInvalidClassSetOperation)
		}
		c.advance(2)
		if op == '&' && c.cur() == '&' {
			c.fail(errInvalidCharacterInClass)
		}
		_, s, _ := c.classSetOperand()
		if op == '&' {
			strings = strings && s
		}
	}
	return c.closeClassSet(negated, strings)
}

func (c *checker) closeClassSet(negated, strings bool) bool {
	if c.cur() == endMarker {
		c.fail(errUnterminatedCharacterClass)
	}
	c.advance(1)
	if negated && strings {
		c.fail(errNegatedClassWithStrings)
	}
	return strings
}

func isLead(r rune) bool  { return r >= 0xD800 && r <= 0xDBFF }
func isTrail(r rune) bool { return r >= 0xDC00 && r <= 0xDFFF }

func isDecimalDigit(r rune) bool { return r >= '0' && r <= '9' }
func isOctalDigit(r rune) bool   { return r >= '0' && r <= '7' }

func hexValue(r rune) rune {
	switch {
	case r >= '0' && r <= '9':
		return r - '0'
	case r >= 'a' && r <= 'f':
		return r - 'a' + 10
	case r >= 'A' && r <= 'F':
		return r - 'A' + 10
	}
	return -1
}

func isPropertyChar(r rune) bool {
	return r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '_'
}

func isSyntaxCharOrSlash(r rune) bool { return r == '/' || IsSyntaxChar(r) }

// isClassSetSyntaxChar reports the v-mode ClassSetSyntaxCharacters a class must escape.
func isClassSetSyntaxChar(r rune) bool {
	switch r {
	case '(', ')', '[', ']', '{', '}', '/', '-', '\\', '|':
		return true
	}
	return false
}

// isClassSetReservedDoublePunctuator reports the characters that, doubled, are reserved in a v-mode
// class.
func isClassSetReservedDoublePunctuator(r rune) bool {
	switch r {
	case '&', '!', '#', '$', '%', '*', '+', ',', '.', ':', ';', '<', '=', '>', '?', '@', '^', '`', '~':
		return true
	}
	return false
}

// isClassSetReservedPunctuator reports the characters a v-mode class may escape beyond the syntax
// characters.
func isClassSetReservedPunctuator(r rune) bool {
	switch r {
	case '&', '-', '!', '#', '%', ',', ':', ';', '<', '=', '>', '@', '`', '~':
		return true
	}
	return false
}

// IsSyntaxChar reports whether cp is an ECMAScript SyntaxCharacter.
func IsSyntaxChar(cp rune) bool {
	switch cp {
	case '^', '$', '\\', '.', '*', '+', '?', '(', ')', '[', ']', '{', '}', '|':
		return true
	}
	return false
}

// v8Kind is the V8 RegExpError kind nearest an error of the matcher's parser.
func v8Kind(code syntax.ErrorCode) string {
	switch code {
	case syntax.ErrInvalidCharRange, syntax.ErrReversedCharRange:
		return errOutOfOrderCharacterClass
	case syntax.ErrInvalidRepeatSize:
		return errRangeOutOfOrder
	case syntax.ErrUnexpectedParen:
		return errUnmatchedParen
	case syntax.ErrMissingParen:
		return errUnterminatedGroup
	case syntax.ErrMissingBrace:
		return errIncompleteQuantifier
	case syntax.ErrInvalidRepeatOp, syntax.ErrMissingRepeatArgument:
		return errNothingToRepeat
	case syntax.ErrInvalidGroupName:
		return errInvalidCaptureGroupName
	case syntax.ErrUndefinedNameRef:
		return errInvalidNamedCaptureReferenced
	case syntax.ErrMalformedNameRef:
		return errInvalidNamedReference
	case syntax.ErrIllegalEndEscape:
		return errEscapeAtEndOfPattern
	case syntax.ErrMalformedSlashP, syntax.ErrIncompleteSlashP, syntax.ErrUnknownSlashP:
		return errInvalidPropertyName
	case syntax.ErrMissingControl, syntax.ErrUnrecognizedControl, syntax.ErrInvalidHex:
		return errInvalidUnicodeEscape
	case syntax.ErrCapNumNotZero, syntax.ErrUndefinedBackRef, syntax.ErrCaptureGroupOutOfRange,
		syntax.ErrUnrecognizedEscape, syntax.ErrTooFewHex:
		return errInvalidEscape
	case syntax.ErrBadClassInCharRange:
		return errInvalidCharacterClass
	case syntax.ErrUnterminatedBracket:
		return errUnterminatedCharacterClass
	case syntax.ErrSubtractionMustBeLast:
		return errInvalidClassSetOperation
	case syntax.ErrUnrecognizedGrouping, syntax.ErrConditionalExpression, syntax.ErrTooManyAlternates,
		syntax.ErrAlternationCantCapture, syntax.ErrAlternationCantHaveComment, syntax.ErrMalformedReference,
		syntax.ErrUndefinedReference:
		return errInvalidGroup
	}
	return string(code)
}
