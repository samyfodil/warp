//go:build !amd64 && !arm64

package runtime

// mathProdKwFn is math.prod called with keywords, which jitcore has no machine code for here.
func mathProdKwFn(r *Runtime, args []Value) (Value, error) { return mathProdKwGo(r, args) }

func mathNextafterKwFn(r *Runtime, args []Value) (Value, error) { return mathNextafterKwGo(r, args) }
func mathIscloseKwFn(r *Runtime, args []Value) (Value, error)   { return mathIscloseKwGo(r, args) }
