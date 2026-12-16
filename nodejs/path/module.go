package path

import (
	"runtime"

	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/goutil"
	"github.com/samyfodil/warp/nodejs/require"
)

// method is one of a namespace's functions, in node's order.
type method struct {
	name   string
	length int
	fn     js.RawFunc
}

func Require(r *js.Runtime, module js.Value) error {
	strProto, err := goutil.Global(r, "String", "prototype")
	if err != nil {
		return err
	}
	lower, err := strProto.Get("toLowerCase")
	if err != nil {
		return err
	}
	m := &mod{r: r, lower: lower}
	r.SetData(modKey{}, m)
	win32, err := m.namespace(true)
	if err != nil {
		return err
	}
	posix, err := m.namespace(false)
	if err != nil {
		return err
	}
	for _, ns := range []js.Value{win32, posix} {
		if err := ns.Set("win32", win32); err != nil {
			return err
		}
		if err := ns.Set("posix", posix); err != nil {
			return err
		}
		// The legacy internal API (DEP0080).
		long, err := ns.Get("toNamespacedPath")
		if err != nil {
			return err
		}
		if err := ns.Set("_makeLong", long); err != nil {
			return err
		}
	}
	if runtime.GOOS == "windows" {
		return module.Set("exports", win32)
	}
	return module.Set("exports", posix)
}

// namespace makes path.win32 or path.posix.
func (m *mod) namespace(win bool) (js.Value, error) {
	r := m.r
	ns, err := r.NewObject()
	if err != nil {
		return js.Value{}, err
	}
	str := func(c js.RawCall, p units, err error) (js.Raw, error) {
		if err != nil {
			return js.Raw{}, err
		}
		return c.StringFromUnits(p)
	}
	oneString := func(name string, f func(units) units) js.RawFunc {
		return func(c js.RawCall) (js.Raw, error) {
			p, err := m.validateString(c.Lend(c.Arg(0)), name)
			if err != nil {
				return js.Raw{}, err
			}
			return c.StringFromUnits(f(p))
		}
	}
	all := func(f func([]js.Value) (units, error)) js.RawFunc {
		return func(c js.RawCall) (js.Raw, error) {
			args, top := m.lendArgs(c)
			p, err := f(args)
			m.args = m.args[:top]
			return str(c, p, err)
		}
	}
	two := func(f func(a, b js.Value) (units, error)) js.RawFunc {
		return func(c js.RawCall) (js.Raw, error) {
			p, err := f(c.Lend(c.Arg(0)), c.Lend(c.Arg(1)))
			return str(c, p, err)
		}
	}
	var methods []method
	if win {
		methods = []method{
			{"resolve", 0, all(m.win32Resolve)},
			{"normalize", 1, oneString("path", win32Normalize)},
			{"isAbsolute", 1, func(c js.RawCall) (js.Raw, error) {
				p, err := m.validateString(c.Lend(c.Arg(0)), "path")
				if err != nil {
					return js.Raw{}, err
				}
				return js.BoolRaw(win32IsAbsolute(p)), nil
			}},
			{"join", 0, all(m.win32Join)},
			{"relative", 2, two(m.win32Relative)},
			{"toNamespacedPath", 1, func(c js.RawCall) (js.Raw, error) {
				v, err := m.win32ToNamespacedPath(c.Lend(c.Arg(0)))
				return v.Raw(), err
			}},
			{"dirname", 1, oneString("path", win32Dirname)},
			{"basename", 2, func(c js.RawCall) (js.Raw, error) { return m.basename(c, driveStart, isPathSeparator) }},
			{"extname", 1, oneString("path", func(p units) units { return extname(p, driveStart(p), isPathSeparator) })},
		}
	} else {
		methods = []method{
			{"resolve", 0, all(m.posixResolve)},
			{"normalize", 1, oneString("path", posixNormalize)},
			{"isAbsolute", 1, func(c js.RawCall) (js.Raw, error) {
				p, err := m.validateString(c.Lend(c.Arg(0)), "path")
				if err != nil {
					return js.Raw{}, err
				}
				return js.BoolRaw(len(p) > 0 && p[0] == charForwardSlash), nil
			}},
			{"join", 0, func(c js.RawCall) (js.Raw, error) {
				args, top := m.lendArgs(c)
				defer func() { m.args = m.args[:top] }()
				if p, ok := posixJoinASCII(args); ok {
					return c.String(p)
				}
				p, err := m.posixJoin(args)
				return str(c, p, err)
			}},
			{"relative", 2, two(m.posixRelative)},
			{"toNamespacedPath", 1, func(c js.RawCall) (js.Raw, error) { return c.Arg(0), nil }},
			{"dirname", 1, oneString("path", posixDirname)},
			{"basename", 2, func(c js.RawCall) (js.Raw, error) {
				return m.basename(c, func(units) int { return 0 }, isPosixPathSeparator)
			}},
			{"extname", 1, oneString("path", func(p units) units { return extname(p, 0, isPosixPathSeparator) })},
		}
	}
	for _, f := range methods {
		if err := m.define(ns, f, win); err != nil {
			return js.Value{}, err
		}
	}
	sep := "/"
	parse := posixParse
	if win {
		sep, parse = "\\", win32Parse
	}
	format, err := m.format(sep)
	if err != nil {
		return js.Value{}, err
	}
	if err := ns.Set("format", format); err != nil {
		return js.Value{}, err
	}
	for _, f := range []method{
		{"parse", 1, func(c js.RawCall) (js.Raw, error) {
			p, err := m.validateString(c.Lend(c.Arg(0)), "path")
			if err != nil {
				return js.Raw{}, err
			}
			o, err := m.parsedObject(parse(p))
			return o.Raw(), err
		}},
		{"matchesGlob", 2, func(c js.RawCall) (js.Raw, error) {
			ok, err := m.matchesGlob(c.Lend(c.Arg(0)), c.Lend(c.Arg(1)), win)
			return js.BoolRaw(ok), err
		}},
	} {
		if err := m.define(ns, f, win); err != nil {
			return js.Value{}, err
		}
	}
	delimiter := ":"
	if win {
		delimiter = ";"
	}
	for _, kv := range [][2]string{{"sep", sep}, {"delimiter", delimiter}} {
		if err := ns.Set(kv[0], kv[1]); err != nil {
			return js.Value{}, err
		}
	}
	for _, k := range []string{"win32", "posix"} {
		if err := ns.Set(k, nil); err != nil {
			return js.Value{}, err
		}
	}
	return ns, nil
}

