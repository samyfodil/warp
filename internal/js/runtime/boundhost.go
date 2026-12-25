package runtime

// Per-instance built-in functions: the finally thunks, a Proxy.revocable revoke function, an Intl
// object's bound compare/format. Each is a fresh function object that has to remember some JS state
// (the onFinally callback, the proxy, the Intl object), and the spec models that state as internal
// slots of the function.
//
// RULE: the state goes in the ARENA, never in a Go closure. A closure handed to DefineHostFunc is
// Go memory, and the collector (gc.go) traces only the arena and the roots it enumerates. A collection
// can run at any safe point once the host function has returned — while a finally reaction waits for
// its promise, between Proxy.revocable() and revoke(), for as long as a bound format is kept — so a
// value only the closure holds is swept, its cell is reused, and the function later acts on whatever
// took its place. (Captured Go scalars — a string, a kind, a flag — are fine; a value.Value, a cell
// ref, or a Go func that captures either, is not.) A per-call DefineHostFunc also costs a hostFuncs
// slot and its Go closure until the collector frees the function.
//
// The mechanism is the one the promise resolving functions already use: ONE host function per realm,
// installed with the builtins and rooted with them (VM.boundHosts, a realm field), and per instance a
// bound function over it (newBoundHost) whose bound arguments ARE the state. Bound arguments live in a
// TagBound cell's argument array, which the collector traces; the host function receives them as its
// leading arguments, ahead of the caller's.
//
// TestHostClosuresCaptureNoJSValues holds the line: it parses this package and engine, and fails on
// any host-function literal that captures a value.Value / mem.Ref, or captures anything it cannot
// prove scalar without a reviewed entry in its allowlist.

import "github.com/samyfodil/warp/internal/value"

// boundHostID names a shared target in VM.boundHosts.
type boundHostID int

const (
	bhFinallyThunk         boundHostID = iota // thenFinally / catchFinally — bound (onFinally, C, isCatch)
	bhFinallyValue                            // the value thunk / thrower finally chains — bound (value, isCatch)
	bhProxyRevoke                             // Proxy.revocable's revoke — bound (proxy)
	bhCollatorCompare                         // Intl.Collator's bound compare — bound (collator)
	bhNumberFormatFormat                      // Intl.NumberFormat's bound format — bound (numberFormat)
	bhDateTimeFormatFormat                    // Intl.DateTimeFormat's bound format — bound (dateTimeFormat)
	bhLazyDataGet                             // a lazy or native data property's getter — bound (holder, key, enumerable, fn id, native)
	bhLazyDataSet                             // its setter — bound the same
	bhReturnUndefined                         // a handler that returns undefined, unbound (topLevelPromise)
	numBoundHosts
)

// installBoundHosts builds the realm's shared targets. Each is a non-constructor: every function bound
// over one is an anonymous built-in non-constructor (newAnonBoundFnLen).
func (vm *VM) installBoundHosts() error {
	for id, fn := range [numBoundHosts]HostFunc{
		bhFinallyThunk:         hostFinallyThunk,
		bhFinallyValue:         hostFinallyValue,
		bhProxyRevoke:          hostProxyRevoke,
		bhCollatorCompare:      hostColBoundCompare,
		bhNumberFormatFormat:   hostNFBoundFormat,
		bhDateTimeFormatFormat: hostDTFBoundFormat,
		bhLazyDataGet:          hostLazyDataGet,
		bhLazyDataSet:          hostLazyDataSet,
		bhReturnUndefined:      hostReturnUndefined,
	} {
		f, err := vm.DefineHostFunc(fn)
		if err != nil {
			return err
		}
		vm.markNonConstructor(f)
		vm.boundHosts[id] = f
		if boundHostID(id) == bhLazyDataGet {
			if vm.lazyGetters == nil {
				vm.lazyGetters = map[uint32]struct{}{}
			}
			getID := vm.readU32(vm.objInternal(f.Ref()), value.FuncTargetOff)
			vm.keepHostID(getID)
			vm.lazyGetters[getID] = struct{}{}
		}
	}
	vm.setHostFlag(vm.boundHosts[bhFinallyValue], value.FuncFlagFinallyValue)
	return nil
}

// newBoundHost returns a fresh anonymous built-in function of the given length (name "", no
// [[Construct]]) that calls the realm's shared target id with state prepended to its arguments.
func (vm *VM) newBoundHost(id boundHostID, length int, state ...value.Value) (value.Value, error) {
	return vm.newAnonBoundFnLen(vm.boundHosts[id], state, length)
}

func hostReturnUndefined(*VM, value.Value, []value.Value) (value.Value, error) {
	return value.Undefined, nil
}
