//go:build !amd64 && !arm64

package runtime

// The sorts with keywords, which jitcore has no machine code for here: their Go bodies.

func listSortKwFn(r *Runtime, args []Value) (Value, error) { return listSortKwGo(r, args) }

func sortedKwFn(r *Runtime, args []Value) (Value, error) { return sortedKwGo(r, args) }
