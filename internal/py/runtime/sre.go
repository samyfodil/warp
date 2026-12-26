package runtime

import (
	"encoding/binary"
	"fmt"
	"math"
	"strings"

	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/py/model"
	"github.com/samyfodil/warp/internal/py/sre"
	"github.com/samyfodil/warp/internal/value"
)

// _sre as Modules/_sre/sre.c has it, over internal/py/sre (docs/56 §7.59): re.Pattern, re.Match
// and the scanner and template objects, which CPython's re package (vendored unchanged) compiles
// patterns for and drives. Each object keeps its state in a private entry tuple:
//
//	Pattern: pattern, flags, code (bytes of the code words), groups, groupindex, indexgroup, isbytes
//	Match:   pattern, string, pos, endpos, lastindex, marks (2*(groups+1) ints), regs
//	Scanner: pattern, string, start (None once done), endpos, pos, must_advance, executing
//	Template: literal, then each group index and literal (None for an empty one)

const (
	pkSrePattern  = "\x00PySrePattern"
	pkSreMatch    = "\x00PySreMatch"
	pkSreScanner  = "\x00PySreScanner"
	pkSreTemplate = "\x00PySreTemplate"
)

const (
	spPattern = iota
	spFlags
	spCode
	spGroups
	spGroupindex
	spIndexgroup
	spIsbytes
	spSerial // the pattern's number, under which its decoded form is kept (srePats)
)

// srePatsKeep is the most decoded patterns kept; past it they are dropped and decoded again as used.
const srePatsKeep = 1 << 12

const (
	smPattern = iota
	smString
	smPos
	smEndpos
	smLastindex
	smMarks
	smRegs
)

var srePatternMembers, sreMatchMembers, sreScannerMembers []member

// sreClass is one of _sre's classes, made at first use.
func (r *Runtime) sreClass(name string) (Value, error) {
	if c, ok := r.hostClasses["sre."+name]; ok {
		return c, nil
	}
	var c Value
	var err error
	switch name {
	case "Pattern":
		c, err = r.sreTypeWithProps("re", "Pattern", srePatternMembers, sreProps["Pattern"])
	case "Match":
		c, err = r.sreTypeWithProps("re", "Match", sreMatchMembers, sreProps["Match"])
	case "SRE_Scanner":
		c, err = r.sreTypeWithProps("_sre", "SRE_Scanner", sreScannerMembers, sreProps["SRE_Scanner"])
	case "SRE_Template":
		c, err = r.goClass("_sre", "SRE_Template", typeValue(tyObject), nil)
	}
	if err != nil {
		return Value{}, err
	}
	if r.hostClasses == nil {
		r.hostClasses = map[string]Value{}
	}
	r.forever(c)
	r.hostClasses["sre."+name] = c
	return c, nil
}

// sreProps are each class's read-only attributes, by name and getter.
var sreProps = map[string][]struct {
	name string
	id   int
}{}

func (r *Runtime) sreTypeWithProps(module, name string, members []member, props []struct {
	name string
	id   int
}) (Value, error) {
	var extra []moduleConst
	for _, p := range props {
		prop, err := r.newProperty(Value{Kind: model.KBuiltin, Payload: uint64(p.id)}, None, None, None)
		if err != nil {
			return Value{}, err
		}
		extra = append(extra, moduleConst{p.name, prop})
	}
	cgi, err := r.newDesc(descClass, Value{Kind: model.KBuiltin, Payload: uint64(classGetitemAlias)}, None, None)
	if err != nil {
		return Value{}, err
	}
	extra = append(extra, moduleConst{"__class_getitem__", cgi})
	if name == "Pattern" {
		extra = append(extra, moduleConst{"__hash__", Value{Kind: model.KBuiltin, Payload: uint64(srePatternHash)}})
	}
	return r.goClass(module, name, typeValue(tyObject), members, extra...)
}

var classGetitemAlias, srePatternHash int

// sreState reads an object's private state tuple, checking its class.
func (r *Runtime) sreState(v Value, key, what string) ([]Value, error) {
	t, err := r.sreStateTuple(v, key, what)
	if err != nil {
		return nil, err
	}
	return r.tupleItems(t), nil
}

func (r *Runtime) sreStateTuple(v Value, key, what string) (Value, error) {
	if v.Kind == model.KObj {
		if cell, off, ok := r.privateEntry(mem.Ref(v.Payload), key); ok {
			return r.heap.EntryRaw(cell, off), nil
		}
	}
	return Value{}, raise("TypeError", "descriptor requires a '%s' object but received '%s'", what, r.typeName(v))
}

