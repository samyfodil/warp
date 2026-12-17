package syntax

import (
	"fmt"
	"math"
	"os"
	"sort"
	"strconv"
	"unicode"
)

type RegexOptions int32

const (
	IgnoreCase              RegexOptions = 0x0001 // "i"
	Multiline                            = 0x0002 // "m"
	ExplicitCapture                      = 0x0004 // "n"
	Compiled                             = 0x0008 // "c"
	Singleline                           = 0x0010 // "s"
	IgnorePatternWhitespace              = 0x0020 // "x"
	RightToLeft                          = 0x0040 // "r"
	Debug                                = 0x0080 // "d"
	ECMAScript                           = 0x0100 // "e"
	RE2                                  = 0x0200 // RE2 compat mode
	Unicode                              = 0x0400 // "u"
	UnicodeSets                          = 0x0800 // "v"
)

func optionFromCode(ch rune) RegexOptions {
	// case-insensitive
	switch ch {
	case 'i', 'I':
		return IgnoreCase
	case 'r', 'R':
		return RightToLeft
	case 'm', 'M':
		return Multiline
	case 'n', 'N':
		return ExplicitCapture
	case 's', 'S':
		return Singleline
	case 'x', 'X':
		return IgnorePatternWhitespace
	case 'd', 'D':
		return Debug
	case 'e', 'E':
		return ECMAScript
	case 'u', 'U':
		return Unicode
	default:
		return 0
	}
}

// An Error describes a failure to parse a regular expression
// and gives the offending expression.
type Error struct {
	Code ErrorCode
	Expr string
	Args []interface{}
}

func (e *Error) Error() string {
	if len(e.Args) == 0 {
		return "error parsing regexp: " + e.Code.String() + " in `" + e.Expr + "`"
	}
	return "error parsing regexp: " + fmt.Sprintf(e.Code.String(), e.Args...) + " in `" + e.Expr + "`"
}

// An ErrorCode describes a failure to parse a regular expression.
type ErrorCode string

const (
	// internal issue
	ErrInternalError ErrorCode = "regexp/syntax: internal error"
	// Parser errors
	ErrUnterminatedComment        = "unterminated comment"
	ErrInvalidCharRange           = "invalid character class range"
	ErrInvalidRepeatSize          = "invalid repeat count"
	ErrInvalidUTF8                = "invalid UTF-8"
	ErrCaptureGroupOutOfRange     = "capture group number out of range"
	ErrUnexpectedParen            = "unexpected )"
	ErrMissingParen               = "missing closing )"
	ErrMissingBrace               = "missing closing }"
	ErrInvalidRepeatOp            = "invalid nested repetition operator"
	ErrMissingRepeatArgument      = "missing argument to repetition operator"
	ErrConditionalExpression      = "illegal conditional (?(...)) expression"
	ErrTooManyAlternates          = "too many | in (?()|)"
	ErrUnrecognizedGrouping       = "unrecognized grouping construct: (%v"
	ErrInvalidGroupName           = "invalid group name: group names must begin with a word character and have a matching terminator"
	ErrCapNumNotZero              = "capture number cannot be zero"
	ErrUndefinedBackRef           = "reference to undefined group number %v"
	ErrUndefinedNameRef           = "reference to undefined group name %v"
	ErrAlternationCantCapture     = "alternation conditions do not capture and cannot be named"
	ErrAlternationCantHaveComment = "alternation conditions cannot be comments"
	ErrMalformedReference         = "(?(%v) ) malformed"
	ErrUndefinedReference         = "(?(%v) ) reference to undefined group"
	ErrIllegalEndEscape           = "illegal \\ at end of pattern"
	ErrMalformedSlashP            = "malformed \\p{X} character escape"
	ErrIncompleteSlashP           = "incomplete \\p{X} character escape"
	ErrUnknownSlashP              = "unknown unicode category, script, or property '%v'"
	ErrUnrecognizedEscape         = "unrecognized escape sequence \\%v"
	ErrMissingControl             = "missing control character"
	ErrUnrecognizedControl        = "unrecognized control character"
	ErrTooFewHex                  = "insufficient hexadecimal digits"
	ErrInvalidHex                 = "hex values may not be larger than 0x10FFFF"
	ErrMalformedNameRef           = "malformed \\k<...> named back reference"
	ErrBadClassInCharRange        = "cannot include class \\%v in character range"
	ErrUnterminatedBracket        = "unterminated [] set"
	ErrSubtractionMustBeLast      = "a subtraction must be the last element in a character class"
	ErrReversedCharRange          = "[%c-%c] range in reverse order"
)

func (e ErrorCode) String() string {
	return string(e)
}

type parser struct {
	stack         *regexNode
	group         *regexNode
	alternation   *regexNode
	concatenation *regexNode
	unit          *regexNode

	patternRaw string
	pattern    []rune

	currentPos  int
	specialCase *unicode.SpecialCase

	autocap  int
	capcount int
	captop   int
	capsize  int

	caps     map[int]int
	capnames map[string]int

	capnumlist  []int
	capnamelist []string

	// ECMAScript duplicate named groups (`(?<x>a)|(?<x>b)`): each occurrence of a name is a DISTINCT
	// capture slot sharing the name. capnameOccurs records every named-group declaration in source
	// order; once a name repeats (hasDupNames) the slot assignment + capnamelist build switch to the
	// duplicate-aware path. capnameSlots maps a name → its slots (source order); capnameNext is the
	// second-pass consumption cursor so each `(?<x>…)` declaration binds the next slot for that name.
	capnameOccurs []capNameOccur
	capnameSlots  map[string][]int
	capnameNext   map[string]int
	hasDupNames   bool
	dupSlots      map[int][]int

	options         RegexOptions
	optionsStack    []RegexOptions
	ignoreNextParen bool

	// mode is the canonicalization the pattern's FLAGS imply. Inline modifier groups toggle `i` per
	// node (p.options), but never change which case mapping a case-insensitive comparison uses, so
	// this is fixed for the whole parse.
	mode CaseMode
}

// capNameOccur is one `(?<name>…)` declaration site (ECMAScript duplicate-named-group support).
type capNameOccur struct {
	name string
	pos  int
	slot int
}

const (
	maxValueDiv10 int = math.MaxInt32 / 10
	maxValueMod10     = math.MaxInt32 % 10
)

// Parse converts a regex string into a parse tree
func Parse(re string, op RegexOptions) (*RegexTree, error) {
	p := parser{
		options: op,
		caps:    make(map[int]int),
	}
	p.setPattern(re)

	if err := p.countCaptures(); err != nil {
		return nil, err
	}

	p.reset(op)
	root, err := p.scanRegex()

	if err != nil {
		return nil, err
	}
	tree := &RegexTree{
		root:       root,
		caps:       p.caps,
		capnumlist: p.capnumlist,
		captop:     p.captop,
		Capnames:   p.capnames,
		Caplist:    p.capnamelist,
		DupSlots:   p.dupSlots,
		options:    op,
	}

	if tree.options&Debug > 0 {
		os.Stdout.WriteString(tree.Dump())
	}

	return tree, nil
}

func (p *parser) setPattern(pattern string) {
	p.patternRaw = pattern
	p.pattern = make([]rune, 0, len(pattern))

	//populate our rune array to handle utf8 encoding
	for _, r := range pattern {
		p.pattern = append(p.pattern, r)
	}
}
func (p *parser) getErr(code ErrorCode, args ...interface{}) error {
	return &Error{Code: code, Expr: p.patternRaw, Args: args}
}

func (p *parser) noteCaptureSlot(i, pos int) {
	if _, ok := p.caps[i]; !ok {
		// the rhs of the hashtable isn't used in the parser
		p.caps[i] = pos
		p.capcount++

		if p.captop <= i {
			if i == math.MaxInt32 {
				p.captop = i
			} else {
				p.captop = i + 1
			}
		}
	}
}

func (p *parser) noteCaptureName(name string, pos int) {
	if p.capnames == nil {
		p.capnames = make(map[string]int)
	}

	if _, ok := p.capnames[name]; !ok {
		p.capnames[name] = pos
		p.capnamelist = append(p.capnamelist, name)
	}
}

// noteCaptureNameE is noteCaptureName for an ECMAScript-mode pattern. Unlike .NET (which numbers every
// UNNAMED group first, in left-to-right order, and only THEN numbers the named groups, each in their
// own left-to-right order — the deferred loop in assignNameSlots below, kept for non-ECMAScript
// patterns), ECMAScript requires EVERY capturing group, named or not, to be numbered in strict
// left-to-right SOURCE order. So a named group must claim its slot HERE, at the exact point
// countCaptures reaches `(?<name>` — the same moment an unnamed `(` claims one via consumeAutocap just
// below in countCaptures — not in a later, name-only pass that only sees what's left over after every
// unnamed group already grabbed the low numbers. (Bug this fixes: `.(?<a>a)(.)` was numbering the
// TRAILING unnamed group 1 and the EARLIER named group "a" 2, swapping match[1]/match[2] — the deferred
// .NET-style scheme doesn't distinguish "named" from "ECMAScript named, must interleave".)
func (p *parser) noteCaptureNameE(name string, pos int) {
	slot := p.consumeAutocap()
	p.noteCaptureSlot(slot, pos)
	if p.capnames == nil {
		p.capnames = make(map[string]int)
	}
	if _, ok := p.capnames[name]; !ok {
		p.capnames[name] = slot
		p.capnamelist = append(p.capnamelist, name)
	} else {
		// A repeated name (`(?<x>a)|(?<x>b)`) is a DISTINCT slot, not a merge.
		p.hasDupNames = true
	}
	p.capnameOccurs = append(p.capnameOccurs, capNameOccur{name: name, pos: pos, slot: slot})
}

func (p *parser) assignNameSlots() {
	if p.useOptionE() {
		p.assignNameSlotsE()
		return
	}
	if p.capnames != nil {
		for _, name := range p.capnamelist {
			for p.isCaptureSlot(p.autocap) {
				p.autocap++
			}
			pos := p.capnames[name]
			p.capnames[name] = p.autocap
			p.noteCaptureSlot(p.autocap, pos)

			p.autocap++
		}
	}

	// if the caps array has at least one gap, construct the list of used slots
	if p.capcount < p.captop {
		p.capnumlist = make([]int, p.capcount)
		i := 0

		for k := range p.caps {
			p.capnumlist[i] = k
			i++
		}

		sort.Ints(p.capnumlist)
	}

	// merge capsnumlist into capnamelist
	if p.capnames != nil || p.capnumlist != nil {
		var oldcapnamelist []string
		var next int
		var k int

		if p.capnames == nil {
			oldcapnamelist = nil
			p.capnames = make(map[string]int)
			p.capnamelist = []string{}
			next = -1
		} else {
			oldcapnamelist = p.capnamelist
			p.capnamelist = []string{}
			next = p.capnames[oldcapnamelist[0]]
		}

		for i := 0; i < p.capcount; i++ {
			j := i
			if p.capnumlist != nil {
				j = p.capnumlist[i]
			}

			if next == j {
				p.capnamelist = append(p.capnamelist, oldcapnamelist[k])
				k++

				if k == len(oldcapnamelist) {
					next = -1
				} else {
					next = p.capnames[oldcapnamelist[k]]
				}

			} else {
				//feature: culture?
				str := strconv.Itoa(j)
				p.capnamelist = append(p.capnamelist, str)
				p.capnames[str] = j
			}
		}
	}
}

