package fs

import (
	"runtime"
	"strings"

	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/errors"
	"github.com/samyfodil/warp/nodejs/internal/agen"
	"github.com/samyfodil/warp/nodejs/internal/minimatch"
	"github.com/samyfodil/warp/nodejs/internal/warning"
	"github.com/samyfodil/warp/nodejs/path"
)

// fs.globSync, fs.glob and fs.promises.glob: node's internal/fs/glob, its Glob walking the tree
// under cwd with the patterns' minimatch sets, its caches keyed by path as node's are (a Dirent
// looked up by a relative path is another one).

// globEntry is a Dirent the walk has: readdir's (its type) or DirentFromStats (an lstat's).
type globEntry struct {
	name, parent string
	typ          int
	st           statVals
	stats        bool
	v            js.Value // the Dirent, once made
	made         bool
}

func (e *globEntry) isDir() bool {
	if e.stats {
		return e.st[1]&sIFMT == sIFDIR
	}
	return e.typ == direntDir
}

func (e *globEntry) isLink() bool {
	if e.stats {
		return e.st[1]&sIFMT == sIFLNK
	}
	return e.typ == direntLink
}

// statSlot is the stat cache's value: a Dirent or null, and whether the async form's lstat put it
// there (a promise in node's cache, which statSync does not return).
type statSlot struct {
	e       *globEntry
	promise bool
}

// globPattern is node's Pattern: a minimatch pattern, the indexes of its portions a path may be
// at, and those of them reached through a symbolic link.
type globPattern struct {
	parts    []minimatch.Part
	globs    []string
	indexes  []int
	symlinks []int
	last     int
}

func hasInt(s []int, x int) bool {
	for _, y := range s {
		if y == x {
			return true
		}
	}
	return false
}

// addInt is a SafeSet's add: x appended unless it is there.
func addInt(s []int, x int) []int {
	if hasInt(s, x) {
		return s
	}
	return append(s, x)
}

// at is ArrayPrototypeAt(pattern, i).
func (p *globPattern) at(i int) (minimatch.Part, bool) {
	if i < 0 {
		i += len(p.parts)
	}
	if i < 0 || i >= len(p.parts) {
		return minimatch.Part{}, false
	}
	return p.parts[i], true
}

func (p *globPattern) literal(i int) (string, bool) {
	part, ok := p.at(i)
	if !ok {
		return "", false
	}
	return part.Literal()
}

func (p *globPattern) isString(i int, s string) bool {
	l, ok := p.literal(i)
	return ok && l == s
}

func (p *globPattern) isGlobstar(i int) bool {
	part, ok := p.at(i)
	return ok && part.IsGlobstar()
}

// isRegExp is typeof at(i) === 'object': neither a literal nor globstar.
func (p *globPattern) isRegExp(i int) bool {
	part, ok := p.at(i)
	if !ok || part.IsGlobstar() {
		return false
	}
	_, lit := part.Literal()
	return !lit
}

func (p *globPattern) isLast(isDir bool) bool {
	return hasInt(p.indexes, p.last) ||
		p.isString(-1, "") && isDir && hasInt(p.indexes, p.last-1) && p.isGlobstar(-2)
}

func (p *globPattern) hasSeenSymlinks() bool {
	for _, i := range p.indexes {
		if !hasInt(p.symlinks, i) {
			return true
		}
	}
	return false
}

func (p *globPattern) child(indexes, symlinks []int) *globPattern {
	return &globPattern{parts: p.parts, globs: p.globs, indexes: indexes, symlinks: symlinks, last: p.last}
}

// test is whether portion index matches name.
func (p *globPattern) test(index int, name string) (bool, error) {
	if index >= len(p.parts) {
		return false, nil
	}
	part := p.parts[index]
	if part.IsGlobstar() {
		return true, nil
	}
	if l, ok := part.Literal(); ok {
		return l == name, nil
	}
	return part.Test(name)
}

func (p *globPattern) cacheKey(index int) string {
	if index >= len(p.globs) {
		return ""
	}
	return strings.Join(p.globs[index:], "/")
}

type globItem struct {
	path     string
	patterns []*globPattern
}

// globSubs is #subpatterns, a Map: paths in the order they came, each with its patterns.
type globSubs struct {
	keys []string
	m    map[string][]*globPattern
}

func (s *globSubs) has(p string) bool { _, ok := s.m[p]; return ok }

func (s *globSubs) set(p string, pts []*globPattern) {
	if !s.has(p) {
		s.keys = append(s.keys, p)
	}
	s.m[p] = pts
}

// The modes a Glob runs in: globSync; a generator's glob(); fs.glob's ArrayFromAsync of it.
const (
	globSyncMode = iota
	globGenMode
	globCollectMode
)

