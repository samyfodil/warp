package web

import (
	"github.com/samyfodil/warp/js"
	nerrors "github.com/samyfodil/warp/nodejs/errors"
	"github.com/samyfodil/warp/nodejs/goutil"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
)

func init() { builtin.RegisterInternal("internal/navigator", loadNavigator) }

// navigatorLib is node's internal/navigator: the Navigator class, its one instance the navigator
// global, and getNavigatorPlatform.
type navigatorLib struct {
	r *js.Runtime
	l *goutil.Lib
	f *goutil.Frames
	// node's module scope: the primordials, requires and bindings it takes, and kInitialize.
	defineProperties, freeze, indexOf, slice, toUpperCase js.Value
	kEnumerableProperty, getAvailableParallelism          js.Value
	platform, arch, nodeVersion, getDefaultLocale         js.Value
	kInitialize, getPlatform                              js.Value
}

// navigatorState is a Navigator's private fields, its brand: #availableParallelism, #userAgent,
// #platform and #languages, each undefined until its getter first runs.
type navigatorState struct {
	availableParallelism, userAgent, platform, languages js.Value
}

func loadNavigator(r *js.Runtime, module js.Value) error {
	n := &navigatorLib{r: r, l: goutil.NewLib(r), f: goutil.NewFrames(r, "node:internal/navigator")}
	if err := builtin.Take(r, n.l,
		builtin.Prim(&n.defineProperties, "ObjectDefineProperties"), builtin.Prim(&n.freeze, "ObjectFreeze"),
		builtin.Prim(&n.indexOf, "StringPrototypeIndexOf"), builtin.Prim(&n.slice, "StringPrototypeSlice"),
		builtin.Prim(&n.toUpperCase, "StringPrototypeToUpperCase"),
		builtin.Imp("internal/errors", nil),
		builtin.Imp("internal/util", &n.kEnumerableProperty, "kEnumerableProperty"),
		builtin.Bind("os", &n.getAvailableParallelism, "getAvailableParallelism"),
		builtin.Imp("internal/process/per_thread", &n.platform, "platform"),
		builtin.Imp("internal/process/per_thread", &n.arch, "arch"),
		builtin.Imp("internal/process/per_thread", &n.nodeVersion, "version"),
		builtin.Bind("config", &n.getDefaultLocale, "getDefaultLocale"),
	); err != nil {
		return err
	}
	sym, err := r.NewSymbol("kInitialize")
	if err != nil {
		return err
	}
	n.kInitialize = sym.Keep()
	if n.getPlatform, err = n.l.Function("getNavigatorPlatform", 2, n.getNavigatorPlatform); err != nil {
		return err
	}
	n.getPlatform = n.getPlatform.Keep()
	class, err := goutil.Class(r, "Navigator", 0, r.NewScopedFunction, n.construct)
	if err != nil {
		return err
	}
	proto, err := n.l.Get(class, "prototype")
	if err != nil {
		return err
	}
	names := []string{"hardwareConcurrency", "language", "languages", "userAgent", "platform"}
	getters := []js.Func{n.hardwareConcurrency, n.language, n.languages, n.userAgent, n.platformGetter}
	methods := make([]goutil.Method, len(names))
	enumerable := make([]any, 0, 2*len(names))
	for i, name := range names {
		methods[i] = goutil.NewMethod(name, "get "+name, 0, getters[i])
		enumerable = append(enumerable, name, n.kEnumerableProperty)
	}
	if err := goutil.DefineMethods(r, proto, methods...); err != nil {
		return err
	}
	props, err := n.l.Scope(enumerable...)
	if err != nil {
		return err
	}
	if _, err := r.Call(n.defineProperties, js.Value{}, proto, props); err != nil {
		return err
	}
	navigator, err := r.Construct(class, class, n.kInitialize)
	if err != nil {
		return err
	}
	exports, err := n.l.Scope("getNavigatorPlatform", n.getPlatform, "navigator", navigator, "Navigator", class)
	if err != nil {
		return err
	}
	return module.Set("exports", exports)
}

// construct is Navigator's constructor: only the module's own construction, with kInitialize,
// makes one; any other is an illegal construction.
func (n *navigatorLib) construct(c js.FunctionCall) (js.Value, error) {
	if c.Argument(0).StrictEquals(n.kInitialize) {
		return c.This, n.r.SetHostData(c.This, &navigatorState{})
	}
	return js.Value{}, n.f.Construct("Navigator", 92, 11, c.This, func() error {
		return nerrors.ThrowNew(n.r, "", "ERR_ILLEGAL_CONSTRUCTOR")
	})
}

// state is this's private fields, or the TypeError of reading the private member member from an
// object that is no Navigator, at line:col.
func (n *navigatorLib) state(x *goutil.Run, line, col int, this js.Value, member string) *navigatorState {
	if d, ok := n.r.HostData(this); ok {
		if s, ok := d.(*navigatorState); ok {
			return s
		}
	}
	x.Do(line, col, func() (js.Value, error) {
		return js.Value{}, n.r.ThrowTypeError("Cannot read private member %s from an object whose class did not declare it", member)
	})
	return nil
}