func (r *Runtime) sreSetState(obj Value, key string, items []Value) error {
	t, err := r.newTuple(items)
	if err != nil {
		return err
	}
	if cell, off, ok := r.privateEntry(mem.Ref(obj.Payload), key); ok {
		r.heap.WriteCellValue(cell, off+value.PropValueOff, t)
		return nil
	}
	k, err := r.internKey(key)
	if err != nil {
		return err
	}
	return r.heap.AppendProp(uint32(obj.Payload), k, t, value.PropPrivate|value.PropWritable)
}

// sreText is a string argument's characters: bytes (a bytes-like object, or a str all ASCII) or
// code points, and whether it is bytes-like.
type sreText struct {
	b       []byte
	rs      []rune
	isBytes bool
	n       int
}

func (r *Runtime) sreGetText(v Value) (sreText, error) {
	u := r.unwrap(v)
	switch {
	case u.Kind == value.KindString:
		// The views stay good through the match, a sub's callbacks included: the string is the
		// caller's, and its kept code points are held for the call.
		t := r.strTextOf(mem.Ref(u.Payload))
		if t.ascii {
			return sreText{b: t.bytes(r), n: t.n}, nil
		}
		if t.cps != 0 {
			r.hold(Value{Kind: value.KindString, Payload: uint64(t.cps)})
		}
		return sreText{rs: t.runes(r), n: t.n}, nil
	case isBytesLike(u):
		b := []byte(r.bytesOf(u))
		return sreText{b: b, isBytes: true, n: len(b)}, nil
	case r.isBuffer(v):
		s, err := r.bytesArg(v)
		if err != nil {
			return sreText{}, err
		}
		return sreText{b: []byte(s), isBytes: true, n: len(s)}, nil
	case v.Kind == model.KMemView:
		bs, err := r.callMethod(v, "tobytes")
		if err != nil {
			return sreText{}, err
		}
		b := []byte(r.bytesOf(bs))
		return sreText{b: b, isBytes: true, n: len(b)}, nil
	}
	return sreText{}, raise("TypeError", "expected string or bytes-like object, got '%s'", r.typeName(v))
}

// sreSlice is string[i:j] of the type the string's text is: str for a str, bytes otherwise.
func (r *Runtime) sreSlice(str Value, t sreText, i, j int) (Value, error) {
	if t.isBytes {
		if str.Kind == model.KBytes && i == 0 && j == t.n {
			return str, nil
		}
		return r.newBytes(string(t.b[i:j]))
	}
	if t.rs == nil {
		return r.newStr(string(t.b[i:j]))
	}
	return r.newStr(runesString(t.rs[i:j]))
}

// srePat is a pattern's state, decoded.
type srePat struct {
	obj        Value
	st         []Value
	code       []uint32
	groups     int
	isBytes    int // 1 bytes, 0 str, -1 None
	flags      int64
	groupindex Value
	indexgroup Value
}

// srePattern is pattern v decoded: decoded once, as a pattern never changes, and kept under its
// serial. A pattern that dies takes its serial with it, so another one made where it was is
// decoded anew.
func (r *Runtime) srePattern(v Value) (*srePat, error) {
	t, err := r.sreStateTuple(v, pkSrePattern, "re.Pattern")
	if err != nil {
		return nil, err
	}
	serial := int64(r.tupleAt(mem.Ref(t.Payload), spSerial).Payload)
	if p := r.srePats[serial]; p != nil {
		return p, nil
	}
	st := r.tupleItems(t)
	cb := r.m.ViewString(mem.Ref(st[spCode].Payload))
	code := make([]uint32, len(cb)/4)
	for i := range code {
		code[i] = binary.LittleEndian.Uint32([]byte(cb[4*i : 4*i+4]))
	}
	p := &srePat{obj: v, st: st, code: code, groups: int(int64(st[spGroups].Payload)), isBytes: int(int64(st[spIsbytes].Payload)),
		flags: int64(st[spFlags].Payload), groupindex: st[spGroupindex], indexgroup: st[spIndexgroup]}
	if r.srePats == nil || len(r.srePats) >= srePatsKeep {
		r.srePats = make(map[int64]*srePat)
	}
	r.srePats[serial] = p
	return p, nil
}

