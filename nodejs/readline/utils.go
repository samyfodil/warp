package readline

import (
	"math"
	"regexp"
	"strconv"

	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/goutil"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
)

func init() { builtin.RegisterInternal("internal/readline/utils", loadUtils) }

const (
	kEscape                  = "\x1b"
	kUTF16SurrogateThreshold = 0x10000
)

// utilsState is internal/readline/utils': its functions and the generator objects of emitKeys.
type utilsState struct {
	f                                               *goutil.Frames
	kSubstringSearch                                js.Value
	csi, charLengthLeft, charLengthAt, commonPrefix js.Value
	emitKeys                                        js.Value
	genBrand, emitKeysProto                         js.Value
	reAlnum, reUpper                                js.Value // /^[0-9A-Za-z]$/ and /^[A-Z]$/
}

func loadUtils(r *js.Runtime, module js.Value) error {
	l, err := libOf(r)
	if err != nil {
		return err
	}
	u := &utilsState{f: goutil.NewFrames(r, utilsScript)}
	l.u = u
	v, err := r.NewSymbol("kSubstringSearch")
	if err := keep(&u.kSubstringSearch, v, err); err != nil {
		return err
	}
	for _, f := range []struct {
		dst    *js.Value
		name   string
		length int
		fn     js.Func
	}{
		{&u.csi, "CSI", 1, l.csiFn},
		{&u.charLengthLeft, "charLengthLeft", 2, l.charLengthLeftFn},
		{&u.charLengthAt, "charLengthAt", 2, l.charLengthAtFn},
		{&u.commonPrefix, "commonPrefix", 1, l.commonPrefixFn},
	} {
		v, err := l.Function(f.name, f.length, f.fn)
		if err := keep(f.dst, v, err); err != nil {
			return err
		}
	}
	for _, p := range [][2]string{
		{"kEscape", kEscape}, {"kClearToLineBeginning", clearToLineBeginning}, {"kClearToLineEnd", clearToLineEnd},
		{"kClearLine", clearLine}, {"kClearScreenDown", clearScreenDown},
	} {
		if err := l.Set(u.csi, p[0], l.Key(p[1])); err != nil {
			return err
		}
	}
	if err := l.defineEmitKeys(); err != nil {
		return err
	}
	for _, re := range []struct {
		dst    *js.Value
		source string
	}{{&u.reAlnum, "^[0-9A-Za-z]$"}, {&u.reUpper, "^[A-Z]$"}} {
		v, err := r.RegExpLiteral(re.source, "")
		if err := keep(re.dst, v, err); err != nil {
			return err
		}
	}
	exports, err := r.NewObject()
	if err != nil {
		return err
	}
	for _, e := range []struct {
		name string
		v    js.Value
	}{
		{"charLengthAt", u.charLengthAt}, {"charLengthLeft", u.charLengthLeft}, {"commonPrefix", u.commonPrefix},
		{"emitKeys", u.emitKeys}, {"kSubstringSearch", u.kSubstringSearch}, {"CSI", u.csi},
	} {
		if err := l.Define(exports, e.name, e.v); err != nil {
			return err
		}
	}
	return module.Set("exports", exports)
}

// add is a + b, the operator: two strings join lazily.
func (l *rlLib) add(a, b js.Value) (js.Value, error) {
	if a.IsString() && b.IsString() {
		return l.R.Concat(a, b)
	}
	return goutil.Add(l.R, a, b)
}

// csiFn is CSI(strings, ...args), the tag of a template whose escape starts with kEscape and [.
func (l *rlLib) csiFn(c js.FunctionCall) (ret js.Value, err error) {
	u := l.u
	strs := c.Argument(0)
	var args []js.Value
	if len(c.Arguments) > 1 {
		args = c.Arguments[1:]
	}
	ret = l.Key(kEscape + "[")
	return ret, u.f.Method("CSI", 20, 31, c.This, u.csi, func() error {
		for n := 0; ; n++ {
			u.f.At("CSI", 20, 31)
			length, err := l.Get(strs, "length")
			if err != nil {
				return err
			}
			u.f.At("CSI", 20, 21)
			if more, err := l.R.LessThan(l.R.Number(float64(n)), length); err != nil || !more {
				return err
			}
			u.f.At("CSI", 21, 19)
			piece, err := goutil.Get(l.R, strs, l.R.Number(float64(n)))
			if err != nil {
				return err
			}
			if ret, err = l.add(ret, piece); err != nil {
				return err
			}
			if n < len(args) {
				u.f.At("CSI", 23, 18)
				if ret, err = l.add(ret, args[n]); err != nil {
					return err
				}
			}
		}
	})
}

