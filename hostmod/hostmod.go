// Package hostmod is the registry of host modules (docs/58): interfaces an embedder defines in WIT
// and implements in Go, which every guest the engine runs can import, a JavaScript or Python
// program or a WebAssembly component.
//
// A Registry is filled, then handed to runtimes; the first runtime freezes it. Definitions and
// implementations are shared by every runtime it is handed to, so an implementation keeps no guest
// object; what one runtime holds (its resource handles) lives in that runtime.
//
//	reg := hostmod.New()
//	if err := reg.DefineSource("kv.wit", src); err != nil {
//		return err
//	}
//	reg.Implement("example:kv/store@1.0.0", "get", get)
//	reg.ImplementResource("example:kv/store@1.0.0", "bucket", dropBucket)
//
// Values are wazy's canonical Go form of a WIT value (component.Value): bool; int32 for s8, s16
// and s32, uint32 for u8, u16 and u32, int64 and uint64; float32 and float64; rune; string; a
// []Value in field order for a record or tuple; a VariantValue; a ResultValue; the case index for
// an enum and the bit set for flags, both uint32; nil or the value for an option; the Go slice of
// the element for a list of a fixed-width primitive and a []Value for any other list; and the
// representation the host chose for a resource, a uint32. A declared failure is returned as a
// ResultValue with IsErr set; a Go error is a trap, which the guest sees as a runtime error, never
// as a value of the declared error type.
package hostmod

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"slices"
	"sort"
	"strings"
	"sync"

	"github.com/samyfodil/wazy/component"
	"github.com/samyfodil/wazy/component/wit"
)

// Value is a WIT value in its canonical Go form.
type Value = component.Value

// VariantValue and ResultValue are the canonical forms of a variant and a result.
type (
	VariantValue = component.VariantValue
	ResultValue  = component.ResultValue
)

// Func implements one WIT function: the arguments in parameter order, the result (none, or one).
type Func func(ctx context.Context, args []Value) ([]Value, error)

// AsyncFunc implements one WIT async function without holding its caller: it returns at once and
// calls done once, from any goroutine, with what a Func returns, even before it returns itself.
// ctx is cancelled when the runtime that called it closes.
type AsyncFunc func(ctx context.Context, args []Value, done func(results []Value, err error))

// Drop releases a resource representation the host minted, once the last handle to it is dropped.
type Drop func(ctx context.Context, rep uint32) error

// ErrFrozen is what changing a registry a runtime already holds returns.
var ErrFrozen = errors.New("hostmod: the registry is frozen: a runtime holds it")

// Registry holds WIT definitions and their Go implementations.
type Registry struct {
	mu      sync.Mutex
	frozen  bool
	ifaces  map[string]*Interface
	order   []string
	tags    wit.Tags
	nextTag uint32
	err     error
}

// Interface is one WIT interface of the registry. It is provided when the embedder implemented any
// of its functions, and then every function must be; an interface with none implemented supplies
// only types (an interface another one uses).
type Interface struct {
	// Name is the qualified name, "ns:pkg/name@version".
	Name      string
	WIT       *wit.Interface
	Funcs     []*Function
	Resources []*Resource
	provided  bool
}

// Function is one function of an interface, under its canonical name ("get", "[constructor]r",
// "[method]r.m", "[static]r.s").
type Function struct {
	Name string
	WIT  *wit.Func
	Sig  *wit.Signature
	Impl Func
	// AsyncImpl implements an async function instead of Impl (ImplementAsync).
	AsyncImpl AsyncFunc
}

// Resource is one resource an interface declares, with the tag its handles are minted under.
type Resource struct {
	Interface string
	Name      string
	Tag       uint32
	Drop      Drop
}

// New returns an empty registry.
func New() *Registry {
	return &Registry{ifaces: map[string]*Interface{}, tags: wit.Tags{}, nextTag: 1}
}

// DefineSource parses one WIT source and defines its interfaces, with those of its nested packages.
func (r *Registry) DefineSource(filename, src string, opts ...wit.Option) error {
	pkg, err := wit.Parse(filename, src, opts...)
	if err != nil {
		return err
	}
	return r.Define(pkg)
}

// DefineFS defines the WIT package in dir of fsys, with its deps/ directory (wit.ParseFS).
func (r *Registry) DefineFS(fsys fs.FS, dir string, opts ...wit.Option) error {
	pkg, err := wit.ParseFS(fsys, dir, opts...)
	if err != nil {
		return err
	}
	return r.Define(pkg)
}

