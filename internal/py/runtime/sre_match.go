package runtime

import (
	"fmt"

	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/py/model"
	"github.com/samyfodil/warp/internal/value"
)

// re.Match, the scanner, sub/subn and replacement templates, as sre.c's.

// sreM is a match, read in place: its state tuple and its marks tuple, which the match holds.
type sreM struct {
	r       *Runtime
	obj     Value
	st      mem.Ref
	pattern *srePat
	marks   mem.Ref
	n       int // the marks' count
}

func (r *Runtime) sreMatch(v Value) (*sreM, error) {
	t, err := r.sreStateTuple(v, pkSreMatch, "re.Match")
	if err != nil {
		return nil, err
	}
	st := mem.Ref(t.Payload)
	p, err := r.srePattern(r.tupleAt(st, smPattern))
	if err != nil {
		return nil, err
	}
	marks := mem.Ref(r.tupleAt(st, smMarks).Payload)
	var m *sreM
	if n := len(r.sreMs); n > 0 {
		m = r.sreMs[n-1]
		r.sreMs = r.sreMs[:n-1]
	} else {
		m = new(sreM)
	}
	*m = sreM{r: r, obj: v, st: st, pattern: p, marks: marks, n: r.tupleLen(marks)}
	return m, nil
}

// sreMDone ends a use of m that sreMatch began, keeping it for the next.
func (r *Runtime) sreMDone(m *sreM) {
	*m = sreM{}
	r.sreMs = append(r.sreMs, m)
}

// at is the match's state slot i.
func (m *sreM) at(i int) Value { return m.r.tupleAt(m.st, i) }

// mark is mark i: a group's start (even) or end (odd), -1 when it did not match.
func (m *sreM) mark(i int) int64 { return int64(m.r.tupleAt(m.marks, i).Payload) }

func (m *sreM) groups() int { return m.n / 2 }

// index is match_getindex: a group by number or name, IndexError when there is none.
func (r *Runtime) sreGroupIndex(m *sreM, g Value) (int, error) {
	if g.Kind == 0 {
		return 0, nil
	}
	i := int64(-1)
	if g.Kind == model.KInt || g.Kind == model.KBool || g.Kind == value.KindBigInt {
		n, err := r.indexOf(g)
		if err != nil {
			return 0, err
		}
		i = n
	} else if _, ok := r.special(g, "__index__"); ok && g.Kind != value.KindString {
		n, err := r.indexOf(g)
		if err != nil {
			return 0, err
		}
		i = n
	} else if m.pattern.groupindex.Kind == model.KDict {
		v, ok, err := r.dictGet(mem.Ref(m.pattern.groupindex.Payload), g)
		if err != nil {
			return 0, err
		}
		if ok && v.Kind == model.KInt {
			i = int64(v.Payload)
		}
	}
	if i < 0 || i >= int64(m.groups()) {
		return 0, raise("IndexError", "no such group")
	}
	return int(i), nil
}

// slice is match_getslice_by_index: the group's text, def when it did not take part.
func (r *Runtime) sreMatchSlice(m *sreM, index int, def Value) (Value, error) {
	s := m.at(smString)
	if s.Kind == model.KNone || m.mark(2*index) < 0 {
		return def, nil
	}
	t, err := r.sreGetText(s)
	if err != nil {
		return Value{}, err
	}
	i, j := int(m.mark(2*index)), int(m.mark(2*index+1))
	return r.sreSlice(s, t, min(i, t.n), min(j, t.n))
}