// field is the getter of a private field kept once its first read makes it: this.#field ??= compute(),
// the field read at line:9, compute making it.
func (n *navigatorLib) field(c js.FunctionCall, name string, line int, member string, field func(*navigatorState) *js.Value,
	compute func(x *goutil.Run) js.Value) (js.Value, error) {
	return n.l.In(n.f, name, line, 9, c.This, js.Value{}, func(x *goutil.Run) js.Value {
		s := n.state(x, line, 9, c.This, member)
		if s == nil {
			return js.Value{}
		}
		v := field(s)
		if v.IsNullish() {
			made := compute(x)
			if x.Err != nil {
				return js.Value{}
			}
			*v = made.Keep()
		}
		return *v
	})
}

func (n *navigatorLib) hardwareConcurrency(c js.FunctionCall) (js.Value, error) {
	return n.field(c, "get hardwareConcurrency", 99, "#availableParallelism",
		func(s *navigatorState) *js.Value { return &s.availableParallelism },
		func(x *goutil.Run) js.Value {
			return x.Call(99, 36, n.getAvailableParallelism, js.Value{}, "getAvailableParallelism")
		})
}

// language is the default locale, read each time, as it may change: getDefaultLocale() || 'en-US'.
func (n *navigatorLib) language(c js.FunctionCall) (js.Value, error) {
	return n.l.In(n.f, "get language", 109, 12, c.This, js.Value{}, func(x *goutil.Run) js.Value {
		if l := x.Call(109, 12, n.getDefaultLocale, js.Value{}, "getDefaultLocale"); l.ToBoolean() || x.Err != nil {
			return l
		}
		return x.Str("en-US")
	})
}

func (n *navigatorLib) languages(c js.FunctionCall) (js.Value, error) {
	return n.field(c, "get languages", 116, "#languages",
		func(s *navigatorState) *js.Value { return &s.languages },
		func(x *goutil.Run) js.Value {
			return x.Prim(116, 25, n.freeze, x.Array(x.Get(116, 44, c.This, "language")))
		})
}

// userAgent is `Node.js/${major}`, the major version of process.version.
func (n *navigatorLib) userAgent(c js.FunctionCall) (js.Value, error) {
	return n.field(c, "get userAgent", 124, "#userAgent",
		func(s *navigatorState) *js.Value { return &s.userAgent },
		func(x *goutil.Run) js.Value {
			dot := x.Prim(124, 73, n.indexOf, n.nodeVersion, x.Str("."))
			major := x.Prim(124, 36, n.slice, n.nodeVersion, x.Number(1), dot)
			return x.Add(124, 25, x.Str("Node.js/"), major)
		})
}

func (n *navigatorLib) platformGetter(c js.FunctionCall) (js.Value, error) {
	return n.field(c, "get platform", 132, "#platform",
		func(s *navigatorState) *js.Value { return &s.platform },
		func(x *goutil.Run) js.Value {
			return x.Call(132, 24, n.getPlatform, js.Value{}, "getNavigatorPlatform", n.arch, n.platform)
		})
}

// navigatorPlatforms are the names browsers give each platform, and for some an arch.
var navigatorPlatforms = map[string]struct {
	name, ia32, x64 string
	archCol         int
}{
	"darwin":  {name: "MacIntel"},
	"win32":   {name: "Win32"},
	"linux":   {name: "Linux", ia32: "Linux i686", x64: "Linux x86_64", archCol: 21},
	"freebsd": {name: "FreeBSD", ia32: "FreeBSD i386", x64: "FreeBSD amd64", archCol: 23},
	"openbsd": {name: "OpenBSD", ia32: "OpenBSD i386", x64: "OpenBSD amd64", archCol: 23},
	"sunos":   {name: "SunOS", ia32: "SunOS i86pc", archCol: 21},
	"aix":     {name: "AIX"},
}

var navigatorArchLines = map[string]int{"linux": 55, "freebsd": 62, "openbsd": 69, "sunos": 74}

// getNavigatorPlatform(arch, platform) is the platform name a browser gives: the platform's own,
// with arch's where browsers name one, else the platform capitalized and arch.
func (n *navigatorLib) getNavigatorPlatform(c js.FunctionCall) (js.Value, error) {
	arch, platform := c.Argument(0), c.Argument(1)
	return n.l.In(n.f, "getNavigatorPlatform", 78, 13, c.This, js.Value{}, func(x *goutil.Run) js.Value {
		is := func(v js.Value, s string) bool { return v.IsString() && v.String() == s }
		if platform.IsString() {
			if p, ok := navigatorPlatforms[platform.String()]; ok {
				switch {
				case p.archCol == 0:
					return x.Str(p.name)
				case p.ia32 != "" && is(arch, "ia32"):
					return x.Str(p.ia32)
				case p.x64 != "" && is(arch, "x64"):
					return x.Str(p.x64)
				}
				return x.Add(navigatorArchLines[platform.String()], p.archCol, x.Str(p.name+" "), x.ToStr(navigatorArchLines[platform.String()], p.archCol, arch))
			}
		}
		first := x.Prim(78, 13, n.toUpperCase, x.GetK(78, 48, platform, x.Number(0)))
		rest := x.Prim(78, 55, n.slice, platform, x.Number(1))
		return x.Add(78, 92, x.Add(78, 55, first, rest), x.Add(78, 92, x.Str(" "), x.ToStr(78, 92, arch)))
	})
}
