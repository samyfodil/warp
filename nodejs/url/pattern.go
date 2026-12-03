package url

import (
	"errors"
	"runtime"
	"slices"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/samyfodil/warp/nodejs/internal/whatwgurl"
)

// The URL Pattern Standard as node has it: ada 3.2.1's url_pattern, ported. Strings are UTF-8 and
// indices are byte offsets into them, as ada's are; where ada departs from the standard, node
// does, and so does this port.

var errPattern = errors.New("url pattern: type error")

type tokenType uint8

const (
	tokInvalidChar tokenType = iota
	tokOpen
	tokClose
	tokRegexp
	tokName
	tokChar
	tokEscapedChar
	tokOtherModifier
	tokAsterisk
	tokEnd
)

type patToken struct {
	typ   tokenType
	index int
	value string
}

type partType uint8

const (
	partFixedText partType = iota
	partRegexp
	partSegmentWildcard
	partFullWildcard
)

type partModifier uint8

const (
	modNone partModifier = iota
	modOptional
	modZeroOrMore
	modOneOrMore
)

type patPart struct {
	typ                  partType
	value                string
	modifier             partModifier
	name, prefix, suffix string
}

// compileOptions are a component's delimiter and prefix code points ("" for none).
type compileOptions struct {
	delimiter, prefix string
	ignoreCase        bool
}

var (
	defaultOptions  = compileOptions{}
	hostnameOptions = compileOptions{delimiter: "."}
	pathnameOptions = compileOptions{delimiter: "/", prefix: "/"}
)

type encodingCallback func(string) (string, error)

// validNameCodePoint is ada's idna::valid_name_code_point. Past the last range of its ID_Continue
// table ada reads the first ID_Start range, so a code point above them all continues a name.
func validNameCodePoint(cp rune, first bool) bool {
	if first && (cp == '$' || cp == '_' || isASCIILetter(cp)) {
		return true
	}
	if !first && (cp == '$' || isASCIILetter(cp) || cp >= '0' && cp <= '9') {
		return true
	}
	if uint32(cp) == 0xffffffff {
		return false
	}
	table := idContinue[:]
	if first {
		table = idStart[:]
	}
	i := sort.Search(len(table), func(i int) bool { return table[i][1] >= uint32(cp) })
	if i == len(table) {
		return !first && uint32(cp) >= idStart[0][0]
	}
	return uint32(cp) >= table[i][0]
}

// validNameByte is validNameCodePoint of a string's first byte, which ada passes as a signed char:
// a byte past ASCII becomes a code point above every table.
func validNameByte(b byte) bool {
	if b >= utf8.RuneSelf {
		return true
	}
	return validNameCodePoint(rune(b), false)
}

func isASCIILetter(c rune) bool { return c >= 'A' && c <= 'Z' || c >= 'a' && c <= 'z' }

type tokenizer struct {
	input     string
	lenient   bool
	tokens    []patToken
	index     int
	nextIndex int
	cp        rune
}

func (t *tokenizer) nextCodePoint() {
	r, n := utf8.DecodeRuneInString(t.input[t.nextIndex:])
	t.cp = r
	t.nextIndex += n
}

func (t *tokenizer) seek(i int) {
	t.nextIndex = i
	t.nextCodePoint()
}

func (t *tokenizer) add(typ tokenType, next, valuePos, valueLen int) {
	t.tokens = append(t.tokens, patToken{typ, t.index, t.input[valuePos : valuePos+valueLen]})
	t.index = next
}

func (t *tokenizer) addLen(typ tokenType, next, valuePos int) {
	t.add(typ, next, valuePos, next-valuePos)
}

func (t *tokenizer) addDefaults(typ tokenType) { t.addLen(typ, t.nextIndex, t.index) }

func (t *tokenizer) fail(next, valuePos int) error {
	if !t.lenient {
		return errPattern
	}
	t.addLen(tokInvalidChar, next, valuePos)
	return nil
}

func tokenize(input string, lenient bool) ([]patToken, error) {
	t := &tokenizer{input: input, lenient: lenient}
	for t.index < len(input) {
		t.seek(t.index)
		switch t.cp {
		case '*':
			t.addDefaults(tokAsterisk)
			continue
		case '+', '?':
			t.addDefaults(tokOtherModifier)
			continue
		case '\\':
			if t.index == len(input)-1 {
				if err := t.fail(t.nextIndex, t.index); err != nil {
					return nil, err
				}
				continue
			}
			escaped := t.nextIndex
			t.nextCodePoint()
			t.addLen(tokEscapedChar, t.nextIndex, escaped)
			continue
		case '{':
			t.addDefaults(tokOpen)
			continue
		case '}':
			t.addDefaults(tokClose)
			continue
		case ':':
			pos := t.nextIndex
			start := pos
			for pos < len(input) {
				t.seek(pos)
				if !validNameCodePoint(t.cp, pos == start) {
					break
				}
				pos = t.nextIndex
			}
			if pos <= start {
				if err := t.fail(start, t.index); err != nil {
					return nil, err
				}
				continue
			}
			t.addLen(tokName, pos, start)
			continue
		case '(':
			if err := t.regexp(); err != nil {
				return nil, err
			}
			continue
		}
		t.addDefaults(tokChar)
	}
	t.addLen(tokEnd, t.index, t.index)
	return t.tokens, nil
}