func sreMatchInit(prop func(class, name string, fn func(r *Runtime, self Value) (Value, error))) {
	mm := func(name string, fn func(r *Runtime, m *sreM, args []Value, kwn []string, kwv []Value) (Value, error)) {
		sreMatchMembers = append(sreMatchMembers, member{name, methodKw(name, func(r *Runtime, args []Value, kwn []string, kwv []Value) (Value, error) {
			if len(args) == 0 {
				return Value{}, raise("TypeError", "descriptor '%s' of 're.Match' object needs an argument", name)
			}
			m, err := r.sreMatch(args[0])
			if err != nil {
				return Value{}, err
			}
			defer r.sreMDone(m)
			return fn(r, m, args[1:], kwn, kwv)
		})})
	}
	group := func(r *Runtime, m *sreM, g Value) (Value, error) {
		i, err := r.sreGroupIndex(m, g)
		if err != nil {
			return Value{}, err
		}
		return r.sreMatchSlice(m, i, None)
	}
	mm("group", func(r *Runtime, m *sreM, args []Value, kwn []string, kwv []Value) (Value, error) {
		if len(kwn) > 0 {
			return Value{}, raise("TypeError", "group() takes no keyword arguments")
		}
		switch len(args) {
		case 0:
			return group(r, m, Int(0))
		case 1:
			return group(r, m, args[0])
		}
		out := make([]Value, len(args))
		for i, a := range args {
			v, err := group(r, m, a)
			if err != nil {
				return Value{}, err
			}
			out[i] = r.held(v)
		}
		return r.newTuple(out)
	})
	mm("__getitem__", func(r *Runtime, m *sreM, args []Value, kwn []string, kwv []Value) (Value, error) {
		if len(args) != 1 {
			return Value{}, raise("TypeError", "expected 1 argument, got %d", len(args))
		}
		return group(r, m, args[0])
	})
	dflt := func(fn string, args []Value, kwn []string, kwv []Value) (Value, error) {
		var a [1]Value
		err := r0Args(a[:], fn, args, kwn, kwv, "default")
		if err != nil {
			return Value{}, err
		}
		if a[0].Kind == 0 {
			return None, nil
		}
		return a[0], nil
	}
	mm("groups", func(r *Runtime, m *sreM, args []Value, kwn []string, kwv []Value) (Value, error) {
		d, err := dflt("groups", args, kwn, kwv)
		if err != nil {
			return Value{}, err
		}
		out := make([]Value, m.groups()-1)
		for i := range out {
			v, err := r.sreMatchSlice(m, i+1, d)
			if err != nil {
				return Value{}, err
			}
			out[i] = r.held(v)
		}
		return r.newTuple(out)
	})
	mm("groupdict", func(r *Runtime, m *sreM, args []Value, kwn []string, kwv []Value) (Value, error) {
		d, err := dflt("groupdict", args, kwn, kwv)
		if err != nil {
			return Value{}, err
		}
		res, err := r.newDict()
		if err != nil {
			return Value{}, err
		}
		r.hold(res)
		if m.pattern.groupindex.Kind != model.KDict {
			return res, nil
		}
		keys, _ := r.dictRecords(mem.Ref(m.pattern.groupindex.Payload))
		for _, k := range keys {
			i, err := r.sreGroupIndex(m, k)
			if err != nil {
				return Value{}, err
			}
			v, err := r.sreMatchSlice(m, i, d)
			if err != nil {
				return Value{}, err
			}
			if err := r.dictSet(mem.Ref(res.Payload), k, v); err != nil {
				return Value{}, err
			}
		}
		return res, nil
	})
	span := func(name string, which int) {
		mm(name, func(r *Runtime, m *sreM, args []Value, kwn []string, kwv []Value) (Value, error) {
			if len(kwn) > 0 {
				return Value{}, raise("TypeError", "%s() takes no keyword arguments", name)
			}
			if len(args) > 1 {
				return Value{}, raise("TypeError", "%s expected at most 1 argument, got %d", name, len(args))
			}
			g := Value{}
			if len(args) == 1 {
				g = args[0]
			}
			i, err := r.sreGroupIndex(m, g)
			if err != nil {
				return Value{}, err
			}
			if which < 2 {
				return Int(m.mark(2*i + which)), nil
			}
			return r.newTuple([]Value{Int(m.mark(2 * i)), Int(m.mark(2*i + 1))})
		})
	}
	span("start", 0)
	span("end", 1)
	span("span", 2)
	mm("expand", func(r *Runtime, m *sreM, args []Value, kwn []string, kwv []Value) (Value, error) {
		var a [1]Value
		err := r0Args(a[:], "expand", args, kwn, kwv, "template")
		if err != nil {
			return Value{}, err
		}
		if a[0].Kind == 0 {
			return Value{}, raise("TypeError", "expand() missing required argument 'template' (pos 1)")
		}
		tmpl, err := r.sreCompileTemplate(m.pattern, a[0])
		if err != nil {
			return Value{}, err
		}
		return r.sreExpand(tmpl, m)
	})
	mm("__copy__", func(r *Runtime, m *sreM, args []Value, kwn []string, kwv []Value) (Value, error) { return m.obj, nil })
	mm("__deepcopy__", func(r *Runtime, m *sreM, args []Value, kwn []string, kwv []Value) (Value, error) { return m.obj, nil })
	mm("__repr__", func(r *Runtime, m *sreM, args []Value, kwn []string, kwv []Value) (Value, error) {
		g0, err := r.sreMatchSlice(m, 0, None)
		if err != nil {
			return Value{}, err
		}
		rp, err := r.toRepr(g0)
		if err != nil {
			return Value{}, err
		}
		if rs := []rune(rp); len(rs) > 50 {
			rp = string(rs[:50])
		}
		return r.newStr(fmt.Sprintf("<%s object; span=(%d, %d), match=%s>", "re.Match", m.mark(0), m.mark(1), rp))
	})
	mp := func(name string, f func(r *Runtime, m *sreM) (Value, error)) {
		prop("Match", name, func(r *Runtime, self Value) (Value, error) {
			m, err := r.sreMatch(self)
			if err != nil {
				return Value{}, err
			}
			defer r.sreMDone(m)
			return f(r, m)
		})
	}
	mp("string", func(r *Runtime, m *sreM) (Value, error) { return m.at(smString), nil })
	mp("re", func(r *Runtime, m *sreM) (Value, error) { return m.at(smPattern), nil })
	mp("pos", func(r *Runtime, m *sreM) (Value, error) { return m.at(smPos), nil })
	mp("endpos", func(r *Runtime, m *sreM) (Value, error) { return m.at(smEndpos), nil })
	mp("lastindex", func(r *Runtime, m *sreM) (Value, error) {
		if li := int64(m.at(smLastindex).Payload); li >= 0 {
			return Int(li), nil
		}
		return None, nil
	})
	mp("lastgroup", func(r *Runtime, m *sreM) (Value, error) {
		li := int64(m.at(smLastindex).Payload)
		if ig := m.pattern.indexgroup; ig.Kind == model.KTuple && li >= 0 && li < int64(r.tupleLen(mem.Ref(ig.Payload))) {
			return r.tupleAt(mem.Ref(ig.Payload), int(li)), nil
		}
		return None, nil
	})
	mp("regs", func(r *Runtime, m *sreM) (Value, error) {
		if m.at(smRegs).Kind != model.KNone {
			return m.at(smRegs), nil
		}
		pairs := make([]Value, m.groups())
		for i := range pairs {
			p, err := r.newTuple([]Value{Int(m.mark(2 * i)), Int(m.mark(2*i + 1))})
			if err != nil {
				return Value{}, err
			}
			pairs[i] = r.held(p)
		}
		regs, err := r.newTuple(pairs)
		if err != nil {
			return Value{}, err
		}
		r.hold(regs)
		st := r.tupleItems(Value{Kind: model.KTuple, Payload: uint64(m.st)})
		st[smRegs] = regs
		return regs, r.sreSetState(m.obj, pkSreMatch, st)
	})
}