// wide is StringPrototypeCodePointAt(str, pos) >= kUTF16SurrogateThreshold, the primordial called at
// the frame's place.
func (l *rlLib) wide(str, pos js.Value) (bool, error) {
	cp, err := l.R.Call(l.codePointAt, js.Value{}, str, pos)
	if err != nil || !cp.IsNumber() {
		return false, err
	}
	f, err := cp.ToNumber()
	return f >= kUTF16SurrogateThreshold, err
}

// charLengthLeftFn is charLengthLeft(str, i): how many UTF-16 units the character before i takes.
func (l *rlLib) charLengthLeftFn(c js.FunctionCall) (out js.Value, err error) {
	n, err := l.charLengthLeftOf(c.This, c.Argument(0), c.Argument(1))
	return l.R.Number(float64(n)), err
}

func (l *rlLib) charLengthLeftOf(this, str, i js.Value) (n int, err error) {
	u, r := l.u, l.R
	const name = "charLengthLeft"
	return n, u.f.Method(name, 39, 9, this, u.charLengthLeft, func() error {
		if le, err := r.LessThanOrEqual(i, r.Number(0)); err != nil || le {
			return err
		}
		u.f.At(name, 41, 10)
		gt, err := r.GreaterThan(i, r.Number(1))
		if err != nil {
			return err
		}
		if gt {
			u.f.At(name, 42, 41)
			pos, err := goutil.Sub(r, i, r.Number(2))
			if err != nil {
				return err
			}
			u.f.At(name, 42, 7)
			if w, err := l.wide(str, pos); err != nil || w {
				n = 2
				return err
			}
		}
		u.f.At(name, 43, 41)
		pos, err := goutil.Sub(r, i, r.Number(1))
		if err != nil {
			return err
		}
		u.f.At(name, 43, 7)
		w, err := l.wide(str, pos)
		if n = 1; w {
			n = 2
		}
		return err
	})
}

// charLengthAtFn is charLengthAt(str, i): how many UTF-16 units the character at i takes, 1 past the
// end.
func (l *rlLib) charLengthAtFn(c js.FunctionCall) (js.Value, error) {
	n, err := l.charLengthAtOf(c.This, c.Argument(0), c.Argument(1))
	return l.R.Number(float64(n)), err
}

func (l *rlLib) charLengthAtOf(this, str, i js.Value) (n int, err error) {
	u, r := l.u, l.R
	const name = "charLengthAt"
	n = 1
	return n, u.f.Method(name, 50, 11, this, u.charLengthAt, func() error {
		length, err := l.Get(str, "length")
		if err != nil {
			return err
		}
		u.f.At(name, 50, 18)
		if past, err := r.LessThanOrEqual(length, i); err != nil || past {
			return err
		}
		u.f.At(name, 55, 10)
		w, err := l.wide(str, i)
		if w {
			n = 2
		}
		return err
	})
}

// commonPrefixFn is commonPrefix(strings): the longest prefix of the least and greatest of strings in
// toSorted's order.
func (l *rlLib) commonPrefixFn(c js.FunctionCall) (out js.Value, err error) {
	u, r := l.u, l.R
	strs := c.Argument(0)
	const name = "commonPrefix"
	return out, u.f.Method(name, 381, 15, c.This, u.commonPrefix, func() error {
		length, err := l.Get(strs, "length")
		if err != nil {
			return err
		}
		if length.IsNumber() && length.StrictEquals(r.Number(0)) {
			out = l.Key("")
			return nil
		}
		u.f.At(name, 384, 15)
		if length, err = l.Get(strs, "length"); err != nil {
			return err
		}
		if length.IsNumber() && length.StrictEquals(r.Number(1)) {
			u.f.At(name, 386, 19)
			out, err = strs.GetIndex(0)
			return err
		}
		u.f.At(name, 387, 18)
		sorted, err := r.Call(l.toSorted, js.Value{}, strs)
		if err != nil {
			return err
		}
		min, err := sorted.GetIndex(0)
		if err != nil {
			return err
		}
		n, err := sorted.Length()
		if err != nil {
			return err
		}
		max, err := sorted.GetIndex(n - 1)
		if err != nil {
			return err
		}
		out = min
		for i := 0; ; i++ {
			u.f.At(name, 390, 27)
			minLength, err := l.Get(min, "length")
			if err != nil {
				return err
			}
			u.f.At(name, 390, 21)
			if more, err := r.LessThan(r.Number(float64(i)), minLength); err != nil || !more {
				return err
			}
			idx := r.Number(float64(i))
			u.f.At(name, 391, 12)
			a, err := goutil.Get(r, min, idx)
			if err != nil {
				return err
			}
			u.f.At(name, 391, 23)
			b, err := goutil.Get(r, max, idx)
			if err != nil {
				return err
			}
			if !a.StrictEquals(b) {
				u.f.At(name, 392, 14)
				out, err = r.Call(l.slice, js.Value{}, min, r.Number(0), idx)
				return err
			}
		}
	})
}