// define makes one of path's functions: raw, since they keep nothing past a call. An argument of
// the wrong type throws in the function's node frame.
func (m *mod) define(ns js.Value, f method, win bool) error {
	var callee js.Value
	fn, err := m.r.NewRawMethod(f.name, f.length, func(c js.RawCall) (js.Raw, error) {
		res, err := f.fn(c)
		if err != nil {
			return js.Raw{}, m.throwIn(err, win, f.name, c.Lend(c.This()), callee)
		}
		return res, nil
	})
	if err != nil {
		return err
	}
	callee = fn
	i := side(win)
	if m.fns[i] == nil {
		m.fns[i] = map[string]js.Value{}
	}
	m.fns[i][f.name], m.ns[i] = fn, ns
	return ns.Set(f.name, fn)
}

// side is the index of path.win32 (1) or path.posix (0) in mod's fns and ns.
func side(win bool) int {
	if win {
		return 1
	}
	return 0
}

// lendArgs is c's arguments as lent Values, on a stack the caller pops to top.
func (m *mod) lendArgs(c js.RawCall) ([]js.Value, int) {
	top := len(m.args)
	for i := range c.Len() {
		m.args = append(m.args, c.Lend(c.Arg(i)))
	}
	return m.args[top:len(m.args):len(m.args)], top
}

func (m *mod) basename(c js.RawCall, start func(units) int, isSep func(uint16) bool) (js.Raw, error) {
	suffixV := c.Arg(1)
	var suffix units
	if !suffixV.IsUndefined() {
		s, err := m.validateString(c.Lend(suffixV), "suffix")
		if err != nil {
			return js.Raw{}, err
		}
		suffix = s
	}
	p, err := m.validateString(c.Lend(c.Arg(0)), "path")
	if err != nil {
		return js.Raw{}, err
	}
	return c.StringFromUnits(basename(p, suffix, !suffixV.IsUndefined(), start(p), isSep))
}

