package url

import (
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/samyfodil/warp/internal/wtf8"
	"github.com/samyfodil/warp/js"
	nerrors "github.com/samyfodil/warp/nodejs/errors"
	"github.com/samyfodil/warp/nodejs/goutil"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
)

// URLPattern as node's C++ binding (src/node_url_pattern.cc) makes it: an API class whose getters
// and methods check their receiver, over ada's pattern. Strings cross into it as UTF-8, a lone
// surrogate becoming U+FFFD, as V8's Utf8Value has them.

var patternComponentNames = [8]string{"protocol", "username", "password", "hostname", "port", "pathname", "search", "hash"}

type patternData struct{ p *urlPattern }

// jsRegex compiles and runs the components' regular expressions as RegExps of the realm.
type jsRegex struct {
	r                 *js.Runtime
	regexpCtor, exec  js.Value
	flags, flagsLower js.Value
}

func (j *jsRegex) compile(source string, ignoreCase bool) (any, bool) {
	src, err := j.r.ToValue(source)
	if err != nil {
		return nil, false
	}
	flags := j.flagsLower
	if ignoreCase {
		flags = j.flags
	}
	re, err := j.r.Construct(j.regexpCtor, j.regexpCtor, src, flags)
	if err != nil {
		return nil, false
	}
	return re, true
}

func (j *jsRegex) search(re any, input string) ([]*string, bool, error) {
	in, err := j.r.ToValue(input)
	if err != nil {
		return nil, false, err
	}
	res, err := j.exec.Call(js.Value{}, re.(js.Value), in)
	if err != nil || res.IsNull() {
		return nil, false, err
	}
	lv, err := res.Get("length")
	if err != nil {
		return nil, false, err
	}
	n, err := lv.ToInteger()
	if err != nil {
		return nil, false, err
	}
	var groups []*string
	for i := int64(1); i < n; i++ {
		v, err := res.Get(strconv.FormatInt(i, 10))
		if err != nil {
			return nil, false, err
		}
		if v.IsUndefined() {
			groups = append(groups, nil)
			continue
		}
		s := toUTF8(v.String())
		groups = append(groups, &s)
	}
	return groups, true, nil
}

// toUTF8 is s with each lone surrogate replaced by U+FFFD.
func toUTF8(s string) string {
	if utf8.ValidString(s) {
		return s
	}
	var b strings.Builder
	for i := 0; i < len(s); {
		r, n := wtf8.DecodeRuneInString(s[i:])
		if r >= 0xD800 && r <= 0xDFFF || r == utf8.RuneError && n == 1 {
			r = utf8.RuneError
		}
		b.WriteRune(r)
		i += n
	}
	return b.String()
}

