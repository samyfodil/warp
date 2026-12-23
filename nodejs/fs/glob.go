package fs

import (
	"runtime"
	"strings"

	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/errors"
	"github.com/samyfodil/warp/nodejs/goutil"
	"github.com/samyfodil/warp/nodejs/internal/agen"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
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

// The modes a Glob walks in: its globSync, its glob.
const (
	globSyncMode = iota
	globAsyncMode
)

// glob is node's Glob: the Go state of a Glob instance, its host data.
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
	// Glob.glob's place: the item whose patterns it delegates to, the next of them, and whether
	// the item's #subpatterns are still to be queued
	item     globItem
	pi       int
	itemOpen bool
	// what a step wants a stat or readdir of, or yields, and #addSubpatterns's call of it
	want   string
	wantAt fsite
	out    js.Value
}

// globKinds is the agen kind of fs.promises.glob's generator and its generators' prototype, and,
// made on first use (globClass), node:internal/fs/glob's Glob: its prototype, the prototype of its
// glob method's generators, the kinds of the machines of glob and #iterateSubpatterns, and the
// ArrayFromAsync fs.glob collects a walk with.
type globKinds struct {
	kind  int
	proto js.Value

	made                           bool
	globProto, genProto, fromAsync js.Value
	globKind, iterKind             int
}

const globPhAwait = 1

// The fields of fs.promises.glob's generator, after agen's: its arguments and receiver, and the
// iterator its yield* delegates to.
const (
	gfPattern = agen.MFields + iota
	gfOptions
	gfThis
	gfIter
	gfEnd = gfIter + agen.ItFields
)

// The fields of Glob.glob's generator: its Glob, and the #iterateSubpatterns its yield* is at.
const (
	ggThis = agen.MFields + iota
	ggIter
	ggEnd = ggIter + agen.ItFields
)

// The fields of #iterateSubpatterns' generator: its Glob. Its walk is its host data, a globFrame.
const (
	giThis = agen.MFields + iota
	giEnd
)

func (a *api) globKinds() *globKinds {
	if a.globK == nil {
		m := a.fh.m
		a.globK = &globKinds{kind: m.Register(agen.Kind{Step: a.globStep, Resume: a.globResume})}
	}
	return a.globK
}

// globClass is globKinds with Glob made.
func (a *api) globClass() (*globKinds, error) {
	k := a.globKinds()
	if k.made {
		return k, nil
	}
	r, m := a.r, a.fh.m
	ctor, err := goutil.Class(r, "Glob", 1, r.NewScopedFunction, func(c js.FunctionCall) (js.Value, error) {
		g, err := a.newGlob(c.This, c.Argument(0), c.Argument(1))
		if err != nil {
			return js.Value{}, err
		}
		return js.Value{}, r.SetHostData(c.This, g)
	})
	if err != nil {
		return nil, err
	}
	proto, err := ctor.Get("prototype")
	if err != nil {
		return nil, err
	}
	genProto, err := m.FunctionPrototype("glob")
	if err != nil {
		return nil, err
	}
	globSync, err := r.NewScopedMethod("globSync", 0, func(c js.FunctionCall) (js.Value, error) {
		g, err := a.globOf(c.This)
		if err != nil {
			return js.Value{}, err
		}
		return g.globSync(c.This)
	})
	if err != nil {
		return nil, err
	}
	globFn, err := r.NewScopedMethod("glob", 0, func(c js.FunctionCall) (js.Value, error) { return a.globGen(c.This) })
	if err != nil {
		return nil, err
	}
	if err := asyncGeneratorFunction(r, globFn, genProto); err != nil {
		return nil, err
	}
	if err := proto.DefineDataProperty("globSync", globSync, true, false, true); err != nil {
		return nil, err
	}
	if err := proto.DefineDataProperty("glob", globFn, true, false, true); err != nil {
		return nil, err
	}
	prim, err := builtin.Primordials(r)
	if err != nil {
		return nil, err
	}
	fromAsync, err := prim.Get("ArrayFromAsync")
	if err != nil {
		return nil, err
	}
	k.globProto, k.genProto, k.fromAsync = proto.Keep(), genProto.Keep(), fromAsync.Keep()
	k.globKind = m.Register(agen.Kind{Step: a.globGlobStep, Resume: a.globGlobResume})
	k.iterKind = m.Register(agen.Kind{Step: a.globIterStep, Resume: a.globIterResume})
	k.made = true
	return k, nil
}

