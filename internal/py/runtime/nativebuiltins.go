package runtime

import (
	"fmt"
	"slices"
	"unsafe"

	"github.com/samyfodil/warp/internal/jitcore"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/py/model"
	"github.com/samyfodil/warp/internal/value"
)

// A pyKernel binds a builtin, named by its holder ("builtins" for a module-level one, a type's name for
// its method) and name, to a kernel (docs/69, the Python arm). A call of it from machine code runs the
// kernel, which leaves to the Go builtin every call it does not answer. A kernel written for a
// JavaScript method (recv) takes the builtin's first argument, self, as its receiver and the rest as
// its arguments, exactly argc of them; any other takes every argument, self first, and checks their
// count itself (argc mem.PyBKAnyArgc).
type pyKernel struct {
	holder, name string
	k            jitcore.HandKernel
	argc         uint32
	recv         bool
}

// handPyKernels are the hand-written kernels whose answers are Python's for that type's own values.
var handPyKernels = []pyKernel{
	// An ASCII str whose case mapping changes no letter is its own; any other's is a new str.
	{"str", "lower", jitcore.HandPyStrLower, 0, true},
	{"str", "upper", jitcore.HandPyStrUpper, 0, true},
	// One ASCII str prefix or suffix: no start, no end, no tuple.
	{"str", "startswith", jitcore.HandStartsWith, 1, true},
	{"str", "endswith", jitcore.HandEndsWith, 1, true},
	// A list with room takes the element counted one more; a full one grows in Go.
	{"list", "append", jitcore.HandListAppend, 1, true},
}

// pyKernels are the builtins with kernels, which a runtime binds as it starts: the hand-written ones,
// then the generated kernels' Python bindings (docs/76), which take every argument and replace a hand
// kernel's binding of the same builtin.
var pyKernels = func() []pyKernel {
	ks := slices.Clone(handPyKernels)
	for _, g := range jitcore.GenBuiltins {
		for _, b := range g.Py {
			ks = slices.DeleteFunc(ks, func(k pyKernel) bool { return k.holder == b.Holder && k.name == b.Name })
			ks = append(ks, pyKernel{b.Holder, b.Name, g.K, mem.PyBKAnyArgc, false})
		}
	}
	return ks
}

// pyKernelIndex is the builtin kernel table's index of holder.name, a builtin, a builtin type's method,
// a builtin module's function or a method of a class Go defines (ioMembers or hostMembers, by the
// class's full name): a builtin type's entry follows the builtins', by its type id, for a call of the
// type itself (type(x), str(s)).
func pyKernelIndex(holder, name string) (int, bool) {
	if holder == "builtins" {
		if t, ok := typeIDs[name]; ok {
			return len(builtins) + t, true
		}
		id, ok := globalBuiltins[name]
		return id, ok
	}
	t, ok := typeIDs[holder]
	if !ok {
		if s := moduleSpecs[holder]; s != nil {
			for _, f := range s.funcs {
				if f.name == name {
					return f.id, true
				}
			}
		}
		for _, m := range append(ioMembers[holder], hostMembers[holder]...) {
			if m.name == name {
				return m.id, true
			}
		}
		return 0, false
	}
	if k, ok := typeKinds[t]; ok {
		if id, ok := methods[methodKey{k, name}]; ok {
			return id, true
		}
	}
	id, ok := typeMethods[typeKey{t, name}]
	return id, ok
}

// The builtin kernel table's words before its entries: the running thread's context's mapping at
// kernelContextOff (publishContext), the property key of an IO object's private state at
// kernelIOKeyOff, str hashing's SipHash keys at kernelHashK1Off
// and kernelHashK0Off, the builtin types' bases at kernelTypeBasesOff (typeBases), the running thread's ident at kernelIdentOff (publishIdent),
// object()'s plan at kernelObjectPlanOff (0 until the first object() made in Go, noteObjectPlan), the
// empty bytes object's ref at kernelEmptyBytesOff, the method plans' and the attribute plans' entries,
// the builtins' count.
const (
	kernelTableHead     = 88
	kernelContextOff    = 88
	kernelIOKeyOff      = 80
	kernelHashK1Off     = 72
	kernelHashK0Off     = 64
	kernelTypeBasesOff  = 56
	kernelIdentOff      = 48
	kernelObjectPlanOff = 40
	kernelEmptyBytesOff = 32
)

// typeBaseNone and typeBaseAsk are a builtin type's entry in typeBases for object, which has no
// base, and for ExceptionGroup, whose second base (isSubtype) the one entry cannot say.
const (
	typeBaseNone = 1<<32 - 1
	typeBaseAsk  = 1<<32 - 2
)

// typeBases is a pinned cell the kernels walk the builtin type hierarchy in: the types' count, then
// each builtin type's base id by id.
func (r *Runtime) typeBases() (mem.Ref, error) {
	cell, err := r.m.Alloc(value.TagNativeFnTable, uint32(4+4*len(types)))
	if err != nil {
		return 0, err
	}
	r.m.Pin(cell)
	r.m.WriteU32(cell, 0, uint32(len(types)))
	for id, t := range types {
		base := uint32(t.base)
		switch {
		case t.base < 0:
			base = typeBaseNone
		case t.name == "ExceptionGroup":
			base = typeBaseAsk
		}
		r.m.WriteU32(cell, 4+4*id, base)
	}
	return cell, nil
}

// publishIdent writes the running thread's ident where the jitcore's get_ident reads it.
func (r *Runtime) publishIdent() {
	if w := r.m.ReadUint64(mem.HdrPyBuiltinKernels); uint32(w) != 0 {
		r.m.WriteUint64(mem.Ref(uint32(w))-kernelIdentOff, uint64(r.cur.ident))
	}
}