func urlPatternBinding(r *js.Runtime) (js.Value, error) {
	prim, err := builtin.Primordials(r)
	if err != nil {
		return js.Value{}, err
	}
	rx := &jsRegex{r: r}
	if rx.regexpCtor, err = prim.Get("RegExp"); err != nil {
		return js.Value{}, err
	}
	if rx.exec, err = prim.Get("RegExpPrototypeExec"); err != nil {
		return js.Value{}, err
	}
	if rx.flags, err = r.ToValue("vsi"); err != nil {
		return js.Value{}, err
	}
	if rx.flagsLower, err = r.ToValue("vs"); err != nil {
		return js.Value{}, err
	}
	native := func(code, msg string) error {
		return nerrors.Throw(nerrors.NewNativeError(r, "TypeError", code, msg))
	}
	data := func(this js.Value) (*patternData, error) {
		if d, ok := r.HostData(this); ok {
			if pd, ok := d.(*patternData); ok {
				return pd, nil
			}
		}
		return nil, r.ThrowTypeError("Illegal invocation")
	}

	ctor, err := r.NewAPIConstructor("URLPattern", func(call js.FunctionCall) (js.Value, error) {
		if call.NewTarget.IsUndefined() {
			return js.Value{}, native("ERR_CONSTRUCT_CALL_REQUIRED", "Cannot call constructor without `new`")
		}
		var input patternInput
		var base *string
		ignoreCase := false
		args := call.Arguments
		if len(args) > 0 {
			switch a := args[0]; {
			case a.IsString():
				input.s = toUTF8(a.String())
			case a.IsObject():
				init, err := initFromObject(a)
				if err != nil {
					return js.Value{}, err
				}
				input = patternInput{isInit: true, init: init}
			default:
				return js.Value{}, native("ERR_INVALID_ARG_TYPE", "Input must be an object or a string")
			}
		} else {
			input.isInit = true
		}
		options := func(o js.Value) error {
			ic, err := o.Get("ignoreCase")
			if err != nil {
				return err
			}
			if !ic.IsBool() {
				return native("ERR_INVALID_ARG_TYPE", "options.ignoreCase must be a boolean")
			}
			ignoreCase = ic.ToBoolean()
			return nil
		}
		if len(args) > 1 {
			switch a := args[1]; {
			case a.IsString():
				s := toUTF8(a.String())
				base = &s
			case a.IsObject():
				if err := options(a); err != nil {
					return js.Value{}, err
				}
			default:
				return js.Value{}, native("ERR_INVALID_ARG_TYPE", "second argument must be a string or object")
			}
			if len(args) > 2 {
				if !args[2].IsObject() {
					return js.Value{}, native("ERR_INVALID_ARG_TYPE", "options must be an object")
				}
				// node asserts that options did not come second already (and aborts when they
				// did); the later ones are taken here.
				if err := options(args[2]); err != nil {
					return js.Value{}, err
				}
			}
		}
		p, err := parseURLPattern(rx, input, base, ignoreCase)
		if err != nil {
			if err == errPattern {
				return js.Value{}, native("ERR_INVALID_URL_PATTERN", "Failed to construct URLPattern")
			}
			return js.Value{}, err
		}
		return js.Value{}, r.SetHostData(call.This, &patternData{p})
	})
	if err != nil {
		return js.Value{}, err
	}
	proto, err := ctor.Get("prototype")
	if err != nil {
		return js.Value{}, err
	}
	if err := proto.Delete("constructor"); err != nil {
		return js.Value{}, err
	}
	getter := func(name string, get func(*urlPattern) (js.Value, error)) error {
		f, err := goutil.Function(r, "", 0, func(call js.FunctionCall) (js.Value, error) {
			d, err := data(call.This)
			if err != nil {
				return js.Value{}, err
			}
			return get(d.p)
		})
		if err != nil {
			return err
		}
		return proto.DefineAccessorProperty(name, f, js.Value{}, true, false)
	}
	for i, name := range patternComponentNames {
		if err := getter(name, func(p *urlPattern) (js.Value, error) {
			return r.ToValue(p.components()[i].pattern)
		}); err != nil {
			return js.Value{}, err
		}
	}
	if err := getter("hasRegExpGroups", func(p *urlPattern) (js.Value, error) { return r.ToValue(p.hasRegexpGroups()) }); err != nil {
		return js.Value{}, err
	}
	run := func(call js.FunctionCall, failed string, then func(*patternResult) (js.Value, error)) (js.Value, error) {
		d, err := data(call.This)
		if err != nil {
			return js.Value{}, err
		}
		input := patternInput{isInit: true}
		args := call.Arguments
		if len(args) > 0 {
			switch a := args[0]; {
			case a.IsString():
				input = patternInput{s: toUTF8(a.String())}
			case a.IsObject():
				init, err := initFromObject(a)
				if err != nil {
					return js.Value{}, err
				}
				input.init = init
			default:
				return js.Value{}, native("ERR_INVALID_ARG_TYPE", "URLPattern input needs to be a string or an object")
			}
		}
		var base *string
		if len(args) > 1 {
			if !args[1].IsString() {
				return js.Value{}, native("ERR_INVALID_ARG_TYPE", "baseURL must be a string")
			}
			s := toUTF8(args[1].String())
			base = &s
		}
		res, err := d.p.match(rx, input, base)
		if err != nil {
			if err == errPattern {
				return js.Value{}, native("ERR_OPERATION_FAILED", failed)
			}
			return js.Value{}, err
		}
		return then(res)
	}
	method := func(name string, fn js.Func) error {
		f, err := r.NewMethod(name, 0, fn)
		if err != nil {
			return err
		}
		return proto.DefineDataProperty(name, f, true, true, true)
	}
	if err := method("exec", func(call js.FunctionCall) (js.Value, error) {
		return run(call, "Failed to exec URLPattern", func(res *patternResult) (js.Value, error) {
			if res == nil {
				return r.ToValue(nil)
			}
			return resultObject(r, res)
		})
	}); err != nil {
		return js.Value{}, err
	}
	if err := method("test", func(call js.FunctionCall) (js.Value, error) {
		return run(call, "Failed to test URLPattern", func(res *patternResult) (js.Value, error) { return r.ToValue(res != nil) })
	}); err != nil {
		return js.Value{}, err
	}
	if err := proto.DefineDataProperty("constructor", ctor, true, false, true); err != nil {
		return js.Value{}, err
	}
	o, err := r.NewObject()
	if err != nil {
		return js.Value{}, err
	}
	return o, o.Set("URLPattern", ctor)
}

