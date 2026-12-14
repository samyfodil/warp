package runtime

import (
	"github.com/samyfodil/warp/internal/regexp2"
	"github.com/samyfodil/warp/internal/value"
)

// RegExp's legacy static properties, as V8 has them: input, lastMatch, lastParen, leftContext,
// rightContext, their aliases $_, $&, $+, $` and $', and $1 to $9, accessors on the RegExp
// constructor over the last match a regexp builtin made in the realm. input alone can be set.
//
// A match notes only how to find itself again (reLastMatch): the program, the subject, and the rune it
// starts at or was searched for from. The first read of one of the properties after it runs that
// search once more and keeps what all of them read (reLegacyMatch).

// reLastMatch is the realm's last match: prog matched the subject (text, else the String val) with
// flag bits, starting at UTF-16 unit start when anchored, else found by a search from there. A nil
// prog means no match yet. input is RegExp.input when set since the match (inputSet); found is what
// the properties read, once found again.
type reLastMatch struct {
	prog     *regexp2.Regexp
	text     string
	val      value.Value
	bits     uint32
	anchored bool
	inputSet bool
	start    int
	input    string
	found    *reLegacyMatch
}

// reLegacyMatch is what the legacy properties read of a match: the subject, the match, the text
// before and after it, its last group and its first nine ("" for a group that did not take part).
type reLegacyMatch struct {
	input, match, left, right, lastParen string
	groups                               [9]string
}

// reMatched notes a match of prog (flag bits) over sub, starting at UTF-16 unit start when anchored,
// else found by a search from there.
func (vm *VM) reMatched(prog *regexp2.Regexp, bits uint32, sub *reSubject, start int, anchored bool) {
	vm.reDropNative()
	if r := vm.reLast; r != nil {
		*r = reLastMatch{prog: prog, text: sub.bytes, val: value.Undefined, bits: bits, start: start, anchored: anchored}
	}
}

// reMatchedString is reMatched for a subject held only as the String s.
func (vm *VM) reMatchedString(prog *regexp2.Regexp, bits uint32, s value.Value, start int, anchored bool) {
	vm.reDropNative()
	if r := vm.reLast; r != nil {
		*r = reLastMatch{prog: prog, val: s, bits: bits, start: start, anchored: anchored}
	}
}

// reLegacy is what the legacy properties read of the realm's last match, found again on the first
// read after it; nil before any match.
func (vm *VM) reLegacy() (*reLegacyMatch, error) {
	vm.reTakeNative()
	r := vm.reLast
	if r == nil || r.prog == nil {
		return nil, nil
	}
	if r.found != nil {
		return r.found, nil
	}
	text := r.text
	if r.val.IsString() {
		var err error
		if text, err = vm.reCopy(r.val.Ref()); err != nil {
			return nil, err
		}
	}
	sub, err := vm.newSubject(value.Undefined, text)
	if err != nil {
		return nil, err
	}
	defer vm.reSubjDone(sub)
	in, err := vm.reInputOf(sub, r.bits)
	if err != nil {
		return nil, err
	}
	m, rerr := r.prog.FindSubject(&in.subj, in.runeAt(r.start), r.anchored)
	if err := vm.reErr(rerr); err != nil {
		return nil, err
	}
	found := &reLegacyMatch{input: text}
	if m != nil {
		start, end := in.unit(m.Index), in.unit(m.Index+m.Length)
		found.match, found.left, found.right = sub.substring(start, end), sub.substring(0, start), sub.substring(end, len(sub.units))
		group := func(i int) string {
			if g := m.GroupByNumber(i); g != nil && len(g.Captures) != 0 {
				return sub.substring(in.unit(g.Index), in.unit(g.Index+g.Length))
			}
			return ""
		}
		n := m.GroupCount()
		if n > 1 {
			found.lastParen = group(n - 1)
		}
		for i := 1; i < n && i <= len(found.groups); i++ {
			found.groups[i-1] = group(i)
		}
	}
	r.found = found
	return found, nil
}