// publishContext writes the running thread's context's mapping, a dict, where the ContextVar.get
// kernel reads it: 0 before the thread has a context. Each change of the thread, of its context
// and of the context's mapping publishes it.
func (r *Runtime) publishContext() {
	w := r.m.ReadUint64(mem.HdrPyBuiltinKernels)
	if uint32(w) == 0 {
		return
	}
	var vars uint64
	if c := r.cur.ctx; c.Kind != 0 {
		vars = uint64(r.ctxVarsOf(c))
	}
	r.m.WriteUint64(mem.Ref(uint32(w))-kernelContextOff, vars)
}

// initBuiltinKernels publishes the builtin kernel table (mem.HdrPyBuiltinKernels), an entry per
// builtin id and then one per builtin type id, the builtins' count in the word before the entries,
// the kernels' entry table (mem.HdrJitCore) the call templates jump through, the kind table
// (mem.HdrPyCounted) and the runtime as the host calls' callee (GoCall).
func (r *Runtime) initBuiltinKernels() error {
	r.m.WriteUint64(mem.HdrJitCore, jitcore.Table())
	r.goCallee.C = r
	jitcore.SetGoCallee(unsafe.Pointer(unsafe.SliceData(r.m.Bytes())), &r.goCallee)
	jitcore.SetLabCall(unsafe.Pointer(unsafe.SliceData(r.m.Bytes())))
	for k := range mem.PyCountedBytes {
		r.m.WriteUint8(mem.HdrPyCounted+mem.Ref(k), model.KindBits(uint64(k)))
	}
	n := uint32(len(builtins) + len(types))
	cell, err := r.m.Alloc(value.TagNativeFnTable, kernelTableHead+n*mem.PyBKEntrySize)
	if err != nil {
		return err
	}
	r.m.Pin(cell)
	body := cell + mem.CellHeaderSize + kernelTableHead
	r.m.WriteUint32(body-16, 0)
	r.m.WriteUint32(body-24, 0)
	r.m.WriteUint64(body-kernelObjectPlanOff, 0)
	eb, err := r.newBytes("")
	if err != nil {
		return err
	}
	r.m.WriteUint64(body-kernelEmptyBytesOff, eb.Payload)
	tb, err := r.typeBases()
	if err != nil {
		return err
	}
	r.m.WriteUint64(body-kernelTypeBasesOff, uint64(tb))
	r.m.WriteUint64(body-kernelHashK0Off, r.hashK0)
	r.m.WriteUint64(body-kernelHashK1Off, r.hashK1)
	iok, err := r.internKey(pkIOState)
	if err != nil {
		return err
	}
	r.m.WriteUint64(body-kernelIOKeyOff, uint64(iok))
	r.m.WriteUint64(body-kernelContextOff, 0)
	r.m.WriteUint64(body-8, uint64(len(builtins)))
	for i := range n {
		r.m.WriteUint64(body+mem.Ref(i)*mem.PyBKEntrySize, 0)
	}
	for _, nb := range pyKernels() {
		i, ok := pyKernelIndex(nb.holder, nb.name)
		if !ok {
			return fmt.Errorf("py: native builtin %s.%s is no builtin", nb.holder, nb.name)
		}
		w := uint32(nb.k+1) | nb.argc<<mem.PyBKArgcShift
		if nb.recv {
			w |= mem.PyBKReceiver
		}
		r.m.WriteUint32(body+mem.Ref(i)*mem.PyBKEntrySize, w)
	}
	r.m.WriteUint32(body+mem.Ref(hostCallID)*mem.PyBKEntrySize, mem.PyBKHost)
	r.m.WriteUint64(mem.HdrPyBuiltinKernels, uint64(body)|uint64(n)<<32)
	return nil
}

// NativeBuiltinHit is how many calls a builtin's kernel answered in machine code, and how many it
// declined (counted with Options.CallStats).
type NativeBuiltinHit struct {
	Name           string
	Hits, Declines int
}

// NativeBuiltinHits reports, for each builtin with a kernel, the calls its kernel answered.
func (r *Runtime) NativeBuiltinHits() []NativeBuiltinHit {
	w := r.m.ReadUint64(mem.HdrPyBuiltinKernels)
	body, n := mem.Ref(uint32(w)), int(w>>32)
	var hits []NativeBuiltinHit
	for _, nb := range pyKernels() {
		i, ok := pyKernelIndex(nb.holder, nb.name)
		if !ok || i >= n {
			continue
		}
		hits = append(hits, NativeBuiltinHit{nb.holder + "." + nb.name, int(r.m.ReadUint32(body + mem.Ref(i)*mem.PyBKEntrySize + mem.PyBKHitsOff)), r.Stats.KernelDeclines[i]})
	}
	return hits
}

// kernelIndex is the kernel table's index of the callee, a builtin or a builtin type; -1 for any
// other.
func kernelIndex(callee Value) int {
	switch callee.Kind {
	case model.KBuiltin:
		return int(callee.Payload)
	case model.KType:
		return len(builtins) + int(callee.Payload)
	}
	return -1
}

// hasBuiltinKernel reports whether the callee, a builtin or a builtin type, has a kernel: its call
// handed off when the kernel declined it.
func (r *Runtime) hasBuiltinKernel(callee Value) bool {
	j := kernelIndex(callee)
	if j < 0 {
		return false
	}
	i := uint64(j)
	w := r.m.ReadUint64(mem.HdrPyBuiltinKernels)
	body, n := mem.Ref(uint32(w)), uint64(w>>32)
	return i < n && r.m.ReadUint32(body+mem.Ref(i)*mem.PyBKEntrySize)&mem.PyBKKernelMask != 0
}
