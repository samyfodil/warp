package python

import (
	"context"
	_ "embed"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/samyfodil/warp/hostmod"
	pyrt "github.com/samyfodil/warp/internal/py/runtime"
	"github.com/samyfodil/wazy/component"
	"github.com/samyfodil/wazy/component/wit"
)

// componentize_py_types.py is componentize-py v0.25.1's file of that name, verbatim
// (https://github.com/bytecodealliance/componentize-py, Apache-2.0 WITH LLVM-exception): the
// Some, Ok and Err classes guests import.
//
//go:embed componentize_py_types.py
var componentizePyTypes string

// WithHostModules makes each provided interface of reg importable (docs/58 §4), at the module path
// componentize-py 0.25.1 gives an import of it, wit_world.imports.<name>, with the wit_world and
// wit_world.imports packages, componentize_py_types and warp_host (Trap, the exception a host
// function's Go error raises). They are built-in modules, so they take precedence over a package of
// the same name on sys.path; WithWorldModule renames wit_world. The registry is frozen.
func WithHostModules(reg *hostmod.Registry) Option { return func(c *config) { c.hostmods = reg } }

// WithWorldModule names the package the host modules are under (componentize-py's --world-module),
// wit_world by default.
func WithWorldModule(name string) Option { return func(c *config) { c.worldModule = name } }

type hostWorld struct {
	rt     *Runtime
	world  string
	ifaces []*hostIface
	funcs  []*hostFunc
	res    map[uint32]*hostRes
	// classes are the classes values convert to and from, by "module.Class", pinned.
	classes map[string]pyrt.Value
	types   pyrt.Value
	host    pyrt.Value
}

type hostIface struct {
	in *hostmod.Interface
	// short is the module's name under <world>.imports, module its dotted path.
	short, module string
	funcs         []*hostFunc
}

type hostFunc struct {
	f       *hostmod.Function
	iface   *hostIface
	index   int
	pyName  string
	resolve component.Resolver
	// outerResult is the function's result type when it is a result: success returns the value,
	// failure raises Err.
	outerResult *component.ResultDesc
}

type hostRes struct {
	tag   uint32
	res   *hostmod.Resource
	class string
	// owner is the provided interface declaring the resource, nil for one declared elsewhere, whose
	// class each module referring to it declares.
	owner *hostIface
}

func newHostWorld(rt *Runtime, reg *hostmod.Registry, world string) (*hostWorld, error) {
	ifaces, err := reg.Interfaces()
	if err != nil {
		return nil, err
	}
	hw := &hostWorld{rt: rt, world: world, res: map[uint32]*hostRes{}, classes: map[string]pyrt.Value{}}
	names := interfaceNames(ifaces)
	for _, in := range ifaces {
		hi := &hostIface{in: in, short: snakeName(names[in.Name])}
		hi.module = world + ".imports." + hi.short
		hw.ifaces = append(hw.ifaces, hi)
		for _, res := range in.Resources {
			hw.res[res.Tag] = &hostRes{tag: res.Tag, res: res, class: camelName(res.Name), owner: hi}
		}
		for _, f := range in.Funcs {
			if f.WIT.Accessor != wit.NotAccessor {
				return nil, fmt.Errorf("python: %s#%s: WIT accessors have no componentize-py 0.25.1 binding", in.Name, f.Name)
			}
			if f.Sig.Desc.Async {
				return nil, fmt.Errorf("python: %s#%s: async WIT functions are not bound to Python yet", in.Name, f.Name)
			}
			if len(f.Sig.Desc.Results.Named) > 0 {
				return nil, fmt.Errorf("python: %s#%s: named results", in.Name, f.Name)
			}
			fn := &hostFunc{f: f, iface: hi, index: len(hw.funcs), resolve: f.Sig.Types.Resolver()}
			switch f.WIT.Kind {
			case wit.Constructor:
				fn.pyName = "__init__"
			case wit.Method, wit.Static:
				fn.pyName = snakeName(f.Name[strings.IndexByte(f.Name, '.')+1:])
			default:
				fn.pyName = snakeName(f.Name)
			}
			if r := f.Sig.Desc.Results.Unnamed; r != nil && r.TypeIndex != nil {
				if rd, ok := fn.resolve(*r.TypeIndex).(component.ResultDesc); ok {
					fn.outerResult = &rd
				}
			}
			hw.funcs = append(hw.funcs, fn)
			hi.funcs = append(hi.funcs, fn)
		}
	}
	return hw, nil
}