// glob is node's Glob.
type glob struct {
	a *api
	p *path.Go

	root      string
	rootV     js.Value // cwd when it is no string: what resolve throws on
	badRoot   bool
	exclude   js.Value // a function
	matchers  []*minimatch.Minimatch
	withTypes bool
	patterns  []*globPattern

	seen  map[string]map[string]struct{} // Cache's #cache
	stats map[string]statSlot
	dirs  map[string][]*globEntry // nil: the async readdir's null

	results     []string
	resultSet   map[string]struct{}
	resultsRoot string // ResultSet's #root, cwd once exclude patterns set it up
	queue       []globItem
	subs        globSubs

	mode int
	// the async walk's place: the item whose patterns it is at, the frame it runs, and what a
	// stat or readdir is wanted of, or what a yield gives
	item      globItem
	pi        int
	itemOpen  bool
	started   bool
	frame     *globFrame
	want      string
	out       js.Value
	collected []js.Value
	cb        js.Value // fs.glob's callback
}

// globKinds is the agen kind of a glob's machine and fs.promises.glob's generator prototype.
type globKinds struct {
	kind  int
	proto js.Value
}

const globPhAwait = 1

// The fields of fs.promises.glob's generator, after agen's: its arguments.
const (
	gfPattern = agen.MFields + iota
	gfOptions
	gfEnd
)

func (a *api) globKinds() *globKinds {
	if a.globK == nil {
		m := a.fh.m
		a.globK = &globKinds{kind: m.Register(agen.Kind{Step: a.globStep, Resume: a.globResume})}
	}
	return a.globK
}

// newGlob is new Glob(pattern, options).
func (a *api) newGlob(pattern, options js.Value, mode int) (*glob, error) {
	r := a.r
	p, err := path.Of(r)
	if err != nil {
		return nil, err
	}
	g := &glob{a: a, p: p, mode: mode, root: ".", resultsRoot: ".",
		seen: map[string]map[string]struct{}{}, stats: map[string]statSlot{}, dirs: map[string][]*globEntry{},
		resultSet: map[string]struct{}{}, subs: globSubs{m: map[string][]*globPattern{}}}
	var exclude, cwd, types js.Value
	if !options.IsUndefined() {
		if err := errors.ValidateObject(r, options, "options", 0); err != nil {
			return nil, err
		}
		for _, f := range []struct {
			dst  *js.Value
			name string
		}{{&exclude, "exclude"}, {&cwd, "cwd"}, {&types, "withFileTypes"}} {
			if *f.dst, err = options.Get(f.name); err != nil {
				return nil, err
			}
		}
	}
	switch {
	case cwd.IsNullish():
	case cwd.IsString():
		g.root = cwd.String()
	default:
		g.rootV, g.badRoot = cwd.Keep(), true
	}
	g.withTypes = types.ToBoolean()
	if !exclude.IsNullish() {
		if exclude.IsArray() {
			n, err := exclude.Length()
			if err != nil {
				return nil, err
			}
			items := make([]string, n)
			for i := range items {
				v, err := exclude.GetIndex(int64(i))
				if err != nil {
					return nil, err
				}
				if !v.IsString() {
					return nil, errors.ArgType(r, "options.exclude["+itoa(i)+"]", []string{"string"}, v)
				}
				items[i] = v.String()
			}
			if g.badRoot {
				return nil, a.internalAssertion("")
			}
			for _, item := range items {
				abs, err := p.Resolve(g.root, item)
				if err != nil {
					return nil, err
				}
				m, err := globMatcher(r, abs)
				if err != nil {
					return nil, err
				}
				g.matchers = append(g.matchers, m)
			}
			g.resultsRoot = g.root
		} else if !exclude.IsFunction() {
			return nil, errors.ArgType(r, "options.exclude", []string{"string[]", "function"}, exclude)
		} else {
			g.exclude = exclude.Keep()
		}
	}
	var patterns []string
	if pattern.IsObject() && !pattern.IsFunction() || pattern.IsNull() {
		if err := errors.ValidateArray(r, pattern, "patterns", 0); err != nil {
			return nil, err
		}
		n, err := pattern.Length()
		if err != nil {
			return nil, err
		}
		for i := int64(0); i < n; i++ {
			v, err := pattern.GetIndex(i)
			if err != nil {
				return nil, err
			}
			if err := errors.ValidateString(r, v, "patterns["+itoa(int(i))+"]"); err != nil {
				return nil, err
			}
			patterns = append(patterns, v.String())
		}
	} else {
		if err := errors.ValidateString(r, pattern, "patterns"); err != nil {
			return nil, err
		}
		patterns = []string{pattern.String()}
	}
	for _, s := range patterns {
		m, err := globMatcher(r, s)
		if err != nil {
			return nil, err
		}
		for i := range m.Len() {
			parts := m.Pattern(i)
			g.patterns = append(g.patterns, &globPattern{parts: parts, globs: m.GlobParts(i), indexes: []int{0}, last: len(parts) - 1})
		}
	}
	return g, nil
}