// initFromObject reads a URLPatternInit off o as node does: each member, in order, where it is a
// string.
func initFromObject(o js.Value) (patternInit, error) {
	var init patternInit
	for _, m := range []struct {
		name string
		dst  **string
	}{{"protocol", &init.protocol}, {"username", &init.username}, {"password", &init.password}, {"hostname", &init.hostname},
		{"port", &init.port}, {"pathname", &init.pathname}, {"search", &init.search}, {"hash", &init.hash}, {"baseURL", &init.baseURL}} {
		v, err := o.Get(m.name)
		if err != nil {
			return patternInit{}, err
		}
		if v.IsString() {
			*m.dst = str(toUTF8(v.String()))
		}
	}
	return init, nil
}

// withFreshProto is an object whose prototype is a new empty object, as v8::Object::New given a
// prototype and properties makes node's result objects; names and values are its data properties.
func withFreshProto(r *js.Runtime, names []string, values []js.Value) (js.Value, error) {
	proto, err := r.NewObject()
	if err != nil {
		return js.Value{}, err
	}
	o, err := r.NewObject()
	if err != nil {
		return js.Value{}, err
	}
	if err := o.SetPrototype(proto); err != nil {
		return js.Value{}, err
	}
	for i, n := range names {
		if err := o.DefineDataProperty(n, values[i], true, true, true); err != nil {
			return js.Value{}, err
		}
	}
	return o, nil
}

func resultObject(r *js.Runtime, res *patternResult) (js.Value, error) {
	inputs := make([]js.Value, len(res.inputs))
	for i, in := range res.inputs {
		var err error
		if !in.isInit {
			inputs[i], err = r.ToValue(in.s)
		} else {
			inputs[i], err = initObject(r, in.init)
		}
		if err != nil {
			return js.Value{}, err
		}
	}
	arr, err := r.NewArray(inputs...)
	if err != nil {
		return js.Value{}, err
	}
	values := []js.Value{arr}
	for _, c := range res.components {
		groups, err := r.NewObject()
		if err != nil {
			return js.Value{}, err
		}
		for i, name := range c.names {
			var v any
			if c.values[i] != nil {
				v = *c.values[i]
			} else {
				v = js.Value{}
			}
			if err := groups.Set(name, v); err != nil {
				return js.Value{}, err
			}
		}
		input, err := r.ToValue(c.input)
		if err != nil {
			return js.Value{}, err
		}
		cr, err := withFreshProto(r, []string{"input", "groups"}, []js.Value{input, groups})
		if err != nil {
			return js.Value{}, err
		}
		values = append(values, cr)
	}
	return withFreshProto(r, append([]string{"inputs"}, patternComponentNames[:]...), values)
}

// initObject is a URLPatternInit as an object: its members that exist, in order.
func initObject(r *js.Runtime, init patternInit) (js.Value, error) {
	o, err := r.NewObject()
	if err != nil {
		return js.Value{}, err
	}
	for _, m := range []struct {
		name string
		v    *string
	}{{"protocol", init.protocol}, {"username", init.username}, {"password", init.password}, {"hostname", init.hostname},
		{"port", init.port}, {"pathname", init.pathname}, {"search", init.search}, {"hash", init.hash}, {"baseURL", init.baseURL}} {
		if m.v == nil {
			continue
		}
		if err := o.Set(m.name, *m.v); err != nil {
			return js.Value{}, err
		}
	}
	return o, nil
}
