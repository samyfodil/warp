package process

import (
	"runtime"
	"strings"

	"github.com/samyfodil/warp/hostos"
	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/errors"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
)

// envInterceptor is process.env: node's env proxy template (src/node_env_var.cc), named handlers over
// the host's environment. A symbol reads undefined; a store sets the variable to the value as a string;
// delete unsets it and always succeeds; the keys are the environment's, in its order; a define must be
// a configurable, writable and enumerable data descriptor. Index keys are not the handlers': V8 keeps
// them on the object.
type envInterceptor struct {
	r   *js.Runtime
	env hostos.Env
	// reads is the string each variable last read as, kept while the variable holds the same value,
	// so a read of an unchanged variable makes no new string (V8 makes one per getenv).
	reads map[string]envRead
}

type envRead struct {
	raw string
	v   js.Value
}

func (e *envInterceptor) lookup(key string) (string, bool) {
	if l, ok := e.env.(hostos.EnvLookuper); ok {
		return l.LookupEnv(key)
	}
	for _, kv := range e.env.Environ() {
		k, v, ok := strings.Cut(kv, "=")
		if !ok {
			continue
		}
		if k == key || runtime.GOOS == "windows" && strings.EqualFold(k, key) {
			return v, true
		}
	}
	return "", false
}

func (e *envInterceptor) Get(_, key js.Value) (js.Value, bool, error) {
	if key.IsSymbol() {
		return js.Value{}, true, nil
	}
	k := key.String()
	v, ok := e.lookup(k)
	if !ok {
		return js.Value{}, false, nil
	}
	if c, ok := e.reads[k]; ok && c.raw == v {
		return c.v, true, nil
	}
	s, err := e.r.ToValue(v)
	if err != nil {
		return js.Value{}, true, err
	}
	s = s.Keep()
	if e.reads == nil {
		e.reads = map[string]envRead{}
	}
	e.reads[k] = envRead{v, s}
	return s, true, nil
}

func (e *envInterceptor) Set(_, key, v js.Value, _, _ bool) (bool, error) {
	if builtin.OptionBool(e.r, "--pending-deprecation") && !v.IsString() && !v.IsNumber() && !v.IsBool() &&
		builtin.EmitProcessEnvWarning(e.r) {
		if err := builtin.ProcessEmitWarning(e.r, "Assigning any value other than a string, number, or boolean to a "+
			"process.env property is deprecated. Please make sure to convert the value to a string before setting "+
			"process.env with it.", "DeprecationWarning", "DEP0104"); err != nil {
			return false, err
		}
	}
	k, err := key.ToString()
	if err != nil {
		return false, err
	}
	s, err := v.ToString()
	if err != nil {
		return false, err
	}
	return true, e.env.Setenv(k, s)
}

func (e *envInterceptor) Query(_, key js.Value) (js.PropertyFlags, bool, error) {
	if key.IsSymbol() {
		return 0, false, nil
	}
	_, ok := e.lookup(key.String())
	return js.Writable | js.Enumerable | js.Configurable, ok, nil
}

func (e *envInterceptor) Delete(_, key js.Value) (bool, bool, error) {
	if !key.IsSymbol() {
		if err := e.env.Unsetenv(key.String()); err != nil {
			return false, false, err
		}
	}
	return true, true, nil
}

func (e *envInterceptor) Define(holder, key, desc js.Value) (bool, error) {
	has := func(name string) (bool, error) { return desc.Has(name) }
	hasValue, err := has("value")
	if err != nil {
		return false, err
	}
	if !hasValue {
		hasGet, err := has("get")
		if err != nil {
			return false, err
		}
		hasSet, err := has("set")
		if err != nil {
			return false, err
		}
		if hasGet || hasSet {
			return true, e.defineError("'process.env' does not accept an accessor(getter/setter) descriptor")
		}
		return true, e.defineError(plainDataOnly)
	}
	for _, f := range []string{"writable", "enumerable", "configurable"} {
		ok, err := has(f)
		if err != nil {
			return false, err
		}
		if !ok {
			return true, e.defineError(plainDataOnly)
		}
		v, err := desc.Get(f)
		if err != nil {
			return false, err
		}
		if !v.ToBoolean() {
			return true, e.defineError(plainDataOnly)
		}
	}
	v, err := desc.Get("value")
	if err != nil {
		return false, err
	}
	return e.Set(holder, key, v, false, false)
}

const plainDataOnly = "'process.env' only accepts a configurable, writable, and enumerable data descriptor"

func (e *envInterceptor) defineError(msg string) error {
	ex, err := errors.NewNativeError(e.r, "TypeError", "ERR_INVALID_OBJECT_DEFINE_PROPERTY", msg)
	if err != nil {
		return err
	}
	return e.r.Throw(ex)
}

func (e *envInterceptor) Descriptor(js.Value, js.Value) (js.Value, bool, error) {
	return js.Value{}, false, nil
}

func (e *envInterceptor) Keys(js.Value) ([]js.Value, error) {
	environ := e.env.Environ()
	out := make([]js.Value, 0, len(environ))
	for _, kv := range environ {
		k, _, ok := strings.Cut(kv, "=")
		if !ok {
			continue
		}
		v, err := e.r.ToValue(k)
		if err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, nil
}

// newEnv is process.env: an instance of node's env proxy template, whose prototype is its anonymous
// constructor's prototype object.
func newEnv(r *js.Runtime, env hostos.Env) (js.Value, error) {
	ctor, err := r.NewConstructor("", nil)
	if err != nil {
		return js.Value{}, err
	}
	proto, err := ctor.Get("prototype")
	if err != nil {
		return js.Value{}, err
	}
	o, err := r.NewInterceptedObject(&envInterceptor{r: r, env: env}, nil, proto)
	if err != nil {
		return js.Value{}, err
	}
	builtin.SetEnvObject(r, o)
	return o, nil
}