// Define defines the interfaces of a parsed package and of its dependencies. An interface already
// defined under the same qualified name is kept.
func (r *Registry) Define(pkg *wit.Package) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.frozen {
		return ErrFrozen
	}
	for _, p := range append([]*wit.Package{pkg}, pkg.Deps...) {
		for _, wi := range p.Interfaces {
			if _, ok := r.ifaces[wi.Name]; ok {
				continue
			}
			in := &Interface{Name: wi.Name, WIT: wi}
			for _, wr := range wi.Resources {
				res := &Resource{Interface: wi.Name, Name: wr.Name, Tag: r.nextTag}
				r.nextTag++
				r.tags[wit.ResourceKey{Interface: wi.Name, Name: wr.Name}] = res.Tag
				in.Resources = append(in.Resources, res)
			}
			for _, wf := range wi.Funcs {
				in.Funcs = append(in.Funcs, &Function{Name: wf.Name, WIT: wf})
			}
			r.ifaces[wi.Name] = in
			r.order = append(r.order, wi.Name)
		}
	}
	return nil
}

// Implement sets the Go implementation of function name of interface iface.
func (r *Registry) Implement(iface, name string, impl Func) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	in, f, err := r.implementable(iface, name, impl == nil)
	if err != nil {
		return err
	}
	f.Impl, f.AsyncImpl = impl, nil
	in.provided = true
	return nil
}

// ImplementAsync sets the AsyncFunc implementing function name of interface iface, which WIT must
// declare async, and which may not take or return a resource yet.
func (r *Registry) ImplementAsync(iface, name string, impl AsyncFunc) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	in, f, err := r.implementable(iface, name, impl == nil)
	if err != nil {
		return err
	}
	sig, err := f.WIT.Signature(r.tags)
	if err != nil {
		return err
	}
	if !sig.Desc.Async {
		return fmt.Errorf("hostmod: %s#%s is not an async function", iface, name)
	}
	types := sig.Types.Resolver()
	for t := uint32(0); types(t) != nil; t++ {
		switch types(t).(type) {
		case component.OwnDesc, component.BorrowDesc:
			return fmt.Errorf("hostmod: %s#%s: an AsyncFunc with resources is not supported yet", iface, name)
		}
	}
	f.Impl, f.AsyncImpl = nil, impl
	in.provided = true
	return nil
}

func (r *Registry) implementable(iface, name string, nilImpl bool) (*Interface, *Function, error) {
	if r.frozen {
		return nil, nil, ErrFrozen
	}
	in, ok := r.ifaces[iface]
	if !ok {
		return nil, nil, fmt.Errorf("hostmod: no interface %s", iface)
	}
	i := slices.IndexFunc(in.Funcs, func(f *Function) bool { return f.Name == name })
	if i < 0 {
		return nil, nil, fmt.Errorf("hostmod: interface %s has no function %s", iface, name)
	}
	if nilImpl {
		return nil, nil, fmt.Errorf("hostmod: %s#%s: nil implementation", iface, name)
	}
	return in, in.Funcs[i], nil
}

// ImplementResource sets what releases a representation of resource name of interface iface (nil:
// nothing to release).
func (r *Registry) ImplementResource(iface, name string, drop Drop) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.frozen {
		return ErrFrozen
	}
	in, ok := r.ifaces[iface]
	if !ok {
		return fmt.Errorf("hostmod: no interface %s", iface)
	}
	i := slices.IndexFunc(in.Resources, func(res *Resource) bool { return res.Name == name })
	if i < 0 {
		return fmt.Errorf("hostmod: interface %s has no resource %s", iface, name)
	}
	in.Resources[i].Drop = drop
	return nil
}

// Freeze ends the registry's definition, as handing it to a runtime does: every function of a
// provided interface must be implemented, and each signature is built. It is idempotent.
func (r *Registry) Freeze() error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.frozen {
		return r.err
	}
	r.frozen = true
	var missing []string
	for _, name := range r.order {
		in := r.ifaces[name]
		for _, f := range in.Funcs {
			sig, err := f.WIT.Signature(r.tags)
			if err != nil {
				r.err = err
				return err
			}
			f.Sig = sig
			if in.provided && f.Impl == nil && f.AsyncImpl == nil {
				missing = append(missing, name+"#"+f.Name)
			}
		}
	}
	if len(missing) > 0 {
		r.err = fmt.Errorf("hostmod: provided interfaces lack implementations: %s", strings.Join(missing, ", "))
	}
	return r.err
}