// regexp tokenizes a (regexp) group: ASCII only, no group of its own but (?...), balanced.
func (t *tokenizer) regexp() error {
	depth := 1
	pos := t.nextIndex
	start := pos
	for pos < len(t.input) {
		t.seek(pos)
		if t.cp >= utf8.RuneSelf || pos == start && t.cp == '?' {
			return t.fail(start, t.index)
		}
		if t.cp == '\\' {
			if pos == len(t.input)-1 {
				return t.fail(start, t.index)
			}
			t.nextCodePoint()
			if t.cp >= utf8.RuneSelf {
				return t.fail(start, t.index)
			}
			pos = t.nextIndex
			continue
		}
		if t.cp == ')' {
			depth--
			if depth == 0 {
				pos = t.nextIndex
				break
			}
		} else if t.cp == '(' {
			depth++
			if pos == len(t.input)-1 {
				return t.fail(start, t.index)
			}
			tmp := t.nextIndex
			t.nextCodePoint()
			if t.cp != '?' {
				return t.fail(start, t.index)
			}
			t.nextIndex = tmp
		}
		pos = t.nextIndex
	}
	if depth != 0 {
		return t.fail(start, t.index)
	}
	n := pos - start - 1
	if n == 0 {
		return t.fail(start, t.index)
	}
	t.add(tokRegexp, pos, start, n)
	return nil
}

type patternParser struct {
	tokens          []patToken
	encode          encodingCallback
	segmentWildcard string
	parts           []patPart
	pendingFixed    string
	index           int
	nextNumericName int
}

func (p *patternParser) consume(typ tokenType) *patToken {
	if p.tokens[p.index].typ != typ {
		return nil
	}
	p.index++
	return &p.tokens[p.index-1]
}

func (p *patternParser) consumeModifier() *patToken {
	if t := p.consume(tokOtherModifier); t != nil {
		return t
	}
	return p.consume(tokAsterisk)
}

func (p *patternParser) consumeRegexpOrWildcard(name *patToken) *patToken {
	t := p.consume(tokRegexp)
	if name == nil && t == nil {
		t = p.consume(tokAsterisk)
	}
	return t
}

func (p *patternParser) consumeText() string {
	var b strings.Builder
	for {
		t := p.consume(tokChar)
		if t == nil {
			t = p.consume(tokEscapedChar)
		}
		if t == nil {
			return b.String()
		}
		b.WriteString(t.value)
	}
}

func (p *patternParser) flushPending() error {
	if p.pendingFixed == "" {
		return nil
	}
	v, err := p.encode(p.pendingFixed)
	if err != nil {
		return err
	}
	p.pendingFixed = ""
	p.parts = append(p.parts, patPart{typ: partFixedText, value: v})
	return nil
}

func (p *patternParser) addPart(prefix string, name, regexpOrWildcard *patToken, suffix string, modifierToken *patToken) error {
	modifier := modNone
	if modifierToken != nil {
		switch modifierToken.value {
		case "?":
			modifier = modOptional
		case "*":
			modifier = modZeroOrMore
		case "+":
			modifier = modOneOrMore
		}
	}
	if name == nil && regexpOrWildcard == nil && modifier == modNone {
		p.pendingFixed += prefix
		return nil
	}
	if err := p.flushPending(); err != nil {
		return err
	}
	if name == nil && regexpOrWildcard == nil {
		if prefix == "" {
			return nil
		}
		v, err := p.encode(prefix)
		if err != nil {
			return err
		}
		p.parts = append(p.parts, patPart{typ: partFixedText, value: v, modifier: modifier})
		return nil
	}
	var value string
	switch {
	case regexpOrWildcard == nil:
		value = p.segmentWildcard
	case regexpOrWildcard.typ == tokAsterisk:
		value = ".*"
	default:
		value = regexpOrWildcard.value
	}
	typ := partRegexp
	switch value {
	case p.segmentWildcard:
		typ, value = partSegmentWildcard, ""
	case ".*":
		typ, value = partFullWildcard, ""
	}
	var partName string
	if name != nil {
		partName = name.value
	} else if regexpOrWildcard != nil {
		partName = strconv.Itoa(p.nextNumericName)
		p.nextNumericName++
	}
	for _, part := range p.parts {
		if part.name == partName {
			return errPattern
		}
	}
	encPrefix, err := p.encode(prefix)
	if err != nil {
		return err
	}
	encSuffix, err := p.encode(suffix)
	if err != nil {
		return err
	}
	p.parts = append(p.parts, patPart{typ: typ, value: value, modifier: modifier, name: partName, prefix: encPrefix, suffix: encSuffix})
	return nil
}

func parsePatternString(input string, options compileOptions, encode encodingCallback) ([]patPart, error) {
	tokens, err := tokenize(input, false)
	if err != nil {
		return nil, err
	}
	p := &patternParser{tokens: tokens, encode: encode, segmentWildcard: segmentWildcardRegexp(options)}
	for p.index < len(p.tokens) {
		charToken := p.consume(tokChar)
		nameToken := p.consume(tokName)
		regexpOrWildcard := p.consumeRegexpOrWildcard(nameToken)
		if nameToken != nil || regexpOrWildcard != nil {
			prefix := ""
			if charToken != nil {
				prefix = charToken.value
			}
			if prefix != "" && prefix != options.prefix {
				p.pendingFixed += prefix
				prefix = ""
			}
			if err := p.flushPending(); err != nil {
				return nil, err
			}
			if err := p.addPart(prefix, nameToken, regexpOrWildcard, "", p.consumeModifier()); err != nil {
				return nil, err
			}
			continue
		}
		fixed := charToken
		if fixed == nil {
			fixed = p.consume(tokEscapedChar)
		}
		if fixed != nil {
			p.pendingFixed += fixed.value
			continue
		}
		if p.consume(tokOpen) != nil {
			prefix := p.consumeText()
			nameToken = p.consume(tokName)
			regexpOrWildcard = p.consumeRegexpOrWildcard(nameToken)
			suffix := p.consumeText()
			if p.consume(tokClose) == nil {
				return nil, errPattern
			}
			if err := p.addPart(prefix, nameToken, regexpOrWildcard, suffix, p.consumeModifier()); err != nil {
				return nil, err
			}
			continue
		}
		if err := p.flushPending(); err != nil {
			return nil, err
		}
		if p.consume(tokEnd) == nil {
			return nil, errPattern
		}
	}
	return p.parts, nil
}