// emitKeys is a generator function node's lib writes in JS, which a Go machine stands for here: its
// generator objects are of prototype emitKeys.prototype, which inherits next, return and throw from
// an object standing for %GeneratorPrototype% as an intrinsic generator's methods do, and that from
// %GeneratorPrototype% itself. The methods take only emitKeys' objects: %GeneratorPrototype%'s own
// methods refuse them, as ours refuse the generators of a script's generator functions.

// A generator's internal fields.
const (
	gBrand = iota
	gState
	gPhase // the yield it is suspended at
	gThis
	gStream
	gCh
	gS
	gEscaped
	gKey
	gCode
	gModifier
	gCmdStart
	gFields
)

// A generator's state.
const (
	genStart = iota
	genSuspended
	genRunning
	genDone
)

// The yields of emitKeys' body, by the line of node's file each is on.
const (
	yTop  = iota // 87: let ch = yield
	yEsc1        // 100
	yEsc2        // 103
	yO1          // 115
	yO2          // 119
	yB1          // 128
	yB2          // 134
	yD1          // 170
	yD2          // 173
	yD3          // 176
	ySemi        // 183
	yMod         // 186: s += yield
)

const (
	reqNext = iota
	reqReturn
	reqThrow
)

func (l *rlLib) defineEmitKeys() error {
	r, u := l.R, l.u
	f, err := r.NewScopedMethod("emitKeys", 1, l.emitKeysFn)
	if err := keep(&u.emitKeys, f, err); err != nil {
		return err
	}
	genFuncProto, err := r.Intrinsic("GeneratorFunctionPrototype")
	if err != nil {
		return err
	}
	if err := f.SetPrototype(genFuncProto); err != nil {
		return err
	}
	genProtoIntrinsic, err := r.Intrinsic("GeneratorPrototype")
	if err != nil {
		return err
	}
	genProto, err := r.NewObjectWithPrototype(genProtoIntrinsic)
	if err != nil {
		return err
	}
	for i, name := range []string{"next", "return", "throw"} {
		kind, site := i, r.FrameSite(name, "", 0, 0)
		m, err := r.NewLentMethod(name, 1, func(c js.FunctionCall) (out js.Value, err error) {
			return out, r.InFrame(site, c.This, func() (err error) {
				out, err = l.genRequest(c.This, kind, name, c.Argument(0))
				return err
			})
		})
		if err != nil {
			return err
		}
		if err := genProto.DefineDataProperty(name, m, true, false, true); err != nil {
			return err
		}
	}
	proto, err := r.NewObjectWithPrototype(genProto)
	if err != nil {
		return err
	}
	if err := r.SetClassName(proto, "emitKeys"); err != nil {
		return err
	}
	u.emitKeysProto = proto.Keep()
	if err := f.DefineDataProperty("prototype", proto, true, false, false); err != nil {
		return err
	}
	brand, err := r.NewObject()
	return keep(&u.genBrand, brand, err)
}

