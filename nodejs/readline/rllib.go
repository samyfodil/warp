package readline

import (
	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/goutil"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
)

// node 23.11.1's lib/internal/readline/utils.js and emitKeypressEvents.js in Go. Each function runs
// in the frame node's has, moved to each of its operations that can throw or run JavaScript, at the
// line and column of the operation in node's file, so what they throw shows node's stack. They read,
// convert and call what node's code does, in its order: a value a script handed them is read,
// compared and converted as node's operators and primordials do it.

const (
	utilsScript    = "node:internal/readline/utils"
	keypressScript = "node:internal/readline/emitKeypressEvents"
)

type libKey struct{}

// rlLib is what readline's modules share in a Runtime.
type rlLib struct {
	r *js.Runtime

	// primordials
	codePointAt, charCodeAt, toLowerCase, exec, toSorted, slice, fromCharCode js.Value

	u  *utilsState    // internal/readline/utils'
	kp *keypressState // internal/readline/emitKeypressEvents'

	keys  map[string]js.Value   // interned constant strings and property names
	props map[string]js.PropKey // property names with their inline caches
}

func libOf(r *js.Runtime) (*rlLib, error) {
	if l, ok := r.Data(libKey{}).(*rlLib); ok {
		return l, nil
	}
	p, err := builtin.Primordials(r)
	if err != nil {
		return nil, err
	}
	l := &rlLib{r: r, keys: map[string]js.Value{}, props: map[string]js.PropKey{}}
	for _, x := range []struct {
		v    *js.Value
		name string
	}{
		{&l.codePointAt, "StringPrototypeCodePointAt"}, {&l.charCodeAt, "StringPrototypeCharCodeAt"},
		{&l.toLowerCase, "StringPrototypeToLowerCase"}, {&l.exec, "RegExpPrototypeExec"},
		{&l.toSorted, "ArrayPrototypeToSorted"}, {&l.slice, "StringPrototypeSlice"},
		{&l.fromCharCode, "StringFromCharCode"},
	} {
		v, err := p.Get(x.name)
		if err := keep(x.v, v, err); err != nil {
			return nil, err
		}
	}
	r.SetData(libKey{}, l)
	return l, nil
}

func keep(dst *js.Value, v js.Value, err error) error {
	if err == nil {
		*dst = v.Keep()
	}
	return err
}

// str is the JS string s; making one fails only on a full arena, which the next operation reports.
func (l *rlLib) str(s string) js.Value {
	v, _ := l.r.ToValue(s)
	return v
}

// key is the constant string s, interned (Runtime.Key) once: a property name or a literal of node's.
func (l *rlLib) key(s string) js.Value {
	if v, ok := l.keys[s]; ok {
		return v
	}
	v, err := l.r.Key(s)
	if err != nil {
		return l.str(s)
	}
	v = v.Keep()
	l.keys[s] = v
	return v
}

// prop is the property name with its inline cache.
func (l *rlLib) prop(name string) (js.PropKey, bool) {
	if k, ok := l.props[name]; ok {
		return k, true
	}
	k, err := l.r.PropKey(name)
	if err != nil {
		return js.PropKey{}, false
	}
	l.props[name] = k
	return k, true
}

// get is strict-mode o[key].
func (l *rlLib) get(o js.Value, key string) (js.Value, error) {
	if o.IsObject() {
		if k, ok := l.prop(key); ok {
			return o.GetProp(k)
		}
	}
	return goutil.Get(l.r, o, l.key(key))
}

// set is strict-mode o[key] = v.
func (l *rlLib) set(o js.Value, key string, v js.Value) error {
	return goutil.Set(l.r, o, l.key(key), v)
}

// define is the property key: v of an object literal.
func (l *rlLib) define(o js.Value, key string, v js.Value) error {
	return o.DefineDataProperty(key, v, true, true, true)
}

// call is a call of fn, which the expression expr names in V8's TypeError when fn is no function.
func (l *rlLib) call(fn, this js.Value, expr string, args ...js.Value) (js.Value, error) {
	if !fn.IsFunction() {
		return js.Value{}, l.r.ThrowTypeError("%s is not a function", expr)
	}
	return l.r.Call(fn, this, args...)
}

// invoke is o.name(...args), expr naming o.name in V8's TypeError.
func (l *rlLib) invoke(o js.Value, name, expr string, args ...js.Value) (js.Value, error) {
	fn, err := l.get(o, name)
	if err != nil {
		return js.Value{}, err
	}
	return l.call(fn, o, expr, args...)
}

// fn makes a function declaration of node's: new may call it and it has a prototype.
func (l *rlLib) fn(name string, length int, body js.Func) (js.Value, error) {
	return goutil.ScopedFunction(l.r, name, length, body)
}

// closure makes a closure of node's from its template, made once, with its scope data.
func (l *rlLib) closure(t **js.FunctionTemplate, name string, length int, fn js.Func, data js.Value) (js.Value, error) {
	if *t == nil {
		tm, err := l.r.NewFunctionTemplate(name, length, fn)
		if err != nil {
			return js.Value{}, err
		}
		*t = tm
	}
	return (*t).New(data)
}

// fnClosure is closure for a function declaration of node's: `new` may call it and it has a prototype.
func (l *rlLib) fnClosure(t **js.FunctionTemplate, name string, length int, fn js.Func, data js.Value) (js.Value, error) {
	if *t == nil {
		tm, err := l.r.NewConstructorTemplate(name, length, fn)
		if err != nil {
			return js.Value{}, err
		}
		*t = tm
	}
	return (*t).New(data)
}

// scope is a closure's scope object, keys and values in pairs.
func (l *rlLib) scope(kv ...any) (js.Value, error) {
	o, err := l.r.NewObject()
	if err != nil {
		return js.Value{}, err
	}
	for i := 0; i < len(kv); i += 2 {
		if err := l.define(o, kv[i].(string), kv[i+1].(js.Value)); err != nil {
			return js.Value{}, err
		}
	}
	return o, nil
}