// sreRun is one engine run over text, of the byte or the code point width. Runs and the states they
// made are kept for the next match (sreDone).
type sreRun struct {
	b     *sre.State[byte]
	u     *sre.State[rune]
	keptB *sre.State[byte]
	keptU *sre.State[rune]
}

// sreTextFits checks that text t is of pattern p's kind, str or bytes.
func sreTextFits(p *srePat, t sreText) error {
	if t.isBytes && p.isBytes == 0 {
		return raise("TypeError", "cannot use a string pattern on a bytes-like object")
	}
	if !t.isBytes && p.isBytes > 0 {
		return raise("TypeError", "cannot use a bytes pattern on a string-like object")
	}
	return nil
}

// sreRunRoom is the most stack entries a kept state holds room for.
const sreRunRoom = 1 << 14

// sreDone ends run x, keeping it for the next.
func (r *Runtime) sreDone(x *sreRun) {
	x.b, x.u = nil, nil
	if x.keptB != nil {
		x.keptB.Str = nil
		if x.keptB.Room() > sreRunRoom {
			x.keptB = nil
		}
	}
	if x.keptU != nil {
		x.keptU.Str = nil
		if x.keptU.Room() > sreRunRoom {
			x.keptU = nil
		}
	}
	r.sreRuns = append(r.sreRuns, x)
}

func (r *Runtime) sreNewRun(p *srePat, t sreText, pos, endpos int) (*sreRun, error) {
	if err := sreTextFits(p, t); err != nil {
		return nil, err
	}
	var x *sreRun
	if n := len(r.sreRuns); n > 0 {
		x = r.sreRuns[n-1]
		r.sreRuns = r.sreRuns[:n-1]
	} else {
		x = new(sreRun)
	}
	if t.rs != nil {
		if x.keptU == nil {
			x.keptU = &sre.State[rune]{Interrupted: r.m.InterruptRequested, Limit: r.opts.MemCap / 32}
		}
		x.u = x.keptU
		x.u.Init(t.rs, pos, endpos, p.groups)
		return x, nil
	}
	if x.keptB == nil {
		x.keptB = &sre.State[byte]{Interrupted: r.m.InterruptRequested, Limit: r.opts.MemCap / 32}
	}
	x.b = x.keptB
	x.b.Init(t.b, pos, endpos, p.groups)
	return x, nil
}

// fields gives the run's state through one view: start, end, ptr, marks, lastmark, lastindex.
func (x *sreRun) start() int {
	if x.b != nil {
		return x.b.Start
	}
	return x.u.Start
}
func (x *sreRun) end() int {
	if x.b != nil {
		return x.b.End
	}
	return x.u.End
}
func (x *sreRun) ptr() int {
	if x.b != nil {
		return x.b.Ptr
	}
	return x.u.Ptr
}
func (x *sreRun) setStart(i int) {
	if x.b != nil {
		x.b.Start = i
	} else {
		x.u.Start = i
	}
}
func (x *sreRun) setMustAdvance(v bool) {
	if x.b != nil {
		x.b.MustAdvance = v
	} else {
		x.u.MustAdvance = v
	}
}
func (x *sreRun) marks() ([]int, int, int) {
	if x.b != nil {
		return x.b.Mark, x.b.LastMark, x.b.LastIndex
	}
	return x.u.Mark, x.u.LastMark, x.u.LastIndex
}

// prepare resets the run for another match from its start (state_reset; state.ptr = state.start).
func (x *sreRun) prepare() {
	if x.b != nil {
		x.b.Reset()
		x.b.Ptr = x.b.Start
	} else {
		x.u.Reset()
		x.u.Ptr = x.u.Start
	}
}

func (r *Runtime) sreErr(err error) error {
	switch err {
	case nil:
		return nil
	case sre.ErrMemory:
		return raise("MemoryError", "")
	case sre.ErrInterrupted:
		return ErrInterrupted
	}
	return raise("RuntimeError", "internal error in regular expression engine")
}

func (x *sreRun) match(code []uint32, all bool) (int, error) {
	if x.b != nil {
		x.b.MatchAll = all
		return x.b.Match(code)
	}
	x.u.MatchAll = all
	return x.u.Match(code)
}

func (x *sreRun) search(code []uint32) (int, error) {
	if x.b != nil {
		return x.b.Search(code)
	}
	return x.u.Search(code)
}

