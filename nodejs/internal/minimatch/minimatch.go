// Package minimatch is the glob matcher node bundles (minimatch 10, deps/minimatch), in Go over the
// UTF-16 code units JS strings are. A glob's regular expressions run on the engine's RegExp, as
// minimatch's do.
package minimatch

import (
	"errors"
	"runtime"

	"github.com/samyfodil/warp/internal/wtf8"
	"github.com/samyfodil/warp/js"
)

// Options are minimatch's options node uses.
type Options struct {
	Dot, NoCase, NoCaseMagicOnly, NoExt, NoBrace, NoGlobstar, NoNegate, NoComment bool
	MatchBase, FlipNegate, Partial, PreserveMultipleSlashes, WindowsPathsNoEscape bool
	// WindowsNoMagicRoot defaults to Platform being win32 with NoCase.
	WindowsNoMagicRoot *bool
	// OptimizationLevel is minimatch's optimizationLevel; 1 is its default.
	OptimizationLevel int
	// Platform is "win32" or anything else; "" is the process's platform.
	Platform string
}

const maxPatternLength = 1024 * 64

// partKind tells a pattern portion's form.
type partKind int

const (
	partString partKind = iota
	partRegExp
	partGlobstar
)

// mmPart is one portion of a pattern: a literal, a regular expression (with minimatch's fast test in
// its place when the glob is a simple one), or globstar.
type mmPart struct {
	kind partKind
	str  units
	re   js.Value
	fast func(units) (bool, error)
}

type mm struct {
	r                       *js.Runtime
	o                       *Options
	pattern                 units
	isWindows               bool
	windowsPathsNoEscape    bool
	preserveMultipleSlashes bool
	negate, comment, empty  bool
	nocase                  bool
	windowsNoMagicRoot      bool
	globParts               [][]units
	set                     [][]mmPart
}

// Match is minimatch(path, pattern, options).
func Match(r *js.Runtime, path, pattern units, o Options) (bool, error) {
	if err := assertValidPattern(r, pattern); err != nil {
		return false, err
	}
	if !o.NoComment && len(pattern) > 0 && pattern[0] == '#' {
		return false, nil
	}
	m, err := newMinimatch(r, pattern, &o)
	if err != nil {
		return false, err
	}
	return m.match(path, o.Partial)
}

// Minimatch is new Minimatch(pattern, options): a glob made into its patterns, one for each of
// its braces' expansions, as node's fs glob walks them.
type Minimatch struct{ m *mm }

// New is new Minimatch(pattern, options), pattern a JS string's WTF-8.
func New(r *js.Runtime, pattern string, o Options) (*Minimatch, error) {
	m, err := newMinimatch(r, u(pattern), &o)
	if err != nil {
		return nil, err
	}
	// a Minimatch outlives the call that made it, and so its regexps must
	for _, parts := range m.set {
		for i := range parts {
			if parts[i].kind == partRegExp {
				parts[i].re = parts[i].re.Keep()
			}
		}
	}
	return &Minimatch{m}, nil
}

// Match is mm.match(path).
func (x *Minimatch) Match(path string) (bool, error) { return x.m.match(u(path), x.m.o.Partial) }

// Len is how many patterns there are (mm.set.length).
func (x *Minimatch) Len() int { return len(x.m.set) }

// Pattern is pattern i's portions (mm.set[i]).
func (x *Minimatch) Pattern(i int) []Part {
	ps := make([]Part, len(x.m.set[i]))
	for j, p := range x.m.set[i] {
		ps[j] = Part{p, x.m}
	}
	return ps
}

// GlobParts is pattern i's portions as the glob wrote them (mm.globParts[i]).
func (x *Minimatch) GlobParts(i int) []string {
	gs := make([]string, len(x.m.globParts[i]))
	for j, g := range x.m.globParts[i] {
		gs[j] = wtf8.Encode(g)
	}
	return gs
}

// Part is one portion of a pattern: a literal, globstar, or a regular expression.
type Part struct {
	p mmPart
	m *mm
}

