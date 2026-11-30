package minimatch

import "errors"

// The AST minimatch builds of one path portion's glob: extglobs as children, each turned into
// regular expression source.

const (
	startNoTraversal = `(?!(?:^|/)\.\.?(?:$|/))`
	startNoDot       = `(?!\.)`
	qmark            = `[^/]`
	star             = qmark + `*?`
	starNoEmpty      = qmark + `+?`
)

func isExtglobType(c uint16) bool { return c == '!' || c == '?' || c == '+' || c == '*' || c == '@' }

func isRESpecial(c uint16) bool {
	for _, s := range "().*{}+?[]^$\\!" {
		if c == uint16(s) {
			return true
		}
	}
	return false
}

func addPatternStart(c uint16) bool { return c == '[' || c == '.' }

// truthy is an optional boolean as JS tests it: undefined is false.
func truthy(b *bool) bool { return b != nil && *b }

// part is a node's child: a string or an extglob.
type part struct {
	str units
	ast *ast
}

type ast struct {
	typ        uint16 // 0 for none, else the extglob's type character
	root       *ast
	hasMagic   *bool
	uflag      bool
	parts      []part
	parent     *ast
	parentIdx  int
	negs       *[]*ast
	filledNegs bool
	opts       *Options
	str        units
	strSet     bool
	emptyExt   bool
}

func newAST(typ uint16, parent *ast, opts *Options) *ast {
	a := &ast{typ: typ, parent: parent}
	if typ != 0 {
		t := true
		a.hasMagic = &t
	}
	if parent != nil {
		a.root = parent.root
		a.opts = a.root.opts
		a.negs = a.root.negs
		a.parentIdx = len(parent.parts)
	} else {
		a.root = a
		a.opts = opts
		a.negs = &[]*ast{}
	}
	if typ == '!' && !a.root.filledNegs {
		*a.negs = append(*a.negs, a)
	}
	return a
}

func (a *ast) magic() bool {
	if a.hasMagic != nil {
		return *a.hasMagic
	}
	for _, p := range a.parts {
		if p.ast == nil {
			continue
		}
		if p.ast.typ != 0 || p.ast.magic() {
			t := true
			a.hasMagic = &t
			return true
		}
	}
	return false
}

func (a *ast) String() units {
	if a.strSet {
		return a.str
	}
	var out units
	if a.typ == 0 {
		for _, p := range a.parts {
			out = append(out, p.string()...)
		}
	} else {
		out = units{a.typ, '('}
		for i, p := range a.parts {
			if i > 0 {
				out = append(out, '|')
			}
			out = append(out, p.string()...)
		}
		out = append(out, ')')
	}
	a.str, a.strSet = orEmpty(out), true
	return a.str
}

func (p part) string() units {
	if p.ast != nil {
		return p.ast.String()
	}
	return p.str
}

func (a *ast) fillNegs() error {
	if a != a.root {
		return errors.New("should only call on root")
	}
	if a.filledNegs {
		return nil
	}
	a.String()
	a.filledNegs = true
	for len(*a.negs) > 0 {
		negs := *a.negs
		n := negs[len(negs)-1]
		*a.negs = negs[:len(negs)-1]
		if n.typ != '!' {
			continue
		}
		p := n
		pp := p.parent
		for pp != nil {
			for i := p.parentIdx + 1; pp.typ == 0 && i < len(pp.parts); i++ {
				for _, np := range n.parts {
					if np.ast == nil {
						return errors.New("string part in extglob AST??")
					}
					np.ast.copyIn(pp.parts[i])
				}
			}
			p = pp
			pp = p.parent
		}
	}
	return nil
}

func (a *ast) push(parts ...part) {
	for _, p := range parts {
		if p.ast == nil && len(p.str) == 0 {
			continue
		}
		a.parts = append(a.parts, p)
	}
}

func (a *ast) isStart() bool {
	if a.root == a {
		return true
	}
	if a.parent == nil || !a.parent.isStart() {
		return false
	}
	if a.parentIdx == 0 {
		return true
	}
	for i := 0; i < a.parentIdx; i++ {
		if pp := a.parent.parts[i]; pp.ast == nil || pp.ast.typ != '!' {
			return false
		}
	}
	return true
}

func (a *ast) isEnd() bool {
	if a.root == a {
		return true
	}
	if a.parent != nil && a.parent.typ == '!' {
		return true
	}
	if a.parent == nil || !a.parent.isEnd() {
		return false
	}
	if a.typ == 0 {
		return a.parent.isEnd()
	}
	return a.parentIdx == len(a.parent.parts)-1
}