// emitKeysFn is emitKeys(stream): a generator suspended at its start.
func (l *rlLib) emitKeysFn(c js.FunctionCall) (js.Value, error) {
	r, u := l.R, l.u
	g, err := r.NewObjectWithPrototype(u.emitKeysProto)
	if err != nil {
		return js.Value{}, err
	}
	if err := g.SetInternalFieldCount(gFields); err != nil {
		return js.Value{}, err
	}
	if err := setFields(g, gBrand, u.genBrand, gThis, c.This, gStream, c.Argument(0)); err != nil {
		return js.Value{}, err
	}
	return g, g.SetInternalFieldNumber(gState, genStart)
}

// setFields sets g's internal fields, indexes and values in pairs.
func setFields(g js.Value, kv ...any) error {
	for i := 0; i < len(kv); i += 2 {
		if err := g.SetInternalField(kv[i].(int), kv[i+1].(js.Value)); err != nil {
			return err
		}
	}
	return nil
}

func field(g js.Value, i int) js.Value {
	v, _ := g.GetInternalField(i)
	return v
}

func intField(g js.Value, i int) int {
	f, _ := g.GetInternalFieldNumber(i)
	return int(f)
}

// genRequest is %GeneratorPrototype%'s next, return or throw on g with v.
func (l *rlLib) genRequest(g js.Value, kind int, name string, v js.Value) (js.Value, error) {
	r := l.R
	if !g.IsObject() || g.InternalFieldCount() != gFields || !field(g, gBrand).StrictEquals(l.u.genBrand) {
		return js.Value{}, r.ThrowTypeError("Method [Generator].prototype.%s called on incompatible receiver %s", name, r.NoSideEffectsToString(g))
	}
	state := intField(g, gState)
	if state == genRunning {
		return js.Value{}, r.ThrowTypeError("Generator is already running")
	}
	switch kind {
	case reqReturn:
		g.SetInternalFieldNumber(gState, genDone)
		return r.NewIterResult(v, true)
	case reqThrow:
		g.SetInternalFieldNumber(gState, genDone)
		return js.Value{}, r.Throw(v)
	}
	switch state {
	case genDone:
		return r.NewIterResult(js.Value{}, true)
	case genStart:
		g.SetInternalFieldNumber(gPhase, yTop)
	default:
		g.SetInternalFieldNumber(gState, genRunning)
		if err := l.emitKeysBody(g, v); err != nil {
			g.SetInternalFieldNumber(gState, genDone)
			return js.Value{}, err
		}
	}
	g.SetInternalFieldNumber(gState, genSuspended)
	return r.NewIterResult(js.Value{}, false)
}

// The escape sequences' codes as emitKeys names them, and the modifiers some imply.
var keyNames = map[string]struct {
	name        string
	shift, ctrl bool
}{
	"[P": {name: "f1"}, "[Q": {name: "f2"}, "[R": {name: "f3"}, "[S": {name: "f4"},
	"OP": {name: "f1"}, "OQ": {name: "f2"}, "OR": {name: "f3"}, "OS": {name: "f4"},
	"[11~": {name: "f1"}, "[12~": {name: "f2"}, "[13~": {name: "f3"}, "[14~": {name: "f4"},
	"[200~": {name: "paste-start"}, "[201~": {name: "paste-end"},
	"[[A": {name: "f1"}, "[[B": {name: "f2"}, "[[C": {name: "f3"}, "[[D": {name: "f4"}, "[[E": {name: "f5"},
	"[15~": {name: "f5"}, "[17~": {name: "f6"}, "[18~": {name: "f7"}, "[19~": {name: "f8"},
	"[20~": {name: "f9"}, "[21~": {name: "f10"}, "[23~": {name: "f11"}, "[24~": {name: "f12"},
	"[A": {name: "up"}, "[B": {name: "down"}, "[C": {name: "right"}, "[D": {name: "left"},
	"[E": {name: "clear"}, "[F": {name: "end"}, "[H": {name: "home"},
	"OA": {name: "up"}, "OB": {name: "down"}, "OC": {name: "right"}, "OD": {name: "left"},
	"OE": {name: "clear"}, "OF": {name: "end"}, "OH": {name: "home"},
	"[1~": {name: "home"}, "[2~": {name: "insert"}, "[3~": {name: "delete"}, "[4~": {name: "end"},
	"[5~": {name: "pageup"}, "[6~": {name: "pagedown"},
	"[[5~": {name: "pageup"}, "[[6~": {name: "pagedown"},
	"[7~": {name: "home"}, "[8~": {name: "end"},
	"[a": {name: "up", shift: true}, "[b": {name: "down", shift: true}, "[c": {name: "right", shift: true},
	"[d": {name: "left", shift: true}, "[e": {name: "clear", shift: true},
	"[2$": {name: "insert", shift: true}, "[3$": {name: "delete", shift: true}, "[5$": {name: "pageup", shift: true},
	"[6$": {name: "pagedown", shift: true}, "[7$": {name: "home", shift: true}, "[8$": {name: "end", shift: true},
	"Oa": {name: "up", ctrl: true}, "Ob": {name: "down", ctrl: true}, "Oc": {name: "right", ctrl: true},
	"Od": {name: "left", ctrl: true}, "Oe": {name: "clear", ctrl: true},
	"[2^": {name: "insert", ctrl: true}, "[3^": {name: "delete", ctrl: true}, "[5^": {name: "pageup", ctrl: true},
	"[6^": {name: "pagedown", ctrl: true}, "[7^": {name: "home", ctrl: true}, "[8^": {name: "end", ctrl: true},
	"[Z": {name: "tab", shift: true},
}