// assignNameSlotsE is assignNameSlots for an ECMAScript-mode pattern (whether or not it has duplicate
// names): countCaptures (via noteCaptureNameE) already gave every group its FINAL slot, in true
// left-to-right source order interleaved with unnamed groups — see noteCaptureNameE — so this only
// DERIVES the lookup structures from what's already assigned; it does not renumber anything.
// capnameSlots (name → every slot sharing that name, for a duplicate) and the merged capnamelist
// (slot → name, "N" for an unnamed slot) / capnames (name → first-or-only slot) mirror what the
// non-ECMAScript assignNameSlots above builds for .NET's deferred (numbered-then-named) scheme.
func (p *parser) assignNameSlotsE() {
	p.capnameSlots = make(map[string][]int)
	nameOf := make(map[int]string, len(p.capnameOccurs))
	for _, o := range p.capnameOccurs {
		p.capnameSlots[o.name] = append(p.capnameSlots[o.name], o.slot)
		nameOf[o.slot] = o.name
	}

	// Every capture slot in ascending order (group 0 included); names may repeat.
	slots := make([]int, 0, len(p.caps))
	for k := range p.caps {
		slots = append(slots, k)
	}
	sort.Ints(slots)

	p.capnamelist = make([]string, 0, len(slots))
	p.capnames = make(map[string]int)
	for _, slot := range slots {
		name, ok := nameOf[slot]
		if !ok {
			name = strconv.Itoa(slot)
		}
		p.capnamelist = append(p.capnamelist, name)
		if _, exists := p.capnames[name]; !exists {
			p.capnames[name] = slot // a duplicate name resolves (scalar) to its FIRST slot
		}
	}

	if p.capcount < p.captop { // sparse: mirror assignNameSlots' gap handling
		p.capnumlist = slots
	}

	// A backreference to a duplicated name names ALL of that name's slots, not one — see
	// Code.RefAlts. Only duplicated names get an entry, so a pattern without them carries nothing.
	for _, ss := range p.capnameSlots {
		if len(ss) < 2 {
			continue
		}
		if p.dupSlots == nil {
			p.dupSlots = make(map[int][]int)
		}
		for _, s := range ss {
			p.dupSlots[s] = ss
		}
	}
}

// consumeCaptureSlotFromName returns the NEXT unbound slot for a duplicate-named group declaration, so
// the second parse pass binds `(?<x>…)` declarations to the same per-occurrence slots the first pass
// assigned (left-to-right). Only used when hasDupNames.
func (p *parser) consumeCaptureSlotFromName(name string) int {
	if p.capnameNext == nil {
		p.capnameNext = make(map[string]int)
	}
	slots := p.capnameSlots[name]
	i := p.capnameNext[name]
	if i >= len(slots) {
		return p.capnames[name] // defensive: both passes scan the same declarations in order
	}
	p.capnameNext[name] = i + 1
	return slots[i]
}

func (p *parser) consumeAutocap() int {
	r := p.autocap
	p.autocap++
	return r
}

// CountCaptures is a prescanner for deducing the slots used for
// captures by doing a partial tokenization of the pattern.
func (p *parser) countCaptures() error {
	var ch rune

	p.noteCaptureSlot(0, 0)

	p.autocap = 1

	for p.charsRight() > 0 {
		pos := p.textpos()
		ch = p.moveRightGetChar()
		switch ch {
		case '\\':
			if p.charsRight() > 0 {
				p.scanBackslash(true)
			}

		case '#':
			if p.useOptionX() {
				p.moveLeft()
				p.scanBlank()
			}

		case '[':
			p.scanCharSet(false, true)

		case ')':
			if !p.emptyOptionsStack() {
				p.popOptions()
			}

		case '(':
			// `(?#…)` is a .NET comment, which scanBlank swallows. In ECMAScript it is not a comment
			// at all, so scanBlank leaves it in place — and rewinding onto the '(' to hand it over
			// would then make this prescan spin forever on the same character. Let the ordinary
			// option-construct arm step past `(?`; the real parse rejects it as an unrecognized
			// grouping.
			if !p.useOptionE() && p.charsRight() >= 2 && p.rightChar(1) == '#' && p.rightChar(0) == '?' {
				p.moveLeft()
				p.scanBlank()
			} else {
				p.pushOptions()
				if p.charsRight() > 0 && p.rightChar(0) == '?' {
					// we have (?...
					p.moveRight(1)

					if p.charsRight() > 1 && (p.rightChar(0) == '<' || p.rightChar(0) == '\'') {
						// named group: (?<... or (?'...

						p.moveRight(1)
						ch = p.rightChar(0)

						if ch >= '1' && ch <= '9' {
							dec, err := p.scanDecimal()
							if err != nil {
								return err
							}
							p.noteCaptureSlot(dec, pos)
						} else if ch != '0' && p.capNameMayStart(ch) {
							name := p.scanCapname()
							if p.useOptionE() {
								p.noteCaptureNameE(name, pos)
							} else {
								p.noteCaptureName(name, pos)
							}
						}
					} else if p.useRE2() && p.charsRight() > 2 && (p.rightChar(0) == 'P' && p.rightChar(1) == '<') {
						// RE2-compat (?P<)
						p.moveRight(2)
						ch = p.rightChar(0)
						if IsWordChar(ch) {
							p.noteCaptureName(p.scanCapname(), pos)
						}

					} else {
						// (?...

						// get the options if it's an option construct (?cimsx-cimsx...)
						p.scanOptions()

						if p.charsRight() > 0 {
							if p.rightChar(0) == ')' {
								// (?cimsx-cimsx)
								p.moveRight(1)
								p.popKeepOptions()
							} else if p.rightChar(0) == '(' {
								// alternation construct: (?(foo)yes|no)
								// ignore the next paren so we don't capture the condition
								p.ignoreNextParen = true

								// break from here so we don't reset ignoreNextParen
								continue
							}
						}
					}
				} else {
					if !p.useOptionN() && !p.ignoreNextParen {
						p.noteCaptureSlot(p.consumeAutocap(), pos)
					}
				}
			}

			p.ignoreNextParen = false

		}
	}

	p.assignNameSlots()
	return nil
}

func (p *parser) reset(topopts RegexOptions) {
	p.currentPos = 0
	p.autocap = 1
	p.ignoreNextParen = false

	if len(p.optionsStack) > 0 {
		p.optionsStack = p.optionsStack[:0]
	}

	p.options = topopts
	p.mode = CaseModeFor(topopts)
	p.stack = nil
}

func (p *parser) scanRegex() (*regexNode, error) {
	ch := '@' // nonspecial ch, means at beginning
	isQuant := false

	p.startGroup(newRegexNodeMN(ntCapture, p.options, 0, -1))

	for p.charsRight() > 0 {
		wasPrevQuantifier := isQuant
		isQuant = false

		if err := p.scanBlank(); err != nil {
			return nil, err
		}

		startpos := p.textpos()

		// move past all of the normal characters.  We'll stop when we hit some kind of control character,
		// or if IgnorePatternWhiteSpace is on, we'll stop when we see some whitespace.
		if p.useOptionX() {
			for p.charsRight() > 0 {
				ch = p.rightChar(0)
				//UGLY: clean up, this is ugly
				if !(!isStopperX(ch) || (ch == '{' && !p.isTrueQuantifier())) {
					break
				}
				p.moveRight(1)
			}
		} else {
			for p.charsRight() > 0 {
				ch = p.rightChar(0)
				if !(!isSpecial(ch) || ch == '{' && !p.isTrueQuantifier()) {
					break
				}
				p.moveRight(1)
			}
		}

		endpos := p.textpos()

		p.scanBlank()

		if p.charsRight() == 0 {
			ch = '!' // nonspecial, means at end
		} else if ch = p.rightChar(0); isSpecial(ch) {
			isQuant = isQuantifier(ch)
			p.moveRight(1)
		} else {
			ch = ' ' // nonspecial, means at ordinary char
		}

		if startpos < endpos {
			cchUnquantified := endpos - startpos
			if isQuant {
				cchUnquantified--
			}
			wasPrevQuantifier = false

			if cchUnquantified > 0 {
				p.addToConcatenate(startpos, cchUnquantified, false)
			}

			if isQuant {
				p.addUnitOne(p.charAt(endpos - 1))
			}
		}

		switch ch {
		case '!':
			goto BreakOuterScan

		case ' ':
			goto ContinueOuterScan

		case '[':
			cc, err := p.scanCharSet(p.useOptionI(), false)
			if err != nil {
				return nil, err
			}
			if len(cc.strings) > 0 {
				// v-mode class with \q{...} strings: lower to an alternation of the strings + the
				// character part, so the existing matcher handles it with no runner changes.
				p.addUnitNode(p.classSetToNode(cc))
			} else {
				p.addUnitSet(cc)
			}

		case '(':
			p.pushOptions()

			if grouper, err := p.scanGroupOpen(); err != nil {
				return nil, err
			} else if grouper == nil {
				p.popKeepOptions()
			} else {
				p.pushGroup()
				p.startGroup(grouper)
			}

			continue

		case '|':
			p.addAlternate()
			goto ContinueOuterScan

		case ')':
			if p.emptyStack() {
				return nil, p.getErr(ErrUnexpectedParen)
			}

			if err := p.addGroup(); err != nil {
				return nil, err
			}
			if err := p.popGroup(); err != nil {
				return nil, err
			}
			p.popOptions()

			if p.unit == nil {
				goto ContinueOuterScan
			}

		case '\\':
			n, err := p.scanBackslash(false)
			if err != nil {
				return nil, err
			}
			p.addUnitNode(n)

		case '^':
			if p.useOptionM() {
				p.addUnitType(ntBol)
			} else {
				p.addUnitType(ntBeginning)
			}

		case '$':
			if p.useOptionM() {
				p.addUnitType(ntEol)
			} else {
				p.addUnitType(ntEndZ)
			}

		case '.':
			if p.useOptionS() {
				p.addUnitSet(AnyClass())
			} else if p.useOptionE() {
				p.addUnitSet(ECMAAnyClass())
			} else {
				p.addUnitNotone('\n')
			}

		case '{', '*', '+', '?':
			if p.unit == nil {
				if wasPrevQuantifier {
					return nil, p.getErr(ErrInvalidRepeatOp)
				} else {
					return nil, p.getErr(ErrMissingRepeatArgument)
				}
			}
			p.moveLeft()

		default:
			return nil, p.getErr(ErrInternalError)
		}

		if err := p.scanBlank(); err != nil {
			return nil, err
		}

		if p.charsRight() > 0 {
			isQuant = p.isTrueQuantifier()
		}
		if p.charsRight() == 0 || !isQuant {
			//maintain odd C# assignment order -- not sure if required, could clean up?
			p.addConcatenate()
			goto ContinueOuterScan
		}

		ch = p.moveRightGetChar()

		// Handle quantifiers
		for p.unit != nil {
			var min, max int
			var lazy bool

			switch ch {
			case '*':
				min = 0
				max = math.MaxInt32

			case '?':
				min = 0
				max = 1

			case '+':
				min = 1
				max = math.MaxInt32

			case '{':
				{
					startpos = p.textpos()
					min = p.scanQuantifierBound()
					max = min
					if startpos < p.textpos() {
						if p.charsRight() > 0 && p.rightChar(0) == ',' {
							p.moveRight(1)
							if p.charsRight() == 0 || p.rightChar(0) == '}' {
								max = math.MaxInt32
							} else {
								max = p.scanQuantifierBound()
							}
						}
					}

					if startpos == p.textpos() || p.charsRight() == 0 || p.moveRightGetChar() != '}' {
						p.addConcatenate()
						p.textto(startpos - 1)
						goto ContinueOuterScan
					}
				}

			default:
				return nil, p.getErr(ErrInternalError)
			}

			if err := p.scanBlank(); err != nil {
				return nil, err
			}

			if p.charsRight() == 0 || p.rightChar(0) != '?' {
				lazy = false
			} else {
				p.moveRight(1)
				lazy = true
			}

			if min > max {
				return nil, p.getErr(ErrInvalidRepeatSize)
			}

			p.addConcatenate3(lazy, min, max)
		}

	ContinueOuterScan:
	}

BreakOuterScan:
	;

	if !p.emptyStack() {
		return nil, p.getErr(ErrMissingParen)
	}

	if err := p.addGroup(); err != nil {
		return nil, err
	}

	return p.unit, nil

}

/*
 * Simple parsing for replacement patterns
 */
