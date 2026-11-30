//go:build (!amd64 && !arm64) || coreoracle

package runtime

// The Go bodies of the math functions jitcore implements (docs/80), for the architectures it has no
// machine code for and for the tests that check its machine code against them (coreoracle).

func mathGcdGo(r *Runtime, args []Value) (Value, error)       { return r.mathGcd(args) }
func mathLcmGo(r *Runtime, args []Value) (Value, error)       { return r.mathLcm(args) }
func mathIsqrtGo(r *Runtime, args []Value) (Value, error)     { return r.mathIsqrt(args) }
func mathFactorialGo(r *Runtime, args []Value) (Value, error) { return r.mathFactorial(args) }
func mathCombGo(r *Runtime, args []Value) (Value, error)      { return r.mathComb(args) }
func mathPermGo(r *Runtime, args []Value) (Value, error)      { return r.mathPerm(args) }
func mathProdKwGo(r *Runtime, args []Value) (Value, error)    { return r.mathProd(args) }
func mathDistGo(r *Runtime, args []Value) (Value, error)      { return r.mathDist(args) }
func mathSumprodGo(r *Runtime, args []Value) (Value, error)   { return r.mathSumprod(args) }
func mathFsumGo(r *Runtime, args []Value) (Value, error)      { return r.mathFsum(args) }

func mathProdGo(r *Runtime, args []Value) (Value, error) {
	if len(args) != 1 {
		return Value{}, prodPositional(len(args))
	}
	return r.mathProd(args)
}