// resource is the resource tag names, named name in a signature.
func (hw *hostWorld) resource(tag uint32, name string) *hostRes {
	if hr, ok := hw.res[tag]; ok {
		return hr
	}
	hr := &hostRes{tag: tag, class: camelName(name)}
	hw.res[tag] = hr
	return hr
}

// interfaceNames gives each interface the name componentize-py 0.25.1 gives its module
// (summary.rs interface_names): its short name when no other interface has it, else qualified by
// its package, and by its version when another version of the package is present.
func interfaceNames(ifaces []*hostmod.Interface) map[string]string {
	type parts struct{ ns, pkg, name, version string }
	split := func(q string) parts {
		var p parts
		q, p.version, _ = strings.Cut(q, "@")
		pkg, name, _ := strings.Cut(q, "/")
		p.ns, p.pkg, _ = strings.Cut(pkg, ":")
		p.name = name
		return p
	}
	byName := map[string]map[string]int{}
	for _, in := range ifaces {
		p := split(in.Name)
		if byName[p.name] == nil {
			byName[p.name] = map[string]int{}
		}
		byName[p.name][p.ns+":"+p.pkg]++
	}
	out := map[string]string{}
	for _, in := range ifaces {
		p := split(in.Name)
		pkgs := byName[p.name]
		switch {
		case p.version != "" && pkgs[p.ns+":"+p.pkg] > 1:
			out[in.Name] = p.ns + "-" + p.pkg + "-" + p.name + "-" + strings.ReplaceAll(p.version, ".", "-")
		case len(pkgs) == 1:
			out[in.Name] = p.name
		default:
			out[in.Name] = p.ns + "-" + p.pkg + "-" + p.name
		}
	}
	return out
}

const warpHostSource = `import weakref

class Trap(RuntimeError):
    """A host function failed: its Go implementation returned an error."""

_live = weakref.WeakValueDictionary()

def _drop(tag, rep):
    _live.pop((tag, rep), None)
    _release(tag, rep)

def _adopt(obj, tag, rep):
    if _live.get((tag, rep)) is not None:
        raise Trap("the host made a resource it already gave out")
    obj.handle = rep
    obj.finalizer = weakref.finalize(obj, _drop, tag, rep)
    _live[tag, rep] = obj
    return obj

def _wrap(cls, tag, rep):
    obj = _live.get((tag, rep))
    if obj is None:
        obj = _adopt(cls.__new__(cls), tag, rep)
    return obj

def _move(obj, tag):
    rep = obj.handle
    del obj.handle
    obj.finalizer.detach()
    _live.pop((tag, rep), None)
`

// modules are the built-in modules the host modules are.
func (hw *hostWorld) modules() map[string]func(pyrt.Value) error {
	mods := map[string]func(pyrt.Value) error{
		"componentize_py_types": func(m pyrt.Value) error {
			return hw.rt.execIn(m, "componentize_py_types.py", componentizePyTypes)
		},
		"warp_host": hw.initHost,
		hw.world: func(m pyrt.Value) error {
			if err := hw.setPackage(m); err != nil {
				return err
			}
			return hw.rt.execIn(m, hw.world+"/__init__.py", worldSource(hw.world))
		},
		hw.world + ".imports": hw.setPackage,
	}
	for _, hi := range hw.ifaces {
		mods[hi.module] = func(m pyrt.Value) error {
			return hw.rt.execIn(m, hw.world+"/imports/"+hi.short+".py", interfaceSource(hw, hi))
		}
	}
	return mods
}

func (hw *hostWorld) setPackage(m pyrt.Value) error {
	l, err := hw.rt.r.NewList(nil)
	if err != nil {
		return err
	}
	return hw.rt.r.SetAttr(m, "__path__", l)
}