func (p *parser) scanReplacement() (*regexNode, error) {
	var c, startpos int

	p.concatenation = newRegexNode(ntConcatenate, p.options)

	for {
		c = p.charsRight()
		if c == 0 {
			break
		}

		startpos = p.textpos()

		for c > 0 && p.rightChar(0) != '$' {
			p.moveRight(1)
			c--
		}

		p.addToConcatenate(startpos, p.textpos()-startpos, true)

		if c > 0 {
			if p.moveRightGetChar() == '$' {
				n, err := p.scanDollar()
				if err != nil {
					return nil, err
				}
				p.addUnitNode(n)
			}
			p.addConcatenate()
		}
	}

	return p.concatenation, nil
}

/*
 * Scans $ patterns recognized within replacement patterns
 */
func (p *parser) scanDollar() (*regexNode, error) {
	if p.charsRight() == 0 {
		return newRegexNodeCh(ntOne, p.options, '$'), nil
	}

	ch := p.rightChar(0)
	angled := false
	backpos := p.textpos()
	lastEndPos := backpos

	// Note angle

	if ch == '{' && p.charsRight() > 1 {
		angled = true
		p.moveRight(1)
		ch = p.rightChar(0)
	}

	// Try to parse backreference: \1 or \{1} or \{cap}

	if ch >= '0' && ch <= '9' {
		if !angled && p.useOptionE() {
			capnum := -1
			newcapnum := int(ch - '0')
			p.moveRight(1)
			if p.isCaptureSlot(newcapnum) {
				capnum = newcapnum
				lastEndPos = p.textpos()
			}

			for p.charsRight() > 0 {
				ch = p.rightChar(0)
				if ch < '0' || ch > '9' {
					break
				}
				digit := int(ch - '0')
				if newcapnum > maxValueDiv10 || (newcapnum == maxValueDiv10 && digit > maxValueMod10) {
					return nil, p.getErr(ErrCaptureGroupOutOfRange)
				}

				newcapnum = newcapnum*10 + digit

				p.moveRight(1)
				if p.isCaptureSlot(newcapnum) {
					capnum = newcapnum
					lastEndPos = p.textpos()
				}
			}
			p.textto(lastEndPos)
			if capnum >= 0 {
				return newRegexNodeM(ntRef, p.options, capnum), nil
			}
		} else {
			capnum, err := p.scanDecimal()
			if err != nil {
				return nil, err
			}
			if !angled || p.charsRight() > 0 && p.moveRightGetChar() == '}' {
				if p.isCaptureSlot(capnum) {
					return newRegexNodeM(ntRef, p.options, capnum), nil
				}
			}
		}
	} else if angled && p.capNameMayStart(ch) {
		capname := p.scanCapname()

		if p.charsRight() > 0 && p.moveRightGetChar() == '}' {
			if p.isCaptureName(capname) {
				return newRegexNodeM(ntRef, p.options, p.captureSlotFromName(capname)), nil
			}
		}
	} else if !angled {
		capnum := 1

		switch ch {
		case '$':
			p.moveRight(1)
			return newRegexNodeCh(ntOne, p.options, '$'), nil
		case '&':
			capnum = 0
		case '`':
			capnum = replaceLeftPortion
		case '\'':
			capnum = replaceRightPortion
		case '+':
			capnum = replaceLastGroup
		case '_':
			capnum = replaceWholeString
		}

		if capnum != 1 {
			p.moveRight(1)
			return newRegexNodeM(ntRef, p.options, capnum), nil
		}
	}

	// unrecognized $: literalize

	p.textto(backpos)
	return newRegexNodeCh(ntOne, p.options, '$'), nil
}

// scanGroupOpen scans chars following a '(' (not counting the '('), and returns
// a RegexNode for the type of group scanned, or nil if the group
// simply changed options (?cimsx-cimsx) or was a comment (#...).
func (p *parser) scanGroupOpen() (*regexNode, error) {
	var ch rune
	var nt nodeType
	var err error
	close := '>'
	start := p.textpos()

	// just return a RegexNode if we have:
	// 1. "(" followed by nothing
	// 2. "(x" where x != ?
	// 3. "(?)"
	if p.charsRight() == 0 || p.rightChar(0) != '?' || (p.rightChar(0) == '?' && (p.charsRight() > 1 && p.rightChar(1) == ')')) {
		if p.useOptionN() || p.ignoreNextParen {
			p.ignoreNextParen = false
			return newRegexNode(ntGroup, p.options), nil
		}
		return newRegexNodeMN(ntCapture, p.options, p.consumeAutocap(), -1), nil
	}

	p.moveRight(1)

	for {
		if p.charsRight() == 0 {
			break
		}

		switch ch = p.moveRightGetChar(); ch {
		case ':':
			nt = ntGroup

		case '=':
			p.options &= ^RightToLeft
			nt = ntRequire

		case '!':
			p.options &= ^RightToLeft
			nt = ntPrevent

		case '>':
			// (?>…) is a .NET/PCRE atomic group. ECMAScript's Atom :: ( GroupSpecifier_opt Disjunction )
			// admits only (?:…) (?=…) (?!…) (?<=…) (?<!…) (?<name>…) and the ES2025 modifier form
			// (?flags:…) — anything else is an early error (22.2.1.1), so fall through to the
			// "unrecognized grouping" bail rather than silently compiling .NET's meaning.
			if p.useOptionE() {
				goto BreakRecognize
			}
			nt = ntGreedy

		case '\'':
			// (?'name'…) is .NET's quoted spelling of a named group; ECMAScript has only (?<name>…).
			if p.useOptionE() {
				goto BreakRecognize
			}
			close = '\''
			fallthrough

		case '<':
			if p.charsRight() == 0 {
				goto BreakRecognize
			}

			switch ch = p.moveRightGetChar(); ch {
			case '=':
				if close == '\'' {
					goto BreakRecognize
				}

				p.options |= RightToLeft
				nt = ntRequire

			case '!':
				if close == '\'' {
					goto BreakRecognize
				}

				p.options |= RightToLeft
				nt = ntPrevent

			default:
				p.moveLeft()
				capnum := -1
				uncapnum := -1
				proceed := false

				// grab part before -

				if ch >= '0' && ch <= '9' {
					if capnum, err = p.scanDecimal(); err != nil {
						return nil, err
					}

					if !p.isCaptureSlot(capnum) {
						capnum = -1
					}

					// check if we have bogus characters after the number
					if p.charsRight() > 0 && !(p.rightChar(0) == close || p.rightChar(0) == '-') {
						return nil, p.getErr(ErrInvalidGroupName)
					}
					if capnum == 0 {
						return nil, p.getErr(ErrCapNumNotZero)
					}
				} else if p.capNameMayStart(ch) {
					capname := p.scanCapname()

					if p.useOptionE() {
						// Keep this (second) pass's p.autocap in lockstep with the first pass
						// (countCaptures/noteCaptureNameE), which claimed this group's slot the
						// moment it first saw `(?<name>`, interleaved with unnamed groups in true
						// left-to-right order — see noteCaptureNameE. The slot itself comes from
						// the name lookup below (unaffected), but any UNNAMED group later in THIS
						// pass still needs the counter advanced here or it will collide with a
						// slot this named group already owns.
						p.consumeAutocap()
					}
					if p.isCaptureName(capname) {
						if p.hasDupNames {
							// duplicate named groups: bind this declaration to its own slot
							capnum = p.consumeCaptureSlotFromName(capname)
						} else {
							capnum = p.captureSlotFromName(capname)
						}
					}

					// check if we have bogus character after the name
					if p.charsRight() > 0 && !(p.rightChar(0) == close || p.rightChar(0) == '-') {
						return nil, p.getErr(ErrInvalidGroupName)
					}
				} else if ch == '-' {
					proceed = true
				} else {
					// bad group name - starts with something other than a word character and isn't a number
					return nil, p.getErr(ErrInvalidGroupName)
				}

				// grab part after - if any

				if (capnum != -1 || proceed == true) && p.charsRight() > 0 && p.rightChar(0) == '-' {
					p.moveRight(1)

					//no more chars left, no closing char, etc
					if p.charsRight() == 0 {
						return nil, p.getErr(ErrInvalidGroupName)
					}

					ch = p.rightChar(0)
					if ch >= '0' && ch <= '9' {
						if uncapnum, err = p.scanDecimal(); err != nil {
							return nil, err
						}

						if !p.isCaptureSlot(uncapnum) {
							return nil, p.getErr(ErrUndefinedBackRef, uncapnum)
						}

						// check if we have bogus characters after the number
						if p.charsRight() > 0 && p.rightChar(0) != close {
							return nil, p.getErr(ErrInvalidGroupName)
						}
					} else if IsWordChar(ch) {
						uncapname := p.scanCapname()

						if !p.isCaptureName(uncapname) {
							return nil, p.getErr(ErrUndefinedNameRef, uncapname)
						}
						uncapnum = p.captureSlotFromName(uncapname)

						// check if we have bogus character after the name
						if p.charsRight() > 0 && p.rightChar(0) != close {
							return nil, p.getErr(ErrInvalidGroupName)
						}
					} else {
						// bad group name - starts with something other than a word character and isn't a number
						return nil, p.getErr(ErrInvalidGroupName)
					}
				}

				// actually make the node

				if (capnum != -1 || uncapnum != -1) && p.charsRight() > 0 && p.moveRightGetChar() == close {
					return newRegexNodeMN(ntCapture, p.options, capnum, uncapnum), nil
				}
				goto BreakRecognize
			}

		case '(':
			// alternation construct (?(...) | ) — a .NET conditional, not in the ECMAScript grammar.
			if p.useOptionE() {
				goto BreakRecognize
			}

			parenPos := p.textpos()
			if p.charsRight() > 0 {
				ch = p.rightChar(0)

				// check if the alternation condition is a backref
				if ch >= '0' && ch <= '9' {
					var capnum int
					if capnum, err = p.scanDecimal(); err != nil {
						return nil, err
					}
					if p.charsRight() > 0 && p.moveRightGetChar() == ')' {
						if p.isCaptureSlot(capnum) {
							return newRegexNodeM(ntTestref, p.options, capnum), nil
						}
						return nil, p.getErr(ErrUndefinedReference, capnum)
					}

					return nil, p.getErr(ErrMalformedReference, capnum)

				} else if IsWordChar(ch) {
					capname := p.scanCapname()

					if p.isCaptureName(capname) && p.charsRight() > 0 && p.moveRightGetChar() == ')' {
						return newRegexNodeM(ntTestref, p.options, p.captureSlotFromName(capname)), nil
					}
				}
			}
			// not a backref
			nt = ntTestgroup
			p.textto(parenPos - 1)   // jump to the start of the parentheses
			p.ignoreNextParen = true // but make sure we don't try to capture the insides

			charsRight := p.charsRight()
			if charsRight >= 3 && p.rightChar(1) == '?' {
				rightchar2 := p.rightChar(2)
				// disallow comments in the condition
				if rightchar2 == '#' {
					return nil, p.getErr(ErrAlternationCantHaveComment)
				}

				// disallow named capture group (?<..>..) in the condition
				if rightchar2 == '\'' {
					return nil, p.getErr(ErrAlternationCantCapture)
				}

				if charsRight >= 4 && (rightchar2 == '<' && p.rightChar(3) != '!' && p.rightChar(3) != '=') {
					return nil, p.getErr(ErrAlternationCantCapture)
				}
			}

		case 'P':
			if p.useRE2() {
				// support for P<name> syntax
				if p.charsRight() < 3 {
					goto BreakRecognize
				}

				ch = p.moveRightGetChar()
				if ch != '<' {
					goto BreakRecognize
				}

				ch = p.moveRightGetChar()
				p.moveLeft()

				if IsWordChar(ch) {
					capnum := -1
					capname := p.scanCapname()

					if p.isCaptureName(capname) {
						capnum = p.captureSlotFromName(capname)
					}

					// check if we have bogus character after the name
					if p.charsRight() > 0 && p.rightChar(0) != '>' {
						return nil, p.getErr(ErrInvalidGroupName)
					}

					// actually make the node

					if capnum != -1 && p.charsRight() > 0 && p.moveRightGetChar() == '>' {
						return newRegexNodeMN(ntCapture, p.options, capnum, -1), nil
					}
					goto BreakRecognize

				} else {
					// bad group name - starts with something other than a word character and isn't a number
					return nil, p.getErr(ErrInvalidGroupName)
				}
			}
			// if we're not using RE2 compat mode then
			// we just behave like normal
			fallthrough

		default:
			p.moveLeft()

			nt = ntGroup
			// disallow options in the children of a testgroup node
			if p.group.t != ntTestgroup {
				p.scanOptions()
			}
			if p.charsRight() == 0 {
				goto BreakRecognize
			}

			if ch = p.moveRightGetChar(); ch == ')' {
				// `(?imsx)` — a .NET option-setting group that changes the options of everything
				// AFTER it. ECMAScript's modifiers proposal only has the scoped `(?flags:…)` form,
				// so the bare one is not in the grammar and must be an early error.
				if p.useOptionE() {
					goto BreakRecognize
				}
				return nil, nil
			}

			if ch != ':' {
				goto BreakRecognize
			}

		}

		return newRegexNode(nt, p.options), nil
	}

BreakRecognize:

	// break Recognize comes here

	return nil, p.getErr(ErrUnrecognizedGrouping, string(p.pattern[start:p.textpos()]))
}