// globOf is the Glob this is, as a private member's read checks it.
func (a *api) globOf(this js.Value) (*glob, error) {
	if d, ok := a.r.HostData(this); ok {
		if g, ok := d.(*glob); ok {
			return g, nil
		}
	}
	return nil, a.r.ThrowTypeError("Cannot read private member #queue from an object whose class did not declare it")
}

// makeGlob is new Glob(pattern, options): the instance and its state.
func (a *api) makeGlob(pattern, options js.Value) (js.Value, *glob, error) {
	k, err := a.globClass()
	if err != nil {
		return js.Value{}, nil, err
	}
	this, err := a.r.NewObjectWithPrototype(k.globProto)
	if err != nil {
		return js.Value{}, nil, err
	}
	g, err := a.newGlob(this, pattern, options)
	if err != nil {
		return js.Value{}, nil, err
	}
	return this, g, a.r.SetHostData(this, g)
}

// newGlob is Glob's constructor, in its frame, this the instance being made.
func (a *api) newGlob(this, pattern, options js.Value) (*glob, error) {
	return inV(a, sGlobOptions, this, func() (*glob, error) { return a.globConstruct(pattern, options) })
}

func (a *api) globConstruct(pattern, options js.Value) (*glob, error) {
	r := a.r
	p, err := path.Of(r)
	if err != nil {
		return nil, err
	}
	g := &glob{a: a, p: p, root: ".", resultsRoot: ".",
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
		a.at(sGlobExclude)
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
				a.at(sGlobAssert)
				return nil, a.in(sAssert, js.Value{}, func() error { return a.internalAssertion("") })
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
		a.at(sGlobPatterns)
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
		a.at(sGlobPattern)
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
		return g.p.ResolveValue(js.Value{}, g.rootV, p)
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

// excludes is this.#exclude(x), the exclude function's say on x, an entry (its Dirent with
// withFileTypes, else its name) or a path.
func (g *glob) excludes(this, x js.Value) (bool, error) {
	v, err := g.exclude.Call(this, x)
	return v.ToBoolean(), err
}

// at moves the walk's frame, #addSubpatterns' or #iterateSubpatterns', to the call sync or async.
func (g *glob) at(sync, async fsite) {
	if g.mode == globSyncMode {
		g.a.at(sync)
	} else {
		g.a.at(async)
	}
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

// statSync is Cache's statSync, called at at: lstatSync(p, { throwIfNoEntry: false })'s Dirent.
func (g *glob) statSync(at fsite, p string) (*globEntry, error) {
	if s, ok := g.stats[p]; ok && s.e != nil && !s.promise {
		return s.e, nil
	}
	if strings.IndexByte(p, 0) >= 0 {
		_, err := g.a.validatedPath(g.a.val(p), "path")
		return nil, err
	}
	a := g.a
	a.at(at)
	var e *globEntry
	err := a.in(sGlobCacheStatSync, js.Value{}, func() error {
		return a.in(sGetDirentSync, js.Value{}, func() error {
			return a.in(sLstatSync, a.exports, func() error {
				a.b.printSyncTrace()
				fields, serr := a.b.statPath(p, true)
				res, err := statResult(fields, serr, "lstat", p, false)
				if err != nil {
					return errors.Throw(jsError(a.r, err))
				}
				if st, ok := res.(statVals); ok {
					e = g.statEntry(p, st)
				}
				return nil
			})
		})
	})
	if err != nil {
		return nil, err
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
	if a := g.a; a.b.syncTracing() != nil {
		a.in(sGlobCacheReaddirSync, js.Value{}, func() error {
			return a.in(sReaddirSync, a.exports, func() error {
				a.b.printSyncTrace()
				return nil
			})
		})
	}
	ents := []*globEntry{}
	if res, err := g.a.b.readdir(p, true, false, nil); err == nil {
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

// addSubpattern is #addSubpattern, in its frame: p queued for pt unless excluded.
func (g *glob) addSubpattern(this js.Value, p string, pt *globPattern) error {
	return g.a.in(sAddSubpatternResolve, this, func() error { return g.addSubpatternIn(this, p, pt) })
}

func (g *glob) addSubpatternIn(this js.Value, p string, pt *globPattern) error {
	if ex, err := g.isExcluded(p); err != nil || ex {
		return err
	}
	full, err := g.resolve(p)
	if err != nil {
		return err
	}
	st, err := g.statSync(sAddSubpatternIsDir, full)
	if err != nil {
		return err
	}
	if st == nil {
		g.a.at(sAddSubpatternStat)
		return g.a.r.ThrowTypeError("Cannot read properties of null (reading 'isDirectory')")
	}
	if st.isDir() {
		if ex, err := g.isExcluded(full + "/"); err != nil || ex {
			return err
		}
	}
	if !g.exclude.IsUndefined() {
		x := g.a.val(p)
		g.a.at(sAddSubpatternExcludePath)
		if g.withTypes {
			// node stats p as it is, relative to the process's cwd, not the glob's
			e, err := g.statSync(sAddSubpatternExcludeTypes, p)
			if err != nil {
				return err
			}
			if x, err = g.value(e); err != nil {
				return err
			}
			g.a.at(sAddSubpatternExcludeStat)
		}
		if !x.IsNull() {
			if ex, err := g.excludes(this, x); err != nil || ex {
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
	g         *glob
	site      fsite // where #iterateSubpatterns goes on from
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

// step runs f, of the Glob this, until it waits for a stat or readdir of g.want, yields g.out, or
// is done.
func (g *glob) step(f *globFrame, this js.Value) (int, error) {
	r := g.a.r
	for {
		pt := f.pattern
		switch f.pc {
		case pcStart:
			if g.cacheAdd(f.path, pt) {
				return globDone, nil
			}
			g.at(sAddSubpatternsResolve, sIterateResolve)
			full, err := g.resolve(f.path)
			if err != nil {
				return 0, err
			}
			f.fullpath, g.want, g.wantAt, f.pc = full, full, sAddSubpatternsStat, pcStatted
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
					g.at(sAddSubpatternsDrive, sIterateDrive)
				case first == "":
					to = "/"
					g.at(sAddSubpatternsRoot, sIterateRoot)
				case first == "..":
					to = "../"
					g.at(sAddSubpatternsUp, sIterateUp)
				case first == ".":
					to = "."
					g.at(sAddSubpatternsDot, sIterateDot)
				}
				if to != "" {
					return globDone, g.addSubpattern(this, to, pt.child([]int{1}, nil))
				}
			}
			if last, ok := pt.literal(-1); f.isLast && ok {
				f.lit, g.want, g.wantAt, f.pc = last, g.p.Join(f.fullpath, last), sAddSubpatternsStatLast, pcLastStatted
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
					f.lit, g.want, g.wantAt, f.pc = first, g.p.Join(f.fullpath, first), sAddSubpatternsStatFirst, pcFirstStatted
					return globStat, nil
				}
			}
			g.want, g.wantAt, f.pc = f.fullpath, sAddSubpatternsReaddir, pcRead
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
				g.a.at(sIterateLength)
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
				g.at(sAddSubpatternsExclude, sIterateExclude)
				ex, err := g.excludes(this, x)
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
				if y, err := g.result(f.path, func() (*globEntry, error) { return g.statSync(sIterateYieldStat, full) }); err != nil || y {
					return globYield, err
				}
			}

		case pcDotDot:
			next := f.index + 1
			f.pc = pcString
			if !g.seenAt(f.path, pt, next) || !g.seenAt(f.parent, pt, next) {
				g.cacheAdd(f.parent, pt.child([]int{next}, nil))
				parent := g.p.Join(g.root, f.parent)
				if y, err := g.result(f.parent, func() (*globEntry, error) { return g.statSync(sIterateYieldParent, parent) }); err != nil || y {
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
				g.at(sAddSubpatternsChild, sIterateChild)
				if err := g.addSubpattern(this, f.entryPath, pt.child(f.sub, f.nSym)); err != nil {
					return 0, err
				}
			}
			f.ci++
			f.pc = pcChild
		}
	}
}

// globSync is Glob's globSync, in its frame, this the Glob.
func (g *glob) globSync(this js.Value) (js.Value, error) {
	g.mode = globSyncMode
	return inV(g.a, sGlobSyncWalk, this, func() (js.Value, error) { return g.globSyncIn(this) })
}

// addSubpatterns is #addSubpatterns, in its frame.
func (g *glob) addSubpatterns(this js.Value, f *globFrame) error {
	return g.a.in(sAddSubpatternsResolve, this, func() error {
		for {
			act, err := g.step(f, this)
			if err != nil {
				return err
			}
			switch act {
			case globDone:
				return nil
			case globStat:
				if f.got, err = g.statSync(g.wantAt, g.want); err != nil {
					return err
				}
			case globReaddir:
				g.a.at(g.wantAt)
				f.ents = g.readdirSync(g.want)
			}
		}
	})
}

func (g *glob) globSyncIn(this js.Value) (js.Value, error) {
	g.queue = append(g.queue, globItem{".", g.patterns})
	for len(g.queue) > 0 {
		item := g.queue[len(g.queue)-1]
		g.queue = g.queue[:len(g.queue)-1]
		for _, pt := range item.patterns {
			if err := g.addSubpatterns(this, &globFrame{g: g, path: item.path, pattern: pt}); err != nil {
				return js.Value{}, err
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
		g.a.at(sGlobSyncResults)
		e, err := inV(g.a, sGlobSyncResultStat, js.Value{}, func() (*globEntry, error) { return g.statSync(sGlobSyncResultStat, p) })
		if err != nil {
			return js.Value{}, err
		}
		if items[i], err = g.value(e); err != nil {
			return js.Value{}, err
		}
	}
	return g.a.r.NewArray(items...)
}

// next is Glob.glob's loop on to its next yield*, over a #iterateSubpatterns of the item it is at,
// or to its end.
func (g *glob) next(gen, this js.Value) error {
	m := g.a.fh.m
	for g.pi >= len(g.item.patterns) {
		if g.itemOpen {
			g.flushSubs()
			g.itemOpen = false
		}
		if len(g.queue) == 0 {
			return m.Finish(gen, agen.Normal(js.Value{}))
		}
		g.item = g.queue[len(g.queue)-1]
		g.queue = g.queue[:len(g.queue)-1]
		g.pi, g.itemOpen = 0, true
	}
	pt := g.item.patterns[g.pi]
	g.pi++
	it, err := g.iterate(this, g.item.path, pt)
	if err != nil {
		return m.FinishErr(gen, err)
	}
	if err := m.GetAsyncIterator(gen, ggIter, it, true); err != nil {
		return m.FinishErr(gen, err)
	}
	return m.Delegate(gen, ggIter, 0, agen.Normal(js.Value{}), g.delegated(gen, this))
}

// delegated is how Glob.glob goes on once a yield* ends: on with its loop, or ended by a throw or
// a return.
func (g *glob) delegated(gen, this js.Value) func(agen.Completion) error {
	return func(c agen.Completion) error {
		if c.Type != agen.CompNormal {
			return g.a.fh.m.Finish(gen, c)
		}
		return g.next(gen, this)
	}
}

// globGen is Glob.prototype.glob called on this: its generator, whose body starts at its first
// request.
func (a *api) globGen(this js.Value) (js.Value, error) {
	k, err := a.globClass()
	if err != nil {
		return js.Value{}, err
	}
	gen, err := a.fh.m.GeneratorOf(k.globKind, ggEnd-agen.MFields, k.genProto)
	if err != nil {
		return js.Value{}, err
	}
	return gen, gen.SetInternalField(ggThis, this)
}

// globGlobResume runs Glob.glob from its start, or goes on with its yield* from a yield, in its
// frame at the yield*, where an async trace through its wait shows it.
func (a *api) globGlobResume(gen js.Value, c agen.Completion) error {
	m := a.fh.m
	this := agen.Field(gen, ggThis)
	if err := m.MarkAt(gen, a.site(sGlobYield), this); err != nil {
		return err
	}
	return a.in(sGlobYield, this, func() error {
		g, err := a.globOf(this)
		if err != nil {
			return m.FinishErr(gen, err)
		}
		if !agen.Field(gen, ggIter+agen.ItIter).IsUndefined() {
			return m.Delegate(gen, ggIter, 0, c, g.delegated(gen, this))
		}
		g.mode = globAsyncMode
		g.queue = append(g.queue, globItem{".", g.patterns})
		return g.next(gen, this)
	})
}

func (a *api) globGlobStep(gen js.Value, phase int, ok bool, v js.Value) error {
	m := a.fh.m
	this := agen.Field(gen, ggThis)
	return a.in(sGlobYield, this, func() error {
		g, err := a.globOf(this)
		if err != nil {
			return m.FinishErr(gen, err)
		}
		return m.DelegateStep(gen, 0, phase, ok, v, g.delegated(gen, this))
	})
}

// iterate is this.#iterateSubpatterns(p, pt): its generator.
func (g *glob) iterate(this js.Value, p string, pt *globPattern) (js.Value, error) {
	a := g.a
	gen, err := a.fh.m.Generator(a.globK.iterKind, giEnd-agen.MFields, "#iterateSubpatterns")
	if err != nil {
		return js.Value{}, err
	}
	if err := gen.SetInternalField(giThis, this); err != nil {
		return js.Value{}, err
	}
	return gen, a.r.SetHostData(gen, &globFrame{g: g, site: sIterateResolve, path: p, pattern: pt})
}

func (a *api) globFrameOf(gen js.Value) *globFrame {
	f, _ := a.r.HostData(gen)
	return f.(*globFrame)
}

// globIterResume runs #iterateSubpatterns from its start or from a yield, which a throw or a
// return ends.
func (a *api) globIterResume(gen js.Value, c agen.Completion) error {
	if c.Type != agen.CompNormal {
		return a.fh.m.Finish(gen, c)
	}
	return a.globFrameOf(gen).run(gen)
}

func (a *api) globIterStep(gen js.Value, _ int, ok bool, v js.Value) error {
	if !ok {
		return a.fh.m.Finish(gen, agen.Throwing(v))
	}
	return a.globFrameOf(gen).run(gen)
}

// run goes on with #iterateSubpatterns in its frame until it awaits a stat or readdir, which
// an async trace shows it at, yields, or ends.
func (f *globFrame) run(gen js.Value) error {
	g := f.g
	a, m := g.a, g.a.fh.m
	this := agen.Field(gen, giThis)
	return a.in(f.site, this, func() error {
		act, err := g.step(f, this)
		if err != nil {
			return m.FinishErr(gen, err)
		}
		switch act {
		case globYield:
			return m.Yield(gen, g.out)
		case globStat, globReaddir:
			f.site = f.awaitSite()
			if err := m.MarkAt(gen, a.site(f.site), this); err != nil {
				return err
			}
			if act == globStat {
				return g.awaitStat(gen, f, g.want)
			}
			return g.awaitReaddir(gen, f, g.want)
		}
		return m.Finish(gen, agen.Normal(js.Value{}))
	})
}

// awaitSite is the await of #iterateSubpatterns the step f waits at goes on from.
func (f *globFrame) awaitSite() fsite {
	switch f.pc {
	case pcStatted:
		return sIterateStat
	case pcLastStatted:
		return sIterateStatLast
	case pcFirstStatted:
		return sIterateStatFirst
	}
	return sIterateReaddir
}

// awaitStat is `await this.#cache.stat(p)`: a cached Dirent, or getDirent's, null on any failure.
func (g *glob) awaitStat(gen js.Value, f *globFrame, p string) error {
	if s, ok := g.stats[p]; ok && (s.promise || s.e != nil) {
		f.got = s.e
		return g.a.fh.m.Await(gen, js.Value{}, globPhAwait)
	}
	b := g.a.b
	return g.awaitOp(gen, func() (any, error) { return b.statPath(p, true) }, func(res any, werr error) {
		var e *globEntry
		if werr == nil {
			e = g.statEntry(p, res.(statVals))
		}
		g.stats[p] = statSlot{e: e, promise: true}
		f.got = e
	})
}

// awaitReaddir is `await this.#cache.readdir(p)`: null for a directory that cannot be read.
func (g *glob) awaitReaddir(gen js.Value, f *globFrame, p string) error {
	if ents, ok := g.dirs[p]; ok {
		f.ents = ents
		return g.a.fh.m.Await(gen, js.Value{}, globPhAwait)
	}
	b := g.a.b
	return g.awaitOp(gen, func() (any, error) { return b.readdir(p, true, false, nil) }, func(res any, werr error) {
		var ents []*globEntry
		if werr == nil {
			ents = g.direntsOf(res)
		}
		g.dirs[p] = ents
		f.ents = ents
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

// globResume runs fs.promises.glob's body from its start (its warning, then new Glob, which may
// throw, and the yield* over its glob()), or goes on with that yield* from a yield, in its frame at
// the yield*, where an async trace through its wait shows it.
func (a *api) globResume(st js.Value, c agen.Completion) error {
	m := a.fh.m
	f := st.Fields()
	this := f.Get(gfThis)
	if err := m.MarkAt(st, a.site(sPGlobYield), this); err != nil {
		return err
	}
	end := func(c agen.Completion) error { return m.Finish(st, c) }
	if !agen.Field(st, gfIter+agen.ItIter).IsUndefined() {
		return a.in(sPGlobYield, this, func() error { return m.Delegate(st, gfIter, 0, c, end) })
	}
	return a.in(sPGlobNew, this, func() error {
		if err := warning.Experimental(a.r, "glob"); err != nil {
			return err
		}
		obj, _, err := a.makeGlob(f.Get(gfPattern), f.Get(gfOptions))
		if err != nil {
			return m.FinishErr(st, err)
		}
		gen, err := a.globGen(obj)
		if err != nil {
			return m.FinishErr(st, err)
		}
		a.at(sPGlobYield)
		if err := m.GetAsyncIterator(st, gfIter, gen, true); err != nil {
			return m.FinishErr(st, err)
		}
		return m.Delegate(st, gfIter, 0, agen.Normal(js.Value{}), end)
	})
}

func (a *api) globStep(st js.Value, phase int, ok bool, v js.Value) error {
	m := a.fh.m
	return a.in(sPGlobYield, agen.Field(st, gfThis), func() error {
		return m.DelegateStep(st, 0, phase, ok, v, func(c agen.Completion) error { return m.Finish(st, c) })
	})
}

// globSync is fs.globSync(pattern[, options]): new Glob(pattern, options).globSync().
func (a *api) globSync(c js.FunctionCall) (js.Value, error) {
	if err := warning.Experimental(a.r, "globSync"); err != nil {
		return js.Value{}, err
	}
	this, g, err := a.makeGlob(c.Argument(0), c.Argument(1))
	if err != nil {
		return js.Value{}, err
	}
	a.at(sGlobSyncCall)
	return g.globSync(this)
}

// glob is fs.glob(pattern[, options], callback): an async arrow, called at once, that awaits
// ArrayFromAsync of new Glob(pattern, options).glob() and calls the callback from its try, then
// from its catch with what the try threw.
func (a *api) glob(c js.FunctionCall) (js.Value, error) {
	if err := warning.Experimental(a.r, "glob"); err != nil {
		return js.Value{}, err
	}
	pattern, options, cb := c.Argument(0), c.Argument(1), c.Argument(2)
	if options.IsFunction() {
		cb, options = options, js.Value{}
	}
	if err := a.makeCallback(cb); err != nil {
		return js.Value{}, err
	}
	made, err := a.madeCallback(cb)
	if err != nil {
		return js.Value{}, err
	}
	made = made.Keep()
	k, err := a.globClass()
	if err != nil {
		return js.Value{}, err
	}
	a.at(sGlobIIFE)
	_, err = a.callAsync(sGlobNew, func(f asyncCall) error {
		catchV := func(v js.Value) error {
			a.at(sGlobCatch)
			if _, err := made.Call(js.Value{}, v); err != nil {
				return err
			}
			return f.ret(js.Value{})
		}
		catch := func(err error) error {
			v, ok := caught(err)
			if !ok {
				return err
			}
			return catchV(v)
		}
		this, _, err := a.makeGlob(pattern, options)
		if err != nil {
			return catch(err)
		}
		gen, err := a.globGen(this)
		if err != nil {
			return catch(err)
		}
		a.at(sGlobFromAsync)
		p, err := k.fromAsync.Call(js.Value{}, gen)
		if err != nil {
			return catch(err)
		}
		return f.await(p, sGlobAwait, func(ok bool, res js.Value) error {
			if !ok {
				return catchV(res)
			}
			a.at(sGlobCallback)
			if _, err := made.Call(js.Value{}, a.null(), res); err != nil {
				return catch(err)
			}
			return f.ret(js.Value{})
		})
	})
	return js.Value{}, err
}

// installPromisesGlob puts the glob async generator function on promises.
func (a *api) installPromisesGlob(promises js.Value) error {
	r, m := a.r, a.fh.m
	k := a.globKinds()
	var err error
	if k.proto, err = m.FunctionPrototype("glob"); err != nil {
		return err
	}
	k.proto = k.proto.Keep()
	fn, err := r.NewScopedMethod("glob", 2, func(c js.FunctionCall) (js.Value, error) {
		gen, err := m.GeneratorOf(k.kind, gfEnd-agen.MFields, k.proto)
		if err != nil {
			return js.Value{}, err
		}
		f := gen.Fields()
		for i, v := range []js.Value{c.Argument(0), c.Argument(1), c.This} {
			if err := f.Set(gfPattern+i, v); err != nil {
				return js.Value{}, err
			}
		}
		return gen, nil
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