func itoa(i int) string {
	if i == 0 {
		return "0"
	}
	var b [20]byte
	n := len(b)
	for ; i > 0; i /= 10 {
		n--
		b[n] = byte('0' + i%10)
	}
	return string(b[n:])
}

// globMatcher is createMatcher: minimatch with node's options for fs glob.
func globMatcher(r *js.Runtime, pattern string) (*minimatch.Minimatch, error) {
	return minimatch.New(r, pattern, minimatch.Options{
		NoCase:               runtime.GOOS == "windows" || runtime.GOOS == "darwin",
		WindowsPathsNoEscape: true,
		NoNegate:             true,
		NoComment:            true,
		OptimizationLevel:    2,
		NoCaseMagicOnly:      true,
	})
}

func (g *glob) resolve(p string) (string, error) {
	if g.badRoot {
		return g.p.ResolveValue(g.rootV, p)
	}
	return g.p.Resolve(g.root, p)
}

func (g *glob) isExcluded(p string) (bool, error) {
	for _, m := range g.matchers {
		if ok, err := m.Match(p); err != nil || ok {
			return ok, err
		}
	}
	return false, nil
}

// excludes is the exclude function's say on x, an entry (its Dirent with withFileTypes, else its
// name) or a path.
func (g *glob) excludes(x js.Value) (bool, error) {
	v, err := g.exclude.Call(js.Value{}, x)
	return v.ToBoolean(), err
}

// value is e's Dirent, made on first need; null for none.
func (g *glob) value(e *globEntry) (js.Value, error) {
	a := g.a
	if e == nil {
		return a.null(), nil
	}
	if e.made {
		return e.v, nil
	}
	var v js.Value
	var err error
	if e.stats {
		var st js.Value
		if st, err = a.newStats(e.st, false); err == nil {
			v, err = a.r.New(a.direntStats, a.val(e.name), st, a.val(e.parent))
		}
	} else {
		v, err = a.newDirent(e.name, e.typ, e.parent)
	}
	if err != nil {
		return js.Value{}, err
	}
	e.v, e.made = v.Keep(), true
	return e.v, nil
}

// rename is stat.name = name.
func (g *glob) rename(e *globEntry, name string) error {
	e.name = name
	if e.made {
		return e.v.Set("name", name)
	}
	return nil
}

func (g *glob) statEntry(p string, st statVals) *globEntry {
	return &globEntry{name: g.p.Basename(p), parent: g.p.Dirname(p), st: st, stats: true}
}

// statSync is Cache's statSync: lstatSync(p, { throwIfNoEntry: false })'s Dirent.
func (g *glob) statSync(p string) (*globEntry, error) {
	if s, ok := g.stats[p]; ok && s.e != nil && !s.promise {
		return s.e, nil
	}
	if strings.IndexByte(p, 0) >= 0 {
		_, err := g.a.validatedPath(g.a.val(p), "path")
		return nil, err
	}
	fields, serr := g.a.b.statPath(p, true)
	res, err := statResult(fields, serr, "lstat", p, false)
	if err != nil {
		return nil, errors.Throw(jsError(g.a.r, err))
	}
	var e *globEntry
	if st, ok := res.(statVals); ok {
		e = g.statEntry(p, st)
	}
	g.stats[p] = statSlot{e: e}
	return e, nil
}

func (g *glob) direntsOf(res any) []*globEntry {
	d, _ := res.(dirents)
	ents := make([]*globEntry, len(d))
	for i, x := range d {
		name, _ := x[0].(string)
		typ, _ := x[1].(int)
		parent, _ := x[2].(string)
		ents[i] = &globEntry{name: name, typ: typ, parent: parent}
	}
	return ents
}

// readdirSync is Cache's readdirSync: an unreadable directory has no entries.
func (g *glob) readdirSync(p string) []*globEntry {
	if ents, ok := g.dirs[p]; ok {
		return ents
	}
	ents := []*globEntry{}
	if res, err := g.a.b.readdir(p, true, false); err == nil {
		ents = g.direntsOf(res)
	}
	g.dirs[p] = ents
	return ents
}