// scans backslash specials and basics
func (p *parser) scanBackslash(scanOnly bool) (*regexNode, error) {

	if p.charsRight() == 0 {
		return nil, p.getErr(ErrIllegalEndEscape)
	}

	switch ch := p.rightChar(0); ch {
	case 'b', 'B':
		p.moveRight(1)
		return newRegexNode(p.typeFromCode(ch), p.options), nil

	case 'A', 'G', 'Z', 'z':
		// .NET/PCRE anchors: \A start of input, \G contiguous-match start, \Z end-before-a-final-
		// newline, \z absolute end. ECMAScript has NONE of them — 22.2.1 AtomEscape :: CharacterEscape
		// leaves them to IdentityEscape, and Annex B B.1.2's SourceCharacterIdentityEscape admits any
		// SourceCharacter but `c`, so /a\z/ matches the two characters "az". Only the ANCHOR spelling
		// was wrong: inside a class `[\z]` already reached scanCharEscape and produced the letter, so
		// the two spellings of one escape used to disagree. Falling through to scanBasicBackslash is
		// what gives the literal.
		if !p.useOptionE() {
			p.moveRight(1)
			return newRegexNode(p.typeFromCode(ch), p.options), nil
		}
		return p.scanBasicBackslash(scanOnly)

	case 'w', 'W':
		p.moveRight(1)
		negate := ch == 'W'
		if p.useOptionE() {
			// WordCharacters(rer) depends on the modifiers in scope — see ECMAWordCharSet.
			return newRegexNodeSet(ntSet, p.options, ECMAWordCharSet(negate, p.useOptionI(), p.mode)), nil
		}
		if p.useRE2() {
			if negate {
				return newRegexNodeSet(ntSet, p.options, NotECMAWordClass()), nil
			}
			return newRegexNodeSet(ntSet, p.options, ECMAWordClass()), nil
		}
		if negate {
			return newRegexNodeSet(ntSet, p.options, NotWordClass()), nil
		}
		return newRegexNodeSet(ntSet, p.options, WordClass()), nil

	case 's':
		p.moveRight(1)
		if p.useOptionE() {
			return newRegexNodeSet(ntSet, p.options, ECMASpaceClass()), nil
		} else if p.useRE2() {
			return newRegexNodeSet(ntSet, p.options, RE2SpaceClass()), nil
		}
		return newRegexNodeSet(ntSet, p.options, SpaceClass()), nil

	case 'S':
		p.moveRight(1)
		if p.useOptionE() {
			return newRegexNodeSet(ntSet, p.options, NotECMASpaceClass()), nil
		} else if p.useRE2() {
			return newRegexNodeSet(ntSet, p.options, NotRE2SpaceClass()), nil
		}
		return newRegexNodeSet(ntSet, p.options, NotSpaceClass()), nil

	case 'd':
		p.moveRight(1)
		if p.useOptionE() || p.useRE2() {
			return newRegexNodeSet(ntSet, p.options, ECMADigitClass()), nil
		}
		return newRegexNodeSet(ntSet, p.options, DigitClass()), nil

	case 'D':
		p.moveRight(1)
		if p.useOptionE() || p.useRE2() {
			return newRegexNodeSet(ntSet, p.options, NotECMADigitClass()), nil
		}
		return newRegexNodeSet(ntSet, p.options, NotDigitClass()), nil

	case 'p', 'P':
		if p.annexBIdentityP() {
			return p.scanBasicBackslash(scanOnly)
		}
		p.moveRight(1)
		if p.useUnicodeSets() {
			// A property of strings (\p{RGI_Emoji} etc.) lowers to an alternation of its sequences.
			save := p.textpos()
			if name, nerr := p.parsePropertyName(); nerr == nil {
				if set, ok := emojiStringPropertySet(name); ok {
					if ch == 'P' {
						// \P{property of strings} is an early error.
						return nil, p.getErr(ErrInvalidCharRange)
					}
					if len(set.strings) > 0 {
						return p.classSetToNode(set), nil
					}
					return newRegexNodeSet(ntSet, p.options, set), nil
				}
			}
			p.textto(save) // not a property of strings; parse as a normal category
		}
		prop, err := p.parseProperty()
		if err != nil {
			return nil, err
		}
		cc := &CharSet{}
		cc.addCategory(prop, (ch != 'p'), p.dotNetCategoryFold(p.useOptionI()), p.patternRaw)
		p.foldSet(cc, p.useOptionI())

		return newRegexNodeSet(ntSet, p.options, cc), nil

	default:
		return p.scanBasicBackslash(scanOnly)
	}
}

// Scans \-style backreferences and character escapes
func (p *parser) scanBasicBackslash(scanOnly bool) (*regexNode, error) {
	if p.charsRight() == 0 {
		return nil, p.getErr(ErrIllegalEndEscape)
	}
	angled := false
	k := false
	close := '\x00'

	backpos := p.textpos()
	ch := p.rightChar(0)

	// Allow \k<foo> instead of \<foo>, which is now deprecated.

	// Per Annex B.1.2 (ParsePattern): a NON-unicode pattern is parsed first with +NamedCaptureGroups
	// and, if that fails, re-parsed with ~NamedCaptureGroups — a grammar in which `AtomEscape :: k
	// GroupName` does not exist and `k` is therefore a plain SourceCharacterIdentityEscape. The
	// observable rule that falls out (and that every engine implements) is: `\k` is a named
	// backreference only when the pattern declares at least one GroupName, and always under /u or /v
	// (where the Annex B fallback parse does not apply at all). With no GroupName anywhere,
	// `/\k<a>/` is the literal text "k<a>" — see annexB/built-ins/RegExp/named-groups/
	// non-unicode-malformed.js — while `/(?<a>x)\k<b>/` and `/\k<a>/u` are SyntaxErrors.
	//
	// The test is capnameOccurs (one entry per `(?<name>` DECLARATION), NOT capnames: since the
	// ECMAScript slot assignment (assignNameSlotsE) started synthesizing a numeric placeholder name
	// for every UNNAMED slot, capnames is non-empty for any pattern at all — including group 0 — so
	// `len(p.capnames) > 0` had silently become "the pattern has a capture", not "…a group NAME".
	// Note, during the first (scanOnly) run we may not have all group names scanned, but that's ok.
	if ch == 'k' && (!p.useOptionE() || len(p.capnameOccurs) > 0 || p.useOptionU() || p.useUnicodeSets()) {
		if p.charsRight() >= 2 {
			p.moveRight(1)
			ch = p.moveRightGetChar()

			if ch == '<' || (!p.useOptionE() && ch == '\'') { // No support for \k'name' in ECMAScript
				angled = true
				if ch == '\'' {
					close = '\''
				} else {
					close = '>'
				}
			}
		}

		if !angled || p.charsRight() <= 0 {
			return nil, p.getErr(ErrMalformedNameRef)
		}

		ch = p.rightChar(0)
		k = true

	} else if !p.useOptionE() && (ch == '<' || ch == '\'') && p.charsRight() > 1 { // Note angle without \g
		angled = true
		if ch == '\'' {
			close = '\''
		} else {
			close = '>'
		}

		p.moveRight(1)
		ch = p.rightChar(0)
	}

	// Try to parse backreference: \<1> or \<cap>

	if angled && ch >= '0' && ch <= '9' {
		capnum, err := p.scanDecimal()
		if err != nil {
			return nil, err
		}

		if p.charsRight() > 0 && p.moveRightGetChar() == close {
			if p.isCaptureSlot(capnum) {
				return newRegexNodeM(ntRef, p.options, capnum), nil
			}
			return nil, p.getErr(ErrUndefinedBackRef, capnum)
		}
	} else if !angled && ch >= '1' && ch <= '9' { // Try to parse backreference or octal: \1
		capnum, err := p.scanDecimal()
		if err != nil {
			return nil, err
		}

		if scanOnly {
			return nil, nil
		}

		if p.isCaptureSlot(capnum) {
			return newRegexNodeM(ntRef, p.options, capnum), nil
		}
		if capnum <= 9 && !p.useOptionE() {
			return nil, p.getErr(ErrUndefinedBackRef, capnum)
		}

	} else if angled {
		capname := p.scanCapname()

		if capname != "" && p.charsRight() > 0 && p.moveRightGetChar() == close {

			if scanOnly {
				return nil, nil
			}

			if p.isCaptureName(capname) {
				return newRegexNodeM(ntRef, p.options, p.captureSlotFromName(capname)), nil
			}
			return nil, p.getErr(ErrUndefinedNameRef, capname)
		} else {
			if k {
				return nil, p.getErr(ErrMalformedNameRef)
			}
		}
	}

	// Not backreference: must be char code

	p.textto(backpos)
	ch, err := p.scanCharEscape(false)
	if err != nil {
		return nil, err
	}

	if scanOnly {
		return nil, nil
	}

	return newRegexNodeCh(ntOne, p.options, p.foldChar(ch)), nil
}

// Scans X for \p{X} or \P{X}
func (p *parser) parseProperty() (string, error) {
	if p.useOptionE() && (p.charsRight() == 0 || p.rightChar(0) != '{') {
		// ECMAScript has only the braced form: \pL is the PCRE extension.
		return "", p.getErr(ErrMalformedSlashP)
	}
	name, err := p.parsePropertyName()
	if err != nil {
		return "", err
	}
	if !isValidUnicodeCat(name) || p.useOptionE() && !isECMAProperty(name) {
		return "", p.getErr(ErrUnknownSlashP, name)
	}
	return name, nil
}

// parsePropertyName consumes a \pX or \p{Name} body and returns the raw name WITHOUT validating it
// against the unicode-category table — callers (notably v-flag properties of strings) decide how to
// interpret the name.
func (p *parser) parsePropertyName() (string, error) {
	// RE2 and PCRE supports \pX syntax (no {} and only 1 letter unicode cats supported)
	// since this is purely additive syntax it's not behind a flag
	if p.charsRight() >= 1 && p.rightChar(0) != '{' {
		return string(p.moveRightGetChar()), nil
	}

	if p.charsRight() < 3 {
		return "", p.getErr(ErrIncompleteSlashP)
	}
	ch := p.moveRightGetChar()
	if ch != '{' {
		return "", p.getErr(ErrMalformedSlashP)
	}

	startpos := p.textpos()
	for p.charsRight() > 0 {
		ch = p.moveRightGetChar()
		// '=' is allowed so ECMAScript \p{Property=Value} (e.g. \p{Script=Latin}) scans as one name.
		if !(IsWordChar(ch) || ch == '-' || ch == '=') {
			p.moveLeft()
			break
		}
	}
	capname := string(p.pattern[startpos:p.textpos()])

	if p.charsRight() == 0 || p.moveRightGetChar() != '}' {
		return "", p.getErr(ErrIncompleteSlashP)
	}
	return capname, nil
}

// Returns ReNode type for zero-length assertions with a \ code.
func (p *parser) typeFromCode(ch rune) nodeType {
	switch ch {
	case 'b':
		if p.useOptionE() {
			return ntECMABoundary
		}
		return ntBoundary
	case 'B':
		if p.useOptionE() {
			return ntNonECMABoundary
		}
		return ntNonboundary
	case 'A':
		return ntBeginning
	case 'G':
		return ntStart
	case 'Z':
		return ntEndZ
	case 'z':
		return ntEnd
	default:
		return ntNothing
	}
}

