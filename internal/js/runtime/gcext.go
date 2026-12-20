package runtime

import (
	"slices"

	"github.com/samyfodil/warp/internal/value"
)

// V8's gc extension (src/extensions/gc-extension.cc), which --expose-gc and --expose-gc-as install: a
// global function that collects. With no argument it runs a full collection at once. An options
// object's type ("minor", "major" or "major-snapshot"), execution ("sync" or "async") and flavor
// ("regular" or "last-resort") choose the collection, and a major-snapshot one writes a heap
// snapshot to its filename ("heap.heapsnapshot" by default). Any other argument, or an object
// naming none of them, runs a minor collection at once. An async collection runs in a task posted
// to the foreground task runner and resolves the promise the call returned.

// gcForce is the collection the gc extension asked for, which the next collection is.
type gcForce uint8

const (
	gcForcedMinor gcForce = iota + 1
	gcForcedMajor
)

// gcRequest is one call's options.
type gcRequest struct {
	force      gcForce
	async      bool
	lastResort bool
	snapshot   bool
	filename   string
}

// asyncGC is an async collection not yet run, and the promise it resolves.
type asyncGC struct {
	cell uint32
	req  gcRequest
}

// WithExposeGC installs the gc extension in every realm, as the global name ("" for none).
func WithExposeGC(name string) Option {
	return func(vm *VM) { vm.exposeGC = name }
}

// SetExposeGC is WithExposeGC for the realms made from now on, as setting V8's --expose-gc while it
// runs (V8::SetFlagsFromString) is: a realm made before keeps what it has.
func (vm *VM) SetExposeGC(name string) { vm.exposeGC = name }

// WithDeferredExtensions has the extensions (WithExposeGC) of the first realm wait for
// InstallExtensions, as V8 installs them in a context it deserializes from a snapshot after the
// globals the snapshot holds: for an embedder that makes those globals after New.
func WithDeferredExtensions() Option {
	return func(vm *VM) { vm.extDeferred = true }
}

// InstallExtensions installs, in the realm running now, the extensions WithDeferredExtensions held
// back.
func (vm *VM) InstallExtensions() error {
	if !vm.extPending {
		return nil
	}
	vm.extPending = false
	return vm.installGCExtension()
}

// installExtensions installs the extensions of a realm InstallBuiltins made, unless they wait
// (WithDeferredExtensions).
func (vm *VM) installExtensions() error {
	if vm.extDeferred {
		vm.extDeferred, vm.extPending = false, true
		return nil
	}
	return vm.installGCExtension()
}

// SetForcedGCHooks installs what a collection the gc extension asks for runs first, prologue (the
// embedder's own collection of what it dropped), and what writes the heap snapshot a major-snapshot
// collection asks for to a file, snapshot. nil is none.
func (vm *VM) SetForcedGCHooks(prologue func(), snapshot func(filename string)) {
	vm.gcForcedPrologue, vm.gcSnapshot = prologue, snapshot
}

// installGCExtension defines the realm's gc function as V8 does an extension's native function: an
// API function of the sloppy function map, global as a function declaration of a script is.
func (vm *VM) installGCExtension() error {
	if vm.exposeGC == "" {
		return nil
	}
	fn, err := vm.DefineHostFunc(hostGC)
	if err != nil {
		return err
	}
	if err := vm.setFuncName(fn.Ref(), vm.exposeGC); err != nil {
		return err
	}
	if err := vm.MakeAPIConstructor(fn); err != nil {
		return err
	}
	keyRef, err := vm.internPropKey(vm.exposeGC)
	if err != nil {
		return err
	}
	return vm.defineOwnProp(vm.globalBacking(), keyRef, fn, value.PropWritable|value.PropEnumerable)
}

func hostGC(vm *VM, _ value.Value, args []value.Value) (value.Value, error) {
	req := gcRequest{force: gcForcedMajor, filename: "heap.heapsnapshot"}
	if len(args) > 0 {
		var err error
		if req, err = vm.parseGCOptions(args[0]); err != nil {
			return value.Undefined, err
		}
	}
	if !req.async {
		vm.invokeGC(req)
		return value.Undefined, nil
	}
	p, cell, err := vm.newPromise()
	if err != nil {
		return value.Undefined, err
	}
	vm.gcAsync = append(vm.gcAsync, asyncGC{cell, req})
	if vm.taskRunner != nil {
		vm.taskRunner(func() error { return vm.runAsyncGC(cell) }, 0)
	}
	return p, nil
}