var (
	reNumChar = regexp.MustCompile(`^(?:(\d\d?)(?:;(\d))?([~^$])|(\d{3}~))$`)
	reLetter  = regexp.MustCompile(`^((\d;)?(\d))?([A-Za-z])$`)
)

// emitter is emitKeys' running body: its locals, which live in its generator's fields between yields.
type emitter struct {
	l                *rlLib
	g, this, stream  js.Value
	ch, s, key, code js.Value
	escaped          bool
	modifier         int
	cmdStart         int64
}

func (e *emitter) at(line, col int) { e.l.u.f.At("emitKeys", line, col) }

// addCh is s += (ch = v) at line:col.
func (e *emitter) addCh(v js.Value, line, col int) (err error) {
	e.ch = v
	e.at(line, col)
	e.s, err = e.l.add(e.s, v)
	return err
}

// digit is ch >= '0' && ch <= '9', the comparisons at line:col1 and line:col2.
func (e *emitter) digit(line, col1, col2 int) (bool, error) {
	r := e.l.R
	e.at(line, col1)
	ge, err := r.GreaterThanOrEqual(e.ch, e.l.Key("0"))
	if err != nil || !ge {
		return false, err
	}
	e.at(line, col2)
	return r.LessThanOrEqual(e.ch, e.l.Key("9"))
}

func (e *emitter) is(s string) bool { return e.ch.IsString() && e.ch.StrictEquals(e.l.Key(s)) }

// emitKeysBody runs emitKeys from the yield its generator g is suspended at, which v resumes, to its
// next yield.
func (l *rlLib) emitKeysBody(g, v js.Value) error {
	e := &emitter{
		l: l, g: g, this: field(g, gThis), stream: field(g, gStream),
		ch: field(g, gCh), s: field(g, gS), key: field(g, gKey), code: field(g, gCode),
		escaped: intField(g, gEscaped) != 0, modifier: intField(g, gModifier),
	}
	f, _ := g.GetInternalFieldNumber(gCmdStart)
	e.cmdStart = int64(f)
	phase := intField(g, gPhase)
	var next int
	err := l.u.f.Method("emitKeys", 87, 15, e.this, l.u.emitKeys, func() (err error) {
		next, err = e.run(phase, v)
		return err
	})
	if err != nil {
		return err
	}
	g.SetInternalFieldNumber(gPhase, float64(next))
	if err := setFields(g, gCh, e.ch, gS, e.s, gKey, e.key, gCode, e.code); err != nil {
		return err
	}
	esc := 0.0
	if e.escaped {
		esc = 1
	}
	g.SetInternalFieldNumber(gEscaped, esc)
	g.SetInternalFieldNumber(gModifier, float64(e.modifier))
	return g.SetInternalFieldNumber(gCmdStart, float64(e.cmdStart))
}