func modifierString(m partModifier) string {
	switch m {
	case modZeroOrMore:
		return "*"
	case modOptional:
		return "?"
	case modOneOrMore:
		return "+"
	}
	return ""
}

func segmentWildcardRegexp(options compileOptions) string {
	return "[^" + escapeRegexpString(options.delimiter) + "]+?"
}

func escapeRegexpString(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '.', '+', '*', '?', '^', '$', '{', '}', '(', ')', '[', ']', '|', '/', '\\':
			b.WriteByte('\\')
		}
		b.WriteByte(s[i])
	}
	return b.String()
}

func escapePatternString(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '+', '*', '?', ':', '{', '}', '(', ')', '\\':
			b.WriteByte('\\')
		}
		b.WriteByte(s[i])
	}
	return b.String()
}

func regexpAndNames(parts []patPart, options compileOptions) (string, []string) {
	var b strings.Builder
	b.WriteString("^")
	var names []string
	for _, part := range parts {
		if part.typ == partFixedText {
			if part.modifier == modNone {
				b.WriteString(escapeRegexpString(part.value))
			} else {
				b.WriteString("(?:" + escapeRegexpString(part.value) + ")" + modifierString(part.modifier))
			}
			continue
		}
		names = append(names, part.name)
		value := part.value
		switch part.typ {
		case partSegmentWildcard:
			value = segmentWildcardRegexp(options)
		case partFullWildcard:
			value = ".*"
		}
		mod := modifierString(part.modifier)
		single := part.modifier == modNone || part.modifier == modOptional
		if part.prefix == "" && part.suffix == "" {
			if single {
				b.WriteString("(" + value + ")" + mod)
			} else {
				b.WriteString("((?:" + value + ")" + mod + ")")
			}
			continue
		}
		prefix, suffix := escapeRegexpString(part.prefix), escapeRegexpString(part.suffix)
		if single {
			b.WriteString("(?:" + prefix + "(" + value + ")" + suffix + ")" + mod)
			continue
		}
		b.WriteString("(?:" + prefix + "((?:" + value + ")(?:" + suffix + prefix + "(?:" + value + "))*)" + suffix + ")")
		if part.modifier == modZeroOrMore {
			b.WriteString("?")
		}
	}
	b.WriteString("$")
	return b.String(), names
}

func isASCIIDigitByte(b byte) bool { return b >= '0' && b <= '9' }

func generatePatternString(parts []patPart, options compileOptions) string {
	var b strings.Builder
	for i, part := range parts {
		var prev, next *patPart
		if i > 0 {
			prev = &parts[i-1]
		}
		if i < len(parts)-1 {
			next = &parts[i+1]
		}
		if part.typ == partFixedText {
			if part.modifier == modNone {
				b.WriteString(escapePatternString(part.value))
				continue
			}
			b.WriteString("{" + escapePatternString(part.value) + "}" + modifierString(part.modifier))
			continue
		}
		customName := !isASCIIDigitByte(part.name[0])
		// Where ada compares the prefix's first byte with the options' prefix, an options without one
		// crashes node 23.11 (an empty string_view's data is null); the standard's comparison stands.
		needsGrouping := part.suffix != "" || part.prefix != "" && (options.prefix == "" || part.prefix[0] != options.prefix[0])
		if !needsGrouping && customName && part.typ == partSegmentWildcard && part.modifier == modNone &&
			next != nil && next.prefix == "" && next.suffix == "" {
			if next.typ == partFixedText {
				needsGrouping = validNameByte(next.value[0])
			} else {
				needsGrouping = next.name != "" && isASCIIDigitByte(next.name[0])
			}
		}
		if !needsGrouping && part.prefix == "" && prev != nil && prev.typ == partFixedText && options.prefix != "" &&
			prev.value[len(prev.value)-1] == options.prefix[0] {
			needsGrouping = true
		}
		if needsGrouping {
			b.WriteString("{")
		}
		b.WriteString(escapePatternString(part.prefix))
		if customName {
			b.WriteString(":" + part.name)
		}
		switch {
		case part.typ == partRegexp:
			b.WriteString("(" + part.value + ")")
		case part.typ == partSegmentWildcard && !customName:
			b.WriteString("(" + segmentWildcardRegexp(options) + ")")
		case part.typ == partFullWildcard:
			if !customName && (prev == nil || prev.typ == partFixedText || prev.modifier != modNone || needsGrouping || part.prefix != "") {
				b.WriteString("*")
			} else {
				b.WriteString("(.*)")
			}
		}
		if part.typ == partSegmentWildcard && customName && part.suffix != "" && validNameByte(part.suffix[0]) {
			b.WriteString("\\")
		}
		b.WriteString(escapePatternString(part.suffix))
		if needsGrouping {
			b.WriteString("}")
		}
		b.WriteString(modifierString(part.modifier))
	}
	return b.String()
}

// patternInit is a URLPatternInit; nil is a member that does not exist.
type patternInit struct {
	protocol, username, password, hostname, port, pathname, search, hash, baseURL *string
}

func str(s string) *string { return &s }

// adaURL is the URL a pattern parses or matches, read as ada's url_aggregator reads it.
type adaURL struct {
	u   *whatwgurl.URL
	rec record
}

func parseAda(input string, base *adaURL) (*adaURL, bool) {
	var b *whatwgurl.URL
	if base != nil {
		b = base.u
	}
	u, ok := whatwgurl.Parse(input, b)
	if !ok {
		return nil, false
	}
	return &adaURL{u: u, rec: recordOf(u)}, true
}

func (a *adaURL) sync() { a.rec = recordOf(a.u) }