// r0Args parses keyword-or-positional arguments by name.
func r0Args(out []Value, fn string, args []Value, kwn []string, kwv []Value, names ...string) error {
	if len(args) > len(names) {
		return raise("TypeError", "%s() takes at most %d argument%s (%d given)", fn, len(names), map[bool]string{true: "", false: "s"}[len(names) == 1], len(args))
	}
	copy(out, args)
	for i, k := range kwn {
		j := indexOf(names, k)
		if j < 0 {
			return raise("TypeError", "%s() got an unexpected keyword argument '%s'", fn, k)
		}
		out[j] = kwv[i]
	}
	return nil
}

func sreScannerInit() {
	step := func(name string, search bool) {
		sreScannerMembers = append(sreScannerMembers, member{name, methodFn(name, func(r *Runtime, args []Value) (Value, error) {
			if err := arity(name, args[1:], 0, 0); err != nil {
				return Value{}, err
			}
			self := args[0]
			st, err := r.sreState(self, pkSreScanner, "_sre.SRE_Scanner")
			if err != nil {
				return Value{}, err
			}
			if st[6].Payload != 0 {
				return Value{}, raise("ValueError", "regular expression scanner already executing")
			}
			if st[2].Kind == model.KNone {
				return None, nil
			}
			p, err := r.srePattern(st[0])
			if err != nil {
				return Value{}, err
			}
			t, err := r.sreGetText(st[1])
			if err != nil {
				return Value{}, err
			}
			x, err := r.sreNewRun(p, t, int(int64(st[2].Payload)), int(int64(st[3].Payload)))
			if err != nil {
				return Value{}, err
			}
			defer r.sreDone(x)
			x.setMustAdvance(st[5].Payload != 0)
			st[6] = Bool(true)
			if err := r.sreSetState(self, pkSreScanner, st); err != nil {
				return Value{}, err
			}
			var status int
			if search {
				status, err = x.search(p.code)
			} else {
				status, err = x.match(p.code, false)
			}
			st[6] = Bool(false)
			if err != nil {
				if serr := r.sreSetState(self, pkSreScanner, st); serr != nil {
					return Value{}, serr
				}
				return Value{}, r.sreErr(err)
			}
			m, err := r.sreNewMatch(p, x, st[1], int(int64(st[4].Payload)), int(int64(st[3].Payload)), status)
			if err != nil {
				return Value{}, err
			}
			if status == 0 {
				st[2] = None
			} else {
				st[5] = Bool(x.ptr() == x.start())
				st[2] = Int(int64(x.ptr()))
			}
			return m, r.sreSetState(self, pkSreScanner, st)
		})})
	}
	step("match", false)
	step("search", true)
	sreProps["SRE_Scanner"] = append(sreProps["SRE_Scanner"], struct {
		name string
		id   int
	}{"pattern", methodFn("pattern", func(r *Runtime, args []Value) (Value, error) {
		st, err := r.sreState(args[0], pkSreScanner, "_sre.SRE_Scanner")
		if err != nil {
			return Value{}, err
		}
		return st[0], nil
	})})
}