// Scans whitespace or x-mode comments.
func (p *parser) scanBlank() error {
	if p.useOptionX() {
		for {
			for p.charsRight() > 0 && isSpace(p.rightChar(0)) {
				p.moveRight(1)
			}

			if p.charsRight() == 0 {
				break
			}

			if p.rightChar(0) == '#' {
				for p.charsRight() > 0 && p.rightChar(0) != '\n' {
					p.moveRight(1)
				}
			} else if p.charsRight() >= 3 && p.rightChar(2) == '#' &&
				p.rightChar(1) == '?' && p.rightChar(0) == '(' {
				for p.charsRight() > 0 && p.rightChar(0) != ')' {
					p.moveRight(1)
				}
				if p.charsRight() == 0 {
					return p.getErr(ErrUnterminatedComment)
				}
				p.moveRight(1)
			} else {
				break
			}
		}
	} else {
		for {
			// `(?#comment)` is a .NET/PCRE inline comment. It is not in the ECMAScript grammar — `(?#`
			// is simply an unrecognized group opener there — so swallowing it would make a pattern that
			// must be an early error compile and run. Leaving it in place lets scanGroupOpen reject it.
			if p.useOptionE() || p.charsRight() < 3 || p.rightChar(2) != '#' ||
				p.rightChar(1) != '?' || p.rightChar(0) != '(' {
				return nil
			}

			for p.charsRight() > 0 && p.rightChar(0) != ')' {
				p.moveRight(1)
			}
			if p.charsRight() == 0 {
				return p.getErr(ErrUnterminatedComment)
			}
			p.moveRight(1)
		}
	}
	return nil
}

func (p *parser) scanCapname() string {
	if !p.useOptionE() {
		startpos := p.textpos()
		for p.charsRight() > 0 {
			if !IsWordChar(p.moveRightGetChar()) {
				p.moveLeft()
				break
			}
		}
		return string(p.pattern[startpos:p.textpos()])
	}
	// ECMAScript RegExpIdentifierName: identifier chars plus \u / \u{...} escapes (and 𐀀
	// surrogate pairs), decoded — independent of the /u flag. The decoded name is the canonical one a
	// \k<name> back-reference and the .groups key also resolve to.
	var name []rune
	for p.charsRight() > 0 {
		save := p.textpos()
		ch := p.rightChar(0)
		var cp rune
		if ch == '\\' {
			c, ok := p.scanCapnameEscape()
			if !ok {
				break
			}
			cp = c
		} else {
			cp = ch
			p.moveRight(1)
		}
		if (len(name) == 0 && !p.isCapNameStart(cp)) || (len(name) > 0 && !p.isCapNamePart(cp)) {
			p.textto(save) // this char isn't part of the name — leave it for the caller
			break
		}
		name = append(name, cp)
	}
	return string(name)
}

// scanCapnameEscape decodes a \u HexDigits4 / \u{ CodePoint } escape (coalescing a high+low surrogate
// pair) at the current position, consuming it on success. ok=false (position restored) if it is not a
// well-formed \u escape. Used only in ECMAScript mode for group names, where \u{...} is allowed
// regardless of the /u flag (a group name always denotes code points).
func (p *parser) scanCapnameEscape() (rune, bool) {
	save := p.textpos()
	if p.charsRight() < 2 || p.rightChar(0) != '\\' || p.rightChar(1) != 'u' {
		return 0, false
	}
	p.moveRight(2)
	if p.charsRight() > 0 && p.rightChar(0) == '{' {
		p.moveRight(1)
		cp, err := p.scanHexUntilBrace()
		if err != nil {
			p.textto(save)
			return 0, false
		}
		return cp, true
	}
	cp, err := p.scanHex(4)
	if err != nil {
		p.textto(save)
		return 0, false
	}
	if cp >= 0xD800 && cp <= 0xDBFF && p.charsRight() >= 6 && p.rightChar(0) == '\\' && p.rightChar(1) == 'u' && p.rightChar(2) != '{' {
		savePair := p.textpos()
		p.moveRight(2)
		if lo, lerr := p.scanHex(4); lerr == nil && lo >= 0xDC00 && lo <= 0xDFFF {
			cp = 0x10000 + (cp-0xD800)*0x400 + (lo - 0xDC00)
		} else {
			p.textto(savePair)
		}
	}
	return cp, true
}

// isCapNameStart/isCapNamePart classify a decoded group-name code point. In ECMAScript mode a group
// name is a RegExpIdentifierName: start = UnicodeIDStart | $ | _, continue = UnicodeIDContinue | $ | _ |
// ZWNJ | ZWJ (the UCD ID_Start/ID_Continue come from the Unicode 17 tables, not Go's lagging stdlib).
// Other modes keep the .NET word-character rule.
func (p *parser) isCapNameStart(ch rune) bool {
	if p.useOptionE() {
		return ch == '$' || ch == '_' || unicode.Is(IDStart, ch)
	}
	return IsWordChar(ch)
}

func (p *parser) isCapNamePart(ch rune) bool {
	if p.useOptionE() {
		return ch == '$' || ch == '_' || ch == '‌' || ch == '‍' || unicode.Is(IDContinue, ch)
	}
	return IsWordChar(ch)
}

// capNameMayStart reports whether ch can begin a group name here: an identifier-start char, or (in
// ECMAScript) a backslash that begins a \u escape (scanCapname validates the decoded code point).
func (p *parser) capNameMayStart(ch rune) bool {
	return p.isCapNameStart(ch) || (p.useOptionE() && ch == '\\')
}

// Scans contents of [] (not including []'s), and converts to a set.
func (p *parser) scanCharSet(caseInsensitive, scanOnly bool) (*CharSet, error) {
	if p.useUnicodeSets() {
		start := p.textpos()
		cc, err := p.scanClassSetExpression(caseInsensitive, scanOnly)
		// Constructs the v-mode parser doesn't implement yet (\q{...} string disjunctions,
		// properties of strings) ask to fall back to the legacy class parser, preserving prior
		// behavior for those patterns instead of regressing them.
		if err != errClassSetFallback {
			return cc, err
		}
		p.textto(start)
	}

	ch := '\x00'
	chPrev := '\x00'
	inRange := false
	firstChar := true
	closed := false

	var cc *CharSet
	if !scanOnly {
		cc = &CharSet{}
	}

	if p.charsRight() > 0 && p.rightChar(0) == '^' {
		p.moveRight(1)
		if !scanOnly {
			cc.negate = true
		}
	}

	for ; p.charsRight() > 0; firstChar = false {
		fTranslatedChar := false
		ch = p.moveRightGetChar()
		if ch == ']' {
			if !firstChar {
				closed = true
				break
			} else if p.useOptionE() {
				if !scanOnly {
					cc.addRanges(NoneClass().ranges)
				}
				closed = true
				break
			}

		} else if ch == '\\' && p.charsRight() > 0 {
			switch ch = p.moveRightGetChar(); ch {
			case 'D', 'd':
				if !scanOnly {
					if inRange {
						return nil, p.getErr(ErrBadClassInCharRange, ch)
					}
					cc.addDigit(p.useOptionE() || p.useRE2(), ch == 'D', p.patternRaw)
				}
				continue

			case 'S', 's':
				if !scanOnly {
					if inRange {
						return nil, p.getErr(ErrBadClassInCharRange, ch)
					}
					cc.addSpace(p.useOptionE(), p.useRE2(), ch == 'S')
				}
				continue

			case 'W', 'w':
				if !scanOnly {
					if inRange {
						return nil, p.getErr(ErrBadClassInCharRange, ch)
					}

					if p.useOptionE() {
						cc.addWordECMA(ch == 'W', caseInsensitive, p.mode)
					} else {
						cc.addWord(p.useRE2(), ch == 'W')
					}
				}
				continue

			case 'p', 'P':
				if p.annexBIdentityP() {
					// Annex B: a literal "p"/"P", handled like any other IdentityEscape below.
					p.moveLeft()
					var err error
					if ch, err = p.scanCharEscape(true); err != nil {
						return nil, err
					}
					fTranslatedChar = true
					break
				}
				if !scanOnly {
					if inRange {
						return nil, p.getErr(ErrBadClassInCharRange, ch)
					}
					prop, err := p.parseProperty()
					if err != nil {
						return nil, err
					}
					cc.addCategory(prop, (ch != 'p'), p.dotNetCategoryFold(caseInsensitive), p.patternRaw)
				} else {
					p.parseProperty()
				}

				continue

			case '-':
				if !scanOnly {
					cc.addRange(ch, ch)
				}
				continue

			default:
				p.moveLeft()
				var err error
				ch, err = p.scanCharEscape(true) // non-literal character
				if err != nil {
					return nil, err
				}
				fTranslatedChar = true
				break // this break will only break out of the switch
			}
		} else if ch == '[' {
			// This is code for Posix style properties - [:Ll:] or [:IsTibetan:].
			// It currently doesn't do anything other than skip the whole thing!
			if p.charsRight() > 0 && p.rightChar(0) == ':' && !inRange {
				savePos := p.textpos()

				p.moveRight(1)
				negate := false
				if p.charsRight() > 1 && p.rightChar(0) == '^' {
					negate = true
					p.moveRight(1)
				}

				nm := p.scanCapname() // snag the name
				if !scanOnly && p.useRE2() {
					// look up the name since these are valid for RE2
					// add the group based on the name
					if ok := cc.addNamedASCII(nm, negate); !ok {
						return nil, p.getErr(ErrInvalidCharRange)
					}
				}
				if p.charsRight() < 2 || p.moveRightGetChar() != ':' || p.moveRightGetChar() != ']' {
					p.textto(savePos)
				} else if p.useRE2() {
					// move on
					continue
				}
			}
		}

		if inRange {
			inRange = false
			if !scanOnly {
				if ch == '[' && !fTranslatedChar && !firstChar && !p.useOptionE() {
					// We thought we were in a range, but we're actually starting a subtraction.
					// In that case, we'll add chPrev to our char class, skip the opening [, and
					// scan the new character class recursively.
					//
					// .NET only: ECMAScript has no class subtraction (the `v` flag's `--` is parsed
					// elsewhere, by scanClassSetExpression). `[a-[b]]` is therefore an ordinary
					// ClassRange from 'a' (U+0061) to '[' (U+005B), i.e. a reversed range and an
					// early error — which is exactly what the range arm below reports.
					cc.addChar(chPrev)
					sub, err := p.scanCharSet(caseInsensitive, false)
					if err != nil {
						return nil, err
					}
					cc.addSubtraction(sub)

					if p.charsRight() > 0 && p.rightChar(0) != ']' {
						return nil, p.getErr(ErrSubtractionMustBeLast)
					}
				} else {
					// a regular range, like a-z
					if chPrev > ch {
						return nil, p.getErr(ErrReversedCharRange, chPrev, ch)
					}
					cc.addRange(chPrev, ch)
				}
			}
		} else if p.charsRight() >= 2 && p.rightChar(0) == '-' && p.rightChar(1) != ']' {
			// this could be the start of a range
			chPrev = ch
			inRange = true
			p.moveRight(1)
		} else if p.charsRight() >= 1 && ch == '-' && !fTranslatedChar && p.rightChar(0) == '[' && !firstChar &&
			!p.useOptionE() {
			// we aren't in a range, and now there is a subtraction.  Usually this happens
			// only when a subtraction follows a range, like [a-z-[b]]. .NET only, as above: in
			// ECMAScript `[\w-[b]]` is the four members {\w, '-', '[', 'b'} and the class ends at the
			// first `]`, leaving the second one a literal — so it does NOT match a bare "a".
			if !scanOnly {
				p.moveRight(1)
				sub, err := p.scanCharSet(caseInsensitive, false)
				if err != nil {
					return nil, err
				}
				cc.addSubtraction(sub)

				if p.charsRight() > 0 && p.rightChar(0) != ']' {
					return nil, p.getErr(ErrSubtractionMustBeLast)
				}
			} else {
				p.moveRight(1)
				p.scanCharSet(caseInsensitive, true)
			}
		} else {
			if !scanOnly {
				cc.addRange(ch, ch)
			}
		}
	}

	if !closed {
		return nil, p.getErr(ErrUnterminatedBracket)
	}

	if !scanOnly {
		p.foldSet(cc, caseInsensitive)
	}

	return cc, nil
}