// parseGCOptions is the extension's Parse: each of type, execution and flavor read once, a value
// other than a string ignored, then filename for a major-snapshot collection. A getter's throw
// ends it.
func (vm *VM) parseGCOptions(arg value.Value) (gcRequest, error) {
	req := gcRequest{force: gcForcedMajor, filename: "heap.heapsnapshot"}
	found := false
	if arg.IsObjectLike() {
		read := func(key string) (string, error) {
			v, err := vm.GetProperty(arg, key)
			if err != nil {
				return "", err
			}
			s, _ := vm.StringContent(v)
			return s, nil
		}
		s, err := read("type")
		if err != nil {
			return req, err
		}
		switch s {
		case "minor":
			req.force, found = gcForcedMinor, true
		case "major":
			req.force, found = gcForcedMajor, true
		case "major-snapshot":
			req.force, req.snapshot, found = gcForcedMajor, true, true
		}
		if s, err = read("execution"); err != nil {
			return req, err
		}
		switch s {
		case "async":
			req.async, found = true, true
		case "sync":
			req.async, found = false, true
		}
		if s, err = read("flavor"); err != nil {
			return req, err
		}
		switch s {
		case "regular":
			req.lastResort, found = false, true
		case "last-resort":
			req.lastResort, found = true, true
		}
		if req.snapshot {
			v, err := vm.GetProperty(arg, "filename")
			if err != nil {
				return req, err
			}
			if s, ok := vm.StringContent(v); ok {
				req.filename = s
			}
		}
	}
	if !found {
		return gcRequest{force: gcForcedMinor, filename: "heap.heapsnapshot"}, nil
	}
	return req, nil
}

// invokeGC runs the collection req asks for, at once where it can (from the extension's own call or
// a task) and otherwise at the next safe point. A minor one in a heap without generations is a full
// one; a last-resort one is two full ones that give back the pages they free, as V8's
// CollectAllAvailableGarbage runs at least two.
func (vm *VM) invokeGC(req gcRequest) {
	if vm.gcForcedPrologue != nil {
		vm.gcForcedPrologue()
	}
	runs := 1
	if req.lastResort && req.force == gcForcedMajor && !req.snapshot {
		runs = 2
		vm.mem.SetReduceMemory(true)
	}
	for range runs {
		vm.forceCollect(req.force)
	}
	vm.mem.SetReduceMemory(false)
	if req.snapshot && vm.gcSnapshot != nil {
		vm.gcSnapshot(req.filename)
	}
}

// forceCollect has the next collection be f's, and runs it now unless a host call below the
// extension's own, a HoldCollection or a lowered activation it cannot walk holds values the
// collector cannot see: then the next safe point runs it (mem.RequestCollection).
func (vm *VM) forceCollect(f gcForce) {
	vm.gcForced = max(vm.gcForced, f)
	vm.mem.RequestCollection()
	if vm.hostCallDepth-vm.hostLifted <= 1 {
		vm.collect()
	}
}

// asyncGCPending reports whether an async collection is work the job drain runs: it is unless a
// foreground task runner runs them.
func (vm *VM) asyncGCPending() bool { return vm.taskRunner == nil && len(vm.gcAsync) != 0 }

// runAsyncGC is the task of the async collection that resolves the promise cell: it collects, then
// resolves it, the promise a root until then.
func (vm *VM) runAsyncGC(cell uint32) error {
	i := slices.IndexFunc(vm.gcAsync, func(a asyncGC) bool { return a.cell == cell })
	if i < 0 {
		return nil
	}
	vm.invokeGC(vm.gcAsync[i].req)
	i = slices.IndexFunc(vm.gcAsync, func(a asyncGC) bool { return a.cell == cell })
	vm.gcAsync = slices.Delete(vm.gcAsync, i, i+1)
	return vm.resolvePromise(cell, value.Undefined)
}