// sreTemplate is _sre.template(pattern, template): template is [literal, group, literal, ...].
func (r *Runtime) sreTemplate(t Value) (Value, error) {
	if t.Kind != model.KList {
		return Value{}, raise("TypeError", "template() argument 2 must be list, not %s", r.typeName(t))
	}
	items, err := r.items(t)
	if err != nil {
		return Value{}, err
	}
	if len(items)%2 == 0 {
		return Value{}, raise("TypeError", "invalid template")
	}
	st := []Value{items[0]}
	for i := 1; i < len(items); i += 2 {
		idx, err := r.indexOf(items[i])
		if err != nil {
			return Value{}, err
		}
		if idx < 0 {
			return Value{}, raise("TypeError", "invalid template")
		}
		lit := items[i+1]
		if lit.Kind == value.KindString && r.m.ReadString(mem.Ref(lit.Payload)) == "" || lit.Kind == model.KBytes && r.bytesOf(lit) == "" {
			lit = None
		}
		st = append(st, Int(idx), lit)
	}
	cls, err := r.sreClass("SRE_Template")
	if err != nil {
		return Value{}, err
	}
	obj, err := r.newObject(cls)
	if err != nil {
		return Value{}, err
	}
	r.hold(obj)
	return obj, r.sreSetState(obj, pkSreTemplate, st)
}

// sreCompileTemplate is compile_template: re._compile_template(pattern, repl), which must make a
// template; an unhashable str or bytes-like repl is tried again as plain str or bytes.
func (r *Runtime) sreCompileTemplate(p *srePat, repl Value) ([]Value, error) {
	re, err := r.importModule("re")
	if err != nil {
		return nil, err
	}
	fn, err := r.getAttr(re, "_compile_template")
	if err != nil {
		return nil, err
	}
	res, err := r.call(fn, []Value{p.obj, repl})
	if err != nil && r.errIs(err, "TypeError") {
		var plain Value
		switch {
		case repl.Kind == model.KObj && r.isSubclass(r.classOf(repl), typeValue(tyStr)):
			plain, err = r.call(typeValue(tyStr), []Value{repl})
		case isBytesLike(repl) && repl.Kind != model.KBytes || repl.Kind == model.KMemView || r.isBuffer(repl):
			plain, err = r.call(typeValue(tyBytes), []Value{repl})
		}
		if plain.Kind == 0 {
			return nil, err
		}
		if err != nil {
			return nil, err
		}
		res, err = r.call(fn, []Value{p.obj, plain})
	}
	if err != nil {
		return nil, err
	}
	st, serr := r.sreState(res, pkSreTemplate, "_sre.SRE_Template")
	if serr != nil {
		return nil, raise("RuntimeError", "the result of compiling a replacement string is %s", r.typeName(res))
	}
	return st, nil
}