func (hw *hostWorld) initHost(m pyrt.Value) error {
	r := hw.rt.r
	for name, fn := range map[string]pyrt.HostFunc{
		"_call":      hw.call,
		"_construct": hw.construct,
		"_release":   hw.release,
	} {
		f, err := r.NewHostFunc(name, m, fn)
		if err != nil {
			return err
		}
		if err := r.SetAttr(m, name, f); err != nil {
			return err
		}
	}
	if err := hw.rt.execIn(m, "warp_host.py", warpHostSource); err != nil {
		return err
	}
	hw.host = m
	r.Pin(m)
	return nil
}

// execIn runs src in module m's namespace.
func (rt *Runtime) execIn(m pyrt.Value, filename, src string) error {
	r := rt.r
	b, err := r.Import("builtins")
	if err != nil {
		return err
	}
	r.Hold(b)
	args := make([]pyrt.Value, 3)
	for i, s := range []string{src, filename, "exec"} {
		if args[i], err = r.NewStr(s); err != nil {
			return err
		}
	}
	compile, err := r.GetAttr(b, "compile")
	if err != nil {
		return err
	}
	code, err := r.Call(compile, args, nil, nil)
	if err != nil {
		return err
	}
	r.Hold(code)
	exec, err := r.GetAttr(b, "exec")
	if err != nil {
		return err
	}
	r.Hold(exec)
	d, err := r.GetAttr(m, "__dict__")
	if err != nil {
		return err
	}
	_, err = r.Call(exec, []pyrt.Value{code, d}, nil, nil)
	return err
}

// class is module's attribute name, kept for the runtime's life.
func (hw *hostWorld) class(module, name string) (pyrt.Value, error) {
	key := module + "." + name
	if c, ok := hw.classes[key]; ok {
		return c, nil
	}
	r := hw.rt.r
	m, err := r.Import(module)
	if err != nil {
		return pyrt.Value{}, err
	}
	c, err := r.GetAttr(m, name)
	if err != nil {
		return pyrt.Value{}, err
	}
	r.Pin(c)
	hw.classes[key] = c
	return c, nil
}

// trap raises warp_host.Trap for err, a host function's Go error.
func (hw *hostWorld) trap(err error) error {
	r := hw.rt.r
	c, cerr := hw.class("warp_host", "Trap")
	if cerr != nil {
		return cerr
	}
	msg, serr := r.NewStr(err.Error())
	if serr != nil {
		return serr
	}
	exc, cerr := r.Call(c, []pyrt.Value{msg}, nil, nil)
	if cerr != nil {
		return cerr
	}
	return r.Raise(exc)
}

func (hw *hostWorld) hostCall(name string, args []pyrt.Value, n int) (*hostFunc, []pyrt.Value, error) {
	r := hw.rt.r
	if len(args) != n || !r.IsInt(args[n-2]) {
		return nil, nil, pyrt.RaiseNew("TypeError", "warp_host."+name+"() takes an index and a list")
	}
	i := r.BigIntOf(args[n-2])
	if !i.IsInt64() || i.Int64() < 0 || i.Int64() >= int64(len(hw.funcs)) {
		return nil, nil, pyrt.RaiseNew("ValueError", "warp_host."+name+"(): no such host function")
	}
	fn := hw.funcs[i.Int64()]
	items, err := r.Items(args[n-1])
	if err != nil {
		return nil, nil, err
	}
	if len(items) != len(fn.f.Sig.Desc.Params) {
		return nil, nil, pyrt.RaiseNew("TypeError", fmt.Sprintf("%s() takes %d arguments, got %d", fn.pyName, len(fn.f.Sig.Desc.Params), len(items)))
	}
	return fn, items, nil
}

// invoke converts a call's arguments, moves the owned handles it passes and calls the
// implementation.
func (hw *hostWorld) invoke(fn *hostFunc, items []pyrt.Value) (hostmod.Value, error) {
	c := &conv{hw: hw, fn: fn}
	args := make([]hostmod.Value, len(items))
	for i, p := range fn.f.Sig.Desc.Params {
		v, err := c.toGo(items[i], p.Type)
		if err != nil {
			return nil, err
		}
		args[i] = v
	}
	for _, mv := range c.moves {
		if err := hw.callHost("_move", mv.obj, pyrt.Int(int64(mv.tag))); err != nil {
			return nil, err
		}
	}
	hw.rt.depth++
	out, err := fn.f.Impl(context.Background(), args)
	hw.rt.depth--
	if err != nil {
		return nil, hw.trap(err)
	}
	if fn.f.Sig.Desc.Results.Unnamed == nil {
		return nil, nil
	}
	if len(out) != 1 {
		return nil, hw.trap(fmt.Errorf("%s returned %d results, want 1", fn.f.Name, len(out)))
	}
	return out[0], nil
}