// newMatch is pattern_new_match: a Match of a successful run, None for a failed one.
func (r *Runtime) sreNewMatch(p *srePat, x *sreRun, string Value, pos, endpos int, status int) (Value, error) {
	if status == 0 {
		return None, nil
	}
	var buf [32]Value
	var marks []Value
	if n := 2 * (p.groups + 1); n <= len(buf) {
		marks = buf[:n]
	} else {
		marks = make([]Value, n)
	}
	marks[0], marks[1] = Int(int64(x.start())), Int(int64(x.ptr()))
	m, lastmark, lastindex := x.marks()
	for i, j := 0, 0; i < p.groups; i, j = i+1, j+2 {
		if j+1 <= lastmark && m[j] >= 0 && m[j+1] >= 0 {
			if m[j] > m[j+1] {
				return Value{}, raise("SystemError", "The span of capturing group is wrong, please report a bug for the re module.")
			}
			marks[j+2], marks[j+3] = Int(int64(m[j])), Int(int64(m[j+1]))
		} else {
			marks[j+2], marks[j+3] = Int(-1), Int(-1)
		}
	}
	mt, err := r.newTuple(marks)
	if err != nil {
		return Value{}, err
	}
	r.hold(mt)
	cls, err := r.sreClass("Match")
	if err != nil {
		return Value{}, err
	}
	obj, err := r.newObject(cls)
	if err != nil {
		return Value{}, err
	}
	r.hold(obj)
	return obj, r.sreSetState(obj, pkSreMatch, []Value{p.obj, string, Int(int64(pos)), Int(int64(endpos)), Int(int64(lastindex)), mt, None})
}

// sreArgs parses (string, pos=0, endpos=sys.maxsize) after self.
// sreArgs fills out, one slot per name, from the positional and keyword arguments.
func (r *Runtime) sreArgs(out []Value, fn string, args []Value, kwn []string, kwv []Value, names ...string) error {
	if len(args) > len(names) {
		return raise("TypeError", "%s() takes at most %d arguments (%d given)", fn, len(names), len(args))
	}
	copy(out, args)
	for i, k := range kwn {
		j := indexOf(names, k)
		if j < 0 {
			return raise("TypeError", "%s() got an unexpected keyword argument '%s'", fn, k)
		}
		if out[j].Kind != 0 {
			return raise("TypeError", "argument for %s() given by name ('%s') and position (%d)", fn, k, j+1)
		}
		out[j] = kwv[i]
	}
	return nil
}

func (r *Runtime) sreSsize(v Value, dflt int) (int, error) {
	if v.Kind == 0 {
		return dflt, nil
	}
	i, err := r.clinicSsize(v)
	if err != nil {
		return 0, err
	}
	if i > math.MaxInt32*1024 {
		return math.MaxInt64 / 2, nil
	}
	return int(i), nil
}

// sreStringArgs is (string, pos, endpos) of a matching method.
func (r *Runtime) sreStringArgs(fn string, args []Value, kwn []string, kwv []Value) (Value, int, int, error) {
	var a [3]Value
	err := r.sreArgs(a[:], fn, args, kwn, kwv, "string", "pos", "endpos")
	if err != nil {
		return Value{}, 0, 0, err
	}
	if a[0].Kind == 0 {
		return Value{}, 0, 0, raise("TypeError", "%s() missing required argument 'string' (pos 1)", fn)
	}
	pos, err := r.sreSsize(a[1], 0)
	if err != nil {
		return Value{}, 0, 0, err
	}
	endpos, err := r.sreSsize(a[2], math.MaxInt64/2)
	if err != nil {
		return Value{}, 0, 0, err
	}
	return a[0], pos, endpos, nil
}

func (r *Runtime) indexOf(v Value) (int64, error) {
	if b, ok := r.baseOf(v); ok && isIntLike(b) {
		v = b
	}
	switch v.Kind {
	case model.KInt, model.KBool:
		return int64(v.Payload), nil
	case value.KindBigInt:
		if b := r.bigOf(v); b.IsInt64() {
			return b.Int64(), nil
		} else if b.Sign() > 0 {
			return math.MaxInt64, nil
		}
		return math.MinInt64, nil
	}
	if fn, ok := r.special(v, "__index__"); ok {
		i, err := r.callSpecial(fn, v)
		if err != nil {
			return 0, err
		}
		return r.indexOf(i)
	}
	return 0, raise("TypeError", "'%s' object cannot be interpreted as an integer", r.typeName(v))
}

