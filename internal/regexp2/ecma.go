package regexp2

import (
	"fmt"
	"strings"
)

// ValidateECMAScript enforces the early errors of an ECMAScript pattern that the lenient,
// .NET-derived parser does not: modifier groups, duplicate group names, and, in Unicode mode (u, or v
// with its class grammar), the escapes UnicodeMode forbids. Both the RegExp constructor and the
// parser's check of a literal run it, so the two cannot disagree.
func ValidateECMAScript(source string, unicode, unicodeSets bool) error {
	if err := validateModifierGroups(source); err != nil {
		return err
	}
	if err := validateDuplicateGroupNames(source); err != nil {
		return err
	}
	if err := validateQuantifiedLookbehind(source); err != nil {
		return err
	}
	if unicode || unicodeSets {
		return validateUnicodeEscapes(source, unicodeSets)
	}
	return nil
}

// validateDuplicateGroupNames enforces the ES2025 early error for a repeated GroupSpecifier name (the
// lenient, .NET-derived regexp2 engine does not): duplicate `(?<name>…)` declarations are legal only in
// MUTUALLY EXCLUSIVE alternatives (`(?<x>a)|(?<x>b)`), never on one execution path (`(?<x>a)(?<x>b)`).
// A static scan of the source text tracks, per open paren, a branch index bumped by each sibling-level
// `|` (as reCountGroups does); each `(?<name>` records the stack of its STRICT ancestors' branch indices
// as its path, and two occurrences of a name conflict iff one path is a prefix of the other.
func validateDuplicateGroupNames(source string) error {
	type occurrence struct {
		name string
		path []int
	}
	var occurs []occurrence
	stack := []int{0}
	inClass := false
	for i := 0; i < len(source); i++ {
		switch c := source[i]; {
		case c == '\\':
			i++ // skip the escaped character
		case inClass:
			if c == ']' {
				inClass = false
			}
		case c == '[':
			inClass = true
		case c == '|':
			stack[len(stack)-1]++
		case c == '(':
			if i+3 < len(source) && source[i+1] == '?' && source[i+2] == '<' && source[i+3] != '=' && source[i+3] != '!' {
				j := i + 3
				for j < len(source) && source[j] != '>' {
					j++
				}
				if j < len(source) {
					path := append([]int(nil), stack...)
					occurs = append(occurs, occurrence{name: source[i+3 : j], path: path})
				}
			}
			stack = append(stack, 0)
		case c == ')':
			if len(stack) > 1 {
				stack = stack[:len(stack)-1]
			}
		}
	}
	byName := map[string][][]int{}
	for _, o := range occurs {
		byName[o.name] = append(byName[o.name], o.path)
	}
	for name, paths := range byName {
		for a := 0; a < len(paths); a++ {
			for b := a + 1; b < len(paths); b++ {
				if pathIsPrefix(paths[a], paths[b]) || pathIsPrefix(paths[b], paths[a]) {
					return fmt.Errorf("duplicate capture group name %q", name)
				}
			}
		}
	}
	return nil
}