// errClassSetFallback is an internal sentinel: the v-mode class parser returns it when it hits a
// construct it doesn't implement yet, asking scanCharSet to rewind and use the legacy parser.
var errClassSetFallback = &Error{Code: "v-mode class fallback (internal)"}

// ---- ECMAScript `v`-flag extended character classes (ES2025 ClassSetExpression) ----
//
// scanClassSetExpression parses a class body (after the opening '[') under the `v` flag, supporting
// union (juxtaposition), intersection (&&), difference (--), nested classes and ranges. Case-folding
// of ranges is applied once at the top here; categories are folded as they're parsed. Strings
// (\q{...}) and properties-of-strings are not yet supported and produce a parse error, which leaves
// such patterns unsupported (compile failure) rather than silently mismatching.
func (p *parser) scanClassSetExpression(caseInsensitive, scanOnly bool) (*CharSet, error) {
	cc, err := p.scanClassSetClass(caseInsensitive, scanOnly)
	if err != nil {
		return nil, err
	}
	if !scanOnly {
		p.foldSet(cc, caseInsensitive)
	}
	return cc, nil
}

// classSetPeekDouble reports whether the next two chars are the reserved double punctuator ch+ch
// ("&&" for intersection, "--" for difference).
func (p *parser) classSetPeekDouble(ch rune) bool {
	return p.charsRight() >= 2 && p.rightChar(0) == ch && p.rightChar(1) == ch
}

// classSetToNode lowers a v-mode class that contains \q{...} strings into an alternation of the
// strings (longest first, so greedy matching prefers longer ones) followed by the character part.
// Callers only invoke this when cc.strings is non-empty.
func (p *parser) classSetToNode(cc *CharSet) *regexNode {
	alt := newRegexNode(ntAlternate, p.options)
	strs := append([][]rune(nil), cc.strings...)
	sort.SliceStable(strs, func(i, j int) bool { return len(strs[i]) > len(strs[j]) })
	for _, s := range strs {
		switch len(s) {
		case 0:
			alt.addChild(newRegexNode(ntEmpty, p.options))
		case 1:
			alt.addChild(newRegexNodeCh(ntOne, p.options, s[0]))
		default:
			alt.addChild(newRegexNodeStr(ntMulti, p.options, s))
		}
	}
	if cc.hasCharPart() {
		alt.addChild(newRegexNodeSet(ntSet, p.options, cc))
	}
	return alt
}

// scanClassSetClass parses one [...] body (without the case-fold pass — see scanClassSetExpression).
func (p *parser) scanClassSetClass(caseInsensitive, scanOnly bool) (*CharSet, error) {
	negate := false
	if p.charsRight() > 0 && p.rightChar(0) == '^' {
		p.moveRight(1)
		negate = true
	}

	// empty class: [] / [^]
	if p.charsRight() > 0 && p.rightChar(0) == ']' {
		p.moveRight(1)
		if scanOnly {
			return nil, nil
		}
		return &CharSet{negate: negate}, nil
	}

	first, firstCh, firstIsChar, err := p.scanClassSetOperand(caseInsensitive, scanOnly)
	if err != nil {
		return nil, err
	}

	var res *CharSet
	switch {
	case p.classSetPeekDouble('&'):
		res, err = p.scanClassSetChain(opIntersect, first, negate, caseInsensitive, scanOnly)
	case p.classSetPeekDouble('-'):
		res, err = p.scanClassSetChain(opDifference, first, negate, caseInsensitive, scanOnly)
	default:
		res, err = p.scanClassSetUnion(first, firstCh, firstIsChar, negate, caseInsensitive, scanOnly)
	}
	if err != nil {
		return nil, err
	}
	if !scanOnly && res.negate && len(res.strings) > 0 {
		// ES2025 early error: a negated class may not contain strings.
		return nil, p.getErr(ErrInvalidCharRange)
	}
	return res, nil
}

// scanClassSetChain parses the tail of an intersection (&&) or difference (--) expression, the first
// operand already parsed. ES forbids mixing the two, and operands are not ranges.
func (p *parser) scanClassSetChain(op setOp, first *CharSet, negate, caseInsensitive, scanOnly bool) (*CharSet, error) {
	opCh := '&'
	if op == opDifference {
		opCh = '-'
	}
	operands := []*CharSet{first}
	for p.classSetPeekDouble(opCh) {
		p.moveRight(2)
		next, _, _, err := p.scanClassSetOperand(caseInsensitive, scanOnly)
		if err != nil {
			return nil, err
		}
		operands = append(operands, next)
	}
	if p.charsRight() == 0 || p.rightChar(0) != ']' {
		// a mixed/garbled operator chain, or unterminated
		return nil, p.getErr(ErrInvalidCharRange)
	}
	p.moveRight(1)
	if scanOnly {
		return nil, nil
	}
	res := &CharSet{op: op, operands: operands, negate: negate}
	// strings half: the character half is handled lazily by the composite CharSet (CharIn).
	switch op {
	case opIntersect:
		strs := operands[0].strings
		for _, o := range operands[1:] {
			strs = intersectStringSets(strs, o.strings)
		}
		res.strings = strs
	case opDifference:
		var rest [][]rune
		for _, o := range operands[1:] {
			rest = unionStringSets(rest, o.strings)
		}
		res.strings = diffStringSets(operands[0].strings, rest)
	}
	return res, nil
}

// scanClassSetUnion parses a union (juxtaposition) class body, the first operand already parsed.
// Flattenable members (plain ranges/categories) are merged into a single leaf accumulator; nested
// composite/negated members are kept as union operands.
func (p *parser) scanClassSetUnion(first *CharSet, firstCh rune, firstIsChar, negate, caseInsensitive, scanOnly bool) (*CharSet, error) {
	var acc *CharSet
	var extra []*CharSet
	var strs [][]rune
	if !scanOnly {
		acc = &CharSet{}
	}
	addOperand := func(s *CharSet) {
		if scanOnly || s == nil {
			return
		}
		strs = unionStringSets(strs, s.strings)
		if !s.hasCharPart() {
			return // strings-only operand (e.g. \q{ab|cd}); strings collected above
		}
		if s.op == opNone && !s.negate && s.sub == nil {
			acc.addSet(*s)
		} else {
			extra = append(extra, s)
		}
	}

	pendingChar := firstIsChar
	pendingCh := firstCh
	if !firstIsChar {
		addOperand(first)
	}

	for {
		if p.charsRight() == 0 {
			return nil, p.getErr(ErrUnterminatedBracket)
		}
		c := p.rightChar(0)

		// range: a pending single char, a lone '-' (not '--'), then a char upper bound
		if pendingChar && c == '-' && p.charsRight() >= 2 && p.rightChar(1) != '-' && p.rightChar(1) != ']' {
			p.moveRight(1) // consume '-'
			_, hiCh, hiIsChar, err := p.scanClassSetOperand(caseInsensitive, scanOnly)
			if err != nil {
				return nil, err
			}
			if !hiIsChar {
				return nil, p.getErr(ErrInvalidCharRange)
			}
			if !scanOnly {
				if pendingCh > hiCh {
					return nil, p.getErr(ErrReversedCharRange, pendingCh, hiCh)
				}
				acc.addRange(pendingCh, hiCh)
			}
			pendingChar = false
			continue
		}

		if pendingChar {
			if !scanOnly {
				acc.addChar(pendingCh)
			}
			pendingChar = false
		}

		if c == ']' {
			p.moveRight(1)
			break
		}

		// reserved double punctuators may not appear inside a union
		if p.classSetPeekDouble('&') || p.classSetPeekDouble('-') {
			return nil, p.getErr(ErrInvalidCharRange)
		}

		s, sCh, sIsChar, err := p.scanClassSetOperand(caseInsensitive, scanOnly)
		if err != nil {
			return nil, err
		}
		if sIsChar {
			pendingChar = true
			pendingCh = sCh
		} else {
			addOperand(s)
		}
	}

	if scanOnly {
		return nil, nil
	}
	if len(extra) == 0 {
		acc.negate = negate
		acc.strings = strs
		return acc, nil
	}
	operands := extra
	if acc.hasCharPart() {
		operands = append([]*CharSet{acc}, extra...)
	}
	return &CharSet{op: opUnion, operands: operands, negate: negate, strings: strs}, nil
}

// scanClassSetOperand parses a single ClassSetOperand: a nested class, an escape (\d \w \s \p \q, char
// escapes), or a literal ClassSetCharacter. When the operand is a single character it is returned via
// (ch, isChar=true) so the union loop can detect ranges. A \q{...} operand returns a set with strings.
func (p *parser) scanClassSetOperand(caseInsensitive, scanOnly bool) (cc *CharSet, ch rune, isChar bool, err error) {
	if p.charsRight() == 0 {
		return nil, 0, false, p.getErr(ErrUnterminatedBracket)
	}
	c := p.rightChar(0)
	switch {
	case c == '[':
		p.moveRight(1)
		nested, e := p.scanClassSetClass(caseInsensitive, scanOnly)
		return nested, 0, false, e
	case c == '\\':
		return p.scanClassSetEscape(caseInsensitive, scanOnly)
	case c == ']':
		return nil, 0, false, p.getErr(ErrUnterminatedBracket)
	case isClassSetSyntaxChar(c):
		// ( ) { } / | - must be escaped in a v-mode class; bail rather than mis-parse
		return nil, 0, false, p.getErr(ErrInvalidCharRange)
	default:
		p.moveRight(1)
		if scanOnly {
			return nil, c, true, nil
		}
		s := &CharSet{}
		s.addChar(c)
		return s, c, true, nil
	}
}

// isClassSetSyntaxChar reports the ClassSetSyntaxCharacters that must be escaped to appear literally
// inside a v-mode class. '[', ']' and '\' are handled by the caller before this is consulted.
func isClassSetSyntaxChar(c rune) bool {
	switch c {
	case '(', ')', '{', '}', '/', '|', '-':
		return true
	}
	return false
}

// scanClassSetEscape parses an escape that starts a ClassSetOperand (the leading '\' is current).
func (p *parser) scanClassSetEscape(caseInsensitive, scanOnly bool) (cc *CharSet, ch rune, isChar bool, err error) {
	p.moveRight(1) // consume '\'
	if p.charsRight() == 0 {
		return nil, 0, false, p.getErr(ErrIllegalEndEscape)
	}
	c := p.rightChar(0)
	switch c {
	case 'd', 'D', 's', 'S', 'w', 'W':
		p.moveRight(1)
		if scanOnly {
			return nil, 0, false, nil
		}
		s := &CharSet{}
		switch c {
		case 'd', 'D':
			s.addDigit(p.useOptionE() || p.useRE2(), c == 'D', p.patternRaw)
		case 's', 'S':
			s.addSpace(p.useOptionE(), p.useRE2(), c == 'S')
		case 'w', 'W':
			if p.useOptionE() {
				s.addWordECMA(c == 'W', caseInsensitive, p.mode)
			} else {
				s.addWord(p.useRE2(), c == 'W')
			}
		}
		return s, 0, false, nil
	case 'p', 'P':
		p.moveRight(1)
		save := p.textpos()
		if name, nerr := p.parsePropertyName(); nerr == nil {
			if set, ok := emojiStringPropertySet(name); ok {
				if c == 'P' {
					// \P{property of strings} is an early error.
					return nil, 0, false, p.getErr(ErrInvalidCharRange)
				}
				if scanOnly {
					return nil, 0, false, nil
				}
				return set, 0, false, nil
			}
		}
		p.textto(save)
		prop, e := p.parseProperty()
		if e != nil {
			// Unknown (non-string) property or malformed \p: defer to the legacy parser, which
			// reproduces the same outcome.
			return nil, 0, false, errClassSetFallback
		}
		if scanOnly {
			return nil, 0, false, nil
		}
		s := &CharSet{}
		s.addCategory(prop, c == 'P', p.dotNetCategoryFold(caseInsensitive), p.patternRaw)
		return s, 0, false, nil
	case 'q':
		p.moveRight(1) // consume 'q'
		alts, e := p.scanClassStringDisjunction(scanOnly)
		if e != nil {
			return nil, 0, false, e
		}
		if scanOnly {
			return nil, 0, false, nil
		}
		s := &CharSet{}
		for _, a := range alts {
			s.addString(a)
		}
		return s, 0, false, nil
	default:
		r, e := p.scanCharEscape(true)
		if e != nil {
			return nil, 0, false, e
		}
		if scanOnly {
			return nil, r, true, nil
		}
		s := &CharSet{}
		s.addChar(r)
		return s, r, true, nil
	}
}