func lazyInit89() {
	pm := func(name string, fn func(r *Runtime, p *srePat, args []Value, kwn []string, kwv []Value) (Value, error)) {
		srePatternMembers = append(srePatternMembers, member{name, methodKw(name, func(r *Runtime, args []Value, kwn []string, kwv []Value) (Value, error) {
			if len(args) == 0 {
				return Value{}, raise("TypeError", "descriptor '%s' of 're.Pattern' object needs an argument", name)
			}
			p, err := r.srePattern(args[0])
			if err != nil {
				return Value{}, err
			}
			return fn(r, p, args[1:], kwn, kwv)
		})})
	}
	matcher := func(name string, all, search bool) {
		pm(name, func(r *Runtime, p *srePat, args []Value, kwn []string, kwv []Value) (Value, error) {
			s, pos, endpos, err := r.sreStringArgs(name, args, kwn, kwv)
			if err != nil {
				return Value{}, err
			}
			t, err := r.sreGetText(s)
			if err != nil {
				return Value{}, err
			}
			x, err := r.sreNewRun(p, t, pos, endpos)
			if err != nil {
				return Value{}, err
			}
			defer r.sreDone(x)
			var st int
			if search {
				st, err = x.search(p.code)
			} else {
				st, err = x.match(p.code, all)
			}
			if err != nil {
				return Value{}, r.sreErr(err)
			}
			return r.sreNewMatch(p, x, s, clampEnd(pos, t.n), clampEnd(endpos, t.n), st)
		})
	}
	matcher("match", false, false)
	matcher("fullmatch", true, false)
	matcher("search", false, true)
	pm("findall", func(r *Runtime, p *srePat, args []Value, kwn []string, kwv []Value) (Value, error) {
		s, pos, endpos, err := r.sreStringArgs("findall", args, kwn, kwv)
		if err != nil {
			return Value{}, err
		}
		t, err := r.sreGetText(s)
		if err != nil {
			return Value{}, err
		}
		x, err := r.sreNewRun(p, t, pos, endpos)
		if err != nil {
			return Value{}, err
		}
		defer r.sreDone(x)
		var out []Value
		for x.start() <= x.end() {
			x.prepare()
			st, err := x.search(p.code)
			if err != nil {
				return Value{}, r.sreErr(err)
			}
			if st == 0 {
				break
			}
			var item Value
			switch p.groups {
			case 0:
				item, err = r.sreSlice(s, t, x.start(), x.ptr())
			case 1:
				item, err = r.sreGroupSlice(x, s, t, 1, true)
			default:
				items := make([]Value, p.groups)
				for i := range items {
					if items[i], err = r.sreGroupSlice(x, s, t, i+1, true); err != nil {
						return Value{}, err
					}
					r.hold(items[i])
				}
				item, err = r.newTuple(items)
			}
			if err != nil {
				return Value{}, err
			}
			out = append(out, r.held(item))
			x.setMustAdvance(x.ptr() == x.start())
			x.setStart(x.ptr())
		}
		return r.newList(out)
	})
	scanner := func(r *Runtime, p *srePat, args []Value, kwn []string, kwv []Value, fn string) (Value, error) {
		s, pos, endpos, err := r.sreStringArgs(fn, args, kwn, kwv)
		if err != nil {
			return Value{}, err
		}
		t, err := r.sreGetText(s)
		if err != nil {
			return Value{}, err
		}
		if err := sreTextFits(p, t); err != nil {
			return Value{}, err
		}
		cls, err := r.sreClass("SRE_Scanner")
		if err != nil {
			return Value{}, err
		}
		obj, err := r.newObject(cls)
		if err != nil {
			return Value{}, err
		}
		r.hold(obj)
		start, end := clampEnd(pos, t.n), clampEnd(endpos, t.n)
		return obj, r.sreSetState(obj, pkSreScanner, []Value{p.obj, s, Int(int64(start)), Int(int64(end)), Int(int64(start)), Bool(false), Bool(false)})
	}
	pm("scanner", func(r *Runtime, p *srePat, args []Value, kwn []string, kwv []Value) (Value, error) {
		return scanner(r, p, args, kwn, kwv, "scanner")
	})
	pm("finditer", func(r *Runtime, p *srePat, args []Value, kwn []string, kwv []Value) (Value, error) {
		sc, err := scanner(r, p, args, kwn, kwv, "finditer")
		if err != nil {
			return Value{}, err
		}
		search, err := r.getAttr(sc, "search")
		if err != nil {
			return Value{}, err
		}
		return r.call(Value{Kind: model.KBuiltin, Payload: uint64(globalBuiltins["iter"])}, []Value{search, None})
	})
	pm("split", func(r *Runtime, p *srePat, args []Value, kwn []string, kwv []Value) (Value, error) {
		var a [2]Value
		err := r.sreArgs(a[:], "split", args, kwn, kwv, "string", "maxsplit")
		if err != nil {
			return Value{}, err
		}
		if a[0].Kind == 0 {
			return Value{}, raise("TypeError", "split() missing required argument 'string' (pos 1)")
		}
		maxsplit, err := r.sreSsize(a[1], 0)
		if err != nil {
			return Value{}, err
		}
		s := a[0]
		t, err := r.sreGetText(s)
		if err != nil {
			return Value{}, err
		}
		x, err := r.sreNewRun(p, t, 0, math.MaxInt64/2)
		if err != nil {
			return Value{}, err
		}
		defer r.sreDone(x)
		var out []Value
		n, last := 0, x.start()
		for maxsplit == 0 || n < maxsplit {
			x.prepare()
			st, err := x.search(p.code)
			if err != nil {
				return Value{}, r.sreErr(err)
			}
			if st == 0 {
				break
			}
			item, err := r.sreSlice(s, t, last, x.start())
			if err != nil {
				return Value{}, err
			}
			out = append(out, r.held(item))
			for i := 0; i < p.groups; i++ {
				g, err := r.sreGroupSlice(x, s, t, i+1, false)
				if err != nil {
					return Value{}, err
				}
				out = append(out, r.held(g))
			}
			n++
			x.setMustAdvance(x.ptr() == x.start())
			last = x.ptr()
			x.setStart(last)
		}
		item, err := r.sreSlice(s, t, last, t.n)
		if err != nil {
			return Value{}, err
		}
		return r.newList(append(out, r.held(item)))
	})
	subx := func(name string, subn bool) {
		pm(name, func(r *Runtime, p *srePat, args []Value, kwn []string, kwv []Value) (Value, error) {
			var a [3]Value
			err := r.sreArgs(a[:], name, args, kwn, kwv, "repl", "string", "count")
			if err != nil {
				return Value{}, err
			}
			for i, n := range []string{"repl", "string"} {
				if a[i].Kind == 0 {
					return Value{}, raise("TypeError", "%s() missing required argument '%s' (pos %d)", name, n, i+1)
				}
			}
			count, err := r.sreSsize(a[2], 0)
			if err != nil {
				return Value{}, err
			}
			return r.sreSubx(p, a[0], a[1], count, subn)
		})
	}
	subx("sub", false)
	subx("subn", true)
	pm("__copy__", func(r *Runtime, p *srePat, args []Value, kwn []string, kwv []Value) (Value, error) { return p.obj, nil })
	pm("__deepcopy__", func(r *Runtime, p *srePat, args []Value, kwn []string, kwv []Value) (Value, error) { return p.obj, nil })
	pm("__repr__", func(r *Runtime, p *srePat, args []Value, kwn []string, kwv []Value) (Value, error) {
		return r.srePatternRepr(p)
	})
	pm("__eq__", func(r *Runtime, p *srePat, args []Value, kwn []string, kwv []Value) (Value, error) {
		if len(args) != 1 {
			return Value{}, raise("TypeError", "expected 1 argument")
		}
		q, err := r.srePattern(args[0])
		if err != nil {
			return Value{Kind: model.KNotImplemented, Payload: 0}, nil
		}
		if q.obj == p.obj {
			return Bool(true), nil
		}
		eq, err := r.equal(p.st[spPattern], q.st[spPattern])
		if err != nil {
			return Value{}, err
		}
		return Bool(p.flags == q.flags && p.isBytes == q.isBytes && r.bytesOf(p.st[spCode]) == r.bytesOf(q.st[spCode]) && eq), nil
	})
	srePatternHash = methodFn("__hash__", func(r *Runtime, args []Value) (Value, error) {
		p, err := r.srePattern(args[0])
		if err != nil {
			return Value{}, err
		}
		hp, err := r.hash(p.st[spPattern])
		if err != nil {
			return Value{}, err
		}
		hc, err := r.hash(p.st[spCode])
		if err != nil {
			return Value{}, err
		}
		h := int64(hp) ^ int64(hc) ^ p.flags ^ int64(p.isBytes) ^ int64(len(p.code))
		if h == -1 {
			h = -2
		}
		return Int(h), nil
	})
	classGetitemAlias = methodFn("__class_getitem__", func(r *Runtime, args []Value) (Value, error) {
		if len(args) != 2 {
			return Value{}, raise("TypeError", "__class_getitem__ expected 1 argument")
		}
		return r.call(typeValue(tyGenericAlias), args)
	})
	prop := func(class, name string, fn func(r *Runtime, self Value) (Value, error)) {
		sreProps[class] = append(sreProps[class], struct {
			name string
			id   int
		}{name, methodFn(name, func(r *Runtime, args []Value) (Value, error) { return fn(r, args[0]) })})
	}
	pp := func(name string, f func(r *Runtime, p *srePat) (Value, error)) {
		prop("Pattern", name, func(r *Runtime, self Value) (Value, error) {
			p, err := r.srePattern(self)
			if err != nil {
				return Value{}, err
			}
			return f(r, p)
		})
	}
	pp("pattern", func(r *Runtime, p *srePat) (Value, error) { return p.st[spPattern], nil })
	pp("flags", func(r *Runtime, p *srePat) (Value, error) { return Int(p.flags), nil })
	pp("groups", func(r *Runtime, p *srePat) (Value, error) { return Int(int64(p.groups)), nil })
	pp("groupindex", func(r *Runtime, p *srePat) (Value, error) {
		if p.groupindex.Kind != model.KDict {
			return r.newDict()
		}
		return r.newProxy(p.groupindex)
	})
	sreMatchInit(prop)
	sreScannerInit()
	modKw("_sre", "compile", []string{"pattern", "flags", "code", "groups", "groupindex", "indexgroup"}, func(r *Runtime, args []Value, kw map[string]Value) (Value, error) {
		names := []string{"pattern", "flags", "code", "groups", "groupindex", "indexgroup"}
		a := make([]Value, 6)
		copy(a, args)
		for k, v := range kw {
			a[indexOf(names, k)] = v
		}
		for i, v := range a {
			if v.Kind == 0 {
				return Value{}, raise("TypeError", "compile() missing required argument '%s' (pos %d)", names[i], i+1)
			}
		}
		return r.sreCompile(a)
	})
	modFn("_sre", "template", func(r *Runtime, args []Value) (Value, error) {
		if err := arity("template", args, 2, 2); err != nil {
			return Value{}, err
		}
		return r.sreTemplate(args[1])
	})
	modFn("_sre", "getcodesize", func(r *Runtime, args []Value) (Value, error) { return Int(4), nil })
	modFn("_sre", "ascii_iscased", func(r *Runtime, args []Value) (Value, error) {
		c, err := r.sreCharArg("ascii_iscased", args)
		return Bool(err == nil && sre.IsCasedASCII(c)), err
	})
	modFn("_sre", "unicode_iscased", func(r *Runtime, args []Value) (Value, error) {
		c, err := r.sreCharArg("unicode_iscased", args)
		return Bool(err == nil && sre.IsCasedUnicode(c)), err
	})
	modFn("_sre", "ascii_tolower", func(r *Runtime, args []Value) (Value, error) {
		c, err := r.sreCharArg("ascii_tolower", args)
		return Int(int64(sre.LowerASCII(c))), err
	})
	modFn("_sre", "unicode_tolower", func(r *Runtime, args []Value) (Value, error) {
		c, err := r.sreCharArg("unicode_tolower", args)
		return Int(int64(sre.LowerUnicode(c))), err
	})
	spec("_sre").consts = func(r *Runtime) ([]moduleConst, error) {
		cr, err := r.newStr(" SRE 2.2.2 Copyright (c) 1997-2002 by Secret Labs AB ")
		if err != nil {
			return nil, err
		}
		return []moduleConst{{"MAGIC", Int(sre.Magic)}, {"CODESIZE", Int(4)}, {"MAXREPEAT", Int(sre.MaxRepeat)},
			{"MAXGROUPS", Int(sre.MaxGroups)}, {"copyright", cr}}, nil
	}
}