// run goes on from the yield phase with v, the value that yield gives, to the next yield, which it
// returns.
func (e *emitter) run(phase int, v js.Value) (int, error) {
	l, r := e.l, e.l.R
	var err error
	switch phase {
	case yTop:
		e.ch, e.s, e.escaped, e.code, e.modifier = v, v, false, js.Value{}, 0
		if e.key, err = e.newKey(); err != nil {
			return 0, err
		}
		if e.is(kEscape) {
			e.escaped = true
			return yEsc1, nil
		}
		return e.plain()
	case yEsc1:
		if err := e.addCh(v, 100, 16); err != nil {
			return 0, err
		}
		if e.is(kEscape) {
			return yEsc2, nil
		}
		return e.afterEscape()
	case yEsc2:
		if err := e.addCh(v, 103, 18); err != nil {
			return 0, err
		}
		return e.afterEscape()
	case yO1:
		if err := e.addCh(v, 115, 18); err != nil {
			return 0, err
		}
		d, err := e.digit(117, 16, 29)
		if err != nil {
			return 0, err
		}
		if d {
			e.at(118, 26)
			n, err := r.ToNumeric(e.ch)
			if err != nil {
				return 0, err
			}
			if n.IsBigInt() {
				return 0, r.ThrowTypeError("Cannot mix BigInt and other types, use explicit conversions")
			}
			f, err := n.ToNumber()
			if err != nil {
				return 0, err
			}
			e.modifier = int(toInt32(f)) - 1
			return yO2, nil
		}
		return e.oLetter()
	case yO2:
		if err := e.addCh(v, 119, 20); err != nil {
			return 0, err
		}
		return e.oLetter()
	case yB1:
		if err := e.addCh(v, 128, 18); err != nil {
			return 0, err
		}
		if e.is("[") {
			if e.code, err = l.add(e.code, e.ch); err != nil {
				return 0, err
			}
			return yB2, nil
		}
		return e.bracketCmd()
	case yB2:
		if err := e.addCh(v, 134, 20); err != nil {
			return 0, err
		}
		return e.bracketCmd()
	case yD1:
		if err := e.addCh(v, 170, 20); err != nil {
			return 0, err
		}
		if d, err := e.digit(172, 18, 31); err != nil || d {
			return yD2, err
		}
		return e.semicolon()
	case yD2:
		if err := e.addCh(v, 173, 22); err != nil {
			return 0, err
		}
		if d, err := e.digit(175, 20, 33); err != nil || d {
			return yD3, err
		}
		return e.semicolon()
	case yD3:
		if err := e.addCh(v, 176, 24); err != nil {
			return 0, err
		}
		return e.semicolon()
	case ySemi:
		if err := e.addCh(v, 183, 20); err != nil {
			return 0, err
		}
		if d, err := e.digit(185, 18, 31); err != nil || d {
			return yMod, err
		}
		return e.match()
	default: // yMod
		e.at(186, 18)
		if e.s, err = l.add(e.s, v); err != nil {
			return 0, err
		}
		return e.match()
	}
}

// newKey is the key object literal of each character: { sequence: null, name: undefined, ctrl:
// false, meta: false, shift: false }.
func (e *emitter) newKey() (js.Value, error) {
	l, r := e.l, e.l.R
	key, err := r.NewObject()
	if err != nil {
		return js.Value{}, err
	}
	null, err := r.ToValue(nil)
	if err != nil {
		return js.Value{}, err
	}
	f := r.Bool(false)
	for _, p := range []struct {
		name string
		v    js.Value
	}{{"sequence", null}, {"name", js.Value{}}, {"ctrl", f}, {"meta", f}, {"shift", f}} {
		if err := l.Define(key, p.name, p.v); err != nil {
			return js.Value{}, err
		}
	}
	return key, nil
}

// afterEscape goes on after the escape and the character after it, at line 107.
func (e *emitter) afterEscape() (int, error) {
	if !e.escaped || !(e.is("O") || e.is("[")) {
		return e.plain()
	}
	e.code, e.modifier = e.ch, 0
	if e.is("O") {
		return yO1, nil
	}
	return yB1, nil
}

// oLetter is code += ch of ESC O, at line 122.
func (e *emitter) oLetter() (int, error) {
	e.at(122, 17)
	var err error
	if e.code, err = e.l.add(e.code, e.ch); err != nil {
		return 0, err
	}
	return e.named()
}

// bracketCmd starts the command of ESC [, at line 166.
func (e *emitter) bracketCmd() (int, error) {
	n, err := e.l.Get(e.s, "length")
	if err != nil {
		return 0, err
	}
	f, err := n.ToNumber()
	if err != nil {
		return 0, err
	}
	e.cmdStart = int64(f) - 1
	d, err := e.digit(169, 16, 29)
	if err != nil {
		return 0, err
	}
	if d {
		return yD1, nil
	}
	return e.semicolon()
}