// scanClassStringDisjunction parses \q{ alt | alt | ... } (the leading \q already consumed, current
// char is '{'). Each alternative is a possibly-empty sequence of ClassSetCharacters / char escapes.
func (p *parser) scanClassStringDisjunction(scanOnly bool) ([][]rune, error) {
	if p.charsRight() == 0 || p.moveRightGetChar() != '{' {
		return nil, p.getErr(ErrInvalidCharRange)
	}
	var alts [][]rune
	cur := []rune{}
	for {
		if p.charsRight() == 0 {
			return nil, p.getErr(ErrUnterminatedBracket) // unterminated \q{
		}
		c := p.moveRightGetChar()
		switch c {
		case '}':
			alts = append(alts, cur)
			if scanOnly {
				return nil, nil
			}
			return alts, nil
		case '|':
			alts = append(alts, cur)
			cur = []rune{}
		case '\\':
			r, err := p.scanCharEscape(true) // positioned just after '\', as scanCharEscape expects
			if err != nil {
				return nil, err
			}
			cur = append(cur, r)
		default:
			cur = append(cur, c)
		}
	}
}

// scanQuantifierBound scans a `{m,n}` bound. Unlike a capture-group number, a quantifier's MV is
// allowed to be an arbitrarily large integer (`QuantifierPrefix :: { DecimalDigits }` puts no bound on
// it), so `/b{9007199254740991}/` is a VALID pattern and must not be a SyntaxError. The count
// SATURATES at 2^31-1 instead: no subject string reachable here is 2^31 characters long, so a
// saturated bound accepts and rejects exactly the same inputs as the true one.
func (p *parser) scanQuantifierBound() int {
	i := 0
	for p.charsRight() > 0 {
		d := int(p.rightChar(0) - '0')
		if d < 0 || d > 9 {
			break
		}
		p.moveRight(1)
		if i > maxValueDiv10 || (i == maxValueDiv10 && d > maxValueMod10) {
			i = math.MaxInt32 // stays saturated: every later digit re-takes this branch
			continue
		}
		i = i*10 + d
	}
	return i
}

// Scans any number of decimal digits (pegs value at 2^31-1 if too large)
func (p *parser) scanDecimal() (int, error) {
	i := 0
	var d int

	for p.charsRight() > 0 {
		d = int(p.rightChar(0) - '0')
		if d < 0 || d > 9 {
			break
		}
		p.moveRight(1)

		if i > maxValueDiv10 || (i == maxValueDiv10 && d > maxValueMod10) {
			return 0, p.getErr(ErrCaptureGroupOutOfRange)
		}

		i *= 10
		i += d
	}

	return int(i), nil
}

// Returns true for options allowed only at the top level
func isOnlyTopOption(option RegexOptions) bool {
	return option == RightToLeft || option == ECMAScript || option == RE2
}

// Scans cimsx-cimsx option string, stops at the first unrecognized char.
func (p *parser) scanOptions() {

	for off := false; p.charsRight() > 0; p.moveRight(1) {
		ch := p.rightChar(0)

		if ch == '-' {
			off = true
		} else if ch == '+' {
			off = false
		} else {
			option := optionFromCode(ch)
			if option == 0 || isOnlyTopOption(option) {
				return
			}

			if off {
				p.options &= ^option
			} else {
				p.options |= option
			}
		}
	}
}

// Scans \ code for escape codes that map to single unicode chars, in a class when inClass.
func (p *parser) scanCharEscape(inClass bool) (r rune, err error) {

	ch := p.moveRightGetChar()

	if ch >= '0' && ch <= '7' {
		p.moveLeft()
		return p.scanOctal(), nil
	}

	pos := p.textpos()

	switch ch {
	case 'x':
		// support for \x{HEX} syntax from Perl and PCRE
		if p.charsRight() > 0 && p.rightChar(0) == '{' {
			if p.useOptionE() {
				return ch, nil
			}
			p.moveRight(1)
			return p.scanHexUntilBrace()
		} else {
			r, err = p.scanHex(2)
		}
	case 'u':
		// ECMAscript suppot \u{HEX} only if `u` is also set
		if p.useOptionE() && p.useOptionU() && p.charsRight() > 0 && p.rightChar(0) == '{' {
			p.moveRight(1)
			return p.scanHexUntilBrace()
		} else {
			r, err = p.scanHex(4)
			// Under /u, a \uHIGH\uLOW surrogate-escape pair is one code point (UTF-16 decoding of the
			// pattern), so `[𝌆]` / `𝌆` matches the astral character U+1D306.
			if err == nil && p.useOptionE() && p.useOptionU() && r >= 0xD800 && r <= 0xDBFF &&
				p.charsRight() >= 6 && p.rightChar(0) == '\\' && p.rightChar(1) == 'u' && p.rightChar(2) != '{' {
				save := p.textpos()
				p.moveRight(2) // consume the "\u"
				if lo, lerr := p.scanHex(4); lerr == nil && lo >= 0xDC00 && lo <= 0xDFFF {
					r = 0x10000 + (r-0xD800)*0x400 + (lo - 0xDC00)
				} else {
					p.textto(save) // not a trailing low surrogate — keep the lone high surrogate
				}
			}
		}
	case 'a':
		// ECMAScript's ControlEscape is exactly `f n r t v` (22.2.1 CharacterEscape), so \a is NOT the
		// bell character it is in .NET/Perl: it falls through to IdentityEscape and matches a literal
		// "a". Same for \e (ESC in .NET). Both keep their control-character meaning for a
		// non-ECMAScript pattern. (\b stays U+0008 — that IS ClassEscape :: b in ECMAScript.)
		if p.useOptionE() {
			return ch, nil
		}
		return '\u0007', nil
	case 'b':
		return '\b', nil
	case 'e':
		if p.useOptionE() {
			return ch, nil
		}
		return '\u001B', nil
	case 'f':
		return '\f', nil
	case 'n':
		return '\n', nil
	case 'r':
		return '\r', nil
	case 't':
		return '\t', nil
	case 'v':
		return '\u000B', nil
	case 'c':
		if p.useOptionE() {
			return p.scanECMAControl(inClass), nil
		}
		r, err = p.scanControl()
	default:
		if !p.useOptionE() && !p.useRE2() && IsWordChar(ch) {
			return 0, p.getErr(ErrUnrecognizedEscape, string(ch))
		}
		return ch, nil
	}
	if err != nil && p.useOptionE() {
		p.textto(pos)
		return ch, nil
	}
	return
}

// scanECMAControl reads ECMAScript's \c past its c: an ASCII letter, or in a class Annex B's digit or
// _, gives that character's low five bits; anything else leaves a lone \, with the c read next as
// Annex B has it. The unicode modes refuse that \ before a pattern reaches this parser.
func (p *parser) scanECMAControl(inClass bool) rune {
	if p.charsRight() > 0 {
		ch := p.rightChar(0)
		if l := ch &^ ('a' ^ 'A'); l >= 'A' && l <= 'Z' || inClass && (ch >= '0' && ch <= '9' || ch == '_') {
			p.moveRight(1)
			return ch & 0x1F
		}
	}
	p.moveLeft()
	return '\\'
}

// Grabs and converts an ascii control character
func (p *parser) scanControl() (rune, error) {
	if p.charsRight() <= 0 {
		return 0, p.getErr(ErrMissingControl)
	}

	ch := p.moveRightGetChar()

	// \ca interpreted as \cA

	if ch >= 'a' && ch <= 'z' {
		ch = (ch - ('a' - 'A'))
	}
	ch = (ch - '@')
	if ch >= 0 && ch < ' ' {
		return ch, nil
	}

	return 0, p.getErr(ErrUnrecognizedControl)

}

// Scan hex digits until we hit a closing brace.
// Non-hex digits, hex value too large for UTF-8, or running out of chars are errors
func (p *parser) scanHexUntilBrace() (rune, error) {
	// PCRE spec reads like unlimited hex digits are allowed, but unicode has a limit
	// so we can enforce that
	i := 0
	hasContent := false

	for p.charsRight() > 0 {
		ch := p.moveRightGetChar()
		if ch == '}' {
			// hit our close brace, we're done here
			// prevent \x{}
			if !hasContent {
				return 0, p.getErr(ErrTooFewHex)
			}
			return rune(i), nil
		}
		hasContent = true
		// no brace needs to be hex digit
		d := hexDigit(ch)
		if d < 0 {
			return 0, p.getErr(ErrMissingBrace)
		}

		i *= 0x10
		i += d

		if i > unicode.MaxRune {
			return 0, p.getErr(ErrInvalidHex)
		}
	}

	// we only make it here if we run out of digits without finding the brace
	return 0, p.getErr(ErrMissingBrace)
}

// Scans exactly c hex digits (c=2 for \xFF, c=4 for \uFFFF)
func (p *parser) scanHex(c int) (rune, error) {

	i := 0

	if p.charsRight() >= c {
		for c > 0 {
			d := hexDigit(p.moveRightGetChar())
			if d < 0 {
				break
			}
			i *= 0x10
			i += d
			c--
		}
	}

	if c > 0 {
		return 0, p.getErr(ErrTooFewHex)
	}

	return rune(i), nil
}

// Returns n <= 0xF for a hex digit.
func hexDigit(ch rune) int {

	if d := uint(ch - '0'); d <= 9 {
		return int(d)
	}

	if d := uint(ch - 'a'); d <= 5 {
		return int(d + 0xa)
	}

	if d := uint(ch - 'A'); d <= 5 {
		return int(d + 0xa)
	}

	return -1
}

// Scans up to three octal digits (stops before exceeding 0377).
func (p *parser) scanOctal() rune {
	// Consume octal chars only up to 3 digits and value 0377

	c := 3

	if c > p.charsRight() {
		c = p.charsRight()
	}

	//we know the first char is good because the caller had to check
	i := 0
	d := int(p.rightChar(0) - '0')
	for c > 0 && d <= 7 && d >= 0 {
		if i >= 0x20 && p.useOptionE() {
			break
		}
		i *= 8
		i += d
		c--

		p.moveRight(1)
		if !p.rightMost() {
			d = int(p.rightChar(0) - '0')
		}
	}

	// Octal codes only go up to 255.  Any larger and the behavior that Perl follows
	// is simply to truncate the high bits.
	i &= 0xFF

	return rune(i)
}

// Returns the current parsing position.
func (p *parser) textpos() int {
	return p.currentPos
}

// Zaps to a specific parsing position.
func (p *parser) textto(pos int) {
	p.currentPos = pos
}

// Returns the char at the right of the current parsing position and advances to the right.
func (p *parser) moveRightGetChar() rune {
	ch := p.pattern[p.currentPos]
	p.currentPos++
	return ch
}

// Moves the current position to the right.
func (p *parser) moveRight(i int) {
	// default would be 1
	p.currentPos += i
}

// Moves the current parsing position one to the left.
func (p *parser) moveLeft() {
	p.currentPos--
}

// Returns the char left of the current parsing position.
func (p *parser) charAt(i int) rune {
	return p.pattern[i]
}

// Returns the char i chars right of the current parsing position.
func (p *parser) rightChar(i int) rune {
	// default would be 0
	return p.pattern[p.currentPos+i]
}