func (r *Runtime) sreCharArg(fn string, args []Value) (uint32, error) {
	if err := arity(fn, args, 1, 1); err != nil {
		return 0, err
	}
	i, err := r.indexOf(args[0])
	if err != nil {
		return 0, err
	}
	return uint32(i), nil
}

func clampEnd(i, n int) int {
	if i < 0 {
		return 0
	}
	if i > n {
		return n
	}
	return i
}

// sreCompile is _sre.compile.
func (r *Runtime) sreCompile(a []Value) (Value, error) {
	pattern, flags, codeList, groups, groupindex, indexgroup := a[0], a[1], a[2], a[3], a[4], a[5]
	if codeList.Kind != model.KList {
		return Value{}, raise("TypeError", "compile() argument 'code' must be list, not %s", r.typeName(codeList))
	}
	items, err := r.items(codeList)
	if err != nil {
		return Value{}, err
	}
	code := make([]byte, 4*len(items))
	words := make([]uint32, len(items))
	for i, it := range items {
		v, err := r.indexOf(it)
		if err != nil {
			return Value{}, err
		}
		if v < 0 {
			return Value{}, raise("OverflowError", "can't convert negative value to unsigned int")
		}
		if v > math.MaxUint32 {
			return Value{}, raise("OverflowError", "regular expression code size limit exceeded")
		}
		words[i] = uint32(v)
		binary.LittleEndian.PutUint32(code[4*i:], uint32(v))
	}
	isBytes := -1
	if pattern.Kind != model.KNone {
		t, err := r.sreGetText(pattern)
		if err != nil {
			return Value{}, err
		}
		isBytes = 0
		if t.isBytes {
			isBytes = 1
		}
	}
	g, err := r.indexOf(groups)
	if err != nil {
		return Value{}, err
	}
	gi, ig := None, None
	if groupindex.Kind == model.KDict && r.dictLen(mem.Ref(groupindex.Payload)) > 0 {
		gi = groupindex
		if indexgroup.Kind == model.KTuple && r.tupleLen(mem.Ref(indexgroup.Payload)) > 0 {
			ig = indexgroup
		}
	}
	if !sre.Validate(words, int(g)) {
		return Value{}, raise("RuntimeError", "invalid SRE code")
	}
	f, err := r.indexOf(flags)
	if err != nil {
		return Value{}, err
	}
	cb, err := r.newBytes(string(code))
	if err != nil {
		return Value{}, err
	}
	r.hold(cb)
	cls, err := r.sreClass("Pattern")
	if err != nil {
		return Value{}, err
	}
	obj, err := r.newObject(cls)
	if err != nil {
		return Value{}, err
	}
	r.hold(obj)
	r.sreSerial++
	return obj, r.sreSetState(obj, pkSrePattern, []Value{pattern, Int(f), cb, Int(g), gi, ig, Int(int64(isBytes)), Int(r.sreSerial)})
}