// sreExpand is expand_template: the literal and each group's text (an unmatched one adds nothing).
func (r *Runtime) sreExpand(t []Value, m *sreM) (Value, error) {
	if len(t) == 1 {
		return t[0], nil
	}
	parts := []Value{t[0]}
	for i := 1; i < len(t); i += 2 {
		idx := int(int64(t[i].Payload))
		if idx >= m.groups() {
			return Value{}, raise("IndexError", "no such group")
		}
		v, err := r.sreMatchSlice(m, idx, None)
		if err != nil {
			return Value{}, err
		}
		if v.Kind != model.KNone {
			parts = append(parts, r.held(v))
		}
		if t[i+1].Kind != model.KNone {
			parts = append(parts, t[i+1])
		}
	}
	return r.sreJoin(t[0].Kind != value.KindString, parts)
}

// sreJoin joins str or bytes pieces as str.join and bytes.join do.
func (r *Runtime) sreJoin(isBytes bool, parts []Value) (Value, error) {
	l, err := r.newList(parts)
	if err != nil {
		return Value{}, err
	}
	r.hold(l)
	var empty Value
	if isBytes {
		empty, err = r.newBytes("")
	} else {
		empty, err = r.newStr("")
	}
	if err != nil {
		return Value{}, err
	}
	return r.callMethod(empty, "join", l)
}

// sreSubx is pattern_subx: sub and subn.
func (r *Runtime) sreSubx(p *srePat, repl, string Value, count int, subn bool) (Value, error) {
	const (
		literal = iota
		template
		callable
	)
	kind := literal
	filter := repl
	var tmpl []Value
	if r.isCallable(repl) {
		kind = callable
	} else {
		lit := false
		if t, err := r.sreGetText(repl); err == nil {
			lit = true
			for _, c := range t.b {
				if c == '\\' {
					lit = false
				}
			}
			for _, c := range t.rs {
				if c == '\\' {
					lit = false
				}
			}
		}
		if !lit {
			var err error
			if tmpl, err = r.sreCompileTemplate(p, repl); err != nil {
				return Value{}, err
			}
			if len(tmpl) == 1 {
				filter = tmpl[0]
			} else {
				kind = template
			}
		}
	}
	t, err := r.sreGetText(string)
	if err != nil {
		return Value{}, err
	}
	x, err := r.sreNewRun(p, t, 0, t.n)
	if err != nil {
		return Value{}, err
	}
	defer r.sreDone(x)
	var parts []Value
	n, i := 0, 0
	for count == 0 || n < count {
		x.prepare()
		st, err := x.search(p.code)
		if err != nil {
			return Value{}, r.sreErr(err)
		}
		if st == 0 {
			break
		}
		b, e := x.start(), x.ptr()
		if i < b {
			item, err := r.sreSlice(string, t, i, b)
			if err != nil {
				return Value{}, err
			}
			parts = append(parts, r.held(item))
		}
		item := filter
		if kind != literal {
			mv, err := r.sreNewMatch(p, x, string, 0, t.n, 1)
			if err != nil {
				return Value{}, err
			}
			if kind == template {
				m, err := r.sreMatch(mv)
				if err != nil {
					return Value{}, err
				}
				item, err = r.sreExpand(tmpl, m)
				r.sreMDone(m)
			} else {
				item, err = r.call(filter, []Value{mv})
			}
			if err != nil {
				return Value{}, err
			}
		}
		if item.Kind != model.KNone {
			parts = append(parts, r.held(item))
		}
		i = e
		n++
		x.setMustAdvance(x.ptr() == x.start())
		x.setStart(x.ptr())
	}
	if i < t.n {
		item, err := r.sreSlice(string, t, i, t.n)
		if err != nil {
			return Value{}, err
		}
		parts = append(parts, r.held(item))
	}
	var res Value
	if len(parts) == 0 {
		res, err = r.sreSlice(string, t, 0, 0)
	} else {
		res, err = r.sreJoin(t.isBytes, parts)
	}
	if err != nil {
		return Value{}, err
	}
	if subn {
		r.hold(res)
		return r.newTuple([]Value{res, Int(int64(n))})
	}
	return res, nil
}