// semicolon is the modifier's check, at line 182.
func (e *emitter) semicolon() (int, error) {
	if e.is(";") {
		return ySemi, nil
	}
	return e.match()
}

// match takes the code and the modifier out of the command, at line 194.
func (e *emitter) match() (int, error) {
	l, r := e.l, e.l.R
	cmdV, err := r.Call(l.slice, js.Value{}, e.s, r.Number(float64(e.cmdStart)))
	if err != nil {
		return 0, err
	}
	cmd, err := cmdV.ToString()
	if err != nil {
		return 0, err
	}
	var add string
	if m := reNumChar.FindStringSubmatchIndex(cmd); m != nil {
		if m[8] >= 0 {
			add = cmd[m[8]:m[9]]
		} else {
			add = cmd[m[2]:m[3]] + cmd[m[6]:m[7]]
			e.modifier = groupDigit(cmd, m[4], m[5]) - 1
		}
	} else if m := reLetter.FindStringSubmatchIndex(cmd); m != nil {
		add = cmd[m[8]:m[9]]
		e.modifier = groupDigit(cmd, m[6], m[7]) - 1
	} else {
		if e.code, err = r.Concat(e.code, cmdV); err != nil {
			return 0, err
		}
		return e.named()
	}
	if e.code, err = r.Concat(e.code, l.Key(add)); err != nil {
		return 0, err
	}
	return e.named()
}

// groupDigit is (match[i] || 1) of a group of one digit, which did not take part when start is -1.
func groupDigit(s string, start, end int) int {
	if start < 0 {
		return 1
	}
	n, _ := strconv.Atoi(s[start:end])
	return n
}

// named parses the modifier and the code of an escape sequence, at line 215.
func (e *emitter) named() (int, error) {
	l, r := e.l, e.l.R
	for _, p := range []struct {
		name string
		on   bool
	}{{"ctrl", e.modifier&4 != 0}, {"meta", e.modifier&10 != 0}, {"shift", e.modifier&1 != 0}} {
		if err := l.Set(e.key, p.name, r.Bool(p.on)); err != nil {
			return 0, err
		}
	}
	if err := l.Set(e.key, "code", e.code); err != nil {
		return 0, err
	}
	code, err := e.code.ToString()
	if err != nil {
		return 0, err
	}
	k, ok := keyNames[code]
	if !ok {
		k.name = "undefined"
	}
	if err := l.Set(e.key, "name", l.Key(k.name)); err != nil {
		return 0, err
	}
	for _, p := range []struct {
		name string
		on   bool
	}{{"shift", k.shift}, {"ctrl", k.ctrl}} {
		if p.on {
			if err := l.Set(e.key, p.name, r.Bool(true)); err != nil {
				return 0, err
			}
		}
	}
	return e.emit()
}