// call is warp_host._call(index, args): the host function's result, an Ok or Err for a result.
func (hw *hostWorld) call(args []pyrt.Value, kwn []string, kwv []pyrt.Value) (pyrt.Value, error) {
	fn, items, err := hw.hostCall("_call", args, 2)
	if err != nil {
		return pyrt.Value{}, err
	}
	out, err := hw.invoke(fn, items)
	if err != nil {
		return pyrt.Value{}, err
	}
	t := fn.f.Sig.Desc.Results.Unnamed
	if t == nil {
		return pyrt.None, nil
	}
	c := &conv{hw: hw, fn: fn}
	v, err := c.toPy(out, *t)
	if err != nil {
		return pyrt.Value{}, c.lift(err)
	}
	return v, nil
}

// construct is warp_host._construct(self, index, args): self becomes the resource the constructor
// made.
func (hw *hostWorld) construct(args []pyrt.Value, kwn []string, kwv []pyrt.Value) (pyrt.Value, error) {
	fn, items, err := hw.hostCall("_construct", args, 3)
	if err != nil {
		return pyrt.Value{}, err
	}
	out, err := hw.invoke(fn, items)
	if err != nil {
		return pyrt.Value{}, err
	}
	t := *fn.f.Sig.Desc.Results.Unnamed
	if fn.outerResult != nil {
		rv, ok := out.(hostmod.ResultValue)
		if !ok {
			return pyrt.Value{}, hw.trap(fmt.Errorf("%s returned %T for a result", fn.f.Name, out))
		}
		if rv.IsErr {
			c := &conv{hw: hw, fn: fn}
			v, err := c.toPy(out, t)
			if err != nil {
				return pyrt.Value{}, c.lift(err)
			}
			return pyrt.Value{}, hw.rt.r.Raise(v)
		}
		out, t = rv.Payload, *fn.outerResult.Ok
	}
	own, ok := fn.resolve(*t.TypeIndex).(component.OwnDesc)
	rep, isRep := out.(uint32)
	if !ok || !isRep {
		return pyrt.Value{}, hw.trap(fmt.Errorf("%s returned %T, not a resource representation", fn.f.Name, out))
	}
	if err := hw.callHost("_adopt", args[0], pyrt.Int(int64(own.ResourceType)), pyrt.Int(int64(rep))); err != nil {
		return pyrt.Value{}, err
	}
	return pyrt.None, nil
}

// release is warp_host._release(tag, rep): the resource's last handle dropped.
func (hw *hostWorld) release(args []pyrt.Value, kwn []string, kwv []pyrt.Value) (pyrt.Value, error) {
	r := hw.rt.r
	if len(args) != 2 || !r.IsInt(args[0]) || !r.IsInt(args[1]) {
		return pyrt.Value{}, pyrt.RaiseNew("TypeError", "warp_host._release() takes a tag and a representation")
	}
	tag, rep := r.BigIntOf(args[0]).Uint64(), r.BigIntOf(args[1]).Uint64()
	hr, ok := hw.res[uint32(tag)]
	if !ok || hr.res == nil || hr.res.Drop == nil {
		return pyrt.None, nil
	}
	hw.rt.depth++
	err := hr.res.Drop(context.Background(), uint32(rep))
	hw.rt.depth--
	if err != nil {
		return pyrt.Value{}, hw.trap(err)
	}
	return pyrt.None, nil
}

func (hw *hostWorld) callHost(name string, args ...pyrt.Value) error {
	r := hw.rt.r
	f, err := r.GetAttr(hw.host, name)
	if err != nil {
		return err
	}
	_, err = r.Call(f, args, nil, nil)
	return err
}

func sortedKeys(m map[string]bool) []string { return slices.Sorted(maps.Keys(m)) }