func (a *adaURL) protocol() string { return a.rec.protocol() }
func (a *adaURL) username() string { return a.rec.username() }
func (a *adaURL) password() string { return a.rec.password() }
func (a *adaURL) hostname() string { return a.rec.hostname() }
func (a *adaURL) pathname() string { return a.rec.pathname() }
func (a *adaURL) search() string   { return a.rec.search() }
func (a *adaURL) hash() string     { return a.rec.hash() }
func (a *adaURL) hasPort() bool    { return a.u.Port >= 0 }

func (a *adaURL) port() string {
	if a.u.Port < 0 {
		return ""
	}
	return strconv.Itoa(a.u.Port)
}

func isSpecialScheme(s string) bool {
	switch s {
	case "http", "https", "ws", "wss", "ftp", "file":
		return true
	}
	return false
}

func specialPort(s string) int {
	switch s {
	case "http", "ws":
		return 80
	case "https", "wss":
		return 443
	case "ftp":
		return 21
	}
	return 0
}

func dummy(href string) *adaURL {
	a, _ := parseAda(href, nil)
	return a
}

func canonicalizeProtocol(input string) (string, error) {
	if input == "" {
		return "", nil
	}
	input = strings.TrimSuffix(input, ":")
	if a, ok := parseAda(input+"://dummy.test", nil); ok {
		p := a.protocol()
		return p[:len(p)-1], nil
	}
	return "", errPattern
}

func canonicalizeUsername(input string) (string, error) {
	if input == "" {
		return "", nil
	}
	a := dummy("fake://dummy.test")
	if !a.u.SetUsername(input) {
		return "", errPattern
	}
	a.sync()
	return a.username(), nil
}

func canonicalizePassword(input string) (string, error) {
	if input == "" {
		return "", nil
	}
	a := dummy("fake://dummy.test")
	if !a.u.SetPassword(input) {
		return "", errPattern
	}
	a.sync()
	return a.password(), nil
}

func canonicalizeHostname(input string) (string, error) {
	if input == "" {
		return "", nil
	}
	a := dummy("https://dummy.test")
	if !a.u.SetHostname(input) {
		return "", errPattern
	}
	a.sync()
	return a.hostname(), nil
}

func canonicalizeIPv6Hostname(input string) (string, error) {
	for i := 0; i < len(input); i++ {
		c := input[i]
		if c != '[' && c != ']' && c != ':' && !(isASCIIDigitByte(c) || c|0x20 >= 'a' && c|0x20 <= 'f') {
			return "", errPattern
		}
	}
	return asciiLower(input), nil
}

func canonicalizePort(input string) (string, error) {
	if input == "" {
		return "", nil
	}
	a := dummy("fake://dummy.test")
	if a.u.SetPort(input) {
		a.sync()
		return a.port(), nil
	}
	return "", errPattern
}

func canonicalizePortWithProtocol(input, protocol string) (string, error) {
	if input == "" {
		return "", nil
	}
	if protocol == "" {
		protocol = "fake"
	} else {
		protocol = strings.TrimSuffix(protocol, ":")
	}
	a, ok := parseAda(protocol+"://dummy.test", nil)
	if ok && a.u.SetPort(input) && a.hasPort() {
		a.sync()
		return a.port(), nil
	}
	if ok && isSpecialScheme(protocol) && a.port() == "" {
		return "", nil
	}
	return "", errPattern
}

func canonicalizePathname(input string) (string, error) {
	if input == "" {
		return "", nil
	}
	leading := strings.HasPrefix(input, "/")
	modified := "/-"
	if leading {
		modified = ""
	}
	if a, ok := parseAda("fake://fake-url"+modified+input, nil); ok {
		p := a.pathname()
		if leading {
			return p, nil
		}
		return p[2:], nil
	}
	return "", errPattern
}

func canonicalizeOpaquePathname(input string) (string, error) {
	if input == "" {
		return "", nil
	}
	if a, ok := parseAda("fake:"+input, nil); ok {
		return a.pathname(), nil
	}
	return "", errPattern
}

func canonicalizeSearch(input string) (string, error) {
	if input == "" {
		return "", nil
	}
	a := dummy("fake://dummy.test")
	a.u.SetSearch(input)
	if a.u.Query != nil {
		a.sync()
		return dropFirst(a.search()), nil
	}
	return "", errPattern
}

// dropFirst is s without its first byte (the ? or # ada's getters lead with). ada takes it off an
// empty getter result too, which aborts node 23.11 for a query or fragment of just ? or #; that is
// the empty string here.
func dropFirst(s string) string {
	if s == "" {
		return ""
	}
	return s[1:]
}

func canonicalizeHash(input string) (string, error) {
	if input == "" {
		return "", nil
	}
	a := dummy("fake://dummy.test")
	a.u.SetHash(input)
	if a.u.Fragment != nil {
		a.sync()
		return dropFirst(a.hash()), nil
	}
	return "", errPattern
}

func processBaseURLString(input string, pattern bool) string {
	if !pattern {
		return input
	}
	return escapePatternString(input)
}

func isAbsolutePathname(input string, pattern bool) bool {
	switch {
	case input == "":
		return false
	case input[0] == '/':
		return true
	case !pattern, len(input) < 2:
		return false
	}
	return input[1] == '/' && (input[0] == '\\' || input[0] == '{')
}