// addResult is ResultSet's add: x unless exclude patterns take its resolved path.
func (g *glob) addResult(x string) (bool, error) {
	abs, err := g.p.Resolve(g.resultsRoot, x)
	if err != nil {
		return false, err
	}
	if ex, err := g.isExcluded(abs); err != nil || ex {
		return false, err
	}
	if _, ok := g.resultSet[x]; !ok {
		g.resultSet[x] = struct{}{}
		g.results = append(g.results, x)
	}
	return true, nil
}

// result is a match. The sync form adds it; the async ones add it when new, and then yield it
// (its Dirent with withFileTypes, which e gives).
func (g *glob) result(x string, e func() (*globEntry, error)) (bool, error) {
	if g.mode == globSyncMode {
		_, err := g.addResult(x)
		return false, err
	}
	if _, ok := g.resultSet[x]; ok {
		return false, nil
	}
	added, err := g.addResult(x)
	if err != nil || !added {
		return false, err
	}
	if !g.withTypes {
		g.out = g.a.val(x)
		return true, nil
	}
	ent, err := e()
	if err != nil {
		return false, err
	}
	g.out, err = g.value(ent)
	return err == nil, err
}

func entryOf(e *globEntry) func() (*globEntry, error) {
	return func() (*globEntry, error) { return e, nil }
}

// seenAt is Cache's seen.
func (g *glob) seenAt(p string, pt *globPattern, index int) bool {
	_, ok := g.seen[p][pt.cacheKey(index)]
	return ok
}

// cacheAdd is Cache's add: whether p was already seen with one of pt's indexes.
func (g *glob) cacheAdd(p string, pt *globPattern) bool {
	set := g.seen[p]
	if set == nil {
		set = map[string]struct{}{}
		g.seen[p] = set
	}
	n := len(set)
	for _, i := range pt.indexes {
		set[pt.cacheKey(i)] = struct{}{}
	}
	return len(set) != n+len(pt.indexes)
}

// addSubpattern is #addSubpattern: p queued for pt unless excluded.
func (g *glob) addSubpattern(p string, pt *globPattern) error {
	if ex, err := g.isExcluded(p); err != nil || ex {
		return err
	}
	full, err := g.resolve(p)
	if err != nil {
		return err
	}
	st, err := g.statSync(full)
	if err != nil {
		return err
	}
	if st == nil {
		return g.a.r.ThrowTypeError("Cannot read properties of null (reading 'isDirectory')")
	}
	if st.isDir() {
		if ex, err := g.isExcluded(full + "/"); err != nil || ex {
			return err
		}
	}
	if !g.exclude.IsUndefined() {
		x := g.a.val(p)
		if g.withTypes {
			// node stats p as it is, relative to the process's cwd, not the glob's
			e, err := g.statSync(p)
			if err != nil {
				return err
			}
			if x, err = g.value(e); err != nil {
				return err
			}
		}
		if !x.IsNull() {
			if ex, err := g.excludes(x); err != nil || ex {
				return err
			}
		}
	}
	if !g.subs.has(p) {
		g.subs.set(p, []*globPattern{pt})
	} else {
		g.subs.m[p] = append(g.subs.m[p], pt)
	}
	return nil
}

// flushSubs queues #subpatterns' paths, in their order, and clears it.
func (g *glob) flushSubs() {
	for _, p := range g.subs.keys {
		g.queue = append(g.queue, globItem{p, g.subs.m[p]})
	}
	g.subs = globSubs{m: map[string][]*globPattern{}}
}

// globFrame is one #addSubpatterns (#iterateSubpatterns in the async form): where it is, and
// what it has, between the stats and readdirs it waits for and the results it yields.
type globFrame struct {
	path      string
	pattern   *globPattern
	pc        int
	fullpath  string
	got       *globEntry   // the stat waited for
	ents      []*globEntry // the readdir waited for
	stat      *globEntry
	isDir     bool
	isLast    bool
	lit       string
	children  []*globEntry
	ci        int
	entry     *globEntry
	entryPath string
	sub, nSym []int
	ii, index int
	nextHit   bool
	parent    string
}

// What a frame waits for.
const (
	globDone = iota
	globStat
	globReaddir
	globYield
)

// The places a frame goes on from.
const (
	pcStart = iota
	pcStatted
	pcLastStatted
	pcAfterLast
	pcHead
	pcFirstStatted
	pcRead
	pcChild
	pcIndex
	pcGlobstar1
	pcGlobstar2
	pcDotDot
	pcString
	pcRegExp
	pcNextIndex
	pcChildEnd
)