// reLegacyGetter is the getter of a legacy property, which reads part of the last match.
func reLegacyGetter(part func(*reLegacyMatch) string) HostFunc {
	return func(vm *VM, _ value.Value, _ []value.Value) (value.Value, error) {
		m, err := vm.reLegacy()
		if err != nil {
			return value.Undefined, err
		}
		s := ""
		if m != nil {
			s = part(m)
		}
		return vm.AllocString(s)
	}
}

// hostRegExpInputGet is the getter of RegExp.input and RegExp.$_: what was set, else the last
// match's subject.
func hostRegExpInputGet(vm *VM, _ value.Value, _ []value.Value) (value.Value, error) {
	vm.reTakeNative()
	if r := vm.reLast; r != nil && r.inputSet {
		return vm.AllocString(r.input)
	}
	m, err := vm.reLegacy()
	if err != nil || m == nil {
		return vm.AllocString("")
	}
	return vm.AllocString(m.input)
}

// hostRegExpInputSet is the setter of RegExp.input and RegExp.$_: ToString of the value, which the
// next match replaces.
func hostRegExpInputSet(vm *VM, _ value.Value, args []value.Value) (value.Value, error) {
	v := value.Undefined
	if len(args) > 0 {
		v = args[0]
	}
	s, err := vm.toStringErr(v)
	if err != nil {
		return value.Undefined, err
	}
	vm.reTakeNative()
	if r := vm.reLast; r != nil {
		r.input, r.inputSet = s, true
	}
	return value.Undefined, nil
}

// hostRegExpLegacyNoSet is the setter of every other legacy property, which changes nothing.
func hostRegExpLegacyNoSet(*VM, value.Value, []value.Value) (value.Value, error) {
	return value.Undefined, nil
}

// installRegExpLegacy gives the realm its last-match record and defines the legacy properties on the
// RegExp constructor, in V8's order, each with a getter and a setter of its own.
func (vm *VM) installRegExpLegacy(ctor value.Value) error {
	vm.reLast = &reLastMatch{}
	type prop struct {
		names [2]string
		get   HostFunc
	}
	props := []prop{
		{[2]string{"input", "$_"}, nil},
		{[2]string{"lastMatch", "$&"}, reLegacyGetter(func(m *reLegacyMatch) string { return m.match })},
		{[2]string{"lastParen", "$+"}, reLegacyGetter(func(m *reLegacyMatch) string { return m.lastParen })},
		{[2]string{"leftContext", "$`"}, reLegacyGetter(func(m *reLegacyMatch) string { return m.left })},
		{[2]string{"rightContext", "$'"}, reLegacyGetter(func(m *reLegacyMatch) string { return m.right })},
	}
	for i := range 9 {
		props = append(props, prop{[2]string{"$" + string(rune('1'+i)), ""}, reLegacyGetter(func(m *reLegacyMatch) string { return m.groups[i] })})
	}
	for _, p := range props {
		for _, name := range p.names {
			if name == "" {
				continue
			}
			get, set := p.get, HostFunc(hostRegExpLegacyNoSet)
			if p.get == nil {
				get, set = hostRegExpInputGet, hostRegExpInputSet
			}
			if err := vm.defineLegacyAccessor(ctor.Ref(), name, get, set); err != nil {
				return err
			}
		}
	}
	return nil
}

// defineLegacyAccessor defines the configurable, non-enumerable accessor name on obj, its getter
// "get name" and setter "set name" new functions.
func (vm *VM) defineLegacyAccessor(obj uint32, name string, get, set HostFunc) error {
	fns := [2]value.Value{}
	for i, half := range [2]struct {
		fn     HostFunc
		prefix string
		length float64
	}{{get, "get ", 0}, {set, "set ", 1}} {
		f, err := vm.DefineHostFunc(half.fn)
		if err != nil {
			return err
		}
		if err := vm.setFuncName(f.Ref(), half.prefix+name); err != nil {
			return err
		}
		if err := vm.setFuncLength(f.Ref(), half.length); err != nil {
			return err
		}
		vm.markNonConstructor(f)
		fns[i] = f
	}
	key, err := vm.internPropKey(name)
	if err != nil {
		return err
	}
	return vm.defineAccessor(obj, key, fns[0], fns[1], value.PropConfigurable)
}