// processInit is process a URLPatternInit: pattern is the "pattern" type, false "url"; the other
// arguments are the members' starting values, nil for none.
func processInit(init patternInit, pattern bool, start patternInit) (patternInit, error) {
	result := start
	var base *adaURL
	if init.baseURL != nil {
		var ok bool
		if base, ok = parseAda(*init.baseURL, nil); !ok {
			return patternInit{}, errPattern
		}
		if init.protocol == nil {
			result.protocol = str(processBaseURLString(strings.TrimSuffix(base.protocol(), ":"), pattern))
		}
		if !pattern && init.protocol == nil && init.hostname == nil && init.port == nil && init.username == nil {
			result.username = str(processBaseURLString(base.username(), pattern))
		}
		if !pattern && init.protocol == nil && init.hostname == nil && init.port == nil && init.username == nil && init.password == nil {
			result.password = str(processBaseURLString(base.password(), pattern))
		}
		if init.protocol == nil && init.hostname == nil {
			result.hostname = str(processBaseURLString(base.hostname(), pattern))
		}
		if init.protocol == nil && init.hostname == nil && init.port == nil {
			result.port = str(base.port())
		}
		if init.protocol == nil && init.hostname == nil && init.port == nil && init.pathname == nil {
			result.pathname = str(processBaseURLString(base.pathname(), pattern))
		}
		if init.protocol == nil && init.hostname == nil && init.port == nil && init.pathname == nil && init.search == nil {
			result.search = str(processBaseURLString(base.search(), pattern))
		}
		if init.protocol == nil && init.hostname == nil && init.port == nil && init.pathname == nil && init.search == nil && init.hash == nil {
			result.hash = str(processBaseURLString(base.hash(), pattern))
		}
	}
	process := func(v *string, f func(string) (string, error)) (*string, error) {
		s, err := f(*v)
		if err != nil {
			return nil, err
		}
		return &s, nil
	}
	var err error
	if init.protocol != nil {
		if result.protocol, err = process(init.protocol, func(v string) (string, error) {
			v = strings.TrimSuffix(v, ":")
			if pattern {
				return v, nil
			}
			return canonicalizeProtocol(v)
		}); err != nil {
			return patternInit{}, err
		}
	}
	plain := func(c func(string) (string, error)) func(string) (string, error) {
		return func(v string) (string, error) {
			if pattern {
				return v, nil
			}
			return c(v)
		}
	}
	if init.username != nil {
		if result.username, err = process(init.username, plain(canonicalizeUsername)); err != nil {
			return patternInit{}, err
		}
	}
	if init.password != nil {
		if result.password, err = process(init.password, plain(canonicalizePassword)); err != nil {
			return patternInit{}, err
		}
	}
	if init.hostname != nil {
		if result.hostname, err = process(init.hostname, plain(canonicalizeHostname)); err != nil {
			return patternInit{}, err
		}
	}
	if init.port != nil {
		protocol := "fake"
		if result.protocol != nil {
			protocol = *result.protocol
		}
		if result.port, err = process(init.port, plain(func(v string) (string, error) {
			return canonicalizePortWithProtocol(v, protocol)
		})); err != nil {
			return patternInit{}, err
		}
	}
	if init.pathname != nil {
		pathname := *init.pathname
		if base != nil && !base.u.Opaque && !isAbsolutePathname(pathname, pattern) {
			basePath := processBaseURLString(base.pathname(), pattern)
			if i := strings.LastIndexByte(basePath, '/'); i >= 0 {
				pathname = basePath[:i+1] + pathname
			}
		}
		protocol := ""
		if result.protocol != nil {
			protocol = *result.protocol
		}
		if result.pathname, err = process(&pathname, plain(func(v string) (string, error) {
			if protocol == "" || isSpecialScheme(protocol) {
				return canonicalizePathname(v)
			}
			return canonicalizeOpaquePathname(v)
		})); err != nil {
			return patternInit{}, err
		}
	}
	if init.search != nil {
		if result.search, err = process(init.search, func(v string) (string, error) {
			v = strings.TrimPrefix(v, "?")
			if pattern {
				return v, nil
			}
			return canonicalizeSearch(v)
		}); err != nil {
			return patternInit{}, err
		}
	}
	if init.hash != nil {
		if result.hash, err = process(init.hash, func(v string) (string, error) {
			v = strings.TrimPrefix(v, "#")
			if pattern {
				return v, nil
			}
			return canonicalizeHash(v)
		}); err != nil {
			return patternInit{}, err
		}
	}
	return result, nil
}

// regexProvider is node's URLPatternRegexProvider: a V8 RegExp with the v and s flags (and i).
type regexProvider interface {
	compile(source string, ignoreCase bool) (any, bool)
	// search is the captures of re's match of input (nil for a capture that did not participate),
	// ok false when it does not match.
	search(re any, input string) (groups []*string, ok bool, err error)
}

type patternComponent struct {
	re              any
	pattern         string
	names           []string
	hasRegexpGroups bool
}

func compileComponent(rp regexProvider, input string, encode encodingCallback, options compileOptions) (*patternComponent, error) {
	parts, err := parsePatternString(input, options, encode)
	if err != nil {
		return nil, err
	}
	source, names := regexpAndNames(parts, options)
	pattern := generatePatternString(parts, options)
	re, ok := rp.compile(source, options.ignoreCase)
	if !ok {
		return nil, errPattern
	}
	c := &patternComponent{re: re, pattern: pattern, names: names}
	for _, p := range parts {
		if p.typ == partRegexp {
			c.hasRegexpGroups = true
		}
	}
	return c, nil
}

func matchesSpecialScheme(rp regexProvider, c *patternComponent) (bool, error) {
	for _, s := range []string{"http", "https", "ws", "wss", "ftp"} {
		_, ok, err := rp.search(c.re, s)
		if err != nil || ok {
			return ok, err
		}
	}
	return false, nil
}

type constructorParser struct {
	rp                regexProvider
	input             string
	tokens            []patToken
	result            patternInit
	componentStart    int
	tokenIndex        int
	tokenIncrement    int
	groupDepth        int
	ipv6BracketDepth  int
	protocolIsSpecial bool
	state             int
}

const (
	csInit = iota
	csProtocol
	csAuthority
	csUsername
	csPassword
	csHostname
	csPort
	csPathname
	csSearch
	csHash
	csDone
)