// plain names a key that is no escape sequence, at line 326.
func (e *emitter) plain() (int, error) {
	l, r := e.l, e.l.R
	name := ""
	switch {
	case e.is("\r"):
		name = "return"
	case e.is("\n"):
		name = "enter"
	case e.is("\t"):
		name = "tab"
	case e.is("\b"), e.is("\x7f"):
		name = "backspace"
	case e.is(kEscape):
		name = "escape"
	case e.is(" "):
		name = "space"
	}
	if name != "" {
		if err := l.Set(e.key, "name", l.Key(name)); err != nil {
			return 0, err
		}
		if err := l.Set(e.key, "meta", r.Bool(e.escaped)); err != nil {
			return 0, err
		}
		return e.emit()
	}
	if !e.escaped {
		e.at(349, 31)
		low, err := r.LessThanOrEqual(e.ch, l.Key("\x1a"))
		if err != nil {
			return 0, err
		}
		if low {
			e.at(352, 9)
			code, err := r.Call(l.charCodeAt, js.Value{}, e.ch)
			if err != nil {
				return 0, err
			}
			if code, err = goutil.Add(r, code, r.Number('a')); err != nil {
				return 0, err
			}
			if code, err = goutil.Sub(r, code, r.Number(1)); err != nil {
				return 0, err
			}
			e.at(351, 18)
			name, err := r.Call(l.fromCharCode, js.Value{}, code)
			if err != nil {
				return 0, err
			}
			if err := l.Set(e.key, "name", name); err != nil {
				return 0, err
			}
			if err := l.Set(e.key, "ctrl", r.Bool(true)); err != nil {
				return 0, err
			}
			return e.emit()
		}
	}
	e.at(355, 16)
	alnum, err := e.test(l.u.reAlnum, 'a')
	if err != nil {
		return 0, err
	}
	if alnum {
		e.at(357, 18)
		var lower js.Value
		if e.ch.IsString() {
			s, _ := e.ch.ToString()
			lower = l.Key(toLowerASCII(s))
		} else if lower, err = r.Call(l.toLowerCase, js.Value{}, e.ch); err != nil {
			return 0, err
		}
		if err := l.Set(e.key, "name", lower); err != nil {
			return 0, err
		}
		e.at(358, 19)
		upper, err := e.test(l.u.reUpper, 'A')
		if err != nil {
			return 0, err
		}
		if err := l.Set(e.key, "shift", r.Bool(upper)); err != nil {
			return 0, err
		}
		if err := l.Set(e.key, "meta", r.Bool(e.escaped)); err != nil {
			return 0, err
		}
	} else if e.escaped {
		e.at(362, 21)
		length, err := l.Get(e.ch, "length")
		if err != nil {
			return 0, err
		}
		name := js.Value{}
		if !length.ToBoolean() {
			name = l.Key("escape")
		}
		if err := l.Set(e.key, "name", name); err != nil {
			return 0, err
		}
		if err := l.Set(e.key, "meta", r.Bool(true)); err != nil {
			return 0, err
		}
	}
	return e.emit()
}

// test is RegExpPrototypeExec(re, ch) !== null for /^[0-9A-Za-z]$/ (class 'a') or /^[A-Z]$/ ('A'): a
// string's answer is the pattern's, anything else's what exec makes of it.
func (e *emitter) test(re js.Value, class byte) (bool, error) {
	if e.ch.IsString() {
		s, err := e.ch.ToString()
		if err != nil || len(s) != 1 {
			return false, err
		}
		c := s[0]
		upper := c >= 'A' && c <= 'Z'
		if class == 'A' {
			return upper, nil
		}
		return upper || c >= 'a' && c <= 'z' || c >= '0' && c <= '9', nil
	}
	m, err := e.l.R.Call(e.l.exec, js.Value{}, re, e.ch)
	return err == nil && !m.IsNull(), err
}

func toLowerASCII(s string) string {
	b := []byte(s)
	for i, c := range b {
		if c >= 'A' && c <= 'Z' {
			b[i] = c + 'a' - 'A'
		}
	}
	return string(b)
}

// emit emits the key, at line 366, and goes back to the loop's yield.
func (e *emitter) emit() (int, error) {
	l, r := e.l, e.l.R
	if err := l.Set(e.key, "sequence", e.s); err != nil {
		return 0, err
	}
	e.at(368, 11)
	length, err := l.Get(e.s, "length")
	if err != nil {
		return 0, err
	}
	name, err := l.Get(e.key, "name")
	if err != nil {
		return 0, err
	}
	if !(length.IsNumber() && length.StrictEquals(r.Number(0))) && (!name.IsUndefined() || e.escaped) {
		s := e.s
		if e.escaped {
			s = js.Value{}
		}
		e.at(370, 14)
		_, err := l.Invoke(e.stream, "emit", "stream.emit", l.Key("keypress"), s, e.key)
		return yTop, err
	}
	e.at(371, 16)
	n, err := l.charLengthAtOf(js.Value{}, e.s, r.Number(0))
	if err != nil {
		return 0, err
	}
	e.at(371, 41)
	if length, err = l.Get(e.s, "length"); err != nil {
		return 0, err
	}
	if length.IsNumber() && length.StrictEquals(r.Number(float64(n))) {
		e.at(373, 14)
		_, err := l.Invoke(e.stream, "emit", "stream.emit", l.Key("keypress"), e.s, e.key)
		return yTop, err
	}
	return yTop, nil
}

// toInt32 is ToInt32 of a number.
func toInt32(f float64) int32 {
	if math.IsNaN(f) || math.IsInf(f, 0) {
		return 0
	}
	return int32(uint32(int64(math.Mod(math.Trunc(f), 1<<32))))
}