func (m *mod) parsedObject(p parsed) (js.Value, error) {
	o, err := m.r.NewObject()
	if err != nil {
		return js.Value{}, err
	}
	for _, kv := range []struct {
		k string
		v units
	}{{"root", p.root}, {"dir", p.dir}, {"base", p.base}, {"ext", p.ext}, {"name", p.name}} {
		v, err := m.str(kv.v)
		if err != nil {
			return js.Value{}, err
		}
		if err := o.Set(kv.k, v); err != nil {
			return js.Value{}, err
		}
	}
	return o, nil
}

// format is node's _format.bind(null, sep): the bound function, named "bound _format".
func (m *mod) format(sep string) (js.Value, error) {
	r := m.r
	var f js.Value
	f, err := r.NewScopedFunction("_format", func(call js.FunctionCall) (js.Value, error) {
		v, err := m.formatPath(call.Argument(0), call.Argument(1))
		if err != nil {
			return js.Value{}, m.throwIn(err, sep == "\\", "_format", call.This, f)
		}
		return v, nil
	})
	if err != nil {
		return js.Value{}, err
	}
	two, err := r.ToValue(2)
	if err != nil {
		return js.Value{}, err
	}
	if err := f.DefineDataProperty("length", two, false, false, true); err != nil {
		return js.Value{}, err
	}
	bind, err := f.Get("bind")
	if err != nil {
		return js.Value{}, err
	}
	sepV, err := r.ToValue(sep)
	if err != nil {
		return js.Value{}, err
	}
	null, err := r.ToValue(nil)
	if err != nil {
		return js.Value{}, err
	}
	return bind.Call(f, null, sepV)
}

func (m *mod) formatPath(sepV, pathObject js.Value) (js.Value, error) {
	r := m.r
	if !pathObject.IsObject() || pathObject.IsFunction() || pathObject.IsArray() {
		return js.Value{}, &argTypeErr{name: "pathObject", want: "of type object", v: pathObject}
	}
	or := func(a, b string) (js.Value, error) {
		v, err := pathObject.Get(a)
		if err != nil || v.ToBoolean() {
			return v, err
		}
		return pathObject.Get(b)
	}
	dir, err := or("dir", "root")
	if err != nil {
		return js.Value{}, err
	}
	baseV, err := pathObject.Get("base")
	if err != nil {
		return js.Value{}, err
	}
	var base string
	if baseV.ToBoolean() {
		if base, err = baseV.ToString(); err != nil {
			return js.Value{}, err
		}
	} else {
		name, err := pathObject.Get("name")
		if err != nil {
			return js.Value{}, err
		}
		if name.ToBoolean() {
			if base, err = name.ToString(); err != nil {
				return js.Value{}, err
			}
		}
		ext, err := pathObject.Get("ext")
		if err != nil {
			return js.Value{}, err
		}
		if ext.ToBoolean() {
			first, err := ext.Get("0")
			if err != nil {
				return js.Value{}, err
			}
			if !(first.IsString() && first.String() == ".") {
				base += "."
			}
			s, err := ext.ToString()
			if err != nil {
				return js.Value{}, err
			}
			base += s
		}
	}
	if !dir.ToBoolean() {
		return r.ToValue(base)
	}
	root, err := pathObject.Get("root")
	if err != nil {
		return js.Value{}, err
	}
	d, err := dir.ToString()
	if err != nil {
		return js.Value{}, err
	}
	if dir.StrictEquals(root) {
		return r.ToValue(d + base)
	}
	sep, err := sepV.ToString()
	if err != nil {
		return js.Value{}, err
	}
	return r.ToValue(d + sep + base)
}

func subModule(name string) require.ModuleLoader {
	return func(r *js.Runtime, module js.Value) error {
		p, err := require.Require(r, ModuleName)
		if err != nil {
			return err
		}
		exports, err := p.Get(name)
		if err != nil {
			return err
		}
		return module.Set("exports", exports)
	}
}

func init() {
	require.RegisterCoreModule(ModuleName, Require)
	require.RegisterCoreModule("path/posix", subModule("posix"))
	require.RegisterCoreModule("path/win32", subModule("win32"))
}
