//go:build (!amd64 && !arm64) || coreoracle

package runtime

import "github.com/samyfodil/warp/internal/mem"

// The Go bodies of the set builtins jitcore implements (docs/80), for the architectures it has no
// machine code for and for the tests that check its machine code against them (coreoracle).

func setAddGo(r *Runtime, args []Value) (Value, error) {
	if len(args) != 2 {
		return Value{}, raise("TypeError", "set.add() takes exactly one argument (%d given)", len(args)-1)
	}
	return None, r.setAdd(mem.Ref(args[0].Payload), args[1])
}

func setDiscardGo(r *Runtime, args []Value) (Value, error) {
	if len(args) != 2 {
		return Value{}, raise("TypeError", "set.discard() takes exactly one argument (%d given)", len(args)-1)
	}
	_, err := r.setDiscard(mem.Ref(args[0].Payload), args[1])
	return None, err
}

func setRemoveGo(r *Runtime, args []Value) (Value, error) {
	if len(args) != 2 {
		return Value{}, raise("TypeError", "set.remove() takes exactly one argument (%d given)", len(args)-1)
	}
	ok, err := r.setDiscard(mem.Ref(args[0].Payload), args[1])
	if err == nil && !ok {
		err = r.keyError(args[1])
	}
	return None, err
}