// pathIsPrefix reports whether a is a prefix of b (equal slices count as a prefix of each other).
func pathIsPrefix(a, b []int) bool {
	if len(a) > len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// validateModifierGroups enforces the ES early errors for inline modifier groups `(?ims:…)` /
// `(?ims-ims:…)` that the (lenient, .NET-derived) regexp2 engine does not: each modifier char must be
// one of i/m/s, no char may repeat within or across the add/remove sets, and a `-` form may not have
// both sets empty. Returns a SyntaxError-worthy error, or nil when no modifier group is malformed.
func validateModifierGroups(source string) error {
	inClass := false
	for i := 0; i < len(source); i++ {
		switch c := source[i]; {
		case c == '\\':
			i++ // skip the escaped character
		case inClass:
			if c == ']' {
				inClass = false
			}
		case c == '[':
			inClass = true
		case c == '(' && i+1 < len(source) && source[i+1] == '?':
			j := i + 2
			if j >= len(source) {
				continue
			}
			switch source[j] { // (?: (?= (?! (?< … are not modifier groups
			case ':', '=', '!', '<':
				continue
			}
			start := j
			for j < len(source) && source[j] != ':' && source[j] != ')' {
				j++
			}
			if j >= len(source) || source[j] != ':' {
				continue // not a `(?…:` modifier group — let regexp2 judge it
			}
			if err := validateModifierString(source[start:j]); err != nil {
				return err
			}
		}
	}
	return nil
}

// validateModifierString validates the text between `(?` and `:` — e.g. "i", "i-s", "ims-m", "-", "d".
func validateModifierString(mods string) error {
	add, remove := mods, ""
	if d := strings.IndexByte(mods, '-'); d >= 0 {
		add, remove = mods[:d], mods[d+1:]
		if strings.IndexByte(remove, '-') >= 0 {
			return fmt.Errorf("multiple '-' in modifiers")
		}
		if add == "" && remove == "" {
			return fmt.Errorf("empty modifiers")
		}
	}
	seen := map[byte]bool{}
	for _, part := range [2]string{add, remove} {
		for k := 0; k < len(part); k++ {
			ch := part[k]
			if ch != 'i' && ch != 'm' && ch != 's' {
				return fmt.Errorf("invalid modifier %q", string(ch))
			}
			if seen[ch] {
				return fmt.Errorf("duplicate modifier %q", string(ch))
			}
			seen[ch] = true
		}
	}
	return nil
}

func reHexDigit(b byte) bool {
	return (b >= '0' && b <= '9') || (b >= 'a' && b <= 'f') || (b >= 'A' && b <= 'F')
}

func reAsciiLetter(b byte) bool {
	return (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z')
}

func reIsQuantifierStart(b byte) bool { return b == '*' || b == '+' || b == '?' || b == '{' }

// reGroupIsAssertion reports whether the group opening at source[i]=='(' is a lookaround assertion
// (`(?=` / `(?!` / `(?<=` / `(?<!`) — which u-mode forbids quantifying.
func reGroupIsAssertion(source string, i int) bool {
	if i+2 >= len(source) || source[i+1] != '?' {
		return false
	}
	switch source[i+2] {
	case '=', '!': // lookahead
		return true
	case '<': // lookbehind (?<= / (?<!  — but not a named group (?<name>
		return i+3 < len(source) && (source[i+3] == '=' || source[i+3] == '!')
	}
	return false
}

// reClassEscRangeLow reports whether the CharacterClassEscape ending at source[end] is the low bound of a
// class range — `\d-a` (a `-` followed by a real atom, not the literal trailing `-` in `[\d-]`).
//
// Under `v` a doubled dash is the ClassSetDifference operator and a CharacterClassEscape is a valid
// operand, so `[\d--_]` is "digits except underscore", not a range starting at `\d`.
func reClassEscRangeLow(source string, end int, unicodeSets bool) bool {
	if end+2 >= len(source) || source[end+1] != '-' || source[end+2] == ']' {
		return false
	}
	return !(unicodeSets && source[end+2] == '-')
}

// validateQuantifiedLookbehind rejects a quantifier on a lookbehind, which no mode allows (Annex B
// lets only a lookahead take one, outside Unicode mode).
func validateQuantifiedLookbehind(source string) error {
	var lookbehind []bool // per open group
	inClass := false
	for i := 0; i < len(source); i++ {
		switch c := source[i]; {
		case c == '\\':
			i++
		case inClass:
			inClass = c != ']'
		case c == '[':
			inClass = true
		case c == '(':
			lookbehind = append(lookbehind, i+3 < len(source) && source[i+1] == '?' && source[i+2] == '<' &&
				(source[i+3] == '=' || source[i+3] == '!'))
		case c == ')' && len(lookbehind) > 0:
			lb := lookbehind[len(lookbehind)-1]
			lookbehind = lookbehind[:len(lookbehind)-1]
			if lb && i+1 < len(source) {
				q := source[i+1]
				if q == '*' || q == '+' || q == '?' {
					return fmt.Errorf("quantified assertion")
				}
				if _, ok := reQuantifierEnd(source, i+1); q == '{' && ok {
					return fmt.Errorf("quantified assertion")
				}
			}
		}
	}
	return nil
}

// reQuantifierEnd validates a `{n}` / `{n,}` / `{n,m}` quantifier starting at source[i]=='{', returning
// the index of the closing `}` and whether it is well-formed.
func reQuantifierEnd(source string, i int) (int, bool) {
	n := len(source)
	j := i + 1
	start := j
	for j < n && source[j] >= '0' && source[j] <= '9' {
		j++
	}
	if j == start {
		return 0, false // need at least one digit
	}
	if j < n && source[j] == ',' {
		j++
		for j < n && source[j] >= '0' && source[j] <= '9' {
			j++
		}
	}
	if j < n && source[j] == '}' {
		return j, true
	}
	return 0, false
}

// reCountGroups counts capturing groups: `(` not opening a `(?…` special form, plus `(?<name>…` named
// captures (but not lookbehind `(?<=`/`(?<!`). Skips escapes and character classes.
func reCountGroups(source string) int {
	count, inClass := 0, false
	for i := 0; i < len(source); i++ {
		switch c := source[i]; {
		case c == '\\':
			i++
		case inClass:
			if c == ']' {
				inClass = false
			}
		case c == '[':
			inClass = true
		case c == '(':
			if i+1 < len(source) && source[i+1] == '?' {
				if i+3 < len(source) && source[i+2] == '<' && source[i+3] != '=' && source[i+3] != '!' {
					count++ // named capture group
				}
			} else {
				count++
			}
		}
	}
	return count
}

// reClassSetSyntaxChar reports the v-mode ClassSetSyntaxCharacters `( ) [ ] { } / - \ |` (22.2.1): inside
// a `v` class each one is grammar, so to stand for itself it has to be escaped. Callers carve out the ones
// that ARE grammar at their position — `[`/`]` nest, `-` is the range/difference operator, `\` opens an
// escape, `|` separates the alternatives of a `\q{}` disjunction.
func reClassSetSyntaxChar(c byte) bool {
	switch c {
	case '(', ')', '[', ']', '{', '}', '/', '-', '\\', '|':
		return true
	}
	return false
}

// reClassSetReservedDoublePunct reports the leading character of a v-mode ClassSetReservedDoublePunctuator
// (22.2.1) other than `&&`: doubled, each of these is reserved for a future set operator, so `[a!!b]` and
// `[a^^b]` are early errors even though `[a!b]` and `[a^b]` are fine. `&&` is excluded because it already
// IS an operator (ClassIntersection); its own rule — a ClassSetOperand on each side — is checked where a
// class opens. `--` is set difference and `__` is not reserved at all, so neither appears here.
func reClassSetReservedDoublePunct(c byte) bool {
	switch c {
	case '!', '#', '$', '%', '*', '+', ',', '.', ':', ';', '<', '=', '>', '?', '@', '^', '`', '~':
		return true
	}
	return false
}

// reClassSetReservedPunct reports the v-mode ClassSetReservedPunctuators `& - ! # % , : ; < = > @ ` ~`
// (22.2.1), which a ClassSetCharacter may escape on top of the SyntaxCharacters — so `[\&]` and `[\~]` are
// legal under `v` where `/\&/v` outside a class is not.
func reClassSetReservedPunct(c byte) bool {
	switch c {
	case '&', '-', '!', '#', '%', ',', ':', ';', '<', '=', '>', '@', '`', '~':
		return true
	}
	return false
}

// validateUnicodeEscapes enforces the UnicodeMode early errors that regexp2 (lenient, Annex-B-ish) accepts:
// every `\` must begin a valid CharacterEscape / CharacterClassEscape / backreference. An identity escape
// is allowed only for a SyntaxCharacter or `/`; a decimal `\1`-`\9` must reference an existing group;
// `\c`/`\x`/`\u`/`\p`/`\k` must be well-formed.
//
// unicodeSets selects the `v` grammar. Outside a class `u` and `v` are the same Pattern production, so the
// whole scan above applies to both; INSIDE a class `v` replaces ClassRanges with ClassSetExpression, which
// differs in four ways this scan has to know about:
//
//   - classes NEST (`[[a-z]--[aeiou]]`), so membership is a depth, not a flag — a `]` that closes an inner
//     class must not make the outer body read as pattern text (that is what turns `[[a]]` into a lone `]`);
//   - `\q{a|bc}` (ClassStringDisjunction) is a class atom, so `\q` is a valid escape there and only there,
//     and its body is ClassString — ClassSetCharacters and `|`, so a bare `-`, `(` or `{` inside it is an
//     early error even though `-` is legal in the surrounding class;
//   - ClassSetCharacter admits `\` + ClassSetReservedPunctuator (`[\&]`, `[\~]`), which `u` rejects;
//   - and it EXCLUDES the unescaped ClassSetSyntaxCharacters (`[(]`, `[|]`) and any doubled
//     ClassSetReservedDoublePunctuator (`[a!!b]`), which `u` accepts as ordinary members.
func validateUnicodeEscapes(source string, unicodeSets bool) error {
	groups := reCountGroups(source)
	classDepth := 0         // 0 or 1 under u; a v-mode class nests, so it can go deeper
	inClassString := false  // inside a v-mode `\q{…}` ClassStringDisjunction
	var grpAssertion []bool // group-type stack: true ⇒ a lookaround assertion (not quantifiable)
	n := len(source)
	for i := 0; i < n; i++ {
		c := source[i]
		if c == '[' && !inClassString && (classDepth == 0 || unicodeSets) {
			classDepth++
			if unicodeSets {
				if i+1 < n && source[i+1] == '^' {
					i++ // the class negation, not a ClassSetCharacter — `[^^]` has one lone `^`
				}
				// ClassIntersection is `ClassSetOperand && ClassSetOperand`; an operand is never empty,
				// so a class that opens on `&&` (`[&&]`, `[&&a]`) has nothing to intersect.
				if i+2 < n && source[i+1] == '&' && source[i+2] == '&' {
					return fmt.Errorf("`&&` without a left operand")
				}
			}
			continue
		}
		if c == ']' && classDepth > 0 && !inClassString {
			classDepth--
			continue
		}
		if unicodeSets && classDepth > 0 && c != '\\' {
			if inClassString {
				if c == '}' { // end of the disjunction; back to the enclosing class body
					inClassString = false
					continue
				}
				if c == '|' { // the ClassString separator, not a ClassSetCharacter
					continue
				}
			}
			// `-` is the class body's range/difference operator, but inside `\q{}` it is only ever a
			// ClassSetSyntaxCharacter, so `[\q{a-b}]` is an early error where `[a-b]` is a range.
			if reClassSetSyntaxChar(c) && (inClassString || c != '-') {
				return fmt.Errorf("unescaped %q in a v-mode class", string(c))
			}
			if i+1 < n && source[i+1] == c && reClassSetReservedDoublePunct(c) {
				return fmt.Errorf("reserved double punctuator %q", string(c)+string(c))
			}
			continue
		}
		if classDepth == 0 {
			switch c {
			case ']', '}': // unescaped, not closing a class or a quantifier — a u-mode early error
				return fmt.Errorf("lone %q", string(c))
			case '{': // must be a complete quantifier `{n}` / `{n,}` / `{n,m}`
				end, ok := reQuantifierEnd(source, i)
				if !ok {
					return fmt.Errorf("incomplete quantifier")
				}
				i = end
				continue
			case '(':
				grpAssertion = append(grpAssertion, reGroupIsAssertion(source, i))
				continue
			case ')':
				if len(grpAssertion) > 0 {
					assertion := grpAssertion[len(grpAssertion)-1]
					grpAssertion = grpAssertion[:len(grpAssertion)-1]
					if assertion && i+1 < n && reIsQuantifierStart(source[i+1]) {
						return fmt.Errorf("quantified assertion")
					}
				}
				continue
			}
		}
		if c != '\\' {
			continue
		}
		if i+1 >= n {
			return fmt.Errorf("trailing backslash")
		}
		i++
		switch x := source[i]; {
		case x == 'f' || x == 'n' || x == 'r' || x == 't' || x == 'v' || x == 'b':
			// ControlEscape / word-boundary (or backspace in a class) — a valid range bound
		case x == 'd' || x == 'D' || x == 's' || x == 'S' || x == 'w' || x == 'W':
			// CharacterClassEscape: valid, but not as the low bound of a class range ([\d-a])
			if classDepth > 0 && reClassEscRangeLow(source, i, unicodeSets) {
				return fmt.Errorf("character class escape as range bound")
			}
		case x == 'B':
			if classDepth > 0 {
				return fmt.Errorf("\\B in character class")
			}
		case x == '0':
			if i+1 < n && source[i+1] >= '0' && source[i+1] <= '9' {
				return fmt.Errorf("legacy octal escape \\0%c", source[i+1])
			}
		case x >= '1' && x <= '9':
			if classDepth > 0 {
				return fmt.Errorf("backreference \\%c in character class", x)
			}
			num := int(x - '0')
			for i+1 < n && source[i+1] >= '0' && source[i+1] <= '9' {
				i++
				num = num*10 + int(source[i]-'0')
			}
			if num > groups {
				return fmt.Errorf("backreference \\%d to nonexistent group", num)
			}
		case x == 'c':
			if i+1 >= n || !reAsciiLetter(source[i+1]) {
				return fmt.Errorf("invalid \\c escape")
			}
			i++
		case x == 'x':
			if i+2 >= n || !reHexDigit(source[i+1]) || !reHexDigit(source[i+2]) {
				return fmt.Errorf("invalid \\x escape")
			}
			i += 2
		case x == 'u':
			adv, ok := validateUnicodeEscapeSeq(source, i+1)
			if !ok {
				return fmt.Errorf("invalid \\u escape")
			}
			i += adv
		case x == 'p' || x == 'P':
			if i+1 >= n || source[i+1] != '{' {
				return fmt.Errorf("invalid \\%c escape", x)
			}
			j := i + 2
			for j < n && source[j] != '}' {
				j++
			}
			if j >= n {
				return fmt.Errorf("unterminated \\%c{", x)
			}
			i = j
			if classDepth > 0 && reClassEscRangeLow(source, i, unicodeSets) { // [\p{L}-a]
				return fmt.Errorf("character class escape as range bound")
			}
		case x == 'k':
			// A named backreference is an AtomEscape, and ClassAtom/ClassSetCharacter has no such
			// production, so `[\k<a>]` is an early error in both modes (Annex B's ClassAtom relaxation
			// is what makes it the two characters "k<a>" without u/v — and this scan is UnicodeMode-only).
			if classDepth > 0 {
				return fmt.Errorf("named backreference \\k in character class")
			}
			if i+1 >= n || source[i+1] != '<' {
				return fmt.Errorf("invalid \\k escape")
			}
			j := i + 2
			for j < n && source[j] != '>' {
				j++
			}
			if j >= n {
				return fmt.Errorf("unterminated \\k<")
			}
			i = j
		case unicodeSets && classDepth > 0 && !inClassString && x == 'q':
			// ClassStringDisjunction `\q{ ClassString (| ClassString)* }` — a class atom, so `\q` is an
			// escape only here. The `{` is consumed; the body is left to the loop, which is already in
			// ClassString mode and so validates the escapes inside it (`[\q{a\zb}]` is an early error).
			if i+1 >= n || source[i+1] != '{' {
				return fmt.Errorf("\\q not followed by {")
			}
			i++
			inClassString = true
		case IsSyntaxChar(rune(x)) || x == '/' || (classDepth > 0 && x == '-') ||
			(unicodeSets && classDepth > 0 && reClassSetReservedPunct(x)):
			// IdentityEscape (a SyntaxCharacter or '/'; '-' is also escapable inside a class). A v-mode
			// class additionally escapes the ClassSetReservedPunctuators, which is why `[\&]` is legal
			// under v while `/a\&b/v` — outside any class — is not.
		default:
			return fmt.Errorf("invalid identity escape \\%c", x)
		}
	}
	return nil
}

// validateUnicodeEscapeSeq validates a RegExpUnicodeEscapeSequence body starting at source[j] (the char
// after `\u`): either Hex4 or `{ Hex+ }`. Returns the number of bytes consumed after `u`, and ok.
func validateUnicodeEscapeSeq(source string, j int) (int, bool) {
	n := len(source)
	if j < n && source[j] == '{' {
		k := j + 1
		for k < n && reHexDigit(source[k]) {
			k++
		}
		if k == j+1 || k >= n || source[k] != '}' {
			return 0, false
		}
		return k - j + 1, true
	}
	if j+3 < n && reHexDigit(source[j]) && reHexDigit(source[j+1]) && reHexDigit(source[j+2]) && reHexDigit(source[j+3]) {
		return 4, true
	}
	return 0, false
}

// IsSyntaxChar reports whether cp is an ECMAScript SyntaxCharacter.
func IsSyntaxChar(cp rune) bool {
	switch cp {
	case '^', '$', '\\', '.', '*', '+', '?', '(', ')', '[', ']', '{', '}', '|':
		return true
	}
	return false
}
