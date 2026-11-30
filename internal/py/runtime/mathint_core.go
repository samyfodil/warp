//go:build amd64 || arm64

package runtime

import "github.com/samyfodil/warp/internal/jitcore"

// mathProdKwFn is math.prod called with keywords: its machine code takes the iterable and start.
func mathProdKwFn(r *Runtime, args []Value) (Value, error) {
	return r.core(jitcore.GenPyMathProdKw, args)
}

// mathNextafterKwFn and mathIscloseKwFn are math.nextafter and math.isclose called with keywords.
func mathNextafterKwFn(r *Runtime, args []Value) (Value, error) {
	return r.core(jitcore.GenPyMathNextafterKw, args)
}

func mathIscloseKwFn(r *Runtime, args []Value) (Value, error) {
	return r.core(jitcore.GenPyMathIscloseKw, args)
}
