package runtime

// Explicit resource management runtime support (`using` / `await using`). The compiler lowers a
// using-scope to statically-unrolled bytecode (see compiler/using.go) that captures each resource's
// dispose method at declaration time (OpDisposeMethod) and, at scope exit, calls them in reverse,
// folding any dispose error into the scope's pending completion via SuppressedError (OpDisposeMerge).
// No per-resource heap structure: the value lives in the binding's register and the captured method in
// a hidden register, both in the frame window.

import "github.com/samyfodil/warp/internal/value"

// getBySymbol reads the symbol-keyed property symRef off recv — its own ref for an object, its wrapper
// prototype for a primitive — invoking an inherited getter with this = recv. recv must not be nullish
// (the dispose path short-circuits null/undefined before calling this).
func (vm *VM) getBySymbol(recv value.Value, symRef uint32) (value.Value, error) {
	if recv.IsObjectLike() {
		return vm.readMember(recv, recv.Ref(), symRef)
	}
	proto := vm.primitiveProto(recv)
	if proto == 0 {
		return value.Undefined, nil
	}
	return vm.readMember(recv, proto, symRef)
}

// getDisposeMethod implements the spec GetDisposeMethod / the method-resolution half of
// AddDisposableResource for a `using` (async=false → @@dispose) or `await using` (async=true →
// @@asyncDispose, falling back to @@dispose) resource value v. Any non-nullish value must expose a
// callable dispose method, else a TypeError is thrown; the captured method is returned (called later
// with this = v). A null/undefined v is a permitted resource with no disposal CALL — but the marker
// returned distinguishes the disposal action the scope must still take: undefined means "no resource"
// (the slot's unreached initial value also reads undefined, so both skip), whereas for `await using`
// null means "reached, no method" — the spec still performs an Await(undefined) at disposal even when
// the value was null/undefined, so the disposal code awaits on the null marker. A sync using never
// awaits, so its nullish case returns undefined (skipped).
func (vm *VM) getDisposeMethod(v value.Value, async bool) (value.Value, error) {
	if v == value.Null || v == value.Undefined {
		if async {
			return value.Null, nil // reached await-using with no disposal method → await-only at disposal
		}
		return value.Undefined, nil // sync using with no disposal action → skipped
	}
	if async {
		m, err := vm.getBySymbol(v, vm.symAsyncDispose)
		if err != nil {
			return value.Undefined, err
		}
		if m != value.Undefined && m != value.Null {
			if !m.IsFunction() {
				return value.Undefined, vm.throwType("[Symbol.asyncDispose] is not a function")
			}
			return m, nil
		}
		// No @@asyncDispose: fall back to @@dispose. The spec wraps the sync method so its result is
		// not awaited; we return it directly and the disposal loop awaits the call result (awaiting a
		// non-thenable just adds a tick). A sync dispose returning a thenable in the
		// await-using fallback is awaited where the spec would not — add a wrapper if a test needs it.
	}
	m, err := vm.getBySymbol(v, vm.symDispose)
	if err != nil {
		return value.Undefined, err
	}
	if m == value.Undefined || m == value.Null {
		return value.Undefined, vm.throwType("using resource does not have a [Symbol.dispose] method")
	}
	if !m.IsFunction() {
		return value.Undefined, vm.throwType("[Symbol.dispose] is not a function")
	}
	return m, nil
}