func (p *constructorParser) safeToken(i int) *patToken {
	if i < len(p.tokens) {
		return &p.tokens[i]
	}
	return &p.tokens[len(p.tokens)-1]
}

func (p *constructorParser) nonSpecialPatternChar(i int, c byte) bool {
	t := p.safeToken(i)
	if t.value != "" && t.value[0] != c {
		return false
	}
	return t.typ == tokChar || t.typ == tokEscapedChar || t.typ == tokInvalidChar
}

func (p *constructorParser) rewind() {
	p.tokenIndex = p.componentStart
	p.tokenIncrement = 0
}

func (p *constructorParser) isHashPrefix() bool { return p.nonSpecialPatternChar(p.tokenIndex, '#') }

func (p *constructorParser) isSearchPrefix() bool {
	if p.nonSpecialPatternChar(p.tokenIndex, '?') {
		return true
	}
	if p.tokens[p.tokenIndex].value != "?" {
		return false
	}
	if p.tokenIndex == 0 {
		return true
	}
	switch p.safeToken(p.tokenIndex - 1).typ {
	case tokName, tokRegexp, tokClose, tokAsterisk:
		return false
	}
	return true
}

func (p *constructorParser) componentString() string {
	end := p.tokens[p.tokenIndex].index
	start := p.safeToken(p.componentStart).index
	return p.input[start:end]
}

func (p *constructorParser) member(state int) **string {
	switch state {
	case csProtocol:
		return &p.result.protocol
	case csUsername:
		return &p.result.username
	case csPassword:
		return &p.result.password
	case csHostname:
		return &p.result.hostname
	case csPort:
		return &p.result.port
	case csPathname:
		return &p.result.pathname
	case csSearch:
		return &p.result.search
	case csHash:
		return &p.result.hash
	}
	return nil
}

func (p *constructorParser) changeState(next, skip int) {
	if p.state != csInit && p.state != csAuthority && p.state != csDone {
		*p.member(p.state) = str(p.componentString())
	}
	beforeHost := p.state == csProtocol || p.state == csAuthority || p.state == csUsername || p.state == csPassword
	if p.state != csInit && next != csDone {
		if beforeHost && (next == csPort || next == csPathname || next == csSearch || next == csHash) && p.result.hostname == nil {
			p.result.hostname = str("")
		}
	}
	beforePath := beforeHost || p.state == csHostname || p.state == csPort
	if beforePath && (next == csSearch || next == csHash) && p.result.pathname == nil {
		if p.protocolIsSpecial {
			p.result.pathname = str("/")
		} else {
			p.result.pathname = str("")
		}
	}
	if (beforePath || p.state == csPathname) && next == csHash && p.result.search == nil {
		p.result.search = str("")
	}
	p.state = next
	p.tokenIndex += skip
	p.componentStart = p.tokenIndex
	p.tokenIncrement = 0
}

func (p *constructorParser) computeProtocolIsSpecial() error {
	c, err := compileComponent(p.rp, p.componentString(), canonicalizeProtocol, defaultOptions)
	if err != nil {
		return err
	}
	special, err := matchesSpecialScheme(p.rp, c)
	if special {
		p.protocolIsSpecial = true
	}
	return err
}

// parseConstructorString is parse a constructor string: the members a pattern string spells.
func parseConstructorString(rp regexProvider, input string) (patternInit, error) {
	tokens, err := tokenize(input, true)
	if err != nil {
		return patternInit{}, err
	}
	p := &constructorParser{rp: rp, input: input, tokens: tokens}
	for p.tokenIndex < len(p.tokens) {
		p.tokenIncrement = 1
		if p.tokens[p.tokenIndex].typ == tokEnd {
			if p.state == csInit {
				p.rewind()
				switch {
				case p.isHashPrefix():
					p.changeState(csHash, 1)
				case p.isSearchPrefix():
					p.changeState(csSearch, 1)
				default:
					p.changeState(csPathname, 0)
				}
				p.tokenIndex += p.tokenIncrement
				continue
			}
			if p.state == csAuthority {
				p.rewind()
				p.changeState(csHostname, 0)
				p.tokenIndex += p.tokenIncrement
				continue
			}
			p.changeState(csDone, 0)
			break
		}
		if p.tokens[p.tokenIndex].typ == tokOpen {
			p.groupDepth++
			p.tokenIndex += p.tokenIncrement
		}
		if p.groupDepth > 0 {
			if p.tokens[p.tokenIndex].typ == tokClose {
				p.groupDepth--
			} else {
				p.tokenIndex += p.tokenIncrement
				continue
			}
		}
		switch p.state {
		case csInit:
			if p.nonSpecialPatternChar(p.tokenIndex, ':') {
				p.rewind()
				p.changeState(csProtocol, 0)
			}
		case csProtocol:
			if p.nonSpecialPatternChar(p.tokenIndex, ':') {
				if err := p.computeProtocolIsSpecial(); err != nil {
					return patternInit{}, err
				}
				next, skip := csPathname, 1
				if p.nonSpecialPatternChar(p.tokenIndex+1, '/') && p.nonSpecialPatternChar(p.tokenIndex+2, '/') {
					next, skip = csAuthority, 3
				} else if p.protocolIsSpecial {
					next = csAuthority
				}
				p.changeState(next, skip)
			}
		case csAuthority:
			if p.nonSpecialPatternChar(p.tokenIndex, '@') {
				p.rewind()
				p.changeState(csUsername, 0)
			} else if p.nonSpecialPatternChar(p.tokenIndex, '/') || p.isSearchPrefix() || p.isHashPrefix() {
				p.rewind()
				p.changeState(csHostname, 0)
			}
		case csUsername:
			if p.nonSpecialPatternChar(p.tokenIndex, ':') {
				p.changeState(csPassword, 1)
			} else if p.nonSpecialPatternChar(p.tokenIndex, '@') {
				p.changeState(csHostname, 1)
			}
		case csPassword:
			if p.nonSpecialPatternChar(p.tokenIndex, '@') {
				p.changeState(csHostname, 1)
			}
		case csHostname:
			switch {
			case p.nonSpecialPatternChar(p.tokenIndex, '['):
				p.ipv6BracketDepth++
			case p.nonSpecialPatternChar(p.tokenIndex, ']'):
				p.ipv6BracketDepth--
			case p.nonSpecialPatternChar(p.tokenIndex, ':') && p.ipv6BracketDepth == 0:
				p.changeState(csPort, 1)
			case p.nonSpecialPatternChar(p.tokenIndex, '/'):
				p.changeState(csPathname, 0)
			case p.isSearchPrefix():
				p.changeState(csSearch, 1)
			case p.isHashPrefix():
				p.changeState(csHash, 1)
			}
		case csPort:
			switch {
			case p.nonSpecialPatternChar(p.tokenIndex, '/'):
				p.changeState(csPathname, 0)
			case p.isSearchPrefix():
				p.changeState(csSearch, 1)
			case p.isHashPrefix():
				p.changeState(csHash, 1)
			}
		case csPathname:
			if p.isSearchPrefix() {
				p.changeState(csSearch, 1)
			} else if p.isHashPrefix() {
				p.changeState(csHash, 1)
			}
		case csSearch:
			if p.isHashPrefix() {
				p.changeState(csHash, 1)
			}
		}
		p.tokenIndex += p.tokenIncrement
	}
	if p.result.hostname != nil && p.result.port == nil {
		p.result.port = str("")
	}
	return p.result, nil
}