// step runs f until it waits for a stat or readdir of g.want, yields g.out, or is done.
func (g *glob) step(f *globFrame) (int, error) {
	r := g.a.r
	for {
		pt := f.pattern
		switch f.pc {
		case pcStart:
			if g.cacheAdd(f.path, pt) {
				return globDone, nil
			}
			full, err := g.resolve(f.path)
			if err != nil {
				return 0, err
			}
			f.fullpath, g.want, f.pc = full, full, pcStatted
			return globStat, nil

		case pcStatted:
			f.stat = f.got
			f.isDir = f.stat != nil && (f.stat.isDir() || f.stat.isLink() && pt.hasSeenSymlinks())
			f.isLast = pt.isLast(f.isDir)
			isFirst := hasInt(pt.indexes, 0)
			if ex, err := g.isExcluded(f.fullpath); err != nil || ex {
				return globDone, err
			}
			if first, ok := pt.literal(0); isFirst && ok {
				var to string
				switch {
				case runtime.GOOS == "windows" && strings.HasSuffix(first, ":"):
					to = first + `\`
				case first == "":
					to = "/"
				case first == "..":
					to = "../"
				case first == ".":
					to = "."
				}
				if to != "" {
					return globDone, g.addSubpattern(to, pt.child([]int{1}, nil))
				}
			}
			if last, ok := pt.literal(-1); f.isLast && ok {
				f.lit, g.want, f.pc = last, g.p.Join(f.fullpath, last), pcLastStatted
				return globStat, nil
			}
			f.pc = pcHead
			if f.isLast && pt.isGlobstar(-1) && (f.path != "." || pt.isString(0, ".") || pt.last == 0 && f.stat != nil) {
				if y, err := g.result(f.path, entryOf(f.stat)); err != nil || y {
					return globYield, err
				}
			}

		case pcLastStatted:
			f.pc = pcAfterLast
			if st := f.got; st != nil && (f.lit != "" || f.isDir) {
				if y, err := g.result(g.p.Join(f.path, f.lit), entryOf(st)); err != nil || y {
					return globYield, err
				}
			}

		case pcAfterLast:
			if len(pt.indexes) == 1 && hasInt(pt.indexes, pt.last) {
				return globDone, nil
			}
			f.pc = pcHead

		case pcHead:
			if !f.isDir {
				return globDone, nil
			}
			if len(pt.indexes) == 1 {
				if first, ok := pt.literal(pt.indexes[0]); ok {
					f.lit, g.want, f.pc = first, g.p.Join(f.fullpath, first), pcFirstStatted
					return globStat, nil
				}
			}
			g.want, f.pc = f.fullpath, pcRead
			return globReaddir, nil

		case pcFirstStatted:
			if f.got == nil {
				return globDone, nil
			}
			if err := g.rename(f.got, f.lit); err != nil {
				return 0, err
			}
			f.children, f.ci, f.pc = []*globEntry{f.got}, 0, pcChild

		case pcRead:
			if f.ents == nil {
				return 0, r.ThrowTypeError("Cannot read properties of null (reading 'length')")
			}
			f.children, f.ci, f.pc = f.ents, 0, pcChild

		case pcChild:
			if f.ci >= len(f.children) {
				return globDone, nil
			}
			e := f.children[f.ci]
			f.entry, f.entryPath = e, g.p.Join(f.path, e.name)
			g.stats[g.p.Join(f.fullpath, e.name)] = statSlot{e: e}
			f.sub, f.nSym, f.ii, f.pc = nil, nil, 0, pcIndex

		case pcIndex:
			if f.ii >= len(pt.indexes) {
				f.pc = pcChildEnd
				continue
			}
			index := pt.indexes[f.ii]
			f.index = index
			if g.seenAt(f.entryPath, pt, index) || g.seenAt(f.entryPath, pt, index+1) {
				return globDone, nil
			}
			if !pt.isGlobstar(index) {
				f.pc = pcString
				continue
			}
			e := f.entry
			if strings.HasPrefix(e.name, ".") {
				f.ii++
				continue
			}
			if !g.exclude.IsUndefined() {
				x := g.a.val(e.name)
				if g.withTypes {
					var err error
					if x, err = g.value(e); err != nil {
						return 0, err
					}
				}
				ex, err := g.excludes(x)
				if err != nil {
					return 0, err
				}
				if ex {
					f.ii++
					continue
				}
			}
			fromLink := hasInt(pt.symlinks, index)
			f.pc = pcGlobstar1
			if !fromLink && e.isDir() {
				f.sub = addInt(f.sub, index)
			} else if !fromLink && index == pt.last {
				if y, err := g.result(f.entryPath, entryOf(e)); err != nil || y {
					return globYield, err
				}
			}

		case pcGlobstar1:
			e, index := f.entry, f.index
			hit, err := pt.test(index+1, e.name)
			if err != nil {
				return 0, err
			}
			f.nextHit, f.pc = hit, pcGlobstar2
			if hit && index+1 == pt.last && !f.isLast {
				if y, err := g.result(f.entryPath, entryOf(e)); err != nil || y {
					return globYield, err
				}
			} else if hit && e.isDir() {
				f.sub = addInt(f.sub, index+2)
			}

		case pcGlobstar2:
			e, index := f.entry, f.index
			fromLink := hasInt(pt.symlinks, index)
			if (f.nextHit || pt.isString(0, ".")) && (e.isDir() || e.isLink()) && !fromLink {
				f.sub = addInt(f.sub, index+1)
			}
			if e.isLink() {
				f.nSym = addInt(f.nSym, index)
			}
			f.pc = pcString
			if !pt.isString(index+1, "..") || !e.isDir() {
				continue
			}
			next := index + 1
			f.parent = g.p.Join(f.path, "..")
			if next < pt.last {
				if !g.subs.has(f.path) && !g.seenAt(f.path, pt, next+1) {
					g.subs.set(f.path, []*globPattern{pt.child([]int{next + 1}, nil)})
				}
				if !g.subs.has(f.parent) && !g.seenAt(f.parent, pt, next+1) {
					g.subs.set(f.parent, []*globPattern{pt.child([]int{next + 1}, nil)})
				}
				continue
			}
			f.pc = pcDotDot
			if !g.seenAt(f.path, pt, next) {
				g.cacheAdd(f.path, pt.child([]int{next}, nil))
				full := f.fullpath
				if y, err := g.result(f.path, func() (*globEntry, error) { return g.statSync(full) }); err != nil || y {
					return globYield, err
				}
			}

		case pcDotDot:
			next := f.index + 1
			f.pc = pcString
			if !g.seenAt(f.path, pt, next) || !g.seenAt(f.parent, pt, next) {
				g.cacheAdd(f.parent, pt.child([]int{next}, nil))
				parent := g.p.Join(g.root, f.parent)
				if y, err := g.result(f.parent, func() (*globEntry, error) { return g.statSync(parent) }); err != nil || y {
					return globYield, err
				}
			}

		case pcString:
			e, index := f.entry, f.index
			f.pc = pcRegExp
			current, ok := pt.literal(index)
			if !ok {
				continue
			}
			hit, err := pt.test(index, e.name)
			if err != nil {
				return 0, err
			}
			if hit && index != pt.last {
				f.sub = addInt(f.sub, index+1)
				continue
			}
			if current != "." {
				continue
			}
			if hit, err = pt.test(index+1, e.name); err != nil || !hit {
				if err != nil {
					return 0, err
				}
				continue
			}
			if index+1 != pt.last {
				f.sub = addInt(f.sub, index+2)
				continue
			}
			if y, err := g.result(f.entryPath, entryOf(e)); err != nil || y {
				return globYield, err
			}

		case pcRegExp:
			e, index := f.entry, f.index
			f.pc = pcNextIndex
			if !pt.isRegExp(index) {
				continue
			}
			hit, err := pt.test(index, e.name)
			if err != nil {
				return 0, err
			}
			if !hit {
				continue
			}
			if index != pt.last {
				if e.isDir() {
					f.sub = addInt(f.sub, index+1)
				}
				continue
			}
			if y, err := g.result(f.entryPath, entryOf(e)); err != nil || y {
				return globYield, err
			}

		case pcNextIndex:
			f.ii++
			f.pc = pcIndex

		case pcChildEnd:
			if len(f.sub) > 0 {
				if err := g.addSubpattern(f.entryPath, pt.child(f.sub, f.nSym)); err != nil {
					return 0, err
				}
			}
			f.ci++
			f.pc = pcChild
		}
	}
}

// globSync is Glob's globSync.
func (g *glob) globSync() (js.Value, error) {
	g.queue = append(g.queue, globItem{".", g.patterns})
	for len(g.queue) > 0 {
		item := g.queue[len(g.queue)-1]
		g.queue = g.queue[:len(g.queue)-1]
		for _, pt := range item.patterns {
			f := &globFrame{path: item.path, pattern: pt}
		frame:
			for {
				act, err := g.step(f)
				if err != nil {
					return js.Value{}, err
				}
				switch act {
				case globDone:
					break frame
				case globStat:
					if f.got, err = g.statSync(g.want); err != nil {
						return js.Value{}, err
					}
				case globReaddir:
					f.ents = g.readdirSync(g.want)
				}
			}
		}
		g.flushSubs()
	}
	items := make([]js.Value, len(g.results))
	for i, x := range g.results {
		if !g.withTypes {
			items[i] = g.a.val(x)
			continue
		}
		p := x
		if !g.p.IsAbsolute(p) {
			p = g.p.Join(g.root, p)
		}
		e, err := g.statSync(p)
		if err != nil {
			return js.Value{}, err
		}
		if items[i], err = g.value(e); err != nil {
			return js.Value{}, err
		}
	}
	return g.a.r.NewArray(items...)
}

// run goes on with the async walk of machine st until it awaits, yields, or ends.
func (g *glob) run(st js.Value) error {
	m := g.a.fh.m
	for {
		if g.frame == nil {
			if g.pi >= len(g.item.patterns) {
				if g.itemOpen {
					g.flushSubs()
					g.itemOpen = false
				}
				if len(g.queue) == 0 {
					return g.end(st, agen.Normal(js.Value{}))
				}
				g.item = g.queue[len(g.queue)-1]
				g.queue = g.queue[:len(g.queue)-1]
				g.pi, g.itemOpen = 0, true
				continue
			}
			g.frame = &globFrame{path: g.item.path, pattern: g.item.patterns[g.pi]}
			g.pi++
		}
		act, err := g.step(g.frame)
		if err != nil {
			c, err := agen.Thrown(err)
			if err != nil {
				return err
			}
			return g.end(st, c)
		}
		switch act {
		case globDone:
			g.frame = nil
		case globYield:
			if g.mode == globGenMode {
				return m.Yield(st, g.out)
			}
			g.collected = append(g.collected, g.out.Keep())
		case globStat:
			return g.awaitStat(st, g.want)
		case globReaddir:
			return g.awaitReaddir(st, g.want)
		}
	}
}

// awaitStat is `await this.#cache.stat(p)`: a cached Dirent, or getDirent's, null on any failure.
func (g *glob) awaitStat(st js.Value, p string) error {
	if s, ok := g.stats[p]; ok && (s.promise || s.e != nil) {
		g.frame.got = s.e
		return g.a.fh.m.Await(st, js.Value{}, globPhAwait)
	}
	b := g.a.b
	return g.awaitOp(st, func() (any, error) { return b.statPath(p, true) }, func(res any, werr error) {
		var e *globEntry
		if werr == nil {
			e = g.statEntry(p, res.(statVals))
		}
		g.stats[p] = statSlot{e: e, promise: true}
		g.frame.got = e
	})
}

// awaitReaddir is `await this.#cache.readdir(p)`: null for a directory that cannot be read.
func (g *glob) awaitReaddir(st js.Value, p string) error {
	if ents, ok := g.dirs[p]; ok {
		g.frame.ents = ents
		return g.a.fh.m.Await(st, js.Value{}, globPhAwait)
	}
	b := g.a.b
	return g.awaitOp(st, func() (any, error) { return b.readdir(p, true, false) }, func(res any, werr error) {
		var ents []*globEntry
		if werr == nil {
			ents = g.direntsOf(res)
		}
		g.dirs[p] = ents
		g.frame.ents = ents
	})
}

// awaitOp runs work off the loop, then done with its outcome, the machine awaiting it.
func (g *glob) awaitOp(st js.Value, work func() (any, error), done func(any, error)) error {
	r := g.a.r
	p, err := r.NewPendingPromise()
	if err != nil {
		return err
	}
	kept := p.Keep()
	if err := g.a.b.later(work, func(res any, werr error) error {
		done(res, werr)
		return r.ResolvePromise(kept, js.Value{})
	}); err != nil {
		return err
	}
	return g.a.fh.m.Await(st, p, globPhAwait)
}

// end ends the walk with c: the generator finishes, or fs.glob's callback gets the results.
func (g *glob) end(st js.Value, c agen.Completion) error {
	if g.mode == globGenMode {
		return g.a.fh.m.Finish(st, c)
	}
	a := g.a
	var err error
	if c.Type == agen.CompThrow {
		_, err = g.cb.Call(js.Value{}, c.Value)
	} else {
		var arr js.Value
		if arr, err = a.r.NewArray(g.collected...); err == nil {
			if _, err = g.cb.Call(js.Value{}, a.null(), arr); err != nil {
				if v, ok := caught(err); ok {
					_, err = g.cb.Call(js.Value{}, v)
				}
			}
		}
	}
	v, ok := caught(err)
	if !ok {
		return err
	}
	// the async function's promise rejects with what its catch threw
	p, err := a.r.NewPendingPromise()
	if err != nil {
		return err
	}
	return a.r.RejectPromise(p, v)
}

func (a *api) globOf(st js.Value) *glob {
	g, _ := a.r.HostData(st)
	return g.(*glob)
}

func (a *api) globStep(st js.Value, _ int, ok bool, v js.Value) error {
	g := a.globOf(st)
	if !ok {
		return g.end(st, agen.Throwing(v))
	}
	return g.run(st)
}

// globResume runs fs.promises.glob's body from its start (its warning, then new Glob, which may
// throw), or goes on from a yield; a throw or return there ends it.
func (a *api) globResume(st js.Value, c agen.Completion) error {
	if g := a.globOf(st); g.started {
		if c.Type != agen.CompNormal {
			return a.fh.m.Finish(st, c)
		}
		return g.run(st)
	}
	if err := warning.Experimental(a.r, "glob"); err != nil {
		return err
	}
	f := st.Fields()
	g, err := a.newGlob(f.Get(gfPattern), f.Get(gfOptions), globGenMode)
	if err != nil {
		return a.fh.m.FinishErr(st, err)
	}
	g.started = true
	if err := a.r.SetHostData(st, g); err != nil {
		return err
	}
	g.queue = append(g.queue, globItem{".", g.patterns})
	return g.run(st)
}

// globSync is fs.globSync(pattern[, options]).
func (a *api) globSync(c js.FunctionCall) (js.Value, error) {
	if err := warning.Experimental(a.r, "globSync"); err != nil {
		return js.Value{}, err
	}
	g, err := a.newGlob(c.Argument(0), c.Argument(1), globSyncMode)
	if err != nil {
		return js.Value{}, err
	}
	return g.globSync()
}

// glob is fs.glob(pattern[, options], callback): an async function's ArrayFromAsync of the walk,
// its callback called from its try, a throw of new Glob's included, and from its catch.
func (a *api) glob(c js.FunctionCall) (js.Value, error) {
	if err := warning.Experimental(a.r, "glob"); err != nil {
		return js.Value{}, err
	}
	options, cb := c.Argument(1), c.Argument(2)
	if options.IsFunction() {
		cb, options = options, js.Value{}
	}
	if err := a.validateFunction(cb); err != nil {
		return js.Value{}, err
	}
	g, err := a.newGlob(c.Argument(0), options, globCollectMode)
	if err != nil {
		v, ok := caught(err)
		if !ok {
			return js.Value{}, err
		}
		if _, err := cb.Call(js.Value{}, v); err != nil {
			v, ok := caught(err)
			if !ok {
				return js.Value{}, err
			}
			p, err := a.r.NewPendingPromise()
			if err != nil {
				return js.Value{}, err
			}
			return js.Value{}, a.r.RejectPromise(p, v)
		}
		return js.Value{}, nil
	}
	g.cb, g.started = cb.Keep(), true
	st, err := a.fh.m.Machine(a.globKinds().kind, 0, js.Value{})
	if err != nil {
		return js.Value{}, err
	}
	if err := a.r.SetHostData(st, g); err != nil {
		return js.Value{}, err
	}
	g.queue = append(g.queue, globItem{".", g.patterns})
	// ArrayFromAsync's settling reaches the callback on a later job, whatever the walk meets first
	return js.Value{}, a.fh.m.Await(st, js.Value{}, globPhAwait)
}

// installPromisesGlob puts the glob async generator function on promises.
func (a *api) installPromisesGlob(promises js.Value) error {
	r, m := a.r, a.fh.m
	k := a.globKinds()
	var err error
	if k.proto, err = m.FunctionPrototype(); err != nil {
		return err
	}
	k.proto = k.proto.Keep()
	fn, err := r.NewScopedMethod("glob", 2, func(c js.FunctionCall) (js.Value, error) {
		gen, err := m.GeneratorOf(k.kind, gfEnd-agen.MFields, k.proto)
		if err != nil {
			return js.Value{}, err
		}
		f := gen.Fields()
		if err := f.Set(gfPattern, c.Argument(0)); err != nil {
			return js.Value{}, err
		}
		if err := f.Set(gfOptions, c.Argument(1)); err != nil {
			return js.Value{}, err
		}
		return gen, a.r.SetHostData(gen, &glob{a: a})
	})
	if err != nil {
		return err
	}
	if err := asyncGeneratorFunction(r, fn, k.proto); err != nil {
		return err
	}
	return promises.Set("glob", fn)
}

// asyncGeneratorFunction gives fn an async generator function's shape: no constructor, the
// prototype of its generators its own, and %AsyncGeneratorFunction.prototype% its prototype.
func asyncGeneratorFunction(r *js.Runtime, fn, proto js.Value) error {
	if err := fn.DefineDataProperty("prototype", proto, true, false, false); err != nil {
		return err
	}
	agf, err := r.Intrinsic("AsyncGeneratorFunctionPrototype")
	if err != nil {
		return err
	}
	return fn.SetPrototype(agf)
}