func (p Part) IsGlobstar() bool { return p.p.kind == partGlobstar }

// Literal is a literal portion's string.
func (p Part) Literal() (string, bool) {
	if p.p.kind != partString {
		return "", false
	}
	return wtf8.Encode(p.p.str), true
}

// Test is a regular expression portion's test(name): its fast test, or the RegExp's.
func (p Part) Test(name string) (bool, error) { return p.p.test(p.m, u(name)) }

func assertValidPattern(r *js.Runtime, pattern units) error {
	if len(pattern) > maxPatternLength {
		return r.ThrowTypeError("pattern is too long")
	}
	return nil
}

func processPlatform() string {
	if runtime.GOOS == "windows" {
		return "win32"
	}
	return runtime.GOOS
}

func newMinimatch(r *js.Runtime, pattern units, o *Options) (*mm, error) {
	if err := assertValidPattern(r, pattern); err != nil {
		return nil, err
	}
	platform := o.Platform
	if platform == "" {
		platform = processPlatform()
	}
	m := &mm{r: r, o: o, pattern: pattern, isWindows: platform == "win32"}
	m.windowsPathsNoEscape = o.WindowsPathsNoEscape
	if m.windowsPathsNoEscape {
		m.pattern = replaceAll(m.pattern, u(`\`), u("/"))
	}
	m.preserveMultipleSlashes = o.PreserveMultipleSlashes
	m.nocase = o.NoCase
	if o.WindowsNoMagicRoot != nil {
		m.windowsNoMagicRoot = *o.WindowsNoMagicRoot
	} else {
		m.windowsNoMagicRoot = m.isWindows && m.nocase
	}
	return m, m.make()
}

func (m *mm) make() error {
	pattern := m.pattern
	if !m.o.NoComment && len(pattern) > 0 && pattern[0] == '#' {
		m.comment = true
		return nil
	}
	if len(pattern) == 0 {
		m.empty = true
		return nil
	}
	m.parseNegate()
	expanded, err := m.braceExpand()
	if err != nil {
		return err
	}
	var globSet []units
	for _, s := range expanded {
		dup := false
		for _, g := range globSet {
			if equal(g, s) {
				dup = true
				break
			}
		}
		if !dup {
			globSet = append(globSet, s)
		}
	}
	raw := make([][]units, len(globSet))
	for i, s := range globSet {
		raw[i] = m.slashSplit(s)
	}
	m.globParts = m.preprocess(raw)

	m.set = make([][]mmPart, len(m.globParts))
	for gi, s := range m.globParts {
		var out []mmPart
		start := 0
		if m.isWindows && m.windowsNoMagicRoot {
			at := func(i int) units {
				if i < len(s) {
					return s[i]
				}
				return nil
			}
			isUNC := len(s) > 1 && len(s[0]) == 0 && len(s[1]) == 0 &&
				(len(s) > 2 && (is(s[2], "?") || !globMagic(s[2])) || len(s) <= 2) &&
				!globMagic(at(3))
			if isUNC {
				for i := 0; i < 4 && i < len(s); i++ {
					out = append(out, mmPart{kind: partString, str: s[i]})
				}
				start = min(4, len(s))
			} else if isDrive(at(0), false) {
				out = append(out, mmPart{kind: partString, str: s[0]})
				start = 1
			}
		}
		for _, ss := range s[start:] {
			p, err := m.parse(ss)
			if err != nil {
				return err
			}
			out = append(out, p)
		}
		m.set[gi] = out
	}
	if m.isWindows {
		for i, p := range m.set {
			if len(p) > 3 && p[0].kind == partString && len(p[0].str) == 0 && p[1].kind == partString && len(p[1].str) == 0 &&
				len(m.globParts[i]) > 2 && is(m.globParts[i][2], "?") && p[3].kind == partString && isDrive(p[3].str, true) {
				p[2] = mmPart{kind: partString, str: u("?")}
			}
		}
	}
	return nil
}

func (m *mm) parseNegate() {
	if m.o.NoNegate {
		return
	}
	negate := false
	offset := 0
	for i := 0; i < len(m.pattern) && m.pattern[i] == '!'; i++ {
		negate = !negate
		offset++
	}
	if offset > 0 {
		m.pattern = m.pattern[offset:]
	}
	m.negate = negate
}

// braceExpand is minimatch's braceExpand.
func (m *mm) braceExpand() ([]units, error) {
	if err := assertValidPattern(m.r, m.pattern); err != nil {
		return nil, err
	}
	if m.o.NoBrace || !hasBraceSet(m.pattern) {
		return []units{m.pattern}, nil
	}
	return expandTop(m.pattern), nil
}

// hasBraceSet is /\{(?:(?!\{).)*\}/.test(s).
func hasBraceSet(s units) bool {
	for i, c := range s {
		if c != '{' {
			continue
		}
		for _, d := range s[i+1:] {
			if d == '}' {
				return true
			}
			if d == '{' || isLineTerminator(d) {
				break
			}
		}
	}
	return false
}

func (m *mm) slashSplit(p units) []units {
	if m.preserveMultipleSlashes {
		return splitUnits(p, '/')
	}
	if m.isWindows && len(p) > 2 && p[0] == '/' && p[1] == '/' && p[2] != '/' {
		return append([]units{{}}, splitSlashes(p)...)
	}
	return splitSlashes(p)
}

// splitSlashes is p.split(/\/+/).
func splitSlashes(p units) []units {
	var out []units
	start := 0
	for i := 0; i < len(p); {
		if p[i] != '/' {
			i++
			continue
		}
		out = append(out, p[start:i])
		for i < len(p) && p[i] == '/' {
			i++
		}
		start = i
	}
	return append(out, p[start:])
}

func indexOfPart(parts []units, s string, from int) int {
	for i := max(from, 0); i < len(parts); i++ {
		if is(parts[i], s) {
			return i
		}
	}
	return -1
}

func partAt(parts []units, i int) (units, bool) {
	if i < 0 || i >= len(parts) {
		return nil, false
	}
	return parts[i], true
}

// splice is Array.prototype.splice(start, n, items...) on a fresh slice.
func splice(parts []units, start, n int, items ...units) []units {
	out := make([]units, 0, len(parts)-n+len(items))
	out = append(out, parts[:start]...)
	out = append(out, items...)
	return append(out, parts[start+n:]...)
}

func (m *mm) preprocess(globParts [][]units) [][]units {
	if m.o.NoGlobstar {
		for i := range globParts {
			for j := range globParts[i] {
				if is(globParts[i][j], "**") {
					globParts[i][j] = u("*")
				}
			}
		}
	}
	switch level := m.o.OptimizationLevel; {
	case level >= 2:
		globParts = m.firstPhasePreProcess(globParts)
		globParts = m.secondPhasePreProcess(globParts)
	case level >= 1:
		globParts = m.levelOneOptimize(globParts)
	default:
		globParts = adjacentGlobstarOptimize(globParts)
	}
	return globParts
}

func adjacentGlobstarOptimize(globParts [][]units) [][]units {
	for gi, parts := range globParts {
		for gs := indexOfPart(parts, "**", 0); gs != -1; gs = indexOfPart(parts, "**", gs+1) {
			i := gs
			for p, ok := partAt(parts, i+1); ok && is(p, "**"); p, ok = partAt(parts, i+1) {
				i++
			}
			if i != gs {
				parts = splice(parts, gs, i-gs)
			}
		}
		globParts[gi] = parts
	}
	return globParts
}

func (m *mm) levelOneOptimize(globParts [][]units) [][]units {
	for gi, parts := range globParts {
		var set []units
		for _, p := range parts {
			prev, hasPrev := partAt(set, len(set)-1)
			if is(p, "**") && hasPrev && is(prev, "**") {
				continue
			}
			if is(p, "..") && hasPrev && len(prev) > 0 && !is(prev, "..") && !is(prev, ".") && !is(prev, "**") {
				set = set[:len(set)-1]
				continue
			}
			set = append(set, p)
		}
		if len(set) == 0 {
			set = []units{{}}
		}
		globParts[gi] = set
	}
	return globParts
}

func (m *mm) levelTwoFileOptimize(parts []units) []units {
	for {
		didSomething := false
		if !m.preserveMultipleSlashes {
			for i := 1; i < len(parts)-1; i++ {
				p := parts[i]
				if i == 1 && len(p) == 0 && len(parts[0]) == 0 {
					continue
				}
				if is(p, ".") || len(p) == 0 {
					didSomething = true
					parts = splice(parts, i, 1)
					i--
				}
			}
			if len(parts) == 2 && is(parts[0], ".") && (is(parts[1], ".") || len(parts[1]) == 0) {
				didSomething = true
				parts = parts[:1]
			}
		}
		for dd := indexOfPart(parts, "..", 1); dd != -1; dd = indexOfPart(parts, "..", dd+1) {
			if p, _ := partAt(parts, dd-1); len(p) > 0 && !is(p, ".") && !is(p, "..") && !is(p, "**") {
				didSomething = true
				parts = splice(parts, dd-1, 2)
				dd -= 2
			}
		}
		if !didSomething {
			break
		}
	}
	if len(parts) == 0 {
		return []units{{}}
	}
	return parts
}

func (m *mm) firstPhasePreProcess(globParts [][]units) [][]units {
	for {
		didSomething := false
		for gi := 0; gi < len(globParts); gi++ {
			parts := globParts[gi]
			for gs := indexOfPart(parts, "**", 0); gs != -1; gs = indexOfPart(parts, "**", gs+1) {
				gss := gs
				for p, ok := partAt(parts, gss+1); ok && is(p, "**"); p, ok = partAt(parts, gss+1) {
					gss++
				}
				if gss > gs {
					parts = splice(parts, gs+1, gss-gs)
				}
				next, _ := partAt(parts, gs+1)
				p, _ := partAt(parts, gs+2)
				p2, _ := partAt(parts, gs+3)
				if !is(next, "..") {
					continue
				}
				if len(p) == 0 || is(p, ".") || is(p, "..") || len(p2) == 0 || is(p2, ".") || is(p2, "..") {
					continue
				}
				didSomething = true
				parts = splice(parts, gs, 1)
				other := append([]units(nil), parts...)
				other[gs] = u("**")
				globParts = append(globParts, other)
				gs--
			}
			if !m.preserveMultipleSlashes {
				for i := 1; i < len(parts)-1; i++ {
					p := parts[i]
					if i == 1 && len(p) == 0 && len(parts[0]) == 0 {
						continue
					}
					if is(p, ".") || len(p) == 0 {
						didSomething = true
						parts = splice(parts, i, 1)
						i--
					}
				}
				if len(parts) == 2 && is(parts[0], ".") && (is(parts[1], ".") || len(parts[1]) == 0) {
					didSomething = true
					parts = parts[:1]
				}
			}
			for dd := indexOfPart(parts, "..", 1); dd != -1; dd = indexOfPart(parts, "..", dd+1) {
				if p, _ := partAt(parts, dd-1); len(p) > 0 && !is(p, ".") && !is(p, "..") && !is(p, "**") {
					didSomething = true
					next, _ := partAt(parts, dd+1)
					var splin []units
					if dd == 1 && is(next, "**") {
						splin = []units{u(".")}
					}
					parts = splice(parts, dd-1, 2, splin...)
					if len(parts) == 0 {
						parts = []units{{}}
					}
					dd -= 2
				}
			}
			globParts[gi] = parts
		}
		if !didSomething {
			return globParts
		}
	}
}

func (m *mm) secondPhasePreProcess(globParts [][]units) [][]units {
	for i := 0; i < len(globParts)-1; i++ {
		for j := i + 1; j < len(globParts); j++ {
			if matched, ok := m.partsMatch(globParts[i], globParts[j], !m.preserveMultipleSlashes); ok {
				globParts[i] = nil
				globParts[j] = matched
				break
			}
		}
	}
	var out [][]units
	for _, gs := range globParts {
		if len(gs) > 0 {
			out = append(out, gs)
		}
	}
	return out
}

func (m *mm) partsMatch(a, b []units, emptyGSMatch bool) ([]units, bool) {
	ai, bi := 0, 0
	var result []units
	which := byte(0)
	dotOK := func(s units) bool { return m.o.Dot || !hasPrefix(s, u(".")) }
	for ai < len(a) && bi < len(b) {
		an, _ := partAt(a, ai+1)
		bn, _ := partAt(b, bi+1)
		switch {
		case equal(a[ai], b[bi]):
			if which == 'b' {
				result = append(result, b[bi])
			} else {
				result = append(result, a[ai])
			}
			ai++
			bi++
		case emptyGSMatch && is(a[ai], "**") && ai+1 < len(a) && equal(b[bi], an):
			result = append(result, a[ai])
			ai++
		case emptyGSMatch && is(b[bi], "**") && bi+1 < len(b) && equal(a[ai], bn):
			result = append(result, b[bi])
			bi++
		case is(a[ai], "*") && len(b[bi]) > 0 && dotOK(b[bi]) && !is(b[bi], "**"):
			if which == 'b' {
				return nil, false
			}
			which = 'a'
			result = append(result, a[ai])
			ai++
			bi++
		case is(b[bi], "*") && len(a[ai]) > 0 && dotOK(a[ai]) && !is(a[ai], "**"):
			if which == 'a' {
				return nil, false
			}
			which = 'b'
			result = append(result, b[bi])
			ai++
			bi++
		default:
			return nil, false
		}
	}
	if len(a) != len(b) {
		return nil, false
	}
	return result, true
}

// parse turns one portion of a glob into its matcher.
func (m *mm) parse(pattern units) (mmPart, error) {
	if err := assertValidPattern(m.r, pattern); err != nil {
		return mmPart{}, err
	}
	if is(pattern, "**") {
		return mmPart{kind: partGlobstar}, nil
	}
	if len(pattern) == 0 {
		return mmPart{kind: partString, str: units{}}, nil
	}
	fast := m.fastTest(pattern)
	a := fromGlob(pattern, m.o)
	glob := a.String()
	src, err := a.toRegExpSource(nil)
	if err != nil {
		return mmPart{}, err
	}
	anyMagic := src.hasMagic || a.magic()
	if !anyMagic && m.o.NoCase && !m.o.NoCaseMagicOnly {
		upper, err := m.caseOf("toUpperCase", glob)
		if err != nil {
			return mmPart{}, err
		}
		lower, err := m.caseOf("toLowerCase", glob)
		if err != nil {
			return mmPart{}, err
		}
		anyMagic = !equal(upper, lower)
	}
	if !anyMagic {
		return mmPart{kind: partString, str: src.body}, nil
	}
	flags := ""
	if m.o.NoCase {
		flags += "i"
	}
	if src.uflag {
		flags += "u"
	}
	ctor, err := m.r.Get("RegExp")
	if err != nil {
		return mmPart{}, err
	}
	re, err := m.r.New(ctor, m.str(cat(u("^"), src.re, u("$"))), m.str(u(flags)))
	if err != nil {
		return mmPart{}, err
	}
	return mmPart{kind: partRegExp, re: re, fast: fast}, nil
}

func (m *mm) str(s units) js.Value {
	v, err := m.r.ToValue(wtf8.Encode(s))
	if err != nil {
		return js.Value{}
	}
	return v
}

// caseOf is s.toUpperCase() or s.toLowerCase(), as String.prototype has them.
func (m *mm) caseOf(method string, s units) (units, error) {
	v := m.str(s)
	f, err := v.Get(method)
	if err != nil {
		return nil, err
	}
	out, err := f.Call(v)
	if err != nil {
		return nil, err
	}
	return u(out.String()), nil
}

// fastTest is the test minimatch puts in a simple glob's regular expression's place, nil for none.
func (m *mm) fastTest(p units) func(units) (bool, error) {
	o := m.o
	notDot := func(f units) bool { return !hasPrefix(f, u(".")) }
	notDots := func(f units) bool { return !is(f, ".") && !is(f, "..") }
	lowerEnds := func(ext units, dotOK bool) func(units) (bool, error) {
		lext, err := m.caseOf("toLowerCase", ext)
		return func(f units) (bool, error) {
			if err != nil {
				return false, err
			}
			if !dotOK && !notDot(f) {
				return false, nil
			}
			lf, err := m.caseOf("toLowerCase", f)
			return err == nil && hasSuffix(lf, lext), err
		}
	}
	stars := 0
	for stars < len(p) && p[stars] == '*' {
		stars++
	}
	plain := func(s units) bool {
		for _, c := range s {
			switch c {
			case '+', '@', '!', '?', '*', '[', '(':
				return false
			}
		}
		return true
	}
	switch {
	case stars > 0 && stars == len(p):
		if o.Dot {
			return func(f units) (bool, error) { return len(f) != 0 && notDots(f), nil }
		}
		return func(f units) (bool, error) { return len(f) != 0 && notDot(f), nil }
	case stars > 0 && plain(p[stars:]):
		ext := p[stars:]
		switch {
		case o.NoCase:
			return lowerEnds(ext, o.Dot)
		case o.Dot:
			return func(f units) (bool, error) { return hasSuffix(f, ext), nil }
		}
		return func(f units) (bool, error) { return notDot(f) && hasSuffix(f, ext), nil }
	}
	q := 0
	for q < len(p) && p[q] == '?' {
		q++
	}
	if q > 0 && plain(p[q:]) {
		length := len(p)
		noext := func(f units) (bool, error) { return len(f) == length && notDot(f), nil }
		if o.Dot {
			noext = func(f units) (bool, error) { return len(f) == length && notDots(f), nil }
		}
		ext := p[q:]
		if len(ext) == 0 {
			return noext
		}
		if o.NoCase {
			ends := lowerEnds(ext, true)
			return func(f units) (bool, error) {
				if ok, _ := noext(f); !ok {
					return false, nil
				}
				return ends(f)
			}
		}
		return func(f units) (bool, error) {
			ok, _ := noext(f)
			return ok && hasSuffix(f, ext), nil
		}
	}
	if stars > 0 && stars < len(p) && p[stars] == '.' {
		rest := p[stars+1:]
		allStars := len(rest) > 0
		for _, c := range rest {
			if c != '*' {
				allStars = false
			}
		}
		if allStars {
			if o.Dot {
				return func(f units) (bool, error) { return notDots(f) && contains(f, '.'), nil }
			}
			return func(f units) (bool, error) { return notDot(f) && contains(f, '.'), nil }
		}
	}
	if len(p) > 1 && p[0] == '.' {
		allStars := true
		for _, c := range p[1:] {
			if c != '*' {
				allStars = false
			}
		}
		if allStars {
			return func(f units) (bool, error) { return notDots(f) && hasPrefix(f, u(".")), nil }
		}
	}
	return nil
}

func (p mmPart) test(m *mm, f units) (bool, error) {
	if p.fast != nil {
		return p.fast(f)
	}
	test, err := p.re.Get("test")
	if err != nil {
		return false, err
	}
	res, err := test.Call(p.re, m.str(f))
	if err != nil {
		return false, err
	}
	return res.ToBoolean(), nil
}

func (m *mm) matchOne(file []units, pattern []mmPart, partial bool) (bool, error) {
	if m.isWindows {
		strAt := func(i int) (units, bool) {
			if i < len(pattern) && pattern[i].kind == partString {
				return pattern[i].str, true
			}
			return nil, false
		}
		fileAt := func(i int) units {
			if i < len(file) {
				return file[i]
			}
			return nil
		}
		fileDrive := len(file) > 0 && isDrive(file[0], true)
		fileUNC := !fileDrive && len(file) > 3 && len(file[0]) == 0 && len(file[1]) == 0 && is(file[2], "?") && isDrive(fileAt(3), true)
		p0, p0ok := strAt(0)
		patternDrive := p0ok && isDrive(p0, true)
		p1, p1ok := strAt(1)
		p2, p2ok := strAt(2)
		p3, p3ok := strAt(3)
		patternUNC := !patternDrive && p0ok && len(p0) == 0 && p1ok && len(p1) == 0 && p2ok && is(p2, "?") && p3ok && isDrive(p3, true)
		fdi, pdi := -1, -1
		switch {
		case fileUNC:
			fdi = 3
		case fileDrive:
			fdi = 0
		}
		switch {
		case patternUNC:
			pdi = 3
		case patternDrive:
			pdi = 0
		}
		if fdi >= 0 && pdi >= 0 {
			fd, pd := file[fdi], pattern[pdi].str
			lf, err := m.caseOf("toLowerCase", fd)
			if err != nil {
				return false, err
			}
			lp, err := m.caseOf("toLowerCase", pd)
			if err != nil {
				return false, err
			}
			if equal(lf, lp) {
				pattern[pdi] = mmPart{kind: partString, str: fd}
				if pdi > fdi {
					pattern = pattern[pdi:]
				} else if fdi > pdi {
					file = file[fdi:]
				}
			}
		}
	}
	if m.o.OptimizationLevel >= 2 {
		file = m.levelTwoFileOptimize(append([]units(nil), file...))
	}
	fi, pi := 0, 0
	fl, pl := len(file), len(pattern)
	for ; fi < fl && pi < pl; fi, pi = fi+1, pi+1 {
		p := pattern[pi]
		f := file[fi]
		if p.kind == partGlobstar {
			fr := fi
			pr := pi + 1
			if pr == pl {
				for ; fi < fl; fi++ {
					if is(file[fi], ".") || is(file[fi], "..") || !m.o.Dot && hasPrefix(file[fi], u(".")) {
						return false, nil
					}
				}
				return true, nil
			}
			for fr < fl {
				swallowee := file[fr]
				ok, err := m.matchOne(append([]units(nil), file[fr:]...), append([]mmPart(nil), pattern[pr:]...), partial)
				if err != nil || ok {
					return ok, err
				}
				if is(swallowee, ".") || is(swallowee, "..") || !m.o.Dot && hasPrefix(swallowee, u(".")) {
					break
				}
				fr++
			}
			return partial && fr == fl, nil
		}
		var hit bool
		if p.kind == partString {
			hit = equal(f, p.str)
		} else {
			var err error
			if hit, err = p.test(m, f); err != nil {
				return false, err
			}
		}
		if !hit {
			return false, nil
		}
	}
	switch {
	case fi == fl && pi == pl:
		return true, nil
	case fi == fl:
		return partial, nil
	case pi == pl:
		return fi == fl-1 && len(file[fi]) == 0, nil
	}
	return false, errors.New("wtf?")
}

func (m *mm) match(f units, partial bool) (bool, error) {
	if m.comment {
		return false, nil
	}
	if m.empty {
		return len(f) == 0, nil
	}
	if is(f, "/") && partial {
		return true, nil
	}
	if m.isWindows {
		f = replaceAll(f, u(`\`), u("/"))
	}
	ff := m.slashSplit(f)
	filename := ff[len(ff)-1]
	if len(filename) == 0 {
		for i := len(ff) - 2; len(filename) == 0 && i >= 0; i-- {
			filename = ff[i]
		}
	}
	for _, pattern := range m.set {
		file := ff
		if m.o.MatchBase && len(pattern) == 1 {
			file = []units{filename}
		}
		hit, err := m.matchOne(file, pattern, partial)
		if err != nil {
			return false, err
		}
		if hit {
			if m.o.FlipNegate {
				return true, nil
			}
			return !m.negate, nil
		}
	}
	if m.o.FlipNegate {
		return false, nil
	}
	return m.negate, nil
}