func isIPv6Address(s string) bool {
	if len(s) < 2 {
		return false
	}
	return s[0] == '[' || strings.HasPrefix(s, "{[") || strings.HasPrefix(s, "\\[")
}

// urlPattern is a compiled URL pattern: its eight components, in order.
type urlPattern struct {
	protocol, username, password, hostname, port, pathname, search, hash *patternComponent
}

func (u *urlPattern) components() []*patternComponent {
	return []*patternComponent{u.protocol, u.username, u.password, u.hostname, u.port, u.pathname, u.search, u.hash}
}

func (u *urlPattern) hasRegexpGroups() bool {
	for _, c := range u.components() {
		if c.hasRegexpGroups {
			return true
		}
	}
	return false
}

// patternInput is a pattern's input: a string, or with isInit, a URLPatternInit.
type patternInput struct {
	isInit bool
	s      string
	init   patternInit
}

// parseURLPattern is ada's parse_url_pattern: input against baseURL (nil for none).
func parseURLPattern(rp regexProvider, input patternInput, baseURL *string, ignoreCase bool) (*urlPattern, error) {
	var init patternInit
	if !input.isInit {
		var err error
		if init, err = parseConstructorString(rp, input.s); err != nil {
			return nil, err
		}
		if baseURL == nil && init.protocol == nil {
			return nil, errPattern
		}
		if baseURL != nil {
			init.baseURL = str(*baseURL)
		}
	} else {
		if baseURL != nil {
			return nil, errPattern
		}
		init = input.init
	}
	processed, err := processInit(init, true, patternInit{})
	if err != nil {
		return nil, err
	}
	for _, m := range []**string{&processed.protocol, &processed.username, &processed.password, &processed.hostname,
		&processed.port, &processed.pathname, &processed.search, &processed.hash} {
		if *m == nil {
			*m = str("*")
		}
	}
	if isSpecialScheme(*processed.protocol) {
		port := strings.TrimFunc(*processed.port, func(r rune) bool { return r <= 0x20 })
		if strconv.Itoa(specialPort(*processed.protocol)) == port {
			processed.port = str("")
		}
	}
	u := &urlPattern{}
	compile := func(dst **patternComponent, input string, encode encodingCallback, options compileOptions) error {
		c, err := compileComponent(rp, input, encode, options)
		*dst = c
		return err
	}
	if err := compile(&u.protocol, *processed.protocol, canonicalizeProtocol, defaultOptions); err != nil {
		return nil, err
	}
	if err := compile(&u.username, *processed.username, canonicalizeUsername, defaultOptions); err != nil {
		return nil, err
	}
	if err := compile(&u.password, *processed.password, canonicalizePassword, defaultOptions); err != nil {
		return nil, err
	}
	if isIPv6Address(*processed.hostname) {
		err = compile(&u.hostname, *processed.hostname, canonicalizeIPv6Hostname, defaultOptions)
	} else {
		err = compile(&u.hostname, *processed.hostname, canonicalizeHostname, hostnameOptions)
	}
	if err != nil {
		return nil, err
	}
	if err := compile(&u.port, *processed.port, canonicalizePort, defaultOptions); err != nil {
		return nil, err
	}
	options := defaultOptions
	options.ignoreCase = ignoreCase
	special, err := matchesSpecialScheme(rp, u.protocol)
	if err != nil {
		return nil, err
	}
	if special {
		path := pathnameOptions
		path.ignoreCase = ignoreCase
		err = compile(&u.pathname, *processed.pathname, canonicalizePathname, path)
	} else {
		err = compile(&u.pathname, *processed.pathname, canonicalizeOpaquePathname, options)
	}
	if err != nil {
		return nil, err
	}
	if err := compile(&u.search, *processed.search, canonicalizeSearch, options); err != nil {
		return nil, err
	}
	if err := compile(&u.hash, *processed.hash, canonicalizeHash, options); err != nil {
		return nil, err
	}
	return u, nil
}

// componentResult is a URLPatternComponentResult: the input and its groups, in the order node's
// unordered_map yields them.
type componentResult struct {
	input  string
	names  []string
	values []*string
}

type patternResult struct {
	inputs     []patternInput
	components [8]componentResult
}