// Interfaces freezes the registry and returns its provided interfaces, by name.
func (r *Registry) Interfaces() ([]*Interface, error) {
	if err := r.Freeze(); err != nil {
		return nil, err
	}
	var out []*Interface
	for _, name := range r.order {
		if in := r.ifaces[name]; in.provided {
			out = append(out, in)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, nil
}

// Interface freezes the registry and returns the interface called name, provided or not.
func (r *Registry) Interface(name string) (*Interface, error) {
	if err := r.Freeze(); err != nil {
		return nil, err
	}
	in, ok := r.ifaces[name]
	if !ok {
		return nil, fmt.Errorf("hostmod: no interface %s", name)
	}
	return in, nil
}

// ResourceByTag freezes the registry and returns the resource whose handles are minted under tag,
// with its interface.
func (r *Registry) ResourceByTag(tag uint32) (*Resource, *Interface, error) {
	if err := r.Freeze(); err != nil {
		return nil, nil, err
	}
	for _, name := range r.order {
		in := r.ifaces[name]
		for _, res := range in.Resources {
			if res.Tag == tag {
				return res, in, nil
			}
		}
	}
	return nil, nil, fmt.Errorf("hostmod: no resource with tag %d", tag)
}

// ComponentOptions freezes the registry and returns what satisfies a WebAssembly component's
// imports of the provided interfaces: each function, each resource's tag and its drop.
func (r *Registry) ComponentOptions() ([]component.Option, error) {
	ifaces, err := r.Interfaces()
	if err != nil {
		return nil, err
	}
	var opts []component.Option
	for _, in := range ifaces {
		for _, res := range in.Resources {
			opts = append(opts, component.WithResourceTag(in.Name, res.Name, res.Tag))
			if res.Drop != nil {
				opts = append(opts, component.WithHostResourceDtor(res.Tag, res.Drop))
			}
		}
		for _, f := range in.Funcs {
			if f.AsyncImpl != nil {
				opts = append(opts, asyncImport(in.Name, f))
				continue
			}
			opts = append(opts, component.WithImportCustom(in.Name, f.Name, component.HostFunc(f.Impl), f.Sig.Desc, f.Sig.Types.Resolver()))
		}
	}
	return opts, nil
}

// asyncImport serves an AsyncFunc to a guest, which may lower it async or sync and call it under
// Instance.Call or CallAsync.
func asyncImport(iface string, f *Function) component.Option {
	desc, types := f.Sig.Desc, f.Sig.Types.Resolver()
	return component.WithInstanceOptions(func() []component.Option {
		var inst *component.Instance
		return []component.Option{
			component.WithInstanceHook(func(i *component.Instance) { inst = i }),
			component.WithAsyncImportCustom(iface, f.Name, func(ctx context.Context, args []Value, call *component.AsyncCall) error {
				c := &asyncCall{name: f.Name, call: call}
				f.AsyncImpl(ctx, args, c.done)
				return c.returned(inst)
			}, desc, types),
		}
	})
}

// asyncCall is one guest call of an AsyncFunc. A done before the AsyncFunc returned completes it
// at once. Otherwise the call holds the instance (Instance.Hold), and done, from any goroutine,
// posts the completion to the instance's scheduler. An error traps the call either way.
type asyncCall struct {
	name    string
	call    *component.AsyncCall
	mu      sync.Mutex
	settled bool
	err     error
	post    func(func() error)
}

func (c *asyncCall) done(res []Value, err error) {
	c.mu.Lock()
	if c.settled {
		c.mu.Unlock()
		panic(fmt.Sprintf("hostmod: %s: done called twice", c.name))
	}
	c.settled = true
	post := c.post
	if post == nil {
		// Under mu: the call stays the AsyncFunc's until Resolve hands wazy the results.
		defer c.mu.Unlock()
		if err != nil {
			c.err = err
		} else {
			c.call.Resolve(res)
		}
		return
	}
	c.mu.Unlock()
	post(func() error {
		if err != nil {
			return err
		}
		c.call.Resolve(res)
		return nil
	})
}

// returned is what the call returns once the AsyncFunc did, taking a hold for a done still to come.
func (c *asyncCall) returned(inst *component.Instance) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.settled {
		c.post = inst.Hold()
	}
	return c.err
}