// Number of characters to the right of the current parsing position.
func (p *parser) charsRight() int {
	return len(p.pattern) - p.currentPos
}

func (p *parser) rightMost() bool {
	return p.currentPos == len(p.pattern)
}

// Looks up the slot number for a given name
func (p *parser) captureSlotFromName(capname string) int {
	return p.capnames[capname]
}

// True if the capture slot was noted
func (p *parser) isCaptureSlot(i int) bool {
	if p.caps != nil {
		_, ok := p.caps[i]
		return ok
	}

	return (i >= 0 && i < p.capsize)
}

// Looks up the slot number for a given name
func (p *parser) isCaptureName(capname string) bool {
	if p.capnames == nil {
		return false
	}

	_, ok := p.capnames[capname]
	return ok
}

// option shortcuts

// True if N option disabling '(' autocapture is on.
func (p *parser) useOptionN() bool {
	return (p.options & ExplicitCapture) != 0
}

// True if I option enabling case-insensitivity is on.
func (p *parser) useOptionI() bool {
	return (p.options & IgnoreCase) != 0
}

// True if M option altering meaning of $ and ^ is on.
func (p *parser) useOptionM() bool {
	return (p.options & Multiline) != 0
}

// True if S option altering meaning of . is on.
func (p *parser) useOptionS() bool {
	return (p.options & Singleline) != 0
}

// True if X option enabling whitespace/comment mode is on.
func (p *parser) useOptionX() bool {
	return (p.options & IgnorePatternWhitespace) != 0
}

// True if E option enabling ECMAScript behavior on.
func (p *parser) useOptionE() bool {
	return (p.options & ECMAScript) != 0
}

// true to use RE2 compatibility parsing behavior.
func (p *parser) useRE2() bool {
	return (p.options & RE2) != 0
}

// True if U option enabling ECMAScript's Unicode behavior on.
func (p *parser) useOptionU() bool {
	return (p.options & Unicode) != 0
}

// True if the V option (ECMAScript `v` flag, extended character classes) is on.
func (p *parser) useUnicodeSets() bool {
	return (p.options & UnicodeSets) != 0
}

// foldChar canonicalizes a literal pattern character when case-insensitivity is in scope. Half of the
// comparison: the runner canonicalizes the subject character the same way (see syntax/casefold.go).
func (p *parser) foldChar(ch rune) rune {
	if !p.useOptionI() {
		return ch
	}
	if p.mode.IsECMA() {
		return p.mode.Canonicalize(ch)
	}
	return unicode.ToLower(ch)
}

// foldSet canonicalizes a set when case-insensitivity is in scope, and returns it for chaining. The
// class scanners carry their own `caseInsensitive` argument (they are also used in scan-only mode),
// so ci is explicit rather than read from the options.
//
// The fixed escapes \d \D \s \S \w \W do NOT go through this and do not need to: their sets are
// already closed under both canonicalizations (every case-varying character's image is a letter, and
// each of those sets either contains a-zA-Z entirely or contains none of it), and a bare escape is
// far more common than a class, so it is not worth a table walk per occurrence.
func (p *parser) foldSet(cc *CharSet, ci bool) *CharSet {
	if !ci {
		return cc
	}
	if p.mode.IsECMA() {
		cc.addCanonicalECMA(p.mode)
	} else {
		cc.addLowercase()
	}
	return cc
}

// annexBIdentityP reports whether `\p` / `\P` here is a property escape or just the letter. Property
// escapes are UnicodeMode-only: without `u` or `v`, Annex B's SourceCharacterIdentityEscape (B.1.2)
// makes `\p` a literal "p", so /\p{L}/ matches the four characters "p{L}" and NOT every letter — `{L}`
// is an ExtendedPatternCharacter run, not a quantifier. A non-ECMAScript (.NET) pattern keeps
// \p{Name} as a property, which is where this engine's unconditional handling came from.
func (p *parser) annexBIdentityP() bool {
	return p.useOptionE() && !p.useOptionU() && !p.useUnicodeSets()
}

// dotNetCategoryFold reports whether addCategory should apply the .NET "\p{Ll}, \p{Lu} and \p{Lt} all
// match each other under IgnoreCase" rule. That rule is a coarse stand-in for canonicalization and is
// wrong for ECMAScript in both directions — it cannot see \P{Lu} (a negated category still has to
// gain 'A', because 'a' is a member whose Canonicalize is 'A') and it over-matches letters whose case
// partner is in neither category — so in ECMAScript mode addCanonicalECMA does the work instead.
func (p *parser) dotNetCategoryFold(ci bool) bool {
	return ci && !p.mode.IsECMA()
}

// True if options stack is empty.
func (p *parser) emptyOptionsStack() bool {
	return len(p.optionsStack) == 0
}

// Finish the current quantifiable (when a quantifier is not found or is not possible)
func (p *parser) addConcatenate() {
	// The first (| inside a Testgroup group goes directly to the group
	p.concatenation.addChild(p.unit)
	p.unit = nil
}

// Finish the current quantifiable (when a quantifier is found)
func (p *parser) addConcatenate3(lazy bool, min, max int) {
	p.concatenation.addChild(p.unit.makeQuantifier(lazy, min, max))
	p.unit = nil
}

// Sets the current unit to a single char node
func (p *parser) addUnitOne(ch rune) {
	p.unit = newRegexNodeCh(ntOne, p.options, p.foldChar(ch))
}

// Sets the current unit to a single inverse-char node
func (p *parser) addUnitNotone(ch rune) {
	p.unit = newRegexNodeCh(ntNotone, p.options, p.foldChar(ch))
}

// Sets the current unit to a single set node
func (p *parser) addUnitSet(set *CharSet) {
	p.unit = newRegexNodeSet(ntSet, p.options, set)
}

// Sets the current unit to a subtree
func (p *parser) addUnitNode(node *regexNode) {
	p.unit = node
}

// Sets the current unit to an assertion of the specified type
func (p *parser) addUnitType(t nodeType) {
	p.unit = newRegexNode(t, p.options)
}

// Finish the current group (in response to a ')' or end)
func (p *parser) addGroup() error {
	if p.group.t == ntTestgroup || p.group.t == ntTestref {
		p.group.addChild(p.concatenation.reverseLeft())
		if (p.group.t == ntTestref && len(p.group.children) > 2) || len(p.group.children) > 3 {
			return p.getErr(ErrTooManyAlternates)
		}
	} else {
		p.alternation.addChild(p.concatenation.reverseLeft())
		p.group.addChild(p.alternation)
	}

	p.unit = p.group
	return nil
}

// Pops the option stack, but keeps the current options unchanged.
func (p *parser) popKeepOptions() {
	lastIdx := len(p.optionsStack) - 1
	p.optionsStack = p.optionsStack[:lastIdx]
}

// Recalls options from the stack.
func (p *parser) popOptions() {
	lastIdx := len(p.optionsStack) - 1
	// get the last item on the stack and then remove it by reslicing
	p.options = p.optionsStack[lastIdx]
	p.optionsStack = p.optionsStack[:lastIdx]
}

// Saves options on a stack.
func (p *parser) pushOptions() {
	p.optionsStack = append(p.optionsStack, p.options)
}

// Add a string to the last concatenate.
func (p *parser) addToConcatenate(pos, cch int, isReplacement bool) {
	var node *regexNode

	if cch == 0 {
		return
	}

	if cch > 1 {
		str := make([]rune, cch)
		copy(str, p.pattern[pos:pos+cch])

		if !isReplacement {
			// Character by character for consistency: folding a whole string at once could change a
			// surrogate pair, and this engine compares one rune at a time.
			for i := 0; i < len(str); i++ {
				str[i] = p.foldChar(str[i])
			}
		}

		node = newRegexNodeStr(ntMulti, p.options, str)
	} else {
		ch := p.charAt(pos)

		if !isReplacement {
			ch = p.foldChar(ch)
		}

		node = newRegexNodeCh(ntOne, p.options, ch)
	}

	p.concatenation.addChild(node)
}

// Push the parser state (in response to an open paren)
func (p *parser) pushGroup() {
	p.group.next = p.stack
	p.alternation.next = p.group
	p.concatenation.next = p.alternation
	p.stack = p.concatenation
}

// Remember the pushed state (in response to a ')')
func (p *parser) popGroup() error {
	p.concatenation = p.stack
	p.alternation = p.concatenation.next
	p.group = p.alternation.next
	p.stack = p.group.next

	// The first () inside a Testgroup group goes directly to the group
	if p.group.t == ntTestgroup && len(p.group.children) == 0 {
		if p.unit == nil {
			return p.getErr(ErrConditionalExpression)
		}

		p.group.addChild(p.unit)
		p.unit = nil
	}
	return nil
}

// True if the group stack is empty.
func (p *parser) emptyStack() bool {
	return p.stack == nil
}

// Start a new round for the parser state (in response to an open paren or string start)
func (p *parser) startGroup(openGroup *regexNode) {
	p.group = openGroup
	p.alternation = newRegexNode(ntAlternate, p.options)
	p.concatenation = newRegexNode(ntConcatenate, p.options)
}

// Finish the current concatenation (in response to a |)
func (p *parser) addAlternate() {
	// The | parts inside a Testgroup group go directly to the group

	if p.group.t == ntTestgroup || p.group.t == ntTestref {
		p.group.addChild(p.concatenation.reverseLeft())
	} else {
		p.alternation.addChild(p.concatenation.reverseLeft())
	}

	p.concatenation = newRegexNode(ntConcatenate, p.options)
}

// For categorizing ascii characters.

const (
	Q byte = 5 // quantifier
	S      = 4 // ordinary stopper
	Z      = 3 // ScanBlank stopper
	X      = 2 // whitespace
	E      = 1 // should be escaped
)

var _category = []byte{
	//01  2  3  4  5  6  7  8  9  A  B  C  D  E  F  0  1  2  3  4  5  6  7  8  9  A  B  C  D  E  F
	0, 0, 0, 0, 0, 0, 0, 0, 0, X, X, X, X, X, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0,
	// !  "  #  $  %  &  '  (  )  *  +  ,  -  .  /  0  1  2  3  4  5  6  7  8  9  :  ;  <  =  >  ?
	X, 0, 0, Z, S, 0, 0, 0, S, S, Q, Q, 0, 0, S, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, Q,
	//@A  B  C  D  E  F  G  H  I  J  K  L  M  N  O  P  Q  R  S  T  U  V  W  X  Y  Z  [  \  ]  ^  _
	0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, S, S, 0, S, 0,
	//'a  b  c  d  e  f  g  h  i  j  k  l  m  n  o  p  q  r  s  t  u  v  w  x  y  z  {  |  }  ~
	0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, Q, S, 0, 0, 0,
}

func isSpace(ch rune) bool {
	return (ch <= ' ' && _category[ch] == X)
}

// Returns true for those characters that terminate a string of ordinary chars.
func isSpecial(ch rune) bool {
	return (ch <= '|' && _category[ch] >= S)
}

// Returns true for those characters that terminate a string of ordinary chars.
func isStopperX(ch rune) bool {
	return (ch <= '|' && _category[ch] >= X)
}

// Returns true for those characters that begin a quantifier.
func isQuantifier(ch rune) bool {
	return (ch <= '{' && _category[ch] >= Q)
}

func (p *parser) isTrueQuantifier() bool {
	nChars := p.charsRight()
	if nChars == 0 {
		return false
	}

	startpos := p.textpos()
	ch := p.charAt(startpos)
	if ch != '{' {
		return ch <= '{' && _category[ch] >= Q
	}

	//UGLY: this is ugly -- the original code was ugly too
	pos := startpos
	for {
		nChars--
		if nChars <= 0 {
			break
		}
		pos++
		ch = p.charAt(pos)
		if ch < '0' || ch > '9' {
			break
		}
	}

	if nChars == 0 || pos-startpos == 1 {
		return false
	}
	if ch == '}' {
		return true
	}
	if ch != ',' {
		return false
	}
	for {
		nChars--
		if nChars <= 0 {
			break
		}
		pos++
		ch = p.charAt(pos)
		if ch < '0' || ch > '9' {
			break
		}
	}

	return nChars > 0 && ch == '}'
}