// match is ada's url_pattern::match: nil for no match, errPattern where node throws.
func (u *urlPattern) match(rp regexProvider, input patternInput, baseURL *string) (*patternResult, error) {
	var values [8]string
	inputs := []patternInput{input}
	if input.isInit {
		if baseURL != nil {
			return nil, errPattern
		}
		applied, err := processInit(input.init, false, patternInit{str(""), str(""), str(""), str(""), str(""), str(""), str(""), str(""), nil})
		if err != nil {
			return nil, nil
		}
		for i, m := range []*string{applied.protocol, applied.username, applied.password, applied.hostname, applied.port,
			applied.pathname, applied.search, applied.hash} {
			values[i] = *m
		}
		values[6] = strings.TrimPrefix(values[6], "?")
	} else {
		var base *adaURL
		if baseURL != nil {
			var ok bool
			if base, ok = parseAda(*baseURL, nil); !ok {
				return nil, nil
			}
			inputs = append(inputs, patternInput{s: *baseURL})
		}
		url, ok := parseAda(input.s, base)
		if !ok {
			return nil, nil
		}
		p := url.protocol()
		values = [8]string{p[:len(p)-1], url.username(), url.password(), url.hostname(), url.port(), url.pathname(), "", ""}
		if url.u.Query != nil {
			values[6] = strings.TrimPrefix(url.search(), "?")
		}
		if url.u.Fragment != nil {
			values[7] = strings.TrimPrefix(url.hash(), "#")
		}
	}
	result := &patternResult{inputs: inputs}
	for i, c := range u.components() {
		groups, ok, err := rp.search(c.re, values[i])
		if err != nil {
			return nil, err
		}
		if !ok {
			return nil, nil
		}
		result.components[i] = groupOrder(values[i], c.names, groups)
	}
	return result, nil
}

// groupOrder lays a component's groups out in the order node's unordered_map iterates them after
// ada reserves room for all and inserts them in order. That is libstdc++'s map, except on Windows:
// a key whose bucket is empty goes to the front of the whole list, any other to the front of its
// bucket's run.
func groupOrder(input string, names []string, values []*string) componentResult {
	if runtime.GOOS == "windows" {
		return msvcGroupOrder(input, names, values)
	}
	n := len(values)
	buckets := bucketCount(n)
	type node struct {
		name  string
		value *string
	}
	var list []node
	head := map[uint64]string{}
	seen := map[string]bool{}
	for i := 0; i < n; i++ {
		name := names[i]
		if seen[name] {
			continue
		}
		seen[name] = true
		b := stdHash(name) % buckets
		at := 0
		if first, ok := head[b]; ok {
			for at = range list {
				if list[at].name == first {
					break
				}
			}
		}
		list = append(list, node{})
		copy(list[at+1:], list[at:])
		list[at] = node{name, values[i]}
		head[b] = name
	}
	r := componentResult{input: input}
	for _, nd := range list {
		r.names = append(r.names, nd.name)
		r.values = append(r.values, nd.value)
	}
	return r
}

// msvcGroupOrder is groupOrder for node's Windows build, whose unordered_map is MSVC's: one list of
// the keys, each bucket a run of it, the buckets a power of two, at least 8 and at least the reserved
// count. A key whose bucket is empty goes to the end of the list, any other before the first of its
// bucket's run.
func msvcGroupOrder(input string, names []string, values []*string) componentResult {
	buckets := uint64(8)
	for buckets < uint64(len(values)) {
		buckets <<= 1
	}
	var order []int
	first := map[uint64]int{}
	seen := map[string]bool{}
	for i := range values {
		name := names[i]
		if seen[name] {
			continue
		}
		seen[name] = true
		b := msvcHash(name) & (buckets - 1)
		at := len(order)
		if f, ok := first[b]; ok {
			at = slices.Index(order, f)
		}
		order = slices.Insert(order, at, i)
		first[b] = i
	}
	r := componentResult{input: input}
	for _, i := range order {
		r.names = append(r.names, names[i])
		r.values = append(r.values, values[i])
	}
	return r
}

// msvcHash is MSVC's std::hash<std::string> on a 64-bit target: FNV-1a.
func msvcHash(s string) uint64 {
	h := uint64(14695981039346656037)
	for i := 0; i < len(s); i++ {
		h ^= uint64(s[i])
		h *= 1099511628211
	}
	return h
}

// bucketCount is the bucket count of a libstdc++ unordered_map reserved for n elements.
func bucketCount(n int) uint64 {
	fast := [...]uint64{2, 2, 2, 3, 5, 5, 7, 7, 11, 11, 11, 11, 13, 13}
	switch {
	case n == 0:
		return 1
	case n < len(fast):
		return fast[n]
	}
	last := len(stdPrimes) - 2
	i := 6 + sort.Search(last-6, func(i int) bool { return stdPrimes[6+i] >= uint64(n) })
	return stdPrimes[i]
}

// stdHash is libstdc++'s std::hash<std::string> on a 64-bit target (_Hash_bytes, seed 0xc70f6907).
func stdHash(s string) uint64 {
	const mul = 0xc6a4a793<<32 + 0x5bd1e995
	shiftMix := func(v uint64) uint64 { return v ^ v>>47 }
	n := len(s)
	aligned := n &^ 7
	h := 0xc70f6907 ^ uint64(n)*mul
	for p := 0; p < aligned; p += 8 {
		var d uint64
		for k := 7; k >= 0; k-- {
			d = d<<8 | uint64(s[p+k])
		}
		h ^= shiftMix(d*mul) * mul
		h *= mul
	}
	if n&7 != 0 {
		var d uint64
		for k := n - 1; k >= aligned; k-- {
			d = d<<8 | uint64(s[k])
		}
		h ^= d
		h *= mul
	}
	h = shiftMix(h) * mul
	return shiftMix(h)
}
