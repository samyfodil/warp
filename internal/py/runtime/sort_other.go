//go:build (!amd64 && !arm64) || coreoracle

package runtime

// The Go bodies of the sort builtins jitcore implements (docs/80), for the architectures it has no
// machine code for and for the tests that check its machine code against them (coreoracle): the
// positional calls, and the calls with their keywords made arguments (x, key, reverse).

func listSortGo(r *Runtime, args []Value) (Value, error) {
	if len(args) != 1 {
		return Value{}, raise("TypeError", "sort() takes no positional arguments")
	}
	return r.sortGo(args[0], None, false, false)
}

func sortedGo(r *Runtime, args []Value) (Value, error) {
	if len(args) != 1 {
		return Value{}, raise("TypeError", "sorted expected 1 argument, got %d", len(args))
	}
	return r.sortGo(args[0], None, false, true)
}

func listSortKwGo(r *Runtime, args []Value) (Value, error) {
	return r.sortGo(args[0], args[1], args[2].Payload != 0, false)
}

func sortedKwGo(r *Runtime, args []Value) (Value, error) {
	return r.sortGo(args[0], args[1], args[2].Payload != 0, true)
}