func (a *ast) copyIn(p part) {
	if p.ast == nil {
		a.push(p)
	} else {
		a.push(part{ast: p.ast.clone(a)})
	}
}

func (a *ast) clone(parent *ast) *ast {
	c := newAST(a.typ, parent, nil)
	for _, p := range a.parts {
		c.copyIn(p)
	}
	return c
}

func parseAST(str units, a *ast, pos int, opt *Options) int {
	escaping := false
	inBrace := false
	braceStart := -1
	braceNeg := false
	at := func(i int) uint16 {
		if i < len(str) {
			return str[i]
		}
		return 0
	}
	if a.typ == 0 {
		i := pos
		var acc units
		for i < len(str) {
			c := str[i]
			i++
			if escaping || c == '\\' {
				escaping = !escaping
				acc = append(acc, c)
				continue
			}
			if inBrace {
				if i == braceStart+1 {
					if c == '^' || c == '!' {
						braceNeg = true
					}
				} else if c == ']' && !(i == braceStart+2 && braceNeg) {
					inBrace = false
				}
				acc = append(acc, c)
				continue
			} else if c == '[' {
				inBrace = true
				braceStart = i
				braceNeg = false
				acc = append(acc, c)
				continue
			}
			if !opt.NoExt && isExtglobType(c) && i < len(str) && at(i) == '(' {
				a.push(part{str: acc})
				acc = nil
				ext := newAST(c, a, nil)
				i = parseAST(str, ext, i, opt)
				a.push(part{ast: ext})
				continue
			}
			acc = append(acc, c)
		}
		a.push(part{str: acc})
		return i
	}

	i := pos + 1
	p := newAST(0, a, nil)
	var parts []part
	var acc units
	for i < len(str) {
		c := str[i]
		i++
		if escaping || c == '\\' {
			escaping = !escaping
			acc = append(acc, c)
			continue
		}
		if inBrace {
			if i == braceStart+1 {
				if c == '^' || c == '!' {
					braceNeg = true
				}
			} else if c == ']' && !(i == braceStart+2 && braceNeg) {
				inBrace = false
			}
			acc = append(acc, c)
			continue
		} else if c == '[' {
			inBrace = true
			braceStart = i
			braceNeg = false
			acc = append(acc, c)
			continue
		}
		if isExtglobType(c) && i < len(str) && at(i) == '(' {
			p.push(part{str: acc})
			acc = nil
			ext := newAST(c, p, nil)
			p.push(part{ast: ext})
			i = parseAST(str, ext, i, opt)
			continue
		}
		if c == '|' {
			p.push(part{str: acc})
			acc = nil
			parts = append(parts, part{ast: p})
			p = newAST(0, a, nil)
			continue
		}
		if c == ')' {
			if len(acc) == 0 && len(a.parts) == 0 {
				a.emptyExt = true
			}
			p.push(part{str: acc})
			acc = nil
			a.push(append(parts, part{ast: p})...)
			return i
		}
		acc = append(acc, c)
	}
	// An unclosed extglob is a literal.
	a.typ = 0
	a.hasMagic = nil
	a.parts = []part{{str: str[pos-1:]}}
	return i
}

func fromGlob(pattern units, opts *Options) *ast {
	a := newAST(0, nil, opts)
	parseAST(pattern, a, 0, opts)
	return a
}

// regExpSource is toRegExpSource's result: the source, the unescaped body, whether a regular
// expression is needed, and whether it needs the u flag.
type regExpSource struct {
	re       units
	body     units
	hasMagic bool
	uflag    bool
}

