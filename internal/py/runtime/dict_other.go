//go:build (!amd64 && !arm64) || coreoracle

package runtime

import "github.com/samyfodil/warp/internal/mem"

// The Go bodies of the dict builtins jitcore implements (docs/80), for the architectures it has no
// machine code for and for the tests that check its machine code against them (coreoracle).

func dictGetGo(r *Runtime, args []Value) (Value, error) {
	if err := unpackTuple("get", args[1:], 1, 2); err != nil {
		return Value{}, err
	}
	v, ok, err := r.dictGet(mem.Ref(args[0].Payload), args[1])
	if err != nil || ok {
		return v, err
	}
	if len(args) == 3 {
		return args[2], nil
	}
	return None, nil
}

func dictSetdefaultGo(r *Runtime, args []Value) (Value, error) {
	if err := unpackTuple("setdefault", args[1:], 1, 2); err != nil {
		return Value{}, err
	}
	return r.dictSetdefault(mem.Ref(args[0].Payload), args[1], args[2:])
}

func dictPopGo(r *Runtime, args []Value) (Value, error) {
	if err := unpackTuple("pop", args[1:], 1, 2); err != nil {
		return Value{}, err
	}
	v, ok, err := r.dictTake(mem.Ref(args[0].Payload), args[1])
	switch {
	case err != nil:
		return Value{}, err
	case ok:
		return v, nil
	case len(args) == 3:
		return args[2], nil
	}
	return Value{}, r.keyError(args[1])
}