// srePatternRepr is pattern_repr: re.compile(pattern[, flags]), re.UNICODE left out of a str
// pattern's.
func (r *Runtime) srePatternRepr(p *srePat) (Value, error) {
	names := []struct {
		name string
		v    int64
	}{{"re.TEMPLATE", 1}, {"re.IGNORECASE", 2}, {"re.LOCALE", 4}, {"re.MULTILINE", 8}, {"re.DOTALL", 16},
		{"re.UNICODE", 32}, {"re.VERBOSE", 64}, {"re.DEBUG", 128}, {"re.ASCII", 256}}
	flags := p.flags
	if p.isBytes == 0 && flags&(4|32|256) == 32 {
		flags &^= 32
	}
	var items []string
	for _, n := range names {
		if flags&n.v != 0 {
			items = append(items, n.name)
			flags &^= n.v
		}
	}
	if flags != 0 {
		items = append(items, fmt.Sprintf("0x%x", flags))
	}
	pr, err := r.toRepr(p.st[spPattern])
	if err != nil {
		return Value{}, err
	}
	if rs := []rune(pr); len(rs) > 200 {
		pr = string(rs[:200])
	}
	if len(items) > 0 {
		return r.newStr("re.compile(" + pr + ", " + strings.Join(items, "|") + ")")
	}
	return r.newStr("re.compile(" + pr + ")")
}

// sreGroupSlice is state_getslice: group index of the run's current match, "" (empty) or None when
// it did not take part.
func (r *Runtime) sreGroupSlice(x *sreRun, string Value, t sreText, index int, empty bool) (Value, error) {
	m, lastmark, _ := x.marks()
	i := (index - 1) * 2
	if i >= lastmark || m[i] < 0 || m[i+1] < 0 {
		if !empty {
			return None, nil
		}
		return r.sreSlice(string, t, 0, 0)
	}
	if m[i] > m[i+1] {
		return Value{}, raise("SystemError", "The span of capturing group is wrong, please report a bug for the re module.")
	}
	return r.sreSlice(string, t, m[i], m[i+1])
}

func init() { lazyInits = append(lazyInits, lazyInit89) }