func (a *ast) toRegExpSource(allowDot *bool) (regExpSource, error) {
	dot := a.opts.Dot
	if allowDot != nil {
		dot = *allowDot
	}
	if a.root == a {
		if err := a.fillNegs(); err != nil {
			return regExpSource{}, err
		}
	}
	if a.typ == 0 {
		noEmpty := a.isStart() && a.isEnd()
		var src units
		for _, p := range a.parts {
			var r regExpSource
			var err error
			if p.ast == nil {
				r = parseGlob(p.str, a.hasMagic != nil && *a.hasMagic, noEmpty)
			} else if r, err = p.ast.toRegExpSource(allowDot); err != nil {
				return regExpSource{}, err
			}
			if r.hasMagic {
				t := true
				a.hasMagic = &t
			}
			a.uflag = a.uflag || r.uflag
			src = append(src, r.re...)
		}
		src = orEmpty(src)
		var start units
		if a.isStart() && len(a.parts) > 0 && a.parts[0].ast == nil {
			dotTravAllowed := len(a.parts) == 1 && (is(a.parts[0].str, ".") || is(a.parts[0].str, ".."))
			if !dotTravAllowed {
				charAt := func(i int) uint16 {
					if i < len(src) {
						return src[i]
					}
					return 0
				}
				needNoTrav := dot && addPatternStart(charAt(0)) ||
					hasPrefix(src, u(`\.`)) && addPatternStart(charAt(2)) ||
					hasPrefix(src, u(`\.\.`)) && addPatternStart(charAt(4))
				needNoDot := !dot && !truthy(allowDot) && addPatternStart(charAt(0))
				switch {
				case needNoTrav:
					start = u(startNoTraversal)
				case needNoDot:
					start = u(startNoDot)
				}
			}
		}
		var end units
		if a.isEnd() && a.root.filledNegs && a.parent != nil && a.parent.typ == '!' {
			end = u(`(?:$|\/)`)
		}
		magic := a.hasMagic != nil && *a.hasMagic
		a.hasMagic = &magic
		return regExpSource{cat(start, src, end), unescape(src, false), magic, a.uflag}, nil
	}

	repeated := a.typ == '*' || a.typ == '+'
	start := u("(?:")
	if a.typ == '!' {
		start = u("(?:(?!(?:")
	}
	body, err := a.partsToRegExp(dot)
	if err != nil {
		return regExpSource{}, err
	}
	if a.isStart() && a.isEnd() && len(body) == 0 && a.typ != '!' {
		s := a.String()
		a.parts = []part{{str: s}}
		a.typ = 0
		a.hasMagic = nil
		return regExpSource{s, unescape(a.String(), false), false, false}, nil
	}
	var bodyDotAllowed units
	if repeated && !truthy(allowDot) && !dot {
		if bodyDotAllowed, err = a.partsToRegExp(true); err != nil {
			return regExpSource{}, err
		}
	}
	if equal(bodyDotAllowed, body) {
		bodyDotAllowed = nil
	}
	if len(bodyDotAllowed) > 0 {
		body = cat(u("(?:"), body, u(")(?:"), bodyDotAllowed, u(")*?"))
	}
	var final units
	if a.typ == '!' && a.emptyExt {
		if a.isStart() && !dot {
			final = u(startNoDot)
		}
		final = cat(final, u(starNoEmpty))
	} else {
		var close units
		switch {
		case a.typ == '!':
			// !() must match something, but !(x) can match ''.
			close = u("))")
			if a.isStart() && !dot && !truthy(allowDot) {
				close = cat(close, u(startNoDot))
			}
			close = cat(close, u(star), u(")"))
		case a.typ == '@':
			close = u(")")
		case a.typ == '?':
			close = u(")?")
		case a.typ == '+' && len(bodyDotAllowed) > 0:
			close = u(")")
		case a.typ == '*' && len(bodyDotAllowed) > 0:
			close = u(")?")
		default:
			close = units{')', a.typ}
		}
		final = cat(start, body, close)
	}
	magic := a.hasMagic != nil && *a.hasMagic
	a.hasMagic = &magic
	return regExpSource{final, unescape(body, false), magic, a.uflag}, nil
}

func (a *ast) partsToRegExp(dot bool) (units, error) {
	var out []units
	for _, p := range a.parts {
		if p.ast == nil {
			return nil, errors.New("string type in extglob ast??")
		}
		r, err := p.ast.toRegExpSource(&dot)
		if err != nil {
			return nil, err
		}
		a.uflag = a.uflag || r.uflag
		if !(a.isStart() && a.isEnd()) || len(r.re) > 0 {
			out = append(out, r.re)
		}
	}
	return joinUnits(out, units{'|'}), nil
}

func parseGlob(glob units, hasMagic, noEmpty bool) regExpSource {
	escaping := false
	var re units
	uflag := false
	for i := 0; i < len(glob); i++ {
		c := glob[i]
		if escaping {
			escaping = false
			if isRESpecial(c) {
				re = append(re, '\\')
			}
			re = append(re, c)
			continue
		}
		if c == '\\' {
			if i == len(glob)-1 {
				re = append(re, '\\', '\\')
			} else {
				escaping = true
			}
			continue
		}
		if c == '[' {
			cl := parseClass(glob, i)
			if cl.consumed > 0 {
				re = append(re, cl.src...)
				uflag = uflag || cl.uflag
				i += cl.consumed - 1
				hasMagic = hasMagic || cl.magic
				continue
			}
		}
		if c == '*' {
			if noEmpty && is(glob, "*") {
				re = append(re, u(starNoEmpty)...)
			} else {
				re = append(re, u(star)...)
			}
			hasMagic = true
			continue
		}
		if c == '?' {
			re = append(re, u(qmark)...)
			hasMagic = true
			continue
		}
		re = append(re, regExpEscape(units{c})...)
	}
	return regExpSource{orEmpty(re), unescape(glob, false), hasMagic, uflag}
}

// The POSIX classes a bracket expression may name, in minimatch's order: the class source, whether
// it needs the u flag, and whether it is a negation.
var posixClasses = []struct {
	name   string
	src    string
	u, neg bool
}{
	{"[:alnum:]", `\p{L}\p{Nl}\p{Nd}`, true, false},
	{"[:alpha:]", `\p{L}\p{Nl}`, true, false},
	{"[:ascii:]", `\x00-\x7f`, false, false},
	{"[:blank:]", `\p{Zs}\t`, true, false},
	{"[:cntrl:]", `\p{Cc}`, true, false},
	{"[:digit:]", `\p{Nd}`, true, false},
	{"[:graph:]", `\p{Z}\p{C}`, true, true},
	{"[:lower:]", `\p{Ll}`, true, false},
	{"[:print:]", `\p{C}`, true, false},
	{"[:punct:]", `\p{P}`, true, false},
	{"[:space:]", `\p{Z}\t\r\n\v\f`, true, false},
	{"[:upper:]", `\p{Lu}`, true, false},
	{"[:word:]", `\p{L}\p{Nl}\p{Nd}\p{Pc}`, true, false},
	{"[:xdigit:]", `A-Fa-f0-9`, false, false},
}

type class struct {
	src      units
	uflag    bool
	consumed int
	magic    bool
}

// parseClass is minimatch's brace-expressions parseClass: the bracket expression at glob[pos] as
// regular expression source.
func parseClass(glob units, pos int) class {
	var ranges, negs []units
	i := pos + 1
	sawStart := false
	uflag := false
	escaping := false
	negate := false
	endPos := pos
	var rangeStart units
outer:
	for i < len(glob) {
		c := glob[i]
		if (c == '!' || c == '^') && i == pos+1 {
			negate = true
			i++
			continue
		}
		if c == ']' && sawStart && !escaping {
			endPos = i + 1
			break
		}
		sawStart = true
		if c == '\\' && !escaping {
			escaping = true
			i++
			continue
		}
		if c == '[' && !escaping {
			for _, pc := range posixClasses {
				if hasPrefix(glob[i:], u(pc.name)) {
					if len(rangeStart) > 0 {
						return class{u("$."), false, len(glob) - pos, true}
					}
					i += len(pc.name)
					if pc.neg {
						negs = append(negs, u(pc.src))
					} else {
						ranges = append(ranges, u(pc.src))
					}
					uflag = uflag || pc.u
					continue outer
				}
			}
		}
		escaping = false
		if len(rangeStart) > 0 {
			if c > rangeStart[0] {
				ranges = append(ranges, cat(braceEscape(rangeStart), units{'-'}, braceEscape(units{c})))
			} else if c == rangeStart[0] {
				ranges = append(ranges, braceEscape(units{c}))
			}
			rangeStart = nil
			i++
			continue
		}
		if hasPrefix(glob[i+1:], u("-]")) {
			ranges = append(ranges, braceEscape(units{c, '-'}))
			i += 2
			continue
		}
		if hasPrefix(glob[i+1:], u("-")) {
			rangeStart = units{c}
			i += 2
			continue
		}
		ranges = append(ranges, braceEscape(units{c}))
		i++
	}
	if endPos < i {
		return class{units{}, false, 0, false}
	}
	if len(ranges) == 0 && len(negs) == 0 {
		return class{u("$."), false, len(glob) - pos, true}
	}
	if len(negs) == 0 && len(ranges) == 1 && singleChar(ranges[0]) && !negate {
		r := ranges[0]
		if len(r) == 2 {
			r = r[1:]
		}
		return class{regExpEscape(r), false, endPos - pos, false}
	}
	neg, pos2 := "", "^"
	if negate {
		neg, pos2 = "^", ""
	}
	sranges := cat(u("["+neg), joinUnits(ranges, nil), u("]"))
	snegs := cat(u("["+pos2), joinUnits(negs, nil), u("]"))
	var comb units
	switch {
	case len(ranges) > 0 && len(negs) > 0:
		comb = cat(u("("), sranges, u("|"), snegs, u(")"))
	case len(ranges) > 0:
		comb = sranges
	default:
		comb = snegs
	}
	return class{comb, uflag, endPos - pos, true}
}

// singleChar is /^\\?.$/.test(s).
func singleChar(s units) bool {
	if len(s) == 2 && s[0] == '\\' {
		s = s[1:]
	}
	return len(s) == 1 && !isLineTerminator(s[0])
}
